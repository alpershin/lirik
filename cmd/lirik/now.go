package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zcag/lirik/hub"
	"github.com/zcag/lirik/lyrics"
	"github.com/zcag/lirik/now"
)

const nowUsage = `lirik now: what plays, from a lirik server.

  lirik now            the song and the line sung now
  lirik -w, --watch    stream: a line per lyric line, "Artist - Title" on a new song, a blank line when it stops
  lirik -j, --json     the whole player view as JSON
  lirik -p, --plain    the lyrics (-c from the current line, -r reversed)
  --with WHAT          each line with its translation, ipa or respell (how to say it); lirik
                       makes them for the song when it has a provider and none yet
  lirik play|pause|toggle|next|prev|vol N   control what plays first

The server is LIRIK_URL (default http://127.0.0.1:8740) with LIRIK_TOKEN, or the
url= and token= lines of ~/.config/lirik/client.
`

type client struct {
	url, token string
}

func newClient() client {
	c := client{url: os.Getenv("LIRIK_URL"), token: os.Getenv("LIRIK_TOKEN")}
	home, _ := os.UserHomeDir()
	if f, err := os.Open(filepath.Join(home, ".config/lirik/client")); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, _ := strings.Cut(strings.TrimSpace(sc.Text()), "=")
			v = strings.Trim(strings.TrimSpace(v), `"'`)
			switch strings.TrimSpace(k) {
			case "url":
				c.url = cmpOr(c.url, v)
			case "token":
				c.token = cmpOr(c.token, v)
			}
		}
	}
	c.url = strings.TrimRight(cmpOr(c.url, "http://127.0.0.1:8740"), "/")
	return c
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (c client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+path, nil)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", c.url, res.Status)
	}
	return res, nil
}

func (c client) view(ctx context.Context) (hub.View, error) {
	var v hub.View
	res, err := c.get(ctx, "/api/v1/player")
	if err != nil {
		return v, err
	}
	defer res.Body.Close()
	return v, json.NewDecoder(res.Body).Decode(&v)
}

// live calls f with every view the server streams until ctx ends or the
// stream breaks.
func (c client) live(ctx context.Context, f func(hub.View)) error {
	res, err := c.get(ctx, "/api/v1/player/live")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			var v hub.View
			if json.Unmarshal([]byte(d), &v) == nil {
				f(v)
			}
		}
	}
	return errors.Join(sc.Err(), errors.New("the stream ended"))
}

// position is where s is at t, by the server's clock skew.
func position(s hub.Playing, t time.Time, skew time.Duration) int64 {
	p := s.PositionMs
	if s.Playing {
		p += t.Add(-skew).Sub(s.At).Milliseconds()
	}
	if s.Track.DurationMs > 0 {
		p = min(p, s.Track.DurationMs)
	}
	return max(p, 0)
}

func runNow(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("now", flag.ExitOnError)
	var watch, js, plain, cur, rev bool
	for _, n := range []struct {
		p        *bool
		long, sh string
	}{{&watch, "watch", "w"}, {&js, "json", "j"}, {&plain, "plain", "p"}, {&cur, "current", "c"}, {&rev, "reverse", "r"}} {
		fs.BoolVar(n.p, n.long, false, "")
		fs.BoolVar(n.p, n.sh, false, "")
	}
	with := fs.String("with", "", "")
	fs.Usage = func() { fmt.Print(nowUsage) }
	fs.Parse(expand(args))
	if !slices.Contains([]string{"", "translation", "ipa", "respell"}, *with) {
		return errors.New("--with is translation, ipa or respell")
	}
	c := newClient()
	if watch {
		return watchLines(ctx, c, *with)
	}
	v, err := c.view(ctx)
	if err != nil {
		return err
	}
	if js {
		return json.NewEncoder(os.Stdout).Encode(v)
	}
	if len(v.Sessions) == 0 {
		return nil
	}
	s := v.Sessions[0]
	c.askExtras(ctx, s, *with)
	skew := time.Since(v.Now)
	at := -1
	if s.Lyrics != nil && s.Lyrics.Synced {
		at = lyrics.At(s.Lyrics.Lines, position(s, time.Now(), skew))
	}
	if plain {
		if s.Lyrics == nil {
			return nil
		}
		lines := s.Lyrics.Lines
		if cur && at >= 0 {
			lines = lines[at:]
		}
		if rev {
			lines = slices.Clone(lines)
			slices.Reverse(lines)
		}
		for _, l := range lines {
			fmt.Println(l.Text)
			if x := extra(l, *with); x != "" {
				fmt.Println(x)
			}
		}
		return nil
	}
	fmt.Println(title(s))
	if at >= 0 {
		fmt.Println(withExtra(s.Lyrics.Lines[at], *with))
	}
	return nil
}

