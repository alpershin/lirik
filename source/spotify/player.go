package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source"
)

const (
	scopeRead    = "user-read-playback-state"
	scopeControl = "user-modify-playback-state"
	scopeStream  = "streaming"
	scopeEmail   = "user-read-email"
	scopePrivate = "user-read-private"
	playingEvery = 3 * time.Second
	pausedEvery  = 10 * time.Second
	idleEvery    = 30 * time.Second
)

type image struct {
	URL string `json:"url"`
}

type item struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	Name       string  `json:"name"`
	DurationMs int64   `json:"duration_ms"`
	Images     []image `json:"images"`
	Artists    []struct {
		Name string `json:"name"`
		URI  string `json:"uri"`
	} `json:"artists"`
	Album struct {
		Name   string  `json:"name"`
		Images []image `json:"images"`
	} `json:"album"`
	Show struct {
		Name   string  `json:"name"`
		Images []image `json:"images"`
	} `json:"show"`
	ExternalIDs struct {
		ISRC string `json:"isrc"`
	} `json:"external_ids"`
	URLs struct {
		Spotify string `json:"spotify"`
	} `json:"external_urls"`
}

type player struct {
	Device struct {
		ID             string `json:"id"`
		Name           string `json:"name"`
		Type           string `json:"type"`
		Volume         *int   `json:"volume_percent"`
		SupportsVolume bool   `json:"supports_volume"`
		Restricted     bool   `json:"is_restricted"`
	} `json:"device"`
	Shuffle   bool   `json:"shuffle_state"`
	Repeat    string `json:"repeat_state"`
	Progress  int64  `json:"progress_ms"`
	IsPlaying bool   `json:"is_playing"`
	Type      string `json:"currently_playing_type"`
	Item      *item  `json:"item"`
	Context   *struct {
		Type string `json:"type"`
		URI  string `json:"uri"`
		URLs struct {
			Spotify string `json:"spotify"`
		} `json:"external_urls"`
	} `json:"context"`
	Actions struct {
		Disallows map[string]bool `json:"disallows"`
	} `json:"actions"`
}

var deviceKinds = map[string]string{"computer": "computer", "smartphone": "phone", "tablet": "phone", "speaker": "speaker",
	"tv": "tv", "avr": "speaker", "stb": "tv", "audiodongle": "speaker", "gameconsole": "tv", "castvideo": "tv",
	"castaudio": "speaker", "automobile": "car", "smartwatch": "phone"}

var repeats = map[string]string{"off": "off", "context": "all", "track": "one"}

// session is the player as the core shows it; from names what it plays
// from, looked up once per playlist.
func session(p player, at time.Time, control bool, from func(kind, uri string) string) (now.Session, bool) {
	if p.Item == nil && p.Type != "ad" {
		return now.Session{}, false
	}
	s := now.Session{ID: p.Device.ID, Player: "Spotify", Device: p.Device.Name, DeviceKind: deviceKinds[strings.ToLower(p.Device.Type)],
		Playing: p.IsPlaying, PositionMs: p.Progress, At: at, Repeat: repeats[p.Repeat], Can: []now.Op{}}
	if s.ID == "" {
		s.ID = "active"
	}
	if s.DeviceKind == "" {
		s.DeviceKind = "other"
	}
	shuffle := p.Shuffle
	s.Shuffle = &shuffle
	if p.Device.SupportsVolume && p.Device.Volume != nil {
		s.Volume = p.Device.Volume
	}
	if it := p.Item; it != nil {
		s.Track = now.Track{ID: it.ID, Title: it.Name, DurationMs: it.DurationMs, Link: it.URLs.Spotify, ISRC: it.ExternalIDs.ISRC, Kind: "track"}
		for _, a := range it.Artists {
			s.Track.Artists = append(s.Track.Artists, a.Name)
		}
		images := it.Album.Images
		s.Track.Album = it.Album.Name
		if it.Type == "episode" {
			s.Track.Kind, s.Track.Album, images = "episode", it.Show.Name, append(it.Images, it.Show.Images...)
			s.Track.Artists = []string{it.Show.Name}
		}
		if len(images) > 0 {
			s.Track.Art = images[0].URL
		}
		if s.Track.Link == "" && it.ID != "" {
			s.Track.Link = "https://open.spotify.com/" + cmp(it.Type, "track") + "/" + it.ID
		}
	}
	if p.Type == "ad" {
		s.Track = now.Track{Kind: "ad", Title: "Advertisement"}
	}
	if c := p.Context; c != nil && c.Type != "" {
		s.From = &now.From{Kind: c.Type, Link: c.URLs.Spotify}
		switch c.Type {
		case "album":
			s.From.Name = s.Track.Album
		case "artist":
			if it := p.Item; it != nil {
				for _, a := range it.Artists {
					if a.URI == c.URI {
						s.From.Name = a.Name
					}
				}
			}
		case "collection":
			s.From.Kind, s.From.Name = "playlist", "Liked Songs"
		case "show":
			s.From.Name = s.Track.Album
		default:
			if from != nil {
				s.From.Name = from(c.Type, c.URI)
			}
		}
	}
	if !control || p.Device.Restricted {
		return s, true
	}
	no := p.Actions.Disallows
	add := func(op now.Op, disallowed ...string) {
		for _, d := range disallowed {
			if no[d] {
				return
			}
		}
		s.Can = append(s.Can, op)
	}
	add(now.Play, "resuming")
	add(now.Pause, "pausing")
	add(now.Next, "skipping_next")
	add(now.Previous, "skipping_prev")
	if p.Type != "ad" {
		add(now.Seek, "seeking")
	}
	add(now.Shuffle, "toggling_shuffle")
	add(now.Repeat, "toggling_repeat_context", "toggling_repeat_track")
	if s.Volume != nil {
		s.Can = append(s.Can, now.Volume)
	}
	return s, true
}

