// Package spotify follows the user's Spotify: what plays now on which
// device, with control of it (a MediaPlayer and MediaController), and every
// play a message in one Listening conversation that never notifies, for the
// journal's day of music.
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
	"sync"
	"time"

	"github.com/zcag/wisp/internal/connector"
	"github.com/zcag/wisp/internal/core"
)

func init() {
	connector.Register(connector.Info{
		Channel:     core.Spotify,
		Name:        "Spotify",
		Color:       "#1DB954",
		Mark:        connector.Mark{Path: "M12 2.5a9.5 9.5 0 1 0 0 19a9.5 9.5 0 1 0 0-19zM6.5 9c3.5-1 8-.7 11 1M7.2 12.3c3-.8 6.5-.4 9 1M7.8 15.3c2.3-.5 4.8-.3 6.8.8", Line: true},
		Description: "What plays on Spotify now, with its lyrics and the controls, every play in one quiet Listening conversation, and the day's music in the journal.",
		Factory: func(env connector.Env) (connector.Connector, error) {
			return &Spotify{env: env, submitted: make(chan struct{}, 1), refresh: make(chan struct{}, 1), names: map[string]string{}, accounts: accountsURL, api: apiURL}, nil
		},
	})
}

const (
	accountsURL = "https://accounts.spotify.com"
	apiURL      = "https://api.spotify.com"
	scope       = "user-read-recently-played"
	kvSetup     = "setup"
	kvToken     = "token"
	kvCursor    = "cursor"
	every       = 20 * time.Minute
	pageSize    = 50
	maxPages    = 5
	plays       = "plays"
)

var form = connector.SetupInfo{Kind: "form",
	Message: "Make an app at developer.spotify.com/dashboard (Web API, any redirect URI such as http://127.0.0.1:8888/callback), " +
		"open accounts.spotify.com/authorize?response_type=code&scope=user-read-recently-played+user-read-playback-state+user-modify-playback-state&client_id=<client id>&redirect_uri=<that URI>, " +
		"and exchange the code from the address you land on for a refresh token: POST accounts.spotify.com/api/token with " +
		"grant_type=authorization_code, the code and the redirect URI, the client id and secret as Basic auth. Wisp reads what you played and what plays now; " +
		"with user-modify-playback-state it also pauses, skips and seeks for you (Premium).",
	Fields: []connector.Field{
		{Name: "clientId", Label: "Client ID", Type: "text", Required: true},
		{Name: "secret", Label: "Client secret", Type: "password", Required: true},
		{Name: "refresh", Label: "Refresh token", Type: "password", Required: true, Help: "From the token exchange above. user-read-recently-played is needed; user-read-playback-state adds what plays now, user-modify-playback-state the controls."},
	}}

type setup struct {
	ClientID string `json:"clientId"`
	Secret   string `json:"secret"`
	Refresh  string `json:"refresh"`
}

type token struct {
	Access  string    `json:"access"`
	Expires time.Time `json:"expires"`
	Scopes  []string  `json:"scopes,omitempty"`
}

type Spotify struct {
	env           connector.Env
	submitted     chan struct{}
	refresh       chan struct{}
	accounts, api string
	mu            sync.Mutex
	s             *setup
	tok           token
	scopes        []string
	names         map[string]string
}

var (
	errExpired = errors.New("spotify refused the sign-in")
	errScope   = errors.New("spotify: the refresh token lacks the user-read-recently-played scope")
	client     = &http.Client{Timeout: 30 * time.Second}
)

type rateLimited struct{ wait time.Duration }

func (r *rateLimited) Error() string { return fmt.Sprintf("spotify: rate limited for %s", r.wait) }

func limited(res *http.Response) error {
	s, _ := strconv.Atoi(res.Header.Get("Retry-After"))
	return &rateLimited{wait: time.Duration(max(s, 60)) * time.Second}
}