func extra(l now.Line, with string) string {
	switch with {
	case "translation":
		return l.Translation
	case "ipa":
		return l.IPA
	case "respell":
		return l.Respell
	}
	return ""
}

func withExtra(l now.Line, with string) string {
	if x := extra(l, with); x != "" && l.Text != "" {
		return l.Text + " · " + x
	}
	return l.Text
}

// askExtras asks lirik to make the extras of what s shows when they are
// wanted and not there; lirik makes them once, so a second ask is free.
func (c client) askExtras(ctx context.Context, s hub.Playing, with string) {
	if with == "" || s.Lyrics == nil || len(s.Lyrics.Lines) == 0 || s.Lyrics.Extras != nil && s.Lyrics.Extras.State != "failed" {
		return
	}
	c.post(ctx, "/api/v1/lyrics/extras", map[string]string{"session": s.Key})
}

// expand reads combined short flags (-pcr) as separate ones.
func expand(args []string) []string {
	var out []string
	for _, a := range args {
		if len(a) > 2 && a[0] == '-' && a[1] != '-' {
			for _, r := range a[1:] {
				out = append(out, "-"+string(r))
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func title(s hub.Playing) string {
	if len(s.Track.Artists) == 0 {
		return s.Track.Title
	}
	return strings.Join(s.Track.Artists, ", ") + " - " + s.Track.Title
}

// watchLines prints a line per lyric line as it is sung, the song on a new
// song, and a blank line when nothing plays; it reconnects on its own.
func watchLines(ctx context.Context, c client, with string) error {
	out := bufio.NewWriter(os.Stdout)
	var last string
	say := func(line string) {
		if line == last {
			return
		}
		last = line
		fmt.Fprintln(out, line)
		out.Flush()
	}
	views := make(chan hub.View, 1)
	go func() {
		for ctx.Err() == nil {
			c.live(ctx, func(v hub.View) {
				select {
				case <-views:
				default:
				}
				views <- v
			})
			select {
			case <-ctx.Done():
			case <-time.After(3 * time.Second):
			}
		}
	}()
	var v hub.View
	var song, asked string
	var skew time.Duration
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case v = <-views:
			skew = time.Since(v.Now)
		case <-tick.C:
		}
		var s *hub.Playing
		if len(v.Sessions) > 0 && v.Sessions[0].Playing {
			s = &v.Sessions[0]
		}
		if s == nil {
			song = ""
			say("")
			continue
		}
		if t := title(*s); t != song {
			song = t
			say(t)
		}
		if l := s.Lyrics; l != nil && l.Synced {
			if l.Extras == nil && with != "" && asked != song {
				asked = song
				go c.askExtras(ctx, *s, with)
			}
			if i := lyrics.At(l.Lines, position(*s, time.Now(), skew)); i >= 0 && l.Lines[i].Text != "" {
				say(withExtra(l.Lines[i], with))
			}
		}
	}
}

// control runs a playback command on what plays first: play, pause,
// toggle, next, prev, vol N.
func control(ctx context.Context, cmd string, args []string) error {
	c := newClient()
	v, err := c.view(ctx)
	if err != nil {
		return err
	}
	if len(v.Sessions) == 0 {
		return errors.New("nothing is playing")
	}
	s := v.Sessions[0]
	body := map[string]any{"session": s.Key}
	switch cmd {
	case "toggle":
		body["op"] = map[bool]string{true: "pause", false: "play"}[s.Playing]
	case "prev":
		body["op"] = "previous"
	case "vol":
		if len(args) != 1 {
			return errors.New("lirik vol 0-100")
		}
		n, err := strconv.Atoi(args[0])
		if err != nil {
			return err
		}
		body["op"], body["volume"] = "volume", n
	default:
		body["op"] = cmd
	}
	return c.post(ctx, "/api/v1/player/control", body)
}

func (c client) post(ctx context.Context, path string, body any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct{ Error string }
		json.NewDecoder(res.Body).Decode(&e)
		return fmt.Errorf("%s: %s", res.Status, e.Error)
	}
	return nil
}
