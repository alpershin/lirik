package hub

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/store"
)

const (
	playSaveEvery   = time.Minute
	playGapUnknown  = time.Hour
	playRestartNear = 15 * time.Second
)

// playLog keeps the history of what played: each track a session plays,
// from its first playing report until another track, or the session, ends.
type playLog struct {
	mu   sync.Mutex
	open map[string]*openPlay
}

type openPlay struct {
	store.Play
	last   now.Session
	lastAt time.Time
	saved  time.Time
	listed bool
}

func (h *Hub) logPlays(source int64, kind string, sessions []now.Session, t time.Time) {
	l := &h.plays
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open = map[string]*openPlay{}
	}
	seen := map[string]bool{}
	for _, s := range sessions {
		if s.Track.Title == "" {
			continue
		}
		k := fmt.Sprintf("%d:%s", source, s.ID)
		seen[k] = true
		op := l.open[k]
		if op != nil && (!sameTrack(op.last.Track, s.Track) || replayed(op, s)) {
			h.endPlay(op, t)
			delete(l.open, k)
			op = nil
		}
		if op == nil {
			if s.Playing {
				op = newPlay(source, kind, s, t)
				l.open[k] = op
				h.savePlay(op, t)
				go h.heard(s.Track, s.Player)
			}
			continue
		}
		toggled := op.last.Playing != s.Playing
		op.advance(s, t)
		if toggled || t.Sub(op.saved) >= playSaveEvery {
			h.savePlay(op, t)
		}
		if !op.listed && op.ListenedMs >= Listened.Milliseconds() {
			op.listed = true
			go h.listMissing(s.Track, s.Player)
		}
	}
	prefix := fmt.Sprintf("%d:", source)
	for k, op := range l.open {
		if !seen[k] && strings.HasPrefix(k, prefix) {
			h.endPlay(op, t)
			delete(l.open, k)
		}
	}
}

func newPlay(source int64, kind string, s now.Session, t time.Time) *openPlay {
	tr := s.Track
	op := &openPlay{last: s, lastAt: t, Play: store.Play{
		SourceID: source, SourceKind: kind, Session: s.ID, Player: s.Player,
		TrackID: tr.ID, Kind: cmp.Or(tr.Kind, "track"), Title: tr.Title, Artists: tr.Artists, Album: tr.Album,
		DurationMs: tr.DurationMs, AudioMs: tr.AudioMs, ISRC: tr.ISRC, Link: tr.Link,
		StartedAt: t, LastSeenAt: t, StartPositionMs: s.PositionMs, MaxPositionMs: s.PositionMs,
	}}
	op.settings(s)
	return op
}

func (op *openPlay) settings(s now.Session) {
	op.Device, op.DeviceKind, op.Shuffle, op.Repeat, op.Volume = s.Device, s.DeviceKind, s.Shuffle, s.Repeat, s.Volume
	if s.Track.Art != "" && !strings.HasPrefix(s.Track.Art, "data:") {
		op.Art = s.Track.Art
	}
	if s.From != nil {
		op.FromKind, op.FromName, op.FromLink = s.From.Kind, s.From.Name, s.From.Link
	}
}

// advance counts the time since the last report as listened when the
// session was playing, and notes pauses, seeks and how far it got.
func (op *openPlay) advance(s now.Session, t time.Time) {
	prev := op.last
	if prev.Playing {
		op.ListenedMs += op.gap(t).Milliseconds()
		if !s.Playing {
			op.Pauses++
		}
	}
	if s.ID == prev.ID && s.Track.ID == prev.Track.ID {
		if d := time.Duration(s.PositionMs-expected(prev, s.At)) * time.Millisecond; d > positionDrift || d < -positionDrift {
			op.Seeks++
		}
	}
	op.MaxPositionMs = max(op.MaxPositionMs, s.PositionMs)
	op.last, op.lastAt, op.LastSeenAt = s, t, t
	op.settings(s)
}

// gap is the time since the last report, at most the track's length: a
// player that went quiet without saying so did not play on for hours.
func (op *openPlay) gap(t time.Time) time.Duration {
	limit := playGapUnknown
	if op.DurationMs > 0 {
		limit = time.Duration(op.DurationMs) * time.Millisecond
	}
	return max(0, min(t.Sub(op.lastAt), limit))
}

func expected(s now.Session, at time.Time) int64 {
	if !s.Playing {
		return s.PositionMs
	}
	return s.PositionMs + at.Sub(s.At).Milliseconds()
}

// replayed says the same track started over from its end, as on repeat:
// another play, not a seek.
func replayed(op *openPlay, s now.Session) bool {
	d, near := op.DurationMs, playRestartNear.Milliseconds()
	return d > 0 && s.PositionMs < near && expected(op.last, s.At) >= d-near && op.MaxPositionMs >= d-near
}

func sameTrack(a, b now.Track) bool {
	if a.ID != "" || b.ID != "" {
		return a.ID == b.ID
	}
	return a.Title == b.Title && slices.Equal(a.Artists, b.Artists)
}

func (h *Hub) endPlay(op *openPlay, t time.Time) {
	if op.last.Playing {
		op.ListenedMs += op.gap(t).Milliseconds()
	}
	op.EndedAt, op.LastSeenAt = &t, t
	h.savePlay(op, t)
}

func (h *Hub) savePlay(op *openPlay, t time.Time) {
	if err := h.Store.SavePlay(context.WithoutCancel(h.ctx), &op.Play); err != nil {
		h.Log.Warn("save play", "err", err)
		return
	}
	op.saved = t
}
