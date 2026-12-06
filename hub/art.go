package hub

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/zcag/lirik/art"
	"github.com/zcag/lirik/store"
)

const (
	artKept    = 32
	artTimeout = 20 * time.Second
	artLimit   = 8 << 20
)

type artState struct {
	pic   map[string][]byte
	color map[string]string
	busy  map[string]bool
	order []string
}

func (a *artState) init() {
	a.pic, a.color, a.busy = map[string][]byte{}, map[string]string{}, map[string]bool{}
}

func artID(u string) string {
	s := sha256.Sum256([]byte(u))
	return hex.EncodeToString(s[:12])
}

// want fetches the cover at u in the background unless it is held or on
// its way; the caller holds h.mu.
func (a *artState) want(h *Hub, u string) {
	if u == "" {
		return
	}
	id := artID(u)
	if a.pic[id] != nil || a.busy[id] {
		return
	}
	a.busy[id] = true
	go func() {
		ctx, cancel := context.WithTimeout(h.ctx, artTimeout)
		defer cancel()
		_, _, err := h.fetchArt(ctx, id, u)
		h.mu.Lock()
		delete(a.busy, id)
		h.mu.Unlock()
		if err != nil {
			h.Log.Debug("art", "err", err)
		}
	}()
}

// Art is the cover id names, of a track a session plays, fetched by lirik
// so clients read it from their own origin.
func (h *Hub) Art(ctx context.Context, id string) ([]byte, string, error) {
	h.mu.Lock()
	b, ok := h.art.pic[id]
	var u string
	for _, sessions := range h.held {
		for _, s := range sessions {
			if s.Track.Art != "" && artID(s.Track.Art) == id {
				u = s.Track.Art
			}
		}
	}
	h.mu.Unlock()
	if ok {
		return b, http.DetectContentType(b), nil
	}
	if u == "" {
		return nil, "", store.ErrNotFound
	}
	return h.fetchArt(ctx, id, u)
}

func (h *Hub) fetchArt(ctx context.Context, id, u string) ([]byte, string, error) {
	b, err := readArt(ctx, h.HTTP, u)
	if err != nil {
		return nil, "", err
	}
	mime := http.DetectContentType(b)
	if !strings.HasPrefix(mime, "image/") {
		return nil, "", fmt.Errorf("art: %s is not a picture", mime)
	}
	color, _ := art.Dominant(b)
	h.mu.Lock()
	a := &h.art
	if _, ok := a.pic[id]; !ok {
		a.pic[id] = b
		a.order = append(a.order, id)
		for len(a.order) > artKept {
			delete(a.pic, a.order[0])
			delete(a.color, a.order[0])
			a.order = a.order[1:]
		}
	}
	fresh := color != "" && a.color[id] == "" && a.pic[id] != nil
	if fresh {
		a.color[id] = color
	}
	h.mu.Unlock()
	if fresh {
		h.changed()
	}
	return b, mime, nil
}

// readArt fetches a cover from a public address, or reads it out of a
// data: address, which is how a source that only has the bytes names it.
func readArt(ctx context.Context, client *http.Client, u string) ([]byte, error) {
	if rest, ok := strings.CutPrefix(u, "data:"); ok {
		_, data, ok := strings.Cut(rest, ";base64,")
		if !ok || len(data) > artLimit*4/3+4 {
			return nil, errors.New("art: not a base64 data address of a picture")
		}
		return base64.StdEncoding.DecodeString(data)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("art: %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, artLimit))
}
