package hook

import (
	"context"
	"strconv"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/song"
)

// A phone's YouTube app names the video and the channel, not the song: each
// video is found on YouTube by its title, channel and length and identified
// once, in the background, and shown only when it is a song.

const (
	videoKeep  = 24 * time.Hour
	videoRetry = 2 * time.Minute
)

type video struct {
	looking bool
	failed  bool
	id      string
	song    *song.Song
	until   time.Time
}

func videoKey(t now.Track) string {
	a := ""
	if len(t.Artists) > 0 {
		a = t.Artists[0]
	}
	return t.Title + "\x1f" + a + "\x1f" + strconv.FormatInt(t.DurationMs/1000, 10)
}

// videoOf is what is known of the video a YouTube app plays, starting a
// lookup when nothing is; the caller holds p.mu.
func (p *Player) videoOf(t now.Track) video {
	k := videoKey(t)
	v, ok := p.videos[k]
	if ok && (v.looking || clock().Before(v.until)) {
		return v
	}
	for key, old := range p.videos {
		if !old.looking && clock().After(old.until) {
			delete(p.videos, key)
		}
	}
	p.videos[k] = video{looking: true}
	go p.lookUp(k, t)
	return p.videos[k]
}

func (p *Player) lookUp(k string, t now.Track) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	channel := ""
	if len(t.Artists) > 0 {
		channel = t.Artists[0]
	}
	v := video{until: clock().Add(videoKeep)}
	id, err := p.yt.Find(ctx, t.Title, channel, t.DurationMs)
	if err == nil && id != "" {
		var retry bool
		_, v.song, retry, err = p.yt.Identify(ctx, id)
		v.id = id
		if retry {
			v.until = clock().Add(videoRetry)
		}
	}
	if err != nil {
		p.env.Log.Warn("could not look the video up", "err", err)
		v = video{failed: true, until: clock().Add(videoRetry)}
	}
	p.mu.Lock()
	p.videos[k] = v
	p.mu.Unlock()
	p.report()
}

// asSong is a YouTube app's session as the song it plays; ok is false for a
// video that is not a song, or not known yet. The caller holds p.mu.
func (p *Player) asSong(s now.Session) (now.Session, bool) {
	v := p.videoOf(s.Track)
	t := &s.Track
	switch {
	case v.looking || v.song == nil && !v.failed:
		return s, false
	case v.song != nil:
		t.Title, t.Artists, t.Album, t.AudioMs = v.song.Title, v.song.Artists, v.song.Album, v.song.AudioMs
		if v.song.Art != "" {
			t.Art = v.song.Art
		}
		t.Link = "https://www.youtube.com/watch?v=" + v.id
	default:
		channel := ""
		if len(t.Artists) > 0 {
			channel = t.Artists[0]
		}
		g := song.SongOf(song.Video{Title: t.Title, Channel: channel, Category: "Music"}, nil, nil)
		t.Title, t.Artists, t.Album = g.Title, g.Artists, ""
	}
	return s, true
}
