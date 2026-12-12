package hub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/store"
)

const (
	searchCacheTTL = 60 * time.Second
	searchCacheMax = 64
	queueCacheTTL  = 6 * time.Second
	queueWindow    = 5 * time.Minute
	queueMax       = 6
	// searchMax is the most results a search asks for: Spotify refuses a
	// limit over 10 (400) for apps in development mode.
	searchMax = 10
)

type searchEntry struct {
	tracks []now.SearchTrack
	at     time.Time
}

type queueState struct {
	mu      sync.Mutex
	cache   map[string]searchEntry
	order   []string
	qTracks []now.SearchTrack
	qAt     time.Time
	enqRate map[string][]time.Time
}

func (q *queueState) getQueue() ([]now.SearchTrack, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.qAt.IsZero() || time.Since(q.qAt) > queueCacheTTL {
		return nil, false
	}
	out := make([]now.SearchTrack, len(q.qTracks))
	copy(out, q.qTracks)
	return out, true
}

func (q *queueState) putQueue(tracks []now.SearchTrack) {
	q.mu.Lock()
	defer q.mu.Unlock()
	cp := make([]now.SearchTrack, len(tracks))
	copy(cp, tracks)
	q.qTracks = cp
	q.qAt = time.Now()
}

func (q *queueState) dropQueue() {
	q.mu.Lock()
	q.qAt = time.Time{}
	q.mu.Unlock()
}

func (q *queueState) getCache(key string) ([]now.SearchTrack, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e, ok := q.cache[key]
	if !ok || time.Since(e.at) > searchCacheTTL {
		return nil, false
	}
	out := make([]now.SearchTrack, len(e.tracks))
	copy(out, e.tracks)
	return out, true
}

func (q *queueState) putCache(key string, tracks []now.SearchTrack) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.cache == nil {
		q.cache = map[string]searchEntry{}
	}
	if _, exists := q.cache[key]; !exists {
		q.order = append(q.order, key)
		for len(q.order) > searchCacheMax {
			delete(q.cache, q.order[0])
			q.order = q.order[1:]
		}
	}
	cp := make([]now.SearchTrack, len(tracks))
	copy(cp, tracks)
	q.cache[key] = searchEntry{tracks: cp, at: time.Now()}
}

func (q *queueState) allowEnqueue(ip string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.enqRate == nil {
		q.enqRate = map[string][]time.Time{}
	}
	t := time.Now()
	if len(q.enqRate) > 64 {
		for k, times := range q.enqRate {
			if len(times) == 0 || t.Sub(times[len(times)-1]) >= queueWindow {
				delete(q.enqRate, k)
			}
		}
	}
	var kept []time.Time
	for _, at := range q.enqRate[ip] {
		if t.Sub(at) < queueWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= queueMax {
		q.enqRate[ip] = kept
		return false
	}
	q.enqRate[ip] = append(kept, t)
	return true
}

func (h *Hub) queuer() now.Queuer {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.running {
		if q, ok := r.impl.(now.Queuer); ok {
			return q
		}
	}
	return nil
}

func (h *Hub) webPlayer() now.WebPlayer {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.running {
		if wp, ok := r.impl.(now.WebPlayer); ok {
			return wp
		}
	}
	return nil
}

func (h *Hub) annotateLyrics(tracks []now.SearchTrack) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range tracks {
		t := now.Track{Title: tracks[i].Title, Artists: tracks[i].Artists, Album: tracks[i].Album, DurationMs: tracks[i].DurationMs}
		if l := h.lyr.ownFor(t); l != nil {
			tracks[i].HasLyrics = true
			tracks[i].Synced = l.Synced
			continue
		}
		if l := h.lyr.found[lyricsKey(t)]; l != nil {
			tracks[i].HasLyrics = true
			tracks[i].Synced = l.Synced
		}
	}
}

// Search queries the active queue-capable source (Spotify) with a short cache
// and annotates results with known local/cached lyrics availability; their
// covers are served by lirik, at ArtPath.
func (h *Hub) Search(ctx context.Context, query string, limit int) ([]now.SearchTrack, error) {
	tracks, err := h.search(ctx, query, limit)
	return h.listArt(tracks, h.ArtPath), err
}

func (h *Hub) search(ctx context.Context, query string, limit int) ([]now.SearchTrack, error) {
	q := h.queuer()
	if q == nil {
		return nil, fmt.Errorf("%w: no source supports search", store.ErrNotFound)
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return []now.SearchTrack{}, nil
	}
	if limit <= 0 || limit > searchMax {
		limit = searchMax
	}
	cacheKey := fmt.Sprintf("%d:%s", limit, strings.ToLower(trimmed))
	if cached, ok := h.qstate.getCache(cacheKey); ok {
		h.annotateLyrics(cached)
		return cached, nil
	}
	tracks, err := q.Search(ctx, trimmed, limit)
	if err != nil {
		return nil, err
	}
	h.qstate.putCache(cacheKey, tracks)
	h.annotateLyrics(tracks)
	return tracks, nil
}

