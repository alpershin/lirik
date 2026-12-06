package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/zcag/lirik/now"
)

func open(t *testing.T) *Store {
	d := t.TempDir()
	s, err := Open(filepath.Join(d, "lirik.db"), filepath.Join(d, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSourcesAreSealed(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	id, err := s.AddSource(ctx, "spotify", "Spotify", `{"secret":"x"}`)
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	s.r.QueryRow(`SELECT config FROM sources WHERE id = ?`, id).Scan(&raw)
	if raw == `{"secret":"x"}` {
		t.Fatal("config stored in the clear")
	}
	src, err := s.Source(ctx, id)
	if err != nil || src.Config != `{"secret":"x"}` {
		t.Fatalf("source %+v %v", src, err)
	}
	kv := s.KV(id)
	kv.Set(ctx, "token", "abc")
	if v, ok, _ := kv.Get(ctx, "token"); !ok || v != "abc" {
		t.Fatalf("kv %q %v", v, ok)
	}
}

func TestListAndPlays(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	id, err := s.PutFlag(ctx, now.Flag{Title: "Song", Artist: "Band", Problem: now.Missing, By: "lirik", At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := s.List(ctx, false); len(l) != 1 {
		t.Fatalf("list %v", l)
	}
	s.ResolveFlags(ctx, "agent", "fixed", time.Now(), id)
	if l, _ := s.List(ctx, false); len(l) != 0 {
		t.Fatalf("open after resolve %v", l)
	}
	p := &Play{SourceID: 1, SourceKind: "demo", Session: "a", Player: "Demo", Kind: "track", Title: "Song", Artists: []string{"Band"}, StartedAt: time.Now(), LastSeenAt: time.Now(), ListenedMs: 60000}
	if err := s.SavePlay(ctx, p); err != nil {
		t.Fatal(err)
	}
	top, err := s.TopSongs(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), 10)
	if err != nil || len(top) != 1 || top[0].Plays != 1 {
		t.Fatalf("top %v %v", top, err)
	}
}
