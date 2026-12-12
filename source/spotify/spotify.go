// Package spotify shows what plays on the user's Spotify, on any device,
// and controls it (Premium). It signs in with the user's own app from
// developer.spotify.com: through lirik's callback, or with a refresh token
// made elsewhere.
package spotify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source"
)

func init() {
	source.Register(source.Kind{Name: "spotify", Label: "Spotify",
		Description: "What plays on your Spotify, on any device, with the controls (Premium).",
		Setup:       &form,
		New: func(env source.Env) (now.Source, error) {
			return &Spotify{env: env, refresh: make(chan struct{}, 1), submitted: make(chan struct{}, 1), names: map[string]string{},
				accounts: accountsURL, api: apiURL}, nil
		}})
}

const (
	accountsURL = "https://accounts.spotify.com"
	apiURL      = "https://api.spotify.com"
	scopes      = scopeRead + " " + scopeControl + " " + scopeStream + " " + scopeEmail + " " + scopePrivate
	kvSetup     = "setup"
	kvToken     = "token"
)

var form = source.Form{
	Message: "Make an app at developer.spotify.com/dashboard (Web API) and add lirik's callback address, shown here, to its Redirect URIs. " +
		"Give its client ID and secret, then sign in with the link lirik shows. A refresh token made elsewhere (scopes " + scopes + ") works too.",
	Fields: []source.Field{
		{Name: "clientId", Label: "Client ID", Type: "text", Required: true},
		{Name: "secret", Label: "Client secret", Type: "secret", Required: true},
		{Name: "refresh", Label: "Refresh token", Type: "secret", Help: "Only when you have one; otherwise sign in with the link."},
	}}

type setup struct {
	ClientID string `json:"clientId"`
	Secret   string `json:"secret"`
	Refresh  string `json:"refresh,omitempty"`
	State    string `json:"state,omitempty"`
}

type token struct {
	Access  string    `json:"access"`
	Expires time.Time `json:"expires"`
	Scopes  []string  `json:"scopes"`
}

type Spotify struct {
	env       source.Env
	refresh   chan struct{}
	submitted chan struct{}
	accounts  string
	api       string

	mu     sync.Mutex
	s      *setup
	tok    token
	scopes []string
	names  map[string]string
}

var (
	errExpired = errors.New("spotify refused the sign-in")
	client     = &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 15 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
			IdleConnTimeout:       20 * time.Second,
		},
	}
)

type rateLimited struct{ wait time.Duration }

func (r *rateLimited) Error() string { return fmt.Sprintf("spotify: rate limited for %s", r.wait) }

func limited(res *http.Response) error {
	d, err := time.ParseDuration(res.Header.Get("Retry-After") + "s")
	if err != nil || d <= 0 {
		d = time.Minute
	}
	return &rateLimited{wait: d}
}