type granted struct {
	Access  string `json:"access_token"`
	Expires int    `json:"expires_in"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
}

func (sp *Spotify) exchange(ctx context.Context, s setup) (granted, error) {
	var g granted
	body := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {s.Refresh}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sp.accounts+"/api/token", strings.NewReader(body))
	if err != nil {
		return g, err
	}
	req.SetBasicAuth(s.ClientID, s.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return g, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnauthorized:
		return g, errExpired
	case res.StatusCode == http.StatusTooManyRequests:
		return g, limited(res)
	case res.StatusCode >= 300:
		return g, fmt.Errorf("spotify: token: %s", res.Status)
	}
	if err := json.NewDecoder(res.Body).Decode(&g); err != nil {
		return g, err
	}
	if g.Access == "" {
		return g, errors.New("spotify: token: no access token")
	}
	if g.Scope != "" && !slices.Contains(strings.Fields(g.Scope), scope) {
		return g, errScope
	}
	return g, nil
}

func (sp *Spotify) keep(ctx context.Context, s *setup, g granted) error {
	if g.Scope != "" {
		sp.scopes = strings.Fields(g.Scope)
	}
	sp.tok = token{Access: g.Access, Expires: time.Now().Add(time.Duration(g.Expires) * time.Second), Scopes: sp.scopes}
	if err := setJSON(ctx, sp.env.KV, kvToken, sp.tok); err != nil {
		return err
	}
	if g.Refresh != "" && g.Refresh != s.Refresh {
		s.Refresh = g.Refresh
		sp.env.Log.Info("refresh token rotated")
		return setJSON(ctx, sp.env.KV, kvSetup, s)
	}
	return nil
}

func (sp *Spotify) access(ctx context.Context) (string, error) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.s == nil {
		return "", errors.New("spotify: not set up")
	}
	if sp.tok.Access != "" && time.Now().Add(time.Minute).Before(sp.tok.Expires) {
		return sp.tok.Access, nil
	}
	g, err := sp.exchange(ctx, *sp.s)
	if err != nil {
		return "", err
	}
	return g.Access, sp.keep(ctx, sp.s, g)
}

func (sp *Spotify) forget() {
	sp.mu.Lock()
	sp.tok = token{}
	sp.mu.Unlock()
}

func (sp *Spotify) get(ctx context.Context, path string, out any) error {
	for try := 0; ; try++ {
		tok, err := sp.access(ctx)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, sp.api+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		switch {
		case res.StatusCode == http.StatusUnauthorized && try == 0:
			res.Body.Close()
			sp.forget()
			continue
		case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
			res.Body.Close()
			return errExpired
		case res.StatusCode == http.StatusTooManyRequests:
			res.Body.Close()
			return limited(res)
		case res.StatusCode >= 300:
			res.Body.Close()
			return fmt.Errorf("spotify: %s: %s", strings.SplitN(path, "?", 2)[0], res.Status)
		}
		defer res.Body.Close()
		return json.NewDecoder(res.Body).Decode(out)
	}
}

type me struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
}

func (sp *Spotify) me(ctx context.Context) (me, error) {
	var m me
	return m, sp.get(ctx, "/v1/me", &m)
}

type play struct {
	PlayedAt string `json:"played_at"`
	Track    *struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		DurationMs int    `json:"duration_ms"`
		Artists    []struct {
			Name string `json:"name"`
		} `json:"artists"`
		Album struct {
			Name   string `json:"name"`
			Images []struct {
				URL string `json:"url"`
			} `json:"images"`
		} `json:"album"`
		URLs struct {
			Spotify string `json:"spotify"`
		} `json:"external_urls"`
	} `json:"track"`
}

type page struct {
	Items []play `json:"items"`
	Next  string `json:"next"`
}

// Track is a play's Extra "track".
type Track struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Artists    []string `json:"artists"`
	Album      string   `json:"album,omitempty"`
	DurationMs int      `json:"durationMs,omitempty"`
	URL        string   `json:"url,omitempty"`
	Image      string   `json:"image,omitempty"`
}

var spotify = core.Person{ExternalID: "spotify", Name: "Spotify"}
var listening = connector.ConversationRef{ExternalID: plays, Kind: core.KindChannel, Title: "Listening"}

// translate makes the plays into messages, oldest first, and answers the
// newest play's time in milliseconds.
func (sp *Spotify) translate(items []play) ([]connector.Event, int64) {
	var newest int64
	var ups []connector.MessageUpsert
	for _, p := range items {
		at, err := time.Parse(time.RFC3339, p.PlayedAt)
		if err != nil {
			sp.env.Log.Warn("play without a time dropped", "playedAt", p.PlayedAt)
			continue
		}
		newest = max(newest, at.UnixMilli())
		m := core.Message{ExternalID: p.PlayedAt, Sender: spotify, SentAt: at, Kind: core.MsgText}
		extra := map[string]any{"automated": core.AutomatedService}
		if t := p.Track; t != nil && t.Name != "" {
			tr := Track{ID: t.ID, Name: t.Name, Album: t.Album.Name, DurationMs: t.DurationMs, URL: t.URLs.Spotify}
			for _, a := range t.Artists {
				tr.Artists = append(tr.Artists, a.Name)
			}
			if len(t.Album.Images) > 0 {
				tr.Image = t.Album.Images[0].URL
			}
			if tr.URL == "" && tr.ID != "" {
				tr.URL = "https://open.spotify.com/track/" + tr.ID
			}
			m.Text = tr.Name
			if len(tr.Artists) > 0 {
				m.Text += " by " + strings.Join(tr.Artists, ", ")
			}
			extra["track"] = tr
			if tr.URL != "" {
				extra["link"] = tr.URL
			}
		} else {
			sp.env.Log.Warn("play without a track", "playedAt", p.PlayedAt)
			m.Kind, m.Text = core.MsgUnknown, "A play Spotify did not describe"
			extra[connector.UnhandledKey] = "play without a track"
		}
		m.Extra, _ = json.Marshal(extra)
		ups = append(ups, connector.MessageUpsert{Conversation: listening, Message: m, History: true, Read: true})
	}
	slices.SortFunc(ups, func(a, b connector.MessageUpsert) int { return a.Message.SentAt.Compare(b.Message.SentAt) })
	evs := make([]connector.Event, len(ups))
	for i, u := range ups {
		evs[i] = u
	}
	return evs, newest
}

// poll stores the plays since the cursor; the first one takes the last 50
// Spotify keeps.
func (sp *Spotify) poll(ctx context.Context) (int, error) {
	cur, ok, err := sp.env.KV.Get(ctx, kvCursor)
	if err != nil {
		return 0, err
	}
	first := !ok
	var evs []connector.Event
	newest, _ := strconv.ParseInt(cur, 10, 64)
	for range maxPages {
		q := "/v1/me/player/recently-played?limit=" + strconv.Itoa(pageSize)
		if newest > 0 {
			q += "&after=" + strconv.FormatInt(newest, 10)
		}
		var p page
		if err := sp.get(ctx, q, &p); err != nil {
			return 0, err
		}
		got, n := sp.translate(p.Items)
		evs = append(evs, got...)
		if first || n <= newest || len(p.Items) < pageSize || p.Next == "" {
			newest = max(newest, n)
			break
		}
		newest = n
	}
	if first {
		title, nothing := listening.Title, core.NotifyNothing
		evs = append([]connector.Event{connector.ConversationUpsert{ExternalID: plays, Kind: core.KindChannel, Title: &title, Quiet: true,
			Native: &connector.NativePatch{Notify: &nothing}}}, evs...)
		if newest == 0 {
			newest = time.Now().UnixMilli()
		}
	}
	if len(evs) > 0 {
		if err := sp.env.Sink.Apply(ctx, evs...); err != nil {
			return 0, err
		}
	}
	n := len(evs)
	if first {
		n--
		sp.env.Log.Info("first fill", "plays", n)
	}
	return n, sp.env.KV.Set(ctx, kvCursor, strconv.FormatInt(newest, 10))
}

func setJSON(ctx context.Context, kv connector.KV, key string, v any) error {
	b, _ := json.Marshal(v)
	return kv.Set(ctx, key, string(b))
}

func getJSON[T any](ctx context.Context, kv connector.KV, key string) (*T, error) {
	v, ok, err := kv.Get(ctx, key)
	if err != nil || !ok {
		return nil, err
	}
	var out T
	return &out, json.Unmarshal([]byte(v), &out)
}

func (sp *Spotify) load(ctx context.Context) (bool, error) {
	s, err := getJSON[setup](ctx, sp.env.KV, kvSetup)
	if err != nil || s == nil {
		return false, err
	}
	t, err := getJSON[token](ctx, sp.env.KV, kvToken)
	if err != nil {
		return false, err
	}
	sp.mu.Lock()
	sp.s, sp.tok = s, token{}
	if t != nil && len(t.Scopes) > 0 {
		sp.tok, sp.scopes = *t, t.Scopes
	}
	sp.mu.Unlock()
	return true, nil
}

var expired = connector.Expired("Spotify refused the sign-in", "Make a new refresh token with the user-read-recently-played scope and set Spotify up again.", connector.FixRelink)

func (sp *Spotify) Run(ctx context.Context) error {
	for {
		ok, err := sp.load(ctx)
		if err != nil {
			return err
		}
		if !ok {
			sp.env.Status.NeedsSetup(form)
		} else if err := sp.follow(ctx); err != nil {
			return err
		}
		if ok && ctx.Err() == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-sp.submitted:
		}
	}
}

// follow polls until the context ends or the setup changes.
func (sp *Spotify) follow(ctx context.Context) error {
	if m, err := sp.me(ctx); err == nil {
		who := m.Name
		if who == "" {
			who = m.ID
		}
		if err := sp.env.Sink.Apply(ctx, connector.IdentityKnown{Identity: who}); err != nil {
			return err
		}
	}
	pctx, stop := context.WithCancel(ctx)
	defer stop()
	go sp.playerLoop(pctx)
	fails, healthy := 0, false
	for {
		n, err := sp.poll(ctx)
		if ctx.Err() != nil {
			return nil
		}
		wait := every
		var rl *rateLimited
		switch {
		case errors.As(err, &rl):
			wait = max(rl.wait, time.Minute)
			sp.env.Log.Warn("rate limited", "wait", wait)
			sp.env.Status.Set(connector.StateDisconnected, "Spotify asked to slow down")
		case err != nil:
			if errors.Is(err, errExpired) || errors.Is(err, errScope) {
				sp.env.Status.Refused()
			}
			fails++
			wait = min(every, time.Minute<<min(fails, 5))
			sp.env.Log.Warn("poll failed", "err", err, "retryIn", wait)
			sp.env.Status.Set(connector.StateDisconnected, err.Error())
		default:
			fails = 0
			if n > 0 {
				sp.env.Log.Info("plays stored", "new", n)
			}
			if !healthy {
				sp.env.Status.Session(connector.Healthy())
				sp.env.Status.Set(connector.StateConnected, "")
				healthy = true
			}
			wait = every
		}
		if err != nil {
			healthy = false
		}
		select {
		case <-ctx.Done():
			return nil
		case <-sp.submitted:
			return nil
		case <-time.After(wait):
		}
	}
}

func (sp *Spotify) set() bool {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.s != nil
}

func (sp *Spotify) Probe(ctx context.Context) error {
	if !sp.set() {
		return nil
	}
	_, err := sp.me(ctx)
	return err
}

func (sp *Spotify) CheckSession(ctx context.Context) (connector.Session, error) {
	_, err := sp.me(ctx)
	if errors.Is(err, errExpired) || errors.Is(err, errScope) {
		sess := expired
		sess.CheckedAt = time.Now()
		return sess, nil
	}
	if err != nil {
		return connector.Session{}, err
	}
	return connector.Healthy(), nil
}

func (sp *Spotify) Submit(ctx context.Context, input map[string]string) error {
	s := setup{ClientID: strings.TrimSpace(input["clientId"]), Secret: strings.TrimSpace(input["secret"]), Refresh: strings.TrimSpace(input["refresh"])}
	if s.ClientID == "" || s.Secret == "" || s.Refresh == "" {
		return errors.New("spotify: the client id, secret and refresh token are needed")
	}
	g, err := sp.exchange(ctx, s)
	if errors.Is(err, errExpired) {
		return errors.New("spotify refused the client id, secret or refresh token")
	}
	if err != nil {
		return err
	}
	sp.mu.Lock()
	err = sp.keep(ctx, &s, g)
	if err == nil {
		err = setJSON(ctx, sp.env.KV, kvSetup, s)
	}
	if err == nil {
		sp.s = &s
	}
	sp.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case sp.submitted <- struct{}{}:
	default:
	}
	return nil
}

// Logout forgets the client and tokens; the cursor stays, so a new sign-in
// to the same account adds only what came after.
func (sp *Spotify) Logout(ctx context.Context) error {
	sp.mu.Lock()
	sp.s, sp.tok, sp.scopes = nil, token{}, nil
	sp.mu.Unlock()
	if err := sp.env.KV.Delete(ctx, kvToken); err != nil {
		return err
	}
	return sp.env.KV.Delete(ctx, kvSetup)
}
