package hub

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/zcag/lirik/lyrics"
	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/store"
)

const (
	lyricsKeep     = 180 * 24 * time.Hour
	lyricsRetry    = 24 * time.Hour
	lyricsTimeout  = 20 * time.Second
	lyricsInMemory = 64
	noteMax        = 500
	// Listened is how long a song with no lyrics plays before it goes on
	// the lyrics list.
	Listened = time.Minute
)

// LyricsWait is how long a lyrics request waits on a lookup before it
// answers "looking".
var LyricsWait = 4 * time.Second

type lyricsState struct {
	found   map[string]*now.Lyrics
	order   []string
	own     map[string]store.Own
	open    []now.Flag
	listed  map[string]bool
	looking map[string]*lookup
}

type lookup struct {
	done   chan struct{}
	lyrics *now.Lyrics
	err    error
}

func (l *lyricsState) has(k string) bool { _, ok := l.found[k]; return ok }

func (h *Hub) startLyrics(ctx context.Context) error {
	own, err := h.Store.OwnLyrics(ctx)
	if err != nil {
		return err
	}
	open, err := h.Store.List(ctx, false)
	if err != nil {
		return err
	}
	all, err := h.Store.List(ctx, true)
	if err != nil {
		return err
	}
	h.lyr = lyricsState{found: map[string]*now.Lyrics{}, own: own, open: open, listed: map[string]bool{}, looking: map[string]*lookup{}}
	for _, f := range all {
		h.lyr.listed[flagSong(f)] = true
	}
	return nil
}

func query(t now.Track) lyrics.Query {
	return lyrics.Query{Title: t.Title, Artist: strings.Join(t.Artists, ", "), Album: t.Album, DurationMs: t.DurationMs, AudioMs: t.AudioMs}
}

func lyricsKey(t now.Track) string { return lyrics.Key(query(t)) }

func flagSong(f now.Flag) string { return lyrics.Song(lyrics.Query{Title: f.Title, Artist: f.Artist}) }

// ownKeys are the keys of the lyrics the user gave that fit t: given for t
// itself, or for the same song at the same length on another player. One
// recording has one timing, so a set replaces them all; of rows kept from
// before, the newest comes first.
func (l *lyricsState) ownKeys(t now.Track) []string {
	k, song := lyricsKey(t), lyrics.Song(query(t))
	var keys []string
	for mk, m := range l.own {
		if mk == k || lyrics.SameRecording(m.DurationMs, t.DurationMs) && lyrics.Song(lyrics.Query{Title: m.Title, Artist: m.Artist}) == song {
			keys = append(keys, mk)
		}
	}
	slices.SortFunc(keys, func(x, y string) int {
		if c := l.own[y].Lyrics.At.Compare(l.own[x].Lyrics.At); c != 0 {
			return c
		}
		if (x == k) != (y == k) {
			if x == k {
				return -1
			}
			return 1
		}
		return strings.Compare(x, y)
	})
	return keys
}

func (l *lyricsState) ownFor(t now.Track) *now.Lyrics {
	if keys := l.ownKeys(t); len(keys) > 0 {
		return l.own[keys[0]].Lyrics
	}
	return nil
}

func flagFits(f now.Flag, t now.Track) bool {
	return flagSong(f) == lyrics.Song(query(t)) && (f.DurationMs == 0 || t.DurationMs == 0 || lyrics.SameRecording(f.DurationMs, t.DurationMs))
}

func (l *lyricsState) flagFor(t now.Track) *now.Flag {
	for i := range l.open {
		if flagFits(l.open[i], t) {
			f := l.open[i]
			return &f
		}
	}
	return nil
}

// lyricsOf is what shows for t, with its state; the caller holds h.mu.
// The user's own win, then the player's, then a lookup's.
func (h *Hub) lyricsOf(t now.Track) (*now.Lyrics, string) {
	l := h.lyr.ownFor(t)
	if l == nil && t.Lyrics != nil {
		c := *t.Lyrics
		c.Origin = "player"
		l = &c
	}
	if l != nil {
		if len(l.Lines) == 0 && !l.Instrumental {
			return nil, "none"
		}
		return l, "found"
	}
	found, ok := h.lyr.found[lyricsKey(t)]
	switch {
	case ok && found != nil:
		return found, "found"
	case ok || !t.Sung():
		return nil, "none"
	}
	return nil, "looking"
}

