package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/zcag/lirik/hub"
	"github.com/zcag/lirik/now"
)

var crawler = regexp.MustCompile(`(?i)bot|crawl|spider|preview|facebookexternalhit|slack|discord|whatsapp|telegram`)

// page is what the public page shows: the player when it is "open", a
// passcode prompt when "locked", and only that it is "off" while the owner
// has it off. Controls is "on" while the page holds the controls, "ask"
// while it has controls behind a passcode it does not.
type page struct {
	State    string    `json:"state"`
	View     *hub.View `json:"view,omitempty"`
	Controls string    `json:"controls,omitempty"`
}

func (s *Server) page(ctx context.Context, key, control string) page {
	acc, err := s.Hub.ShareOpen(ctx, key, control)
	p := page{State: "off"}
	switch {
	case err == nil:
		v := s.Hub.SharedView(PublicPath+"/art/", acc)
		p.State, p.View = "open", &v
	case errors.Is(err, hub.ErrLocked):
		p.State = "locked"
	}
	if acc.Controls {
		p.Controls = "on"
	} else if acc.ControlPIN {
		p.Controls = "ask"
	}
	return p
}

func (s *Server) publicRoutes() {
	s.open("GET "+PublicPath+"/state", func(w http.ResponseWriter, r *http.Request) (any, error) {
		p := s.page(r.Context(), r.URL.Query().Get("k"), r.URL.Query().Get("c"))
		if p.State != "off" && !crawler.MatchString(r.UserAgent()) {
			go s.Hub.Refresh(context.WithoutCancel(r.Context()))
		}
		return p, nil
	})
	s.open("POST "+PublicPath+"/unlock", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Passcode string `json:"passcode"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		ip, _ := s.client(r)
		return s.Hub.Unlock(r.Context(), req.Passcode, ip.String())
	})
	s.open("POST "+PublicPath+"/control", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Control string `json:"control"`
			now.Command
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.SharedControl(r.Context(), req.Control, req.Command)
	})
	s.open("POST "+PublicPath+"/flag", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Control string `json:"control"`
			Clear   bool   `json:"clear"`
			hub.FlagRequest
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.SharedFlag(r.Context(), req.Control, req.FlagRequest, req.Clear)
	})
	s.open("POST "+PublicPath+"/extras", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Key     string `json:"k"`
			Control string `json:"c"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.SharedExtras(r.Context(), req.Key, req.Control)
	})
	s.open("GET "+PublicPath+"/search", func(w http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		tracks, err := s.Hub.SharedSearch(r.Context(), q.Get("k"), q.Get("c"), q.Get("q"), int(queryInt(r, "limit")), PublicPath+"/art/")
		return map[string]any{"tracks": tracks}, err
	})
	s.open("GET "+PublicPath+"/queue", func(w http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		tracks, err := s.Hub.SharedQueue(r.Context(), q.Get("k"), q.Get("c"), PublicPath+"/art/")
		return map[string]any{"tracks": tracks}, err
	})
	s.open("POST "+PublicPath+"/queue", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Key     string `json:"k"`
			Control string `json:"c"`
			URI     string `json:"uri"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		ip, _ := s.client(r)
		return nil, s.Hub.SharedEnqueue(r.Context(), req.Key, req.Control, req.URI, ip.String())
	})
	// The party's screen plays Spotify itself: its token and moving the
	// playback to it, for a page holding the screen's key only.
	s.open("POST "+PublicPath+"/web-token", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Control string `json:"c"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		tok, exp, err := s.Hub.SharedWebToken(r.Context(), req.Control)
		if err != nil {
			return nil, err
		}
		w.Header().Set("Cache-Control", "no-store")
		return map[string]any{"token": tok, "expires": exp}, nil
	})
	s.open("POST "+PublicPath+"/transfer", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Control  string `json:"c"`
			DeviceID string `json:"deviceId"`
			Play     bool   `json:"play"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.SharedTransfer(r.Context(), req.Control, req.DeviceID, req.Play)
	})
	s.mux.HandleFunc("GET "+PublicPath+"/live", s.publicLive)
	s.mux.HandleFunc("GET "+PublicPath+"/art/{id}", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.Hub.ShareOpen(r.Context(), r.URL.Query().Get("k"), r.URL.Query().Get("c")); err != nil {
			http.NotFound(w, r)
			return
		}
		s.art(w, r)
	})
}

// publicLive streams the public page: now, then each time what plays or
// the page changes, off included, so a screen left on it comes alive when
// the owner turns it on. It ends once the page asks this key for the
// passcode. Its pings are events the page sees, so it can tell a stream
// that died without a word.
func (s *Server) publicLive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key, control := r.URL.Query().Get("k"), r.URL.Query().Get("c")
	ch, unsub := s.Hub.Subscribe()
	defer unsub()
	out, ok := newSSE(w)
	if !ok {
		return
	}
	send := func() bool {
		p := s.page(ctx, key, control)
		return out.data(p) && p.State != "locked"
	}
	if !send() {
		return
	}
	ping := time.NewTicker(ssePing)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if _, err := w.Write([]byte("event: ping\ndata: {}\n\n")); err != nil {
				return
			}
			out.f.Flush()
		case <-ch:
			if !send() {
				return
			}
		}
	}
}

func (s *Server) webRoutes() {
	s.mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeErr(w, http.StatusNotFound, "no such endpoint")
			return
		}
		if s.Web == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte("<!doctype html><title>lirik</title><p>lirik is running. The web app is not built into this binary.</p>"))
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == strings.TrimPrefix(PublicPath, "/") {
			name = "nowplaying.html"
		}
		if f, err := s.Web.Open(name); name != "" && err == nil {
			st, _ := f.Stat()
			f.Close()
			if !st.IsDir() {
				switch {
				case strings.HasPrefix(name, "assets/"):
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				case strings.HasSuffix(name, ".webmanifest"):
					w.Header().Set("Content-Type", "application/manifest+json")
					w.Header().Set("Cache-Control", "no-cache")
				case name == "sw.js" || strings.HasSuffix(name, ".html"):
					// The service worker and the pages must be checked each
					// time, or an old app outlives the binary that served it.
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, s.Web, name)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, s.Web, "index.html")
	})
}
