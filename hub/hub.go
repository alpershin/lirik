// Package hub is lirik's core: it runs the sources, holds what each one
// plays, finds the lyrics and covers, keeps the lyrics list and the history
// of plays, and tells subscribers when what plays changed.
package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zcag/lirik/extras"
	"github.com/zcag/lirik/lyrics"
	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/store"
)

var (
	ErrInvalid   = errors.New("invalid")
	ErrConflict  = errors.New("conflict")
	ErrForbidden = errors.New("forbidden")
)

// Playing is one session as clients get it: the source's, with the source
// it came from, a key for commands, the cover served by lirik (the
// track's own art address stays on the server) and its colour, and the
// lyrics with their state: "found", "none" or "looking".
type Playing struct {
	now.Session
	SourceID    int64       `json:"sourceId"`
	Source      string      `json:"source"`
	Key         string      `json:"key"`
	Art         string      `json:"art,omitempty"`
	ArtColor    string      `json:"artColor,omitempty"`
	Lyrics      *now.Lyrics `json:"lyrics,omitempty"`
	LyricsState string      `json:"lyricsState"`
	LyricsFlag  *now.Flag   `json:"lyricsFlag,omitempty"`
}

// View is every session, the one to show first first, and the server's
// clock so clients can extrapolate positions from At.
// Extras says whether lirik can make extras of lyrics on request.
type View struct {
	Sessions []Playing `json:"sessions"`
	Now      time.Time `json:"now"`
	Extras   bool      `json:"extras,omitempty"`
	Queue    bool      `json:"queue,omitempty"`
	WebPlay  bool      `json:"webPlay,omitempty"`
}

const (
	pausedShown   = time.Hour
	positionDrift = 1500 * time.Millisecond
)

type Hub struct {
	Store *store.Store
	Log   *slog.Logger
	HTTP  *http.Client
	// ArtHTTP fetches covers; by default only from public addresses.
	ArtHTTP *http.Client
	Lyrics  lyrics.Client
	// Extras makes translations, readings and notes of lyrics; nil makes
	// none, though extras given through the API still show.
	Extras *extras.Maker
	// ArtPath is where covers are served, followed by their id.
	ArtPath string
	// PublicURL is the server's external address, for sources that sign in
	// through a redirect. Empty when unknown.
	PublicURL string
	// Listener makes timed lyrics of a song by listening to it; nil when
	// this machine can't.
	Listener Listener

	ctx     context.Context
	mu      sync.Mutex
	running map[int64]*running
	held    map[int64][]now.Session
	subs    map[chan struct{}]struct{}
	lyr     lyricsState
	ext     extrasState
	art     artState
	plays   playLog
	share   shareState
	qstate  queueState
	lis     listenState
}

type running struct {
	src    store.Source
	impl   now.Source
	cancel context.CancelFunc
	done   chan struct{}
	state  string
	detail string
}

// Start runs every enabled source until ctx ends.
func (h *Hub) Start(ctx context.Context) error {
	h.ctx = ctx
	if h.Log == nil {
		h.Log = slog.Default()
	}
	if h.HTTP == nil {
		h.HTTP = &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
				DialContext: (&net.Dialer{
					Timeout:   5 * time.Second,
					KeepAlive: 15 * time.Second,
				}).DialContext,
				TLSHandshakeTimeout:   5 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
				IdleConnTimeout:       20 * time.Second,
			},
		}
	} else if h.Lyrics.HTTP == nil {
		// Propagate a caller-supplied HTTP client (e.g. in tests); otherwise
		// let lyrics.Client use its own fast 5s transport.
		h.Lyrics.HTTP = h.HTTP
	}
	if h.ArtPath == "" {
		h.ArtPath = "/api/v1/player/art/"
	}
	h.running, h.held, h.subs = map[int64]*running{}, map[int64][]now.Session{}, map[chan struct{}]struct{}{}
	if err := h.startLyrics(ctx); err != nil {
		return err
	}
	h.startExtras()
	h.art.init()
	if err := h.Store.EndOpenPlays(ctx); err != nil {
		return err
	}
	srcs, err := h.Store.Sources(ctx)
	if err != nil {
		return err
	}
	for _, s := range srcs {
		if s.Enabled {
			h.run(s)
		}
	}
	return nil
}

// Subscribe gives a channel that is signalled whenever the view changed;
// cancel drops it.
func (h *Hub) Subscribe() (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	return c, func() {
		h.mu.Lock()
		delete(h.subs, c)
		h.mu.Unlock()
	}
}

func (h *Hub) changed() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) report(id int64, sessions []now.Session) {
	at := time.Now()
	h.mu.Lock()
	r := h.running[id]
	h.mu.Unlock()
	if r == nil {
		return
	}
	h.logPlays(id, r.src.Kind, sessions, at)
	h.mu.Lock()
	changed := !sameSessions(h.held[id], sessions)
	if len(sessions) == 0 {
		delete(h.held, id)
	} else {
		h.held[id] = sessions
	}
	for _, s := range sessions {
		if s.Track.Lyrics == nil && s.Track.Title != "" && s.Track.Sung() {
			if k := lyricsKey(s.Track); !h.lyr.has(k) {
				h.lookLyrics(k, s.Track)
			}
		}
		h.art.want(h, s.Track.Art)
	}
	h.mu.Unlock()
	if changed {
		h.qstate.dropQueue()
		h.changed()
	}
}

