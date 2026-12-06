package hook

import (
	"context"
	"fmt"
	"github.com/zcag/lirik/song"
	"net/http"
	"testing"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source/sourcetest"
)

var t0 = time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)

func newPlayer(t *testing.T) *Player {
	env, _ := sourcetest.Env(t)
	return &Player{env: env, held: map[string][]held{}, pulls: map[string]*pull{}}
}

func push(t *testing.T, p *Player, body string) {
	t.Helper()
	if _, err := p.Post(context.Background(), []byte(body)); err != nil {
		t.Fatal(err)
	}
}

func TestReport(t *testing.T) {
	clock = func() time.Time { return t0 }
	defer func() { clock = time.Now }()
	p := newPlayer(t)
	push(t, p, `{"reporter":"server","sessions":[{"id":"web-1","player":"Radio","device":"Laptop","deviceKind":"laptop","playing":true,
		"positionMs":61000.6,"at":"2026-11-29T19:59:58Z","volume":140,
		"track":{"title":"Paper Lanterns","artists":["The Night Shift",""],"durationMs":60000,"art":"https://example.com/a.jpg","kind":"track"},
		"from":{"kind":"station","name":"Night FM"},
		"lyrics":{"synced":true,"source":"LRCLIB","lines":[{"at":9000,"text":"b"},{"at":2000,"text":"a"}]}},
		{"id":"app","ttlS":5,"playing":false,"track":{"title":"Morning news","kind":"talk"},"lyrics":{"synced":false,"lines":[]}}]}`)
	ss := p.sessions()
	if len(ss) != 2 {
		t.Fatalf("sessions: %+v", ss)
	}
	s := ss[0]
	if s.ID != "web-1" || s.DeviceKind != "other" || *s.Volume != 100 || s.PositionMs != 60000 || !s.At.Equal(t0.Add(-2*time.Second)) ||
		len(s.Track.Artists) != 1 || s.Track.ID != "Paper Lanterns|The Night Shift" || s.From.Name != "Night FM" || s.Can == nil {
		t.Errorf("session: %+v", s)
	}
	if l := s.Track.Lyrics; l == nil || l.Source != "LRCLIB" || l.Lines[0].AtMs != 2000 || l.Lines[1].Text != "b" {
		t.Errorf("lyrics: %+v", s.Track.Lyrics)
	}
	if a := ss[1]; a.Player != "Web player" || !a.At.Equal(t0) || a.Track.Lyrics == nil || len(a.Track.Lyrics.Lines) != 0 {
		t.Errorf("second: %+v", a)
	}

	push(t, p, `{"reporter":"phone","sessions":[{"id":"car","playing":true,"track":{"title":"Static Bloom"}}]}`)
	if ss := p.sessions(); len(ss) != 3 || ss[0].ID != "car" {
		t.Errorf("another reporter adds to the first: %+v", ss)
	}
	if !p.expire(t0.Add(6*time.Second)) || len(p.sessions()) != 2 {
		t.Errorf("a ttl of 5 s should be gone after 6: %+v", p.sessions())
	}
	if p.expire(t0.Add(80 * time.Second)) {
		t.Error("90 s by default")
	}
	if !p.expire(t0.Add(91*time.Second)) || len(p.sessions()) != 0 {
		t.Errorf("all gone: %+v", p.sessions())
	}
	push(t, p, `{"reporter":"phone","sessions":[{"id":"car","playing":true,"track":{"title":"Static Bloom"}}]}`)
	push(t, p, `{"reporter":"phone","sessions":[]}`)
	if len(p.sessions()) != 0 {
		t.Error("an empty report clears the reporter")
	}
}

func TestBadReports(t *testing.T) {
	for _, b := range []string{`nope`, `{"sessions":[{"id":"a","track":{"title":" "}}]}`, `{"sessions":[{"id":"a","track":{"title":"x"}},{"id":"a","track":{"title":"y"}}]}`} {
		if _, err := parse([]byte(b)); err == nil {
			t.Errorf("%s: taken", b)
		}
	}
}

