package hub

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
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

func TestShareInviteOpensThePageButNotItsControls(t *testing.T) {
	h := start(t)
	ctx := context.Background()
	if _, err := h.ShareInvite(ctx); !errors.Is(err, ErrShareOff) {
		t.Fatalf("invite while off: %v", err)
	}
	if _, err := h.SetShare(ctx, ShareRequest{}); err != nil {
		t.Fatal(err)
	}
	if k, err := h.ShareInvite(ctx); err != nil || k != "" {
		t.Fatalf("invite without a passcode: %q %v", k, err)
	}
	pin, ctl := "1234", "9876"
	if _, err := h.SetShare(ctx, ShareRequest{Passcode: &pin, ControlPasscode: &ctl}); err != nil {
		t.Fatal(err)
	}
	k, err := h.ShareInvite(ctx)
	if err != nil || k == "" {
		t.Fatalf("invite: %q %v", k, err)
	}
	acc, err := h.ShareOpen(ctx, k, "")
	if err != nil || acc.Controls {
		t.Fatalf("open with the invite: %+v %v", acc, err)
	}
	if _, err := h.ShareOpen(ctx, "", ""); !errors.Is(err, ErrLocked) {
		t.Fatalf("open without it: %v", err)
	}
}

func TestListedCoversAreServedByLirikQuietly(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 32))
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(png) }))
	defer img.Close()
	h := start(t)
	h.ArtHTTP = img.Client()
	ctx := context.Background()

	tracks := h.listArt([]now.SearchTrack{{Title: "a", Art: img.URL + "/a.png"}, {Title: "b"}}, "/x/art/")
	id, ok := strings.CutPrefix(tracks[0].Art, "/x/art/")
	if !ok || tracks[1].Art != "" {
		t.Fatalf("covers not pointed at lirik: %+v", tracks)
	}
	ch, unsub := h.Subscribe()
	defer unsub()
	b, mime, err := h.Art(ctx, id)
	if err != nil || mime != "image/png" || len(b) != len(png) {
		t.Fatalf("art %q %d %v", mime, len(b), err)
	}
	select {
	case <-ch:
		t.Fatal("a listed cover told the pages something changed")
	case <-time.After(100 * time.Millisecond):
	}
	if _, _, err := h.Art(ctx, artID(img.URL+"/never-listed.png")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unlisted cover: %v", err)
	}
}

func TestScreenPINOpensControlsAndBrowserPlaybackOnly(t *testing.T) {
	h := start(t)
	ctx := context.Background()
	if _, err := h.AddSource(ctx, "demo", ""); err != nil {
		t.Fatal(err)
	}
	wait(t, h, func(v View) bool { return len(v.Sessions) == 1 })
	view, ctl, scr := "1111", "2222", "3333"
	if _, err := h.SetShare(ctx, ShareRequest{Passcode: &view, ControlPasscode: &ctl, ScreenPasscode: &scr}); err != nil {
		t.Fatal(err)
	}
	if info, _ := h.Share(ctx); !info.Screen {
		t.Fatalf("share %+v", info)
	}
	for _, pin := range []string{view, ctl} {
		k, err := h.Unlock(ctx, pin, "1.2.3.4")
		if err != nil {
			t.Fatal(err)
		}
		if acc, _ := h.ShareOpen(ctx, k.Key, k.Control); acc.Screen {
			t.Fatalf("PIN %s opens the screen", pin)
		}
		if _, _, err := h.SharedWebToken(ctx, k.Control); !errors.Is(err, ErrForbidden) {
			t.Fatalf("PIN %s gets a token: %v", pin, err)
		}
	}
	k, err := h.Unlock(ctx, scr, "1.2.3.4")
	if err != nil || k.Key == "" || k.Control == "" {
		t.Fatalf("screen unlock %+v %v", k, err)
	}
	acc, err := h.ShareOpen(ctx, k.Key, k.Control)
	if err != nil || !acc.Screen || !acc.Controls {
		t.Fatalf("screen access %+v %v", acc, err)
	}
	if v := h.SharedView("/a/", acc); len(v.Sessions) != 1 {
		t.Fatalf("screen view %+v", v)
	}
	// The demo player has no browser playback: the screen gets that far.
	if _, _, err := h.SharedWebToken(ctx, k.Control); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("screen token: %v", err)
	}
	if _, _, err := h.SharedWebToken(ctx, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no key gets a token: %v", err)
	}
}