func cmp(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

type apiError struct {
	status int
	reason string
}

func (e *apiError) Error() string {
	switch {
	case e.reason == "PREMIUM_REQUIRED":
		return "Spotify controls playback only on a Premium account"
	case e.reason == "NO_ACTIVE_DEVICE" || e.status == http.StatusNotFound:
		return "nothing is playing on Spotify right now"
	case e.reason != "":
		return "Spotify refused: " + strings.ToLower(strings.ReplaceAll(e.reason, "_", " "))
	}
	return fmt.Sprintf("spotify: %d", e.status)
}

// call is one Web API request whose refusals are the caller's to judge: a
// 401 gets one fresh token, anything else not 2xx is an apiError (or a
// rateLimited). out is filled only by a 200 with a body.
func (sp *Spotify) call(ctx context.Context, method, path string, out any) (int, error) {
	return sp.callBody(ctx, method, path, nil, out)
}

func (sp *Spotify) callBody(ctx context.Context, method, path string, body []byte, out any) (int, error) {
	for try := 0; ; try++ {
		tok, err := sp.access(ctx)
		if err != nil {
			return 0, err
		}
		var r io.Reader
		if len(body) > 0 {
			r = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, sp.api+path, r)
		if err != nil {
			return 0, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			client.CloseIdleConnections()
			return 0, err
		}
		if res.StatusCode == http.StatusUnauthorized && try == 0 {
			res.Body.Close()
			sp.forget()
			continue
		}
		defer res.Body.Close()
		switch {
		case res.StatusCode == http.StatusTooManyRequests:
			return res.StatusCode, limited(res)
		case res.StatusCode >= 300:
			var e struct {
				Error struct {
					Reason string `json:"reason"`
				} `json:"error"`
			}
			json.NewDecoder(res.Body).Decode(&e)
			return res.StatusCode, &apiError{status: res.StatusCode, reason: e.Error.Reason}
		case res.StatusCode == http.StatusOK && out != nil:
			return res.StatusCode, json.NewDecoder(res.Body).Decode(out)
		}
		return res.StatusCode, nil
	}
}

func (sp *Spotify) can(scope string) bool {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return slices.Contains(sp.scopes, scope)
}

// readPlayer asks for the player and reports it; At is the middle of the
// request, the best guess of when Spotify read the position.
func (sp *Spotify) readPlayer(ctx context.Context) (now.Session, bool, error) {
	var p player
	start := time.Now()
	status, err := sp.call(ctx, http.MethodGet, "/v1/me/player?additional_types=episode", &p)
	if err != nil {
		return now.Session{}, false, err
	}
	at := start.Add(time.Since(start) / 2)
	if status == http.StatusNoContent {
		return now.Session{}, false, nil
	}
	s, ok := session(p, at, sp.can(scopeControl), func(kind, uri string) string { return sp.contextName(ctx, kind, uri) })
	return s, ok, nil
}

func (sp *Spotify) contextName(ctx context.Context, kind, uri string) string {
	if kind != "playlist" {
		return ""
	}
	sp.mu.Lock()
	name, ok := sp.names[uri]
	sp.mu.Unlock()
	if ok {
		return name
	}
	id := uri[strings.LastIndex(uri, ":")+1:]
	var pl struct {
		Name string `json:"name"`
	}
	if _, err := sp.call(ctx, http.MethodGet, "/v1/playlists/"+url.PathEscape(id)+"?fields=name", &pl); err != nil {
		var rl *rateLimited
		if errors.As(err, &rl) {
			return ""
		}
	}
	sp.mu.Lock()
	if len(sp.names) > 200 {
		clear(sp.names)
	}
	sp.names[uri] = pl.Name
	sp.mu.Unlock()
	return pl.Name
}

// playerLoop reports the player while the account runs: every 3 seconds
// while playing (and as the track should end), every 10 while paused,
// every 30 while nothing plays, at once when asked.
func (sp *Spotify) playerLoop(ctx context.Context) {
	if !sp.can(scopeRead) {
		sp.env.Status(source.Failed, "The sign-in lacks "+scopeRead+": sign in again")
		return
	}
	fails := 0
	for {
		s, ok, err := sp.readPlayer(ctx)
		if ctx.Err() != nil {
			sp.env.Report(nil)
			return
		}
		wait := idleEvery
		var rl *rateLimited
		var ae *apiError
		switch {
		case errors.As(err, &rl):
			wait = rl.wait
			sp.env.Log.Warn("player rate limited", "wait", wait)
		case errors.As(err, &ae) && ae.status == http.StatusForbidden:
			sp.env.Status(source.Failed, "Spotify refused to show what plays: "+ae.reason)
			return
		case err != nil:
			fails++
			wait = min(idleEvery, playingEvery<<min(fails, 4))
			if fails == 1 || fails%20 == 0 {
				sp.env.Log.Warn("player read failed", "err", err, "fails", fails)
			}
		default:
			fails = 0
			var np []now.Session
			if ok {
				np = []now.Session{s}
				wait = pausedEvery
				if s.Playing {
					wait = playingEvery
					if left := time.Duration(s.Track.DurationMs-s.PositionMs) * time.Millisecond; left > 0 && left < wait {
						wait = left + 300*time.Millisecond
					}
				}
			}
			sp.env.Report(np)
			sp.env.Status(source.Connected, "")
		}
		select {
		case <-ctx.Done():
			sp.env.Report(nil)
			return
		case <-sp.refresh:
		case <-time.After(wait):
		}
	}
}

func (sp *Spotify) Refresh(ctx context.Context) error {
	select {
	case sp.refresh <- struct{}{}:
	default:
	}
	return nil
}

func (sp *Spotify) Control(ctx context.Context, device string, c now.Command) error {
	if !sp.can(scopeControl) {
		return errors.New("spotify: the sign-in lacks " + scopeControl + "; set Spotify up again with it")
	}
	q := url.Values{}
	if device != "" && device != "active" {
		q.Set("device_id", device)
	}
	method, path := http.MethodPut, ""
	switch c.Op {
	case now.Play:
		path = "play"
	case now.Pause:
		path = "pause"
	case now.Next:
		method, path = http.MethodPost, "next"
	case now.Previous:
		method, path = http.MethodPost, "previous"
	case now.Seek:
		path = "seek"
		q.Set("position_ms", strconv.FormatInt(max(c.PositionMs, 0), 10))
	case now.Volume:
		path = "volume"
		q.Set("volume_percent", strconv.Itoa(min(max(c.Volume, 0), 100)))
	case now.Shuffle:
		path = "shuffle"
		q.Set("state", strconv.FormatBool(c.Shuffle))
	case now.Repeat:
		state := map[string]string{"off": "off", "all": "context", "one": "track"}[c.Repeat]
		if state == "" {
			return fmt.Errorf("spotify: repeat %q", c.Repeat)
		}
		path = "repeat"
		q.Set("state", state)
	default:
		return fmt.Errorf("spotify: %q is not a player command", c.Op)
	}
	p := "/v1/me/player/" + path
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	_, err := sp.call(ctx, method, p, nil)
	return err
}

type apiTrack struct {
	URI        string `json:"uri"`
	ID         string `json:"id"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	DurationMs int64  `json:"duration_ms"`
	Explicit   bool   `json:"explicit"`
	Artists    []struct {
		Name string `json:"name"`
	} `json:"artists"`
	Album struct {
		Name   string  `json:"name"`
		Images []image `json:"images"`
	} `json:"album"`
}

func (t apiTrack) toSearchTrack() now.SearchTrack {
	out := now.SearchTrack{
		URI:        t.URI,
		ID:         t.ID,
		Title:      t.Name,
		Album:      t.Album.Name,
		DurationMs: t.DurationMs,
		Explicit:   t.Explicit,
	}
	for _, a := range t.Artists {
		if a.Name != "" {
			out.Artists = append(out.Artists, a.Name)
		}
	}
	// Prefer medium thumbnail (~300px, usually index 1) for fast list rendering.
	if n := len(t.Album.Images); n > 0 {
		idx := min(1, n-1)
		out.Art = t.Album.Images[idx].URL
	}
	return out
}

// Search queries Spotify's track catalog using the signed-in owner's token.
func (sp *Spotify) Search(ctx context.Context, query string, limit int) ([]now.SearchTrack, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []now.SearchTrack{}, nil
	}
	// Spotify answers 400 to a limit over 10 for apps in development mode.
	if limit <= 0 || limit > 10 {
		limit = 10
	}
	q := url.Values{"q": {query}, "type": {"track"}, "limit": {strconv.Itoa(limit)}}
	var res struct {
		Tracks struct {
			Items []apiTrack `json:"items"`
		} `json:"tracks"`
	}
	if _, err := sp.call(ctx, http.MethodGet, "/v1/search?"+q.Encode(), &res); err != nil {
		return nil, err
	}
	out := make([]now.SearchTrack, 0, len(res.Tracks.Items))
	for _, it := range res.Tracks.Items {
		if it.URI == "" || it.Name == "" {
			continue
		}
		out = append(out, it.toSearchTrack())
	}
	return out, nil
}

// Queue returns the upcoming tracks in the user's Spotify playback queue.
func (sp *Spotify) Queue(ctx context.Context) ([]now.SearchTrack, error) {
	var res struct {
		Queue []apiTrack `json:"queue"`
	}
	status, err := sp.call(ctx, http.MethodGet, "/v1/me/player/queue", &res)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent {
		return []now.SearchTrack{}, nil
	}
	out := make([]now.SearchTrack, 0, min(len(res.Queue), 20))
	for _, it := range res.Queue {
		if it.Type != "" && it.Type != "track" {
			continue
		}
		if it.URI == "" || it.Name == "" {
			continue
		}
		out = append(out, it.toSearchTrack())
		if len(out) >= 20 {
			break
		}
	}
	return out, nil
}

// Enqueue adds a Spotify track URI to the user's playback queue.
func (sp *Spotify) Enqueue(ctx context.Context, uri string) error {
	if !sp.can(scopeControl) {
		return errors.New("spotify: the sign-in lacks " + scopeControl + "; set Spotify up again with it")
	}
	if !strings.HasPrefix(uri, "spotify:track:") || len(uri) <= len("spotify:track:") {
		return errors.New("spotify: invalid track URI")
	}
	q := url.Values{"uri": {uri}}
	if _, err := sp.call(ctx, http.MethodPost, "/v1/me/player/queue?"+q.Encode(), nil); err != nil {
		return err
	}
	_ = sp.Refresh(ctx)
	return nil
}

// WebToken returns a fresh access token for the Spotify Web Playback SDK.
func (sp *Spotify) WebToken(ctx context.Context) (string, time.Time, error) {
	if !sp.can(scopeStream) {
		return "", time.Time{}, errors.New("spotify: войди в Spotify заново (Sources → «Войти заново»), чтобы включить звук в браузере: у входа нет разрешения streaming")
	}
	tok, err := sp.access(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	sp.mu.Lock()
	exp := sp.tok.Expires
	sp.mu.Unlock()
	return tok, exp, nil
}

// Transfer moves Spotify playback to deviceID (e.g. a Web Playback SDK browser device).
func (sp *Spotify) Transfer(ctx context.Context, deviceID string, play bool) error {
	if !sp.can(scopeControl) {
		return errors.New("spotify: the sign-in lacks " + scopeControl + "; set Spotify up again with it")
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return errors.New("spotify: deviceId is required")
	}
	body, _ := json.Marshal(map[string]any{"device_ids": []string{deviceID}, "play": play})
	if _, err := sp.callBody(ctx, http.MethodPut, "/v1/me/player", body, nil); err != nil {
		return err
	}
	_ = sp.Refresh(ctx)
	return nil
}