// Queue returns upcoming tracks in the active queue-capable source, their
// covers served by lirik at ArtPath.
func (h *Hub) Queue(ctx context.Context) ([]now.SearchTrack, error) {
	tracks, err := h.queue(ctx)
	return h.listArt(tracks, h.ArtPath), err
}

func (h *Hub) queue(ctx context.Context) ([]now.SearchTrack, error) {
	q := h.queuer()
	if q == nil {
		return []now.SearchTrack{}, nil
	}
	if cached, ok := h.qstate.getQueue(); ok {
		h.annotateLyrics(cached)
		return cached, nil
	}
	tracks, err := q.Queue(ctx)
	if err != nil {
		return nil, err
	}
	h.qstate.putQueue(tracks)
	h.annotateLyrics(tracks)
	return tracks, nil
}

// Enqueue adds uri to the playback queue of the active queue-capable source.
func (h *Hub) Enqueue(ctx context.Context, uri string) error {
	q := h.queuer()
	if q == nil {
		return fmt.Errorf("%w: no source supports queue", store.ErrNotFound)
	}
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return fmt.Errorf("%w: uri is required", ErrInvalid)
	}
	if err := q.Enqueue(ctx, uri); err != nil {
		return err
	}
	h.qstate.dropQueue()
	return nil
}

// SharedSearch lets anyone who can view the public page search tracks.
// Their covers are served at artPath, the public page's.
func (h *Hub) SharedSearch(ctx context.Context, key, control, query string, limit int, artPath string) ([]now.SearchTrack, error) {
	if _, err := h.ShareOpen(ctx, key, control); err != nil {
		return nil, err
	}
	tracks, err := h.search(ctx, query, limit)
	return h.listArt(tracks, artPath), err
}

// SharedQueue lets anyone who can view the public page see the upcoming queue.
func (h *Hub) SharedQueue(ctx context.Context, key, control, artPath string) ([]now.SearchTrack, error) {
	if _, err := h.ShareOpen(ctx, key, control); err != nil {
		return nil, err
	}
	tracks, err := h.queue(ctx)
	return h.listArt(tracks, artPath), err
}

// SharedEnqueue lets a public page visitor add a track to the queue, rate-limited by IP.
func (h *Hub) SharedEnqueue(ctx context.Context, key, control, uri, ip string) error {
	if _, err := h.ShareOpen(ctx, key, control); err != nil {
		return err
	}
	if !h.qstate.allowEnqueue(ip) {
		return ErrRateLimited
	}
	return h.Enqueue(ctx, uri)
}

// WebToken returns a short-lived access token for the owner's browser playback SDK.
func (h *Hub) WebToken(ctx context.Context) (string, time.Time, error) {
	wp := h.webPlayer()
	if wp == nil {
		return "", time.Time{}, fmt.Errorf("%w: no source supports browser playback", store.ErrNotFound)
	}
	return wp.WebToken(ctx)
}

// screen is the public page holding the screen's key, or ErrForbidden.
func (h *Hub) screen(ctx context.Context, control string) error {
	acc, err := h.ShareOpen(ctx, "", control)
	if err != nil && !errors.Is(err, ErrLocked) {
		return err
	}
	if !acc.Screen {
		return fmt.Errorf("%w: this needs the screen's PIN", ErrForbidden)
	}
	return nil
}

// SharedWebToken is WebToken for the party's screen: a public page holding
// the screen's key, never a guest's.
func (h *Hub) SharedWebToken(ctx context.Context, control string) (string, time.Time, error) {
	if err := h.screen(ctx, control); err != nil {
		return "", time.Time{}, err
	}
	return h.WebToken(ctx)
}

// SharedTransfer is Transfer for the party's screen.
func (h *Hub) SharedTransfer(ctx context.Context, control, deviceID string, play bool) error {
	if err := h.screen(ctx, control); err != nil {
		return err
	}
	return h.Transfer(ctx, deviceID, play)
}

// Transfer moves playback to a browser Web Playback SDK device ID.
func (h *Hub) Transfer(ctx context.Context, deviceID string, play bool) error {
	wp := h.webPlayer()
	if wp == nil {
		return fmt.Errorf("%w: no source supports browser playback", store.ErrNotFound)
	}
	return wp.Transfer(ctx, deviceID, play)
}
