// Package demo is a made-up player: two songs on a loop, one with synced
// lyrics and one instrumental, taking every command. For trying lirik out,
// development and tests.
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
	source.Register(source.Kind{Name: "demo", Label: "Demo player", Description: "Made-up songs on a loop, with lyrics, to try lirik out.",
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
	{ID: "s1", Title: "Paper Lanterns", Artists: []string{"The Night Shift"}, Album: "Low Tide", DurationMs: 48000, Link: "https://example.com/songs/s1",
		Lyrics: &now.Lyrics{Synced: true, Source: "Demo", Lines: []now.Line{
			{AtMs: 2000, Text: "Paper lanterns on the water"}, {AtMs: 7000, Text: "Drifting where the river bends"},
			{AtMs: 12000, Text: "Every light a little quieter"}, {AtMs: 17000, Text: "Than the one that came before"},
			{AtMs: 22000, Text: ""}, {AtMs: 26000, Text: "Hold the line, hold the line"},
			{AtMs: 31000, Text: "Till the morning finds us"}, {AtMs: 36000, Text: "Hold the line, hold the line"},
			{AtMs: 41000, Text: "Paper lanterns, all of us"}}}},
	{ID: "s2", Title: "Static Bloom", Artists: []string{"Mira Vale", "Odd Hours"}, Album: "Signals", DurationMs: 36000, Link: "https://example.com/songs/s2",
		Lyrics: &now.Lyrics{Instrumental: true, Source: "Demo", Lines: []now.Line{}}},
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
