package demo

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/zcag/wisp/internal/connector"
	"github.com/zcag/wisp/internal/core"
)

// A Demo account whose label contains "music" plays a made-up song on a
// loop, with its own synced lyrics, and takes every player command.
func withMusic(a core.Account) bool { return strings.Contains(strings.ToLower(a.Label), "music") }

var demoSongs = []core.Track{
	{ID: "s1", Title: "Paper Lanterns", Artists: []string{"The Night Shift"}, Album: "Low Tide", DurationMs: 48000, Link: "https://example.com/songs/s1",
		Lyrics: &core.Lyrics{Synced: true, Source: "Demo", Lines: []core.LyricLine{
			{AtMs: 2000, Text: "Paper lanterns on the water"}, {AtMs: 7000, Text: "Drifting where the river bends"},
			{AtMs: 12000, Text: "Every light a little quieter"}, {AtMs: 17000, Text: "Than the one that came before"},
			{AtMs: 22000, Text: ""}, {AtMs: 26000, Text: "Hold the line, hold the line"},
			{AtMs: 31000, Text: "Till the morning finds us"}, {AtMs: 36000, Text: "Hold the line, hold the line"},
			{AtMs: 41000, Text: "Paper lanterns, all of us"}}}},
	{ID: "s2", Title: "Static Bloom", Artists: []string{"Mira Vale", "Odd Hours"}, Album: "Signals", DurationMs: 36000, Link: "https://example.com/songs/s2",
		Lyrics: &core.Lyrics{Instrumental: true, Source: "Demo", Lines: []core.LyricLine{}}},
}

type demoPlayer struct {
	mu      sync.Mutex
	song    int
	playing bool
	pos     int64
	at      time.Time
	volume  int
	shuffle bool
	repeat  string
	kick    chan struct{}
}

func (p *demoPlayer) position(now time.Time) int64 {
	if !p.playing {
		return p.pos
	}
	return p.pos + now.Sub(p.at).Milliseconds()
}

func (d *Demo) playerState() connector.NowPlaying {
	p := &d.player
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for p.playing && p.position(now) >= demoSongs[p.song].DurationMs {
		over := p.position(now) - demoSongs[p.song].DurationMs
		p.song, p.pos, p.at = (p.song+1)%len(demoSongs), 0, now.Add(-time.Duration(over)*time.Millisecond)
	}
	vol, shuffle := p.volume, p.shuffle
	return connector.NowPlaying{Sessions: []connector.MediaSession{{ID: "desk", Player: "Demo Music", Device: "Desk speaker", DeviceKind: "speaker",
		Track: demoSongs[p.song], Playing: p.playing, PositionMs: p.position(now), At: now, Volume: &vol, Shuffle: &shuffle, Repeat: p.repeat,
		From: &connector.MediaFrom{Kind: "album", Name: demoSongs[p.song].Album},
		Can: []connector.MediaOp{connector.MediaPlay, connector.MediaPause, connector.MediaNext, connector.MediaPrevious, connector.MediaSeek,
			connector.MediaVolume, connector.MediaShuffle, connector.MediaRepeat}}}}
}

func (d *Demo) playMusic(ctx context.Context) {
	p := &d.player
	p.mu.Lock()
	p.playing, p.at, p.pos, p.volume, p.repeat, p.kick = true, time.Now().Add(-5*time.Second), 0, 60, "all", make(chan struct{}, 1)
	p.mu.Unlock()
	for {
		d.env.Sink.Ephemeral(d.playerState())
		select {
		case <-ctx.Done():
			d.env.Sink.Ephemeral(connector.NowPlaying{})
			return
		case <-p.kick:
		case <-time.After(5 * time.Second):
		}
	}
}

func (d *Demo) RefreshPlayer(ctx context.Context) error {
	d.player.mu.Lock()
	kick := d.player.kick
	d.player.mu.Unlock()
	if kick != nil {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	return nil
}

func (d *Demo) Control(ctx context.Context, session string, c connector.MediaCommand) error {
	p := &d.player
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.pos, p.at = p.position(now), now
	switch c.Op {
	case connector.MediaPlay:
		p.playing = true
	case connector.MediaPause:
		p.playing = false
	case connector.MediaNext:
		p.song, p.pos = (p.song+1)%len(demoSongs), 0
	case connector.MediaPrevious:
		if p.pos < 3000 {
			p.song = (p.song + len(demoSongs) - 1) % len(demoSongs)
		}
		p.pos = 0
	case connector.MediaSeek:
		p.pos = min(max(c.PositionMs, 0), demoSongs[p.song].DurationMs)
	case connector.MediaVolume:
		p.volume = min(max(c.Volume, 0), 100)
	case connector.MediaShuffle:
		p.shuffle = c.Shuffle
	case connector.MediaRepeat:
		p.repeat = c.Repeat
	}
	return nil
}
