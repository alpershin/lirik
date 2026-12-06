package hub

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/zcag/lirik/now"
	_ "github.com/zcag/lirik/source/demo"
	"github.com/zcag/lirik/store"
)

func start(t *testing.T) *Hub {
	d := t.TempDir()
	st, err := store.Open(filepath.Join(d, "lirik.db"), filepath.Join(d, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); st.Close() })
	h := &Hub{Store: st}
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	return h
}

func wait(t *testing.T, h *Hub, ok func(View) bool) View {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if v := h.View(); ok(v) {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("view never got there: %+v", h.View())
	return View{}
}

func TestDemoPlaysWithLyricsAndControls(t *testing.T) {
	h := start(t)
	ctx := context.Background()
	if _, err := h.AddSource(ctx, "demo", ""); err != nil {
		t.Fatal(err)
	}
	v := wait(t, h, func(v View) bool { return len(v.Sessions) == 1 })
	p := v.Sessions[0]
	if p.Track.Title != "Scarborough Fair" || p.LyricsState != "found" || p.Lyrics.Origin != "player" || !p.Playing {
		t.Fatalf("session %+v", p)
	}
	if err := h.Control(ctx, p.Key, now.Command{Op: now.Pause}); err != nil {
		t.Fatal(err)
	}
	wait(t, h, func(v View) bool { return len(v.Sessions) == 1 && !v.Sessions[0].Playing })
	plays, err := h.Store.Plays(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil || len(plays) != 1 || plays[0].Pauses != 1 {
		t.Fatalf("plays %+v %v", plays, err)
	}
}

func TestOwnLyricsWinAndCloseTheList(t *testing.T) {
	h := start(t)
	ctx := context.Background()
	h.AddSource(ctx, "demo", "")
	p := wait(t, h, func(v View) bool { return len(v.Sessions) == 1 }).Sessions[0]
	if _, err := h.Flag(ctx, FlagRequest{Song: Song{Session: p.Key}, Problem: now.Timing}, "me"); err != nil {
		t.Fatal(err)
	}
	if l, _ := h.List(ctx, false); len(l) != 1 {
		t.Fatalf("list %+v", l)
	}
	if _, err := h.SetLyrics(ctx, Given{Song: Song{Session: p.Key, Title: p.Track.Title}, Text: "[00:01.00]Mine"}, "me"); err != nil {
		t.Fatal(err)
	}
	v := wait(t, h, func(v View) bool {
		return len(v.Sessions) == 1 && v.Sessions[0].Lyrics != nil && v.Sessions[0].Lyrics.Origin == "manual"
	})
	if v.Sessions[0].LyricsFlag != nil {
		t.Fatal("flag still open")
	}
	if l, _ := h.List(ctx, false); len(l) != 0 {
		t.Fatalf("list %+v", l)
	}
	own := h.Own()
	if len(own) != 1 || own[0].Title != p.Track.Title || !own[0].Lyrics.Synced || len(own[0].Lyrics.Lines) != 1 ||
		own[0].Link != p.Track.Link || own[0].Player != p.Player {
		t.Fatalf("own %+v", own)
	}
	made := now.Track{Title: "Made Up Song", Artists: []string{"Nobody"}, DurationMs: 200000}
	if _, err := h.SetLyrics(ctx, Given{Song: Song{Title: "Made Up Song", Artist: "Nobody", DurationMs: 200000}, Text: "Plain words"}, "me"); err != nil {
		t.Fatal(err)
	}
	if own := h.Own(); len(own) != 2 || own[0].Lyrics.At.Before(own[1].Lyrics.At) {
		t.Fatalf("own %+v", own)
	}
	made.DurationMs, made.Link = 200900, "https://example.com/songs/made-up"
	h.heard(made, "Demo")
	stored, err := h.Store.OwnLyrics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(slices.Collect(maps.Values(stored)), func(o store.Own) bool { return o.Link == made.Link && o.Player == "Demo" }) {
		t.Fatalf("not noted where it was heard: %+v", stored)
	}
	if _, err := h.SetLyrics(ctx, Given{Song: Song{Title: "Made Up Song", Artist: "Nobody", DurationMs: 200000}}, "me"); err != nil {
		t.Fatal(err)
	}
	if own := h.Own(); len(own) != 1 || own[0].Title != p.Track.Title {
		t.Fatalf("own after drop %+v", own)
	}
}
