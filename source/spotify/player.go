package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zcag/wisp/internal/connector"
	"github.com/zcag/wisp/internal/core"
)

const (
	scopeRead    = "user-read-playback-state"
	scopeControl = "user-modify-playback-state"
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
func session(p player, at time.Time, control bool, from func(kind, uri string) string) (connector.MediaSession, bool) {
	if p.Item == nil && p.Type != "ad" {
		return connector.MediaSession{}, false
	}
	s := connector.MediaSession{ID: p.Device.ID, Player: "Spotify", Device: p.Device.Name, DeviceKind: deviceKinds[strings.ToLower(p.Device.Type)],
		Playing: p.IsPlaying, PositionMs: p.Progress, At: at, Repeat: repeats[p.Repeat], Can: []connector.MediaOp{}}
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
		s.Track = core.Track{ID: it.ID, Title: it.Name, DurationMs: it.DurationMs, Link: it.URLs.Spotify, ISRC: it.ExternalIDs.ISRC, Kind: "track"}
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
		s.Track = core.Track{Kind: "ad", Title: "Advertisement"}
	}
	if c := p.Context; c != nil && c.Type != "" {
		s.From = &connector.MediaFrom{Kind: c.Type, Link: c.URLs.Spotify}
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
	add := func(op connector.MediaOp, disallowed ...string) {
		for _, d := range disallowed {
			if no[d] {
				return
			}
		}
		s.Can = append(s.Can, op)
	}
	add(connector.MediaPlay, "resuming")
	add(connector.MediaPause, "pausing")
	add(connector.MediaNext, "skipping_next")
	add(connector.MediaPrevious, "skipping_prev")
	if p.Type != "ad" {
		add(connector.MediaSeek, "seeking")
	}
	add(connector.MediaShuffle, "toggling_shuffle")
	add(connector.MediaRepeat, "toggling_repeat_context", "toggling_repeat_track")
	if s.Volume != nil {
		s.Can = append(s.Can, connector.MediaVolume)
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
	for try := 0; ; try++ {
		tok, err := sp.access(ctx)
		if err != nil {
			return 0, err
		}
		req, err := http.NewRequestWithContext(ctx, method, sp.api+path, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := client.Do(req)
		if err != nil {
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
func (sp *Spotify) readPlayer(ctx context.Context) (connector.MediaSession, bool, error) {
	var p player
	start := time.Now()
	status, err := sp.call(ctx, http.MethodGet, "/v1/me/player?additional_types=episode", &p)
	if err != nil {
		return connector.MediaSession{}, false, err
	}
	at := start.Add(time.Since(start) / 2)
	if status == http.StatusNoContent {
		return connector.MediaSession{}, false, nil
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
		sp.env.Log.Info("now playing is off: the sign-in lacks " + scopeRead)
		return
	}
	fails := 0
	for {
		s, ok, err := sp.readPlayer(ctx)
		if ctx.Err() != nil {
			sp.env.Sink.Ephemeral(connector.NowPlaying{})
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
			sp.env.Log.Warn("now playing is off: Spotify refused the player", "reason", ae.reason)
			return
		case err != nil:
			fails++
			wait = min(idleEvery, playingEvery<<min(fails, 4))
			if fails == 1 || fails%20 == 0 {
				sp.env.Log.Warn("player read failed", "err", err, "fails", fails)
			}
		default:
			fails = 0
			np := connector.NowPlaying{}
			if ok {
				np.Sessions = []connector.MediaSession{s}
				wait = pausedEvery
				if s.Playing {
					wait = playingEvery
					if left := time.Duration(s.Track.DurationMs-s.PositionMs) * time.Millisecond; left > 0 && left < wait {
						wait = left + 300*time.Millisecond
					}
				}
			}
			sp.env.Sink.Ephemeral(np)
		}
		select {
		case <-ctx.Done():
			sp.env.Sink.Ephemeral(connector.NowPlaying{})
			return
		case <-sp.refresh:
		case <-time.After(wait):
		}
	}
}

func (sp *Spotify) RefreshPlayer(ctx context.Context) error {
	select {
	case sp.refresh <- struct{}{}:
	default:
	}
	return nil
}

func (sp *Spotify) Control(ctx context.Context, device string, c connector.MediaCommand) error {
	if !sp.can(scopeControl) {
		return errors.New("spotify: the sign-in lacks " + scopeControl + "; set Spotify up again with it")
	}
	q := url.Values{}
	if device != "" && device != "active" {
		q.Set("device_id", device)
	}
	method, path := http.MethodPut, ""
	switch c.Op {
	case connector.MediaPlay:
		path = "play"
	case connector.MediaPause:
		path = "pause"
	case connector.MediaNext:
		method, path = http.MethodPost, "next"
	case connector.MediaPrevious:
		method, path = http.MethodPost, "previous"
	case connector.MediaSeek:
		path = "seek"
		q.Set("position_ms", strconv.FormatInt(max(c.PositionMs, 0), 10))
	case connector.MediaVolume:
		path = "volume"
		q.Set("volume_percent", strconv.Itoa(min(max(c.Volume, 0), 100)))
	case connector.MediaShuffle:
		path = "shuffle"
		q.Set("state", strconv.FormatBool(c.Shuffle))
	case connector.MediaRepeat:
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
