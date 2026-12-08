package spotify

import (
	"context"
	"encoding/json"
	"github.com/zcag/lirik/source"
	"github.com/zcag/lirik/source/sourcetest"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zcag/lirik/now"
)

const playerFixture = `{
 "device": {"id": "dev1", "name": "Kitchen", "type": "Speaker", "volume_percent": 40, "supports_volume": true},
 "shuffle_state": true, "repeat_state": "context", "progress_ms": 61000, "is_playing": true,
 "currently_playing_type": "track",
 "context": {"type": "playlist", "uri": "spotify:playlist:pl1", "external_urls": {"spotify": "https://open.spotify.com/playlist/pl1"}},
 "actions": {"disallows": {"resuming": true, "skipping_prev": true}},
 "item": {"id": "t1", "type": "track", "name": "A Song", "duration_ms": 200000,
  "artists": [{"name": "First", "uri": "spotify:artist:a1"}, {"name": "Second"}],
  "album": {"name": "The Album", "images": [{"url": "https://i.example.com/big.jpg"}, {"url": "https://i.example.com/small.jpg"}]},
  "external_ids": {"isrc": "XX0000000001"}, "external_urls": {"spotify": "https://open.spotify.com/track/t1"}}
}`

func TestSession(t *testing.T) {
	var p player
	if err := json.Unmarshal([]byte(playerFixture), &p); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(100, 0)
	s, ok := session(p, at, true, func(kind, uri string) string { return "Mix of " + uri })
	if !ok {
		t.Fatal("no session")
	}
	if s.ID != "dev1" || s.Device != "Kitchen" || s.DeviceKind != "speaker" || !s.Playing || s.PositionMs != 61000 || !s.At.Equal(at) {
		t.Errorf("session %+v", s)
	}
	if s.Track.Title != "A Song" || !slices.Equal(s.Track.Artists, []string{"First", "Second"}) || s.Track.Art != "https://i.example.com/big.jpg" || s.Track.ISRC != "XX0000000001" {
		t.Errorf("track %+v", s.Track)
	}
	if s.Repeat != "all" || s.Shuffle == nil || !*s.Shuffle || s.Volume == nil || *s.Volume != 40 {
		t.Errorf("settings %+v", s)
	}
	if s.From == nil || s.From.Name != "Mix of spotify:playlist:pl1" {
		t.Errorf("from %+v", s.From)
	}
	want := []now.Op{now.Pause, now.Next, now.Seek, now.Shuffle, now.Repeat, now.Volume}
	if !slices.Equal(s.Can, want) {
		t.Errorf("can %v, want %v", s.Can, want)
	}
	if s, _ := session(p, at, false, nil); len(s.Can) != 0 {
		t.Errorf("read-only sign-in can %v", s.Can)
	}
	if _, ok := session(player{}, at, true, nil); ok {
		t.Error("an empty player is a session")
	}
}

func TestSignInAndReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token":
			r.ParseForm()
			if id, secret, _ := r.BasicAuth(); id != "cid" || secret != "sec" {
				http.Error(w, "bad client", http.StatusUnauthorized)
				return
			}
			if r.Form.Get("grant_type") == "authorization_code" && r.Form.Get("code") != "good" {
				http.Error(w, "bad code", http.StatusBadRequest)
				return
			}
			io.WriteString(w, `{"access_token":"at","expires_in":3600,"refresh_token":"rt","scope":"user-read-playback-state user-modify-playback-state"}`)
		case "/v1/me/player":
			if r.Header.Get("Authorization") != "Bearer at" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			io.WriteString(w, playerFixture)
		case "/v1/playlists/pl1":
			io.WriteString(w, `{"name":"Morning"}`)
		}
	}))
	defer srv.Close()
	env, seen := sourcetest.Env(t)
	env.PublicURL = "https://lirik.example.com"
	src, _ := source.Get("spotify")
	impl, _ := src.New(env)
	sp := impl.(*Spotify)
	sp.accounts, sp.api = srv.URL, srv.URL
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sp.Run(ctx)
	if err := sp.Submit(ctx, map[string]string{"clientId": "cid", "secret": "sec"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for st, d := seen.Status(); !strings.Contains(d, "/authorize?"); st, d = seen.Status() {
		if time.Now().After(deadline) {
			t.Fatalf("no sign-in link: %s %s", st, d)
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, d := seen.Status()
	if !strings.Contains(d, url.QueryEscape("https://lirik.example.com/api/v1/sources/1/callback")) {
		t.Fatalf("callback missing from %s", d)
	}
	u, _ := url.Parse(d[strings.Index(d, "http"):])
	if err := sp.Submit(ctx, map[string]string{"code": "good", "state": "forged"}); err == nil {
		t.Fatal("a callback with another state signs in")
	}
	if err := sp.Submit(ctx, map[string]string{"code": "good", "state": u.Query().Get("state")}); err != nil {
		t.Fatal(err)
	}
	for len(seen.Last()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no report")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s := seen.Last()[0]; s.Track.Title != "A Song" || s.From.Name != "Morning" {
		t.Fatalf("session %+v", s)
	}

	// Signing in again keeps the app and asks Spotify anew, with a new state.
	if err := sp.Submit(ctx, map[string]string{"signIn": "again"}); err != nil {
		t.Fatal(err)
	}
	for st, d := seen.Status(); !strings.Contains(d, "/authorize?") || strings.Contains(d, u.Query().Get("state")); st, d = seen.Status() {
		if time.Now().After(deadline) {
			t.Fatalf("no new sign-in link: %s %s", st, d)
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, d = seen.Status()
	again, _ := url.Parse(d[strings.Index(d, "http"):])
	if !strings.Contains(again.Query().Get("scope"), "streaming") || again.Query().Get("client_id") != "cid" {
		t.Fatalf("sign-in link %s", again)
	}
	if err := sp.Submit(ctx, map[string]string{"code": "good", "state": again.Query().Get("state")}); err != nil {
		t.Fatal(err)
	}
}
