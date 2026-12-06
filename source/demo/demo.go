// Package demo is a made-up player: two traditional songs on a loop with
// synced lyrics and public domain paintings for covers (Van Gogh's The
// Starry Night, Monet's Impression, Sunrise), taking every command. For
// trying lirik out, development and tests.
package demo

import (
	"context"
	"embed"
	"encoding/base64"
	"sync"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source"
)

func init() {
	source.Register(source.Kind{Name: "demo", Label: "Demo player", Description: "Two songs on a loop, with lyrics, to try lirik out.",
		New: func(env source.Env) (now.Source, error) { return &Demo{env: env, kick: make(chan struct{}, 1)}, nil }})
}

//go:embed covers/*.jpg
var covers embed.FS

func cover(id string) string {
	b, _ := covers.ReadFile("covers/" + id + ".jpg")
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)
}

func init() {
	for i := range Songs {
		Songs[i].Art = cover(Songs[i].ID)
	}
}

var Songs = []now.Track{
	{ID: "s1", Title: "Scarborough Fair", Artists: []string{"The Night Shift"}, Album: "Old Roads", DurationMs: 62000, Link: "https://example.com/songs/s1",
		Lyrics: &now.Lyrics{Synced: true, Source: "Traditional", Lines: []now.Line{
			{AtMs: 3000, Text: "Are you going to Scarborough Fair?"}, {AtMs: 9000, Text: "Parsley, sage, rosemary and thyme"},
			{AtMs: 15000, Text: "Remember me to one who lives there"}, {AtMs: 21000, Text: "She once was a true love of mine"},
			{AtMs: 28000, Text: "Tell her to make me a cambric shirt"}, {AtMs: 34000, Text: "Parsley, sage, rosemary and thyme"},
			{AtMs: 40000, Text: "Without any seam or needlework"}, {AtMs: 46000, Text: "Then she shall be a true love of mine"},
			{AtMs: 54000, Text: ""}}}},
	{ID: "s2", Title: "Greensleeves", Artists: []string{"Mira Vale"}, Album: "Harbour Lights", DurationMs: 52000, Link: "https://example.com/songs/s2",
		Lyrics: &now.Lyrics{Synced: true, Source: "Traditional", Lines: []now.Line{
			{AtMs: 2500, Text: "Alas, my love, you do me wrong"}, {AtMs: 8500, Text: "To cast me off discourteously"},
			{AtMs: 14500, Text: "For I have loved you well and long"}, {AtMs: 20500, Text: "Delighting in your company"},
			{AtMs: 27000, Text: "Greensleeves was all my joy"}, {AtMs: 33000, Text: "Greensleeves was my delight"},
			{AtMs: 39000, Text: "Greensleeves was my heart of gold"}, {AtMs: 45000, Text: "And who but my lady Greensleeves?"}}}},
}

type Demo struct {
	env  source.Env
	kick chan struct{}

	mu      sync.Mutex
	song    int
	playing bool
	pos     int64
	at      time.Time
	volume  int
	shuffle bool
	repeat  string
}

func (d *Demo) position(t time.Time) int64 {
	if !d.playing {
		return d.pos
	}
	return d.pos + t.Sub(d.at).Milliseconds()
}

func (d *Demo) state() []now.Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := time.Now()
	for d.playing && d.position(t) >= Songs[d.song].DurationMs {
		over := d.position(t) - Songs[d.song].DurationMs
		d.song, d.pos, d.at = (d.song+1)%len(Songs), 0, t.Add(-time.Duration(over)*time.Millisecond)
	}
	vol, shuffle := d.volume, d.shuffle
	return []now.Session{{ID: "desk", Player: "Demo", Device: "Desk speaker", DeviceKind: "speaker",
		Track: Songs[d.song], Playing: d.playing, PositionMs: d.position(t), At: t, Volume: &vol, Shuffle: &shuffle, Repeat: d.repeat,
		From: &now.From{Kind: "album", Name: Songs[d.song].Album},
		Can:  []now.Op{now.Play, now.Pause, now.Next, now.Previous, now.Seek, now.Volume, now.Shuffle, now.Repeat}}}
}

func (d *Demo) Run(ctx context.Context) error {
	d.mu.Lock()
	d.playing, d.at, d.pos, d.volume, d.repeat = true, time.Now().Add(-5*time.Second), 0, 60, "all"
	d.mu.Unlock()
	d.env.Status(source.Connected, "")
	for {
		d.env.Report(d.state())
		select {
		case <-ctx.Done():
			d.env.Report(nil)
			return nil
		case <-d.kick:
		case <-time.After(5 * time.Second):
		}
	}
}

func (d *Demo) Refresh(context.Context) error {
	select {
	case d.kick <- struct{}{}:
	default:
	}
	return nil
}

func (d *Demo) Control(_ context.Context, _ string, c now.Command) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	t := time.Now()
	d.pos, d.at = d.position(t), t
	switch c.Op {
	case now.Play:
		d.playing = true
	case now.Pause:
		d.playing = false
	case now.Next:
		d.song, d.pos = (d.song+1)%len(Songs), 0
	case now.Previous:
		if d.pos < 3000 {
			d.song = (d.song + len(Songs) - 1) % len(Songs)
		}
		d.pos = 0
	case now.Seek:
		d.pos = min(max(c.PositionMs, 0), Songs[d.song].DurationMs)
	case now.Volume:
		d.volume = min(max(c.Volume, 0), 100)
	case now.Shuffle:
		d.shuffle = c.Shuffle
	case now.Repeat:
		d.repeat = c.Repeat
	}
	return nil
}