// sameSessions says whether b only carries on what a said: the same tracks
// and settings, each position where a's would be by now.
func sameSessions(a, b []now.Session) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.ID != y.ID || x.Track.ID != y.Track.ID || x.Track.Title != y.Track.Title || x.Playing != y.Playing ||
			x.Device != y.Device || x.Repeat != y.Repeat || !eqPtr(x.Volume, y.Volume) || !eqPtr(x.Shuffle, y.Shuffle) ||
			!slices.Equal(x.Can, y.Can) || x.Track.Art != y.Track.Art || !sameLyrics(x.Track.Lyrics, y.Track.Lyrics) {
			return false
		}
		want := x.PositionMs
		if x.Playing {
			want += y.At.Sub(x.At).Milliseconds()
		}
		if d := time.Duration(want-y.PositionMs) * time.Millisecond; d > positionDrift || d < -positionDrift {
			return false
		}
	}
	return true
}

func sameLyrics(a, b *now.Lyrics) bool {
	return (a == nil) == (b == nil) && (a == nil || a.Synced == b.Synced && a.Instrumental == b.Instrumental && slices.Equal(a.Lines, b.Lines))
}

func eqPtr[T comparable](a, b *T) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// View is what plays: playing sessions first, then paused ones of the last
// hour, most recent first.
func (h *Hub) View() View {
	t := time.Now()
	v := View{Sessions: []Playing{}, Now: t, Extras: h.Extras != nil}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.running {
		if _, ok := r.impl.(now.Queuer); ok {
			v.Queue = true
		}
		if _, ok := r.impl.(now.WebPlayer); ok {
			v.WebPlay = true
		}
	}
	for id, sessions := range h.held {
		r := h.running[id]
		if r == nil {
			continue
		}
		for _, s := range sessions {
			if !s.Playing && t.Sub(s.At) > pausedShown {
				continue
			}
			v.Sessions = append(v.Sessions, h.playing(r.src, s))
		}
	}
	slices.SortStableFunc(v.Sessions, func(x, y Playing) int {
		if x.Playing != y.Playing {
			if x.Playing {
				return -1
			}
			return 1
		}
		if c := y.At.Compare(x.At); c != 0 {
			return c
		}
		return strings.Compare(x.Key, y.Key)
	})
	return v
}

// playing is one held session as clients get it; the caller holds h.mu.
func (h *Hub) playing(src store.Source, s now.Session) Playing {
	p := Playing{Session: s, SourceID: src.ID, Source: src.Kind, Key: fmt.Sprintf("%d:%s", src.ID, s.ID)}
	p.Track.Lyrics, p.Track.Art = nil, ""
	if s.Track.Art != "" {
		id := artID(s.Track.Art)
		p.Art, p.ArtColor = h.ArtPath+id, h.art.color[id]
	}
	p.Lyrics, p.LyricsState = h.lyricsOf(s.Track)
	p.Lyrics = h.withExtras(p.Lyrics)
	p.LyricsFlag = h.lyr.flagFor(s.Track)
	return p
}

func (h *Hub) session(key string) (*running, now.Session, bool) {
	src, id, ok := strings.Cut(key, ":")
	if !ok {
		return nil, now.Session{}, false
	}
	for sid, sessions := range h.held {
		if fmt.Sprint(sid) != src {
			continue
		}
		for _, s := range sessions {
			if s.ID == id {
				return h.running[sid], s, h.running[sid] != nil
			}
		}
	}
	return nil, now.Session{}, false
}

// Control runs one command on the session key names and asks its source
// for its state after it.
func (h *Hub) Control(ctx context.Context, key string, c now.Command) error {
	h.mu.Lock()
	r, s, ok := h.session(key)
	h.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: no session %s", store.ErrNotFound, key)
	}
	ctl, ok := r.impl.(now.Controller)
	if !ok || !slices.Contains(s.Can, c.Op) {
		return fmt.Errorf("%w: %s does not take %s now", ErrInvalid, r.src.Label, c.Op)
	}
	if err := ctl.Control(ctx, s.ID, c); err != nil {
		return err
	}
	if rf, ok := r.impl.(now.Refresher); ok {
		return rf.Refresh(ctx)
	}
	return nil
}

// Refresh asks every source for its state now: a screen showing it opened.
func (h *Hub) Refresh(ctx context.Context) {
	h.mu.Lock()
	var rs []*running
	for _, r := range h.running {
		rs = append(rs, r)
	}
	h.mu.Unlock()
	for _, r := range rs {
		if rf, ok := r.impl.(now.Refresher); ok {
			if err := rf.Refresh(ctx); err != nil {
				h.Log.Debug("refresh", "source", r.src.ID, "err", err)
			}
		}
	}
}