// lookLyrics starts the lookup of t's lyrics, or joins the one under way;
// the caller holds h.mu.
func (h *Hub) lookLyrics(k string, t now.Track) *lookup {
	if l := h.lyr.looking[k]; l != nil {
		return l
	}
	l := &lookup{done: make(chan struct{})}
	h.lyr.looking[k] = l
	go func() {
		l.lyrics, l.err = h.lyricsFor(h.ctx, k, t)
		h.mu.Lock()
		delete(h.lyr.looking, k)
		close(l.done)
		if l.err == nil {
			h.lyr.found[k] = l.lyrics
			h.lyr.order = append(slices.DeleteFunc(h.lyr.order, func(o string) bool { return o == k }), k)
			for len(h.lyr.order) > lyricsInMemory {
				delete(h.lyr.found, h.lyr.order[0])
				h.lyr.order = h.lyr.order[1:]
			}
		}
		h.mu.Unlock()
		if l.err != nil {
			h.Log.Warn("lyrics lookup failed", "err", l.err)
			return
		}
		h.changed()
	}()
	return l
}

// lyricsFor reads the stored lookup and asks again when it is due: found
// lyrics are kept half a year, nothing found a day.
func (h *Hub) lyricsFor(ctx context.Context, key string, t now.Track) (*now.Lyrics, error) {
	l, at, ok, err := h.Store.Lyrics(ctx, key)
	if err != nil {
		return nil, err
	}
	if ok && time.Since(at) < map[bool]time.Duration{true: lyricsKeep, false: lyricsRetry}[l != nil] {
		return l, nil
	}
	cctx, cancel := context.WithTimeout(ctx, lyricsTimeout)
	defer cancel()
	found, err := h.Lyrics.Find(cctx, query(t))
	if errors.Is(err, lyrics.ErrNotFound) {
		found, err = nil, nil
	}
	if err != nil {
		if ok {
			return l, nil
		}
		return nil, err
	}
	t0 := time.Now()
	if found != nil {
		found.Origin, found.At = "lookup", t0.UTC().Truncate(time.Second)
	}
	return found, h.Store.PutLyrics(ctx, key, found, t0)
}

