// Package server is lirik's HTTP side: the Now API for clients, the
// owner's API to set lirik up, the public page, the hooks players post to,
// and the web app. Mount Handler anywhere; it needs nothing else.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/zcag/lirik/hub"
	"github.com/zcag/lirik/store"
)

const (
	cookie  = "lirik"
	ssePing = 25 * time.Second
	maxBody = 1 << 20
)

type Server struct {
	Hub *hub.Hub
	Log *slog.Logger
	// Trusted are networks whose requests count as the owner's without a
	// token (a home network, a tailnet). Empty trusts none.
	Trusted []netip.Prefix
	// Web is the built web app; nil serves a bare page.
	Web fs.FS
	// Proxies are the addresses of reverse proxies whose X-Forwarded-For
	// is believed.
	Proxies []netip.Prefix

	mux *http.ServeMux
}

func (s *Server) Handler() http.Handler {
	if s.Log == nil {
		s.Log = slog.Default()
	}
	s.mux = http.NewServeMux()
	s.routes()
	return gzipMiddleware(s.mux)
}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

// owner serves f to the owner only: a token, the session cookie, or a
// trusted network.
func (s *Server) owner(pattern string, f handler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		who, ok := s.who(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "sign in with a token")
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), whoKey{}, who))
		s.serve(w, r, f)
	})
}

// open serves f to anyone.
func (s *Server) open(pattern string, f handler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { s.serve(w, r, f) })
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, f handler) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	out, err := f(w, r)
	if err != nil {
		code := statusOf(err)
		if code >= 500 {
			s.Log.Warn("request failed", "path", r.URL.Path, "err", err)
		}
		writeErr(w, code, err.Error())
		return
	}
	if out == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type whoKey struct{}

// by is who made the request, for the lyrics list: a token's name, or
// "owner".
func by(r *http.Request) string {
	if v, ok := r.Context().Value(whoKey{}).(string); ok && v != "" {
		return v
	}
	return "owner"
}

func (s *Server) who(r *http.Request) (string, bool) {
	if tok := bearer(r); tok != "" {
		return s.Hub.Store.CheckToken(r.Context(), tok)
	}
	if c, err := r.Cookie(cookie); err == nil {
		if name, ok := s.Hub.Store.CheckToken(r.Context(), c.Value); ok {
			return name, true
		}
	}
	if ip, ok := s.client(r); ok {
		for _, p := range s.Trusted {
			if p.Contains(ip) {
				return "owner", true
			}
		}
	}
	return "", false
}

// client is the address the request came from: the peer, or the one a
// trusted proxy forwarded.
func (s *Server) client(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return ip, false
	}
	ip = ip.Unmap()
	for _, p := range s.Proxies {
		if p.Contains(ip) {
			fwd := strings.TrimSpace(lastOf(r.Header.Get("X-Forwarded-For")))
			if f, err := netip.ParseAddr(fwd); err == nil {
				return f.Unmap(), true
			}
		}
	}
	return ip, true
}

func lastOf(list string) string {
	if i := strings.LastIndex(list, ","); i >= 0 {
		return list[i+1:]
	}
	return list
}

func bearer(r *http.Request) string {
	v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(v)
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: %v", hub.ErrInvalid, err)
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: id is a number", hub.ErrInvalid)
	}
	return id, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func statusOf(err error) int {
	switch {
	case errors.Is(err, hub.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, hub.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, hub.ErrLocked):
		return http.StatusUnauthorized
	case errors.Is(err, hub.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, hub.ErrRateLimited):
		return http.StatusTooManyRequests
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, context.Canceled):
		return 499
	}
	var mb *http.MaxBytesError
	if errors.As(err, &mb) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusInternalServerError
}

// sse streams JSON as server-sent events.
type sse struct {
	w http.ResponseWriter
	f http.Flusher
}

func newSSE(w http.ResponseWriter) (sse, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return sse{}, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	return sse{w, f}, true
}

func (s sse) data(v any) bool {
	b, _ := json.Marshal(v)
	if _, err := fmt.Fprintf(s.w, "data: %s\n\n", b); err != nil {
		return false
	}
	s.f.Flush()
	return true
}

func (s sse) comment(c string) bool {
	if _, err := fmt.Fprintf(s.w, ": %s\n\n", c); err != nil {
		return false
	}
	s.f.Flush()
	return true
}

// live streams view() now and whole each time the hub says what plays
// changed.
func (s *Server) live(w http.ResponseWriter, r *http.Request, view func() any) {
	ch, unsub := s.Hub.Subscribe()
	defer unsub()
	out, ok := newSSE(w)
	if !ok || !out.data(view()) {
		return
	}
	ping := time.NewTicker(ssePing)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			if !out.comment("ping") {
				return
			}
		case <-ch:
			if !out.data(view()) {
				return
			}
		}
	}
}