func TestCommandsByPull(t *testing.T) {
	p := newPlayer(t)
	report := `{"reporter":"ext","waitS":%s,"sessions":[{"id":"tab-1","playing":true,"can":["play","pause","seek"],"track":{"title":"Paper Lanterns"}}]}`
	answer := func(wait string) chan any {
		out := make(chan any, 1)
		go func() {
			r, err := p.Post(context.Background(), []byte(fmt.Sprintf(report, wait)))
			if err != nil {
				t.Error(err)
			}
			out <- r
		}()
		return out
	}
	waiting := func(want chan struct{}) chan struct{} {
		t.Helper()
		for i := 0; i < 400; i++ {
			p.mu.Lock()
			var w chan struct{}
			if pl := p.pulls["ext"]; pl != nil {
				w = pl.waiting
			}
			p.mu.Unlock()
			if w != nil && w != want {
				return w
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("no poll waiting")
		return nil
	}
	commands := func(ch chan any) []command {
		t.Helper()
		select {
		case r := <-ch:
			return r.(reply).Commands
		case <-time.After(2 * time.Second):
			t.Fatal("the wait did not end")
			return nil
		}
	}

	first := answer("20")
	w := waiting(nil)
	if s := p.sessions(); len(s) != 1 || len(s[0].Can) != 3 {
		t.Fatalf("a pulling reporter's sessions take their commands: %+v", s)
	}
	if err := p.Control(context.Background(), "tab-1", now.Command{Op: now.Seek, PositionMs: 42000}); err != nil {
		t.Fatal(err)
	}
	if cs := commands(first); len(cs) != 1 || cs[0].Session != "tab-1" || cs[0].Op != now.Seek || cs[0].PositionMs != 42000 {
		t.Errorf("answer: %+v", cs)
	}

	second := answer("20")
	w = waiting(w)
	third := answer("20")
	waiting(w)
	if cs := commands(second); cs == nil || len(cs) != 0 {
		t.Errorf("a newer report releases the older with nothing: %+v", cs)
	}
	p.Control(context.Background(), "tab-1", now.Command{Op: now.Pause})
	if cs := commands(third); len(cs) != 1 || cs[0].Op != now.Pause {
		t.Errorf("the newest wait gets the command: %+v", cs)
	}

	if r, _ := p.Post(context.Background(), []byte(`{"reporter":"plain","sessions":[{"id":"x","can":["play"],"track":{"title":"y"}}]}`)); r != nil {
		t.Errorf("a report that does not wait gets no answer: %+v", r)
	}
	if err := p.Control(context.Background(), "x", now.Command{Op: now.Play}); err == nil {
		t.Error("a reporter with neither an address nor a wait takes no commands")
	}
}

func TestYouTubeAppWaitsForTheSong(t *testing.T) {
	p := newPlayer(t)
	p.videos, p.yt = map[string]video{}, &song.Client{HTTP: http.DefaultClient, Web: "http://127.0.0.1:1", Music: "http://127.0.0.1:1"}
	push(t, p, `{"reporter":"phone","sessions":[{"id":"yt","app":"com.google.android.youtube","playing":true,"track":{"title":"Some Band - Some Song (Official Video)","artists":["Some Band"],"durationMs":200000}}]}`)
	if ss := p.sessions(); len(ss) != 0 {
		t.Fatalf("a video not yet known is not shown: %+v", ss)
	}
	push(t, p, `{"reporter":"phone","sessions":[{"id":"sp","app":"com.spotify.music","playing":true,"track":{"title":"Song","artists":["Band"]}}]}`)
	if ss := p.sessions(); len(ss) != 1 || ss[0].Track.Title != "Song" {
		t.Fatalf("other apps pass through: %+v", ss)
	}
}