type granted struct {
	Access  string `json:"access_token"`
	Expires int    `json:"expires_in"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
}

func (sp *Spotify) grant(ctx context.Context, s setup, form url.Values) (granted, error) {
	var g granted
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sp.accounts+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return g, err
	}
	req.SetBasicAuth(s.ClientID, s.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		client.CloseIdleConnections()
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
	return g, nil
}

// keep holds a fresh access token, and the refresh token when Spotify
// rotated it; the caller holds sp.mu.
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
		return setJSON(ctx, sp.env.KV, kvSetup, s)
	}
	return nil
}

func (sp *Spotify) access(ctx context.Context) (string, error) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	if sp.s == nil || sp.s.Refresh == "" {
		return "", errors.New("spotify: not signed in")
	}
	if sp.tok.Access != "" && time.Now().Add(time.Minute).Before(sp.tok.Expires) {
		return sp.tok.Access, nil
	}
	g, err := sp.grant(ctx, *sp.s, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {sp.s.Refresh}})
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

func setJSON(ctx context.Context, kv source.KV, key string, v any) error {
	b, _ := json.Marshal(v)
	return kv.Set(ctx, key, string(b))
}

func getJSON[T any](ctx context.Context, kv source.KV, key string) (*T, error) {
	s, ok, err := kv.Get(ctx, key)
	if err != nil || !ok {
		return nil, err
	}
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (sp *Spotify) load(ctx context.Context) error {
	s, err := getJSON[setup](ctx, sp.env.KV, kvSetup)
	if err != nil {
		return err
	}
	t, err := getJSON[token](ctx, sp.env.KV, kvToken)
	if err != nil {
		return err
	}
	sp.mu.Lock()
	defer sp.mu.Unlock()
	sp.s = s
	if t != nil {
		sp.tok, sp.scopes = *t, t.Scopes
	}
	return nil
}

// Callback is where Spotify sends the user back after signing in.
func (sp *Spotify) Callback() string {
	return strings.TrimRight(sp.env.PublicURL, "/") + fmt.Sprintf("/api/v1/sources/%d/callback", sp.env.ID)
}

func (sp *Spotify) signIn(s setup) string {
	return sp.accounts + "/authorize?" + url.Values{"response_type": {"code"}, "client_id": {s.ClientID}, "scope": {scopes},
		"redirect_uri": {sp.Callback()}, "state": {s.State}}.Encode()
}

func (sp *Spotify) Run(ctx context.Context) error {
	for {
		if err := sp.load(ctx); err != nil {
			return err
		}
		sp.mu.Lock()
		s := sp.s
		sp.mu.Unlock()
		switch {
		case s == nil:
			sp.env.Status(source.Waiting, "Give your Spotify app's client ID and secret. Its Redirect URIs need "+sp.Callback())
		case s.Refresh == "":
			sp.env.Status(source.Waiting, "Sign in with Spotify: "+sp.signIn(*s))
		default:
			pctx, stop := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { sp.playerLoop(pctx); close(done) }()
			select {
			case <-ctx.Done():
			case <-sp.submitted:
			}
			stop()
			<-done
			if ctx.Err() != nil {
				return nil
			}
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-sp.submitted:
		}
	}
}

// Submit takes the setup form (client ID and secret, maybe a refresh
// token), the sign-in callback's code, or signIn "again": the same app
// signs in anew, for the scopes lirik asks for now (a sign-in from before
// browser playback lacks "streaming").
func (sp *Spotify) Submit(ctx context.Context, input map[string]string) error {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	var s setup
	if input["signIn"] == "again" {
		if sp.s == nil || sp.s.ClientID == "" {
			return errors.New("spotify: give the client ID and secret first")
		}
		s = *sp.s
		b := make([]byte, 16)
		rand.Read(b)
		s.Refresh, s.State = "", hex.EncodeToString(b)
		sp.tok, sp.scopes = token{}, nil
		if err := setJSON(ctx, sp.env.KV, kvToken, sp.tok); err != nil {
			return err
		}
	} else if code := input["code"]; code != "" {
		if sp.s == nil || sp.s.State == "" || input["state"] != sp.s.State {
			return errors.New("spotify: this sign-in was not started here")
		}
		s = *sp.s
		g, err := sp.grant(ctx, s, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {sp.Callback()}})
		if err != nil {
			return err
		}
		s.Refresh, s.State = g.Refresh, ""
		if err := sp.keep(ctx, &s, g); err != nil {
			return err
		}
	} else {
		s = setup{ClientID: strings.TrimSpace(input["clientId"]), Secret: strings.TrimSpace(input["secret"]), Refresh: strings.TrimSpace(input["refresh"])}
		if s.ClientID == "" || s.Secret == "" {
			return errors.New("spotify: the client ID and secret are needed")
		}
		if s.Refresh != "" {
			g, err := sp.grant(ctx, s, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {s.Refresh}})
			if err != nil {
				return errors.New("spotify refused the client ID, secret or refresh token")
			}
			if err := sp.keep(ctx, &s, g); err != nil {
				return err
			}
		} else {
			b := make([]byte, 16)
			rand.Read(b)
			s.State = hex.EncodeToString(b)
		}
	}
	if err := setJSON(ctx, sp.env.KV, kvSetup, s); err != nil {
		return err
	}
	sp.s = &s
	select {
	case sp.submitted <- struct{}{}:
	default:
	}
	return nil
}