// RetryLyrics looks up lyrics for s again, bypassing the stored lookup cache,
// refreshes in-memory state, and closes open "missing" flags when found.
func (h *Hub) RetryLyrics(ctx context.Context, s Song, by string) (*now.Lyrics, error) {
	t, _, err := h.track(s)
	if err != nil {
		return nil, err
	}
	k := lyricsKey(t)
	cctx, cancel := context.WithTimeout(ctx, lyricsTimeout)
	defer cancel()
	found, err := h.Lyrics.Find(cctx, query(t))
	if errors.Is(err, lyrics.ErrNotFound) {
		found, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	t0 := time.Now()
	if found != nil {
		found.Origin, found.At = "lookup", t0.UTC().Truncate(time.Second)
	}
	if err := h.Store.PutLyrics(ctx, k, found, t0); err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.lyr.found[k] = found
	h.lyr.order = append(slices.DeleteFunc(h.lyr.order, func(o string) bool { return o == k }), k)
	for len(h.lyr.order) > lyricsInMemory {
		delete(h.lyr.found, h.lyr.order[0])
		h.lyr.order = h.lyr.order[1:]
	}
	var closeIDs []int64
	if found != nil {
		for _, f := range h.lyr.open {
			if f.Problem == now.Missing && flagFits(f, t) {
				closeIDs = append(closeIDs, f.ID)
			}
		}
	}
	h.mu.Unlock()
	if len(closeIDs) > 0 {
		if err := h.close(ctx, by, "found on retry: "+cmp.Or(found.Source, "lookup"), closeIDs...); err != nil {
			h.Log.Warn("resolve after retry", "err", err)
		}
	}
	h.changed()
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.withExtras(found), nil
}

// LyricsFor finds the lyrics of any track the way the player does, with
// their state; "looking" when the lookup has not answered within
// LyricsWait. The lookup goes on, so asking again soon has the answer.
func (h *Hub) LyricsFor(ctx context.Context, t now.Track) (*now.Lyrics, string, error) {
	if strings.TrimSpace(t.Title) == "" {
		return nil, "", fmt.Errorf("%w: title is required", ErrInvalid)
	}
	k := lyricsKey(t)
	h.mu.Lock()
	if l := h.lyr.ownFor(t); l != nil {
		defer h.mu.Unlock()
		return h.withExtras(l), "found", nil
	}
	if l, ok := h.lyr.found[k]; ok {
		defer h.mu.Unlock()
		return h.withExtras(l), state(l), nil
	}
	look := h.lookLyrics(k, t)
	h.mu.Unlock()
	select {
	case <-look.done:
	case <-time.After(LyricsWait):
		return nil, "looking", nil
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	if look.err != nil {
		return nil, "", look.err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.withExtras(look.lyrics), state(look.lyrics), nil
}

func state(l *now.Lyrics) string {
	if l == nil {
		return "none"
	}
	return "found"
}

// Song names a track, by a playing session's key or by title, artist and
// lengths.
type Song struct {
	Session    string `json:"session"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album"`
	DurationMs int64  `json:"durationMs"`
	AudioMs    int64  `json:"audioMs"`
}

// track is the track s names: the playing session's (refused when its
// title names another song: it moved on), else the one s describes.
func (h *Hub) track(s Song) (now.Track, string, error) {
	t := now.Track{Title: s.Title, Album: s.Album, DurationMs: s.DurationMs, AudioMs: s.AudioMs}
	if s.Artist != "" {
		t.Artists = []string{s.Artist}
	}
	if s.Session != "" {
		h.mu.Lock()
		_, held, ok := h.session(s.Session)
		h.mu.Unlock()
		if !ok {
			return t, "", fmt.Errorf("%w: no session %s", store.ErrNotFound, s.Session)
		}
		named := lyrics.Query{Title: s.Title, Artist: cmp.Or(s.Artist, strings.Join(held.Track.Artists, ", "))}
		if strings.TrimSpace(s.Title) != "" && lyrics.Song(named) != lyrics.Song(query(held.Track)) {
			return t, "", fmt.Errorf("%w: session %s plays %q by %q now", ErrConflict, s.Session, held.Track.Title, strings.Join(held.Track.Artists, ", "))
		}
		return held.Track, held.Player, nil
	}
	if strings.TrimSpace(t.Title) == "" {
		return t, "", fmt.Errorf("%w: session or title is required", ErrInvalid)
	}
	return t, "", nil
}

// Given is lyrics given for a song: LRC (synced) or plain lines, empty to
// drop lyrics given before. Source, URL and Note say where they came from
// and show wherever the lyrics do.
type Given struct {
	Song
	Text   string `json:"text"`
	Source string `json:"source"`
	URL    string `json:"url"`
	Note   string `json:"note"`
}

// SetLyrics keeps lyrics given for a song; they win over the player's own
// and a lookup, never expire, and close the song's entries on the list.
func (h *Hub) SetLyrics(ctx context.Context, g Given, by string) (*now.Lyrics, error) {
	if g.Session != "" && strings.TrimSpace(g.Title) == "" {
		return nil, fmt.Errorf("%w: a session needs the title it plays", ErrInvalid)
	}
	t, player, err := h.track(g.Song)
	if err != nil {
		return nil, err
	}
	if u, err := url.Parse(g.URL); g.URL != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
		return nil, fmt.Errorf("%w: url is not an http address", ErrInvalid)
	}
	if len(g.Note) > noteMax {
		return nil, fmt.Errorf("%w: note is longer than %d bytes", ErrInvalid, noteMax)
	}
	var l *now.Lyrics
	if text := strings.TrimSpace(g.Text); text != "" {
		l = &now.Lyrics{Source: strings.TrimSpace(g.Source), Origin: "manual", URL: g.URL, Note: strings.TrimSpace(g.Note), At: time.Now().UTC().Truncate(time.Second)}
		if l.Lines = lyrics.ParseLRC(text); len(l.Lines) > 0 {
			l.Synced = true
		} else {
			l.Lines = lyrics.Plain(text)
		}
	}
	k := lyricsKey(t)
	o := store.Own{Title: t.Title, Artist: strings.Join(t.Artists, ", "), Album: t.Album, DurationMs: t.DurationMs, AudioMs: t.AudioMs,
		Link: t.Link, Player: player, Lyrics: l}
	h.mu.Lock()
	drop := h.lyr.ownKeys(t)
	if o.Link == "" {
		for _, d := range drop {
			if had := h.lyr.own[d]; had.Link != "" {
				o.Album, o.AudioMs, o.Link, o.Player = cmp.Or(o.Album, had.Album), cmp.Or(o.AudioMs, had.AudioMs), had.Link, had.Player
				break
			}
		}
	}
	if f := h.lyr.flagFor(t); o.Link == "" && f != nil && f.Link != "" {
		o.Album, o.AudioMs, o.Link, o.Player = cmp.Or(o.Album, f.Album), cmp.Or(o.AudioMs, f.AudioMs), f.Link, f.Player
	}
	h.mu.Unlock()
	if l == nil {
		err = h.Store.DropOwnLyrics(ctx, drop...)
	} else {
		err = h.Store.PutOwnLyrics(ctx, k, o, drop...)
	}
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	for _, d := range drop {
		delete(h.lyr.own, d)
	}
	if l != nil {
		h.lyr.own[k] = o
	}
	h.mu.Unlock()
	if l != nil {
		if err := h.resolveFits(ctx, t, by, cmp.Or("lyrics given: "+l.Note, "lyrics given")); err != nil {
			return nil, err
		}
	}
	h.changed()
	return l, nil
}

// OwnLyrics are the lyrics given for the song s names, if any.
func (h *Hub) OwnLyrics(s Song) (*now.Lyrics, error) {
	t, _, err := h.track(s)
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lyr.ownFor(t), nil
}

// OwnSong is a song with the lyrics given for it, and where it was heard
// (Link and Player) when lirik knows.
type OwnSong struct {
	Title      string      `json:"title"`
	Artist     string      `json:"artist,omitempty"`
	Album      string      `json:"album,omitempty"`
	DurationMs int64       `json:"durationMs,omitempty"`
	AudioMs    int64       `json:"audioMs,omitempty"`
	Link       string      `json:"link,omitempty"`
	Player     string      `json:"player,omitempty"`
	Lyrics     *now.Lyrics `json:"lyrics"`
}

// Own is every song given lyrics, the newest first.
func (h *Hub) Own() []OwnSong {
	h.mu.Lock()
	out := make([]OwnSong, 0, len(h.lyr.own))
	for _, o := range h.lyr.own {
		out = append(out, OwnSong{o.Title, o.Artist, o.Album, o.DurationMs, o.AudioMs, o.Link, o.Player, o.Lyrics})
	}
	h.mu.Unlock()
	slices.SortFunc(out, func(x, y OwnSong) int {
		return cmp.Or(y.Lyrics.At.Compare(x.Lyrics.At), strings.Compare(x.Title, y.Title), strings.Compare(x.Artist, y.Artist))
	})
	return out
}

// heard notes where a song given lyrics plays, for those that do not
// know yet.
func (h *Hub) heard(t now.Track, player string) {
	if t.Link == "" {
		return
	}
	h.mu.Lock()
	noted := map[string]store.Own{}
	for _, k := range h.lyr.ownKeys(t) {
		if o := h.lyr.own[k]; o.Link == "" {
			o.Album, o.AudioMs, o.Link, o.Player = cmp.Or(o.Album, t.Album), cmp.Or(o.AudioMs, t.AudioMs), t.Link, player
			h.lyr.own[k] = o
			noted[k] = o
		}
	}
	h.mu.Unlock()
	for k, o := range noted {
		if err := h.Store.HeardOwn(h.ctx, k, o); err != nil {
			h.Log.Warn("note where own lyrics were heard", "err", err)
		}
	}
}

// FlagRequest puts a song on the lyrics list: Problem is missing, words,
// timing or other; AtMs is where in the track, when it is one place.
type FlagRequest struct {
	Song
	Problem string `json:"problem"`
	Note    string `json:"note"`
	AtMs    *int64 `json:"atMs"`
}

var problems = []string{now.Missing, now.Words, now.Timing, now.Other}

// Flag puts a song on the lyrics list, or changes its open entry.
func (h *Hub) Flag(ctx context.Context, req FlagRequest, by string) (now.Flag, error) {
	if !slices.Contains(problems, req.Problem) {
		return now.Flag{}, fmt.Errorf("%w: problem is one of %s", ErrInvalid, strings.Join(problems, ", "))
	}
	if len(req.Note) > noteMax {
		return now.Flag{}, fmt.Errorf("%w: note is longer than %d bytes", ErrInvalid, noteMax)
	}
	t, player, err := h.track(req.Song)
	if err != nil {
		return now.Flag{}, err
	}
	return h.flag(ctx, t, player, req.Problem, strings.TrimSpace(req.Note), req.AtMs, by)
}

func (h *Hub) flag(ctx context.Context, t now.Track, player, problem, note string, atMs *int64, by string) (now.Flag, error) {
	f := now.Flag{Title: t.Title, Artist: strings.Join(t.Artists, ", "), Album: t.Album, DurationMs: t.DurationMs, AudioMs: t.AudioMs, Link: t.Link,
		Player: player, Problem: problem, Note: note, AtMs: atMs, By: by, At: time.Now().UTC().Truncate(time.Second)}
	h.mu.Lock()
	if shown, _ := h.lyricsOf(t); shown != nil {
		c := *shown
		c.Lines = nil
		f.Shown = &c
	}
	if open := h.lyr.flagFor(t); open != nil {
		f.ID, f.Title, f.Artist, f.Album, f.DurationMs, f.AudioMs, f.Link, f.Player = open.ID, open.Title, open.Artist, open.Album, open.DurationMs, open.AudioMs, open.Link, open.Player
	}
	h.mu.Unlock()
	id, err := h.Store.PutFlag(ctx, f)
	if err != nil {
		return f, err
	}
	f.ID = id
	h.mu.Lock()
	h.lyr.open = append([]now.Flag{f}, slices.DeleteFunc(h.lyr.open, func(o now.Flag) bool { return o.ID == id })...)
	h.lyr.listed[flagSong(f)] = true
	h.mu.Unlock()
	h.changed()
	return f, nil
}

// List is the lyrics list, open entries unless all, newest first.
func (h *Hub) List(ctx context.Context, all bool) ([]now.Flag, error) { return h.Store.List(ctx, all) }

// Resolve closes the open entry id, saying how ("fixed", "no lyrics
// exist", ...).
func (h *Hub) Resolve(ctx context.Context, id int64, resolution, by string) error {
	h.mu.Lock()
	ok := slices.ContainsFunc(h.lyr.open, func(f now.Flag) bool { return f.ID == id })
	h.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: no open entry %d", store.ErrNotFound, id)
	}
	if err := h.close(ctx, by, resolution, id); err != nil {
		return err
	}
	h.changed()
	return nil
}

// Unflag closes every open entry of the song s names.
func (h *Hub) Unflag(ctx context.Context, s Song, resolution, by string) error {
	t, _, err := h.track(s)
	if err != nil {
		return err
	}
	if err := h.resolveFits(ctx, t, by, cmp.Or(strings.TrimSpace(resolution), "withdrawn")); err != nil {
		return err
	}
	h.changed()
	return nil
}

func (h *Hub) resolveFits(ctx context.Context, t now.Track, by, resolution string) error {
	h.mu.Lock()
	var ids []int64
	for _, f := range h.lyr.open {
		if flagFits(f, t) {
			ids = append(ids, f.ID)
		}
	}
	h.mu.Unlock()
	if len(ids) == 0 {
		return nil
	}
	return h.close(ctx, by, resolution, ids...)
}

func (h *Hub) close(ctx context.Context, by, resolution string, ids ...int64) error {
	if len(resolution) > noteMax {
		return fmt.Errorf("%w: resolution is longer than %d bytes", ErrInvalid, noteMax)
	}
	if err := h.Store.ResolveFlags(ctx, by, resolution, time.Now(), ids...); err != nil {
		return err
	}
	h.mu.Lock()
	h.lyr.open = slices.DeleteFunc(h.lyr.open, func(f now.Flag) bool { return slices.Contains(ids, f.ID) })
	h.mu.Unlock()
	return nil
}

// listMissing puts a song that played a while with no lyrics on the list,
// once: a song that was on it before, fixed or not, is not added again.
func (h *Hub) listMissing(t now.Track, player string) {
	h.mu.Lock()
	_, st := h.lyricsOf(t)
	song := lyrics.Song(query(t))
	skip := st != "none" || !t.Sung() || h.lyr.listed[song]
	if !skip {
		h.lyr.listed[song] = true
	}
	h.mu.Unlock()
	if skip {
		return
	}
	if _, err := h.flag(h.ctx, t, player, now.Missing, "", nil, "lirik"); err != nil {
		h.Log.Warn("list missing lyrics", "err", err)
	}
}
