package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zcag/lirik/art"
	"github.com/zcag/lirik/hub"
	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source"
	"github.com/zcag/lirik/store"
)

const (
	ArtPath    = "/api/v1/player/art/"
	PublicPath = "/nowplaying"
)

func (s *Server) routes() {
	s.Hub.ArtPath = ArtPath

	s.owner("GET /api/v1/player", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.Hub.View(), nil })
	s.mux.HandleFunc("GET /api/v1/player/live", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.who(r); !ok {
			writeErr(w, http.StatusUnauthorized, "sign in with a token")
			return
		}
		s.live(w, r, func() any { return s.Hub.View() })
	})
	s.owner("POST /api/v1/player/refresh", func(w http.ResponseWriter, r *http.Request) (any, error) {
		go s.Hub.Refresh(context.WithoutCancel(r.Context()))
		return nil, nil
	})
	s.owner("POST /api/v1/player/control", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			Session string `json:"session"`
			now.Command
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.Control(r.Context(), req.Session, req.Command)
	})
	s.owner("GET /api/v1/player/search", func(w http.ResponseWriter, r *http.Request) (any, error) {
		tracks, err := s.Hub.Search(r.Context(), r.URL.Query().Get("q"), int(queryInt(r, "limit")))
		return map[string]any{"tracks": tracks}, err
	})
	s.owner("GET /api/v1/player/queue", func(w http.ResponseWriter, r *http.Request) (any, error) {
		tracks, err := s.Hub.Queue(r.Context())
		return map[string]any{"tracks": tracks}, err
	})
	s.owner("POST /api/v1/player/queue", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			URI string `json:"uri"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.Enqueue(r.Context(), req.URI)
	})
	s.owner("GET /api/v1/player/web-token", func(w http.ResponseWriter, r *http.Request) (any, error) {
		tok, exp, err := s.Hub.WebToken(r.Context())
		if err != nil {
			return nil, err
		}
		return map[string]any{"token": tok, "expires": exp}, nil
	})
	s.owner("POST /api/v1/player/transfer", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			DeviceID string `json:"deviceId"`
			Play     bool   `json:"play"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.Transfer(r.Context(), req.DeviceID, req.Play)
	})
	s.mux.HandleFunc("GET "+ArtPath+"{id}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.who(r); !ok {
			writeErr(w, http.StatusUnauthorized, "sign in with a token")
			return
		}
		s.art(w, r)
	})

	s.owner("GET /api/v1/lyrics", func(w http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		t := now.Track{Title: q.Get("title"), Album: q.Get("album"), DurationMs: queryInt(r, "durationMs"), AudioMs: queryInt(r, "audioMs")}
		if a := q.Get("artist"); a != "" {
			t.Artists = []string{a}
		}
		l, state, err := s.Hub.LyricsFor(r.Context(), t)
		if err != nil {
			return nil, err
		}
		if l != nil && q.Get("extras") == "make" && l.Extras == nil && s.Hub.ExtrasOn() {
			if l, err = s.Hub.MakeExtras(r.Context(), hub.Song{Title: t.Title, Artist: q.Get("artist"), Album: t.Album, DurationMs: t.DurationMs, AudioMs: t.AudioMs}); err != nil {
				return nil, err
			}
		}
		return map[string]any{"lyrics": l, "state": state}, nil
	})
	s.owner("POST /api/v1/lyrics/extras", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var song hub.Song
		if err := decode(r, &song); err != nil {
			return nil, err
		}
		l, err := s.Hub.MakeExtras(r.Context(), song)
		return map[string]any{"lyrics": l}, err
	})
	setExtras := func(w http.ResponseWriter, r *http.Request) (any, error) {
		var g hub.GivenExtras
		if err := decode(r, &g); err != nil {
			return nil, err
		}
		if r.Method == http.MethodDelete {
			g.Lines = nil
		} else if g.Lines == nil {
			return nil, fmt.Errorf("%w: lines are required, one per line of the lyrics", hub.ErrInvalid)
		}
		l, err := s.Hub.SetExtras(r.Context(), g, by(r))
		return map[string]any{"lyrics": l}, err
	}
	s.owner("GET /api/v1/lyrics/extras", func(w http.ResponseWriter, r *http.Request) (any, error) {
		songs, err := s.Hub.Store.ExtrasSongs(r.Context())
		return map[string]any{"songs": songs}, err
	})
	s.owner("GET /api/v1/lyrics/extras/{key}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		m, _, err := s.Hub.Store.Extras(r.Context(), r.PathValue("key"))
		if err == nil && m == nil {
			err = fmt.Errorf("%w: no extras %s", store.ErrNotFound, r.PathValue("key"))
		}
		return m, err
	})
	s.owner("DELETE /api/v1/lyrics/extras/{key}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.Hub.DropExtrasKey(r.Context(), r.PathValue("key"))
	})
	s.owner("PUT /api/v1/lyrics/extras", setExtras)
	s.owner("DELETE /api/v1/lyrics/extras", setExtras)
	set := func(w http.ResponseWriter, r *http.Request) (any, error) {
		var g hub.Given
		if err := decode(r, &g); err != nil {
			return nil, err
		}
		if r.Method == http.MethodDelete {
			g.Text = ""
		}
		l, err := s.Hub.SetLyrics(r.Context(), g, by(r))
		if err != nil || l == nil {
			return nil, err
		}
		return map[string]any{"lyrics": l}, nil
	}
	s.owner("GET /api/v1/lyrics/own", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"songs": s.Hub.Own()}, nil
	})
	s.owner("PUT /api/v1/lyrics", set)
	s.owner("DELETE /api/v1/lyrics", set)
	s.owner("POST /api/v1/lyrics/retry", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var song hub.Song
		if err := decode(r, &song); err != nil {
			return nil, err
		}
		l, err := s.Hub.RetryLyrics(r.Context(), song, by(r))
		if err != nil {
			return nil, err
		}
		st := "none"
		if l != nil {
			st = "found"
		}
		return map[string]any{"lyrics": l, "state": st}, nil
	})

	// Listening: the Spotify app on lirik's machine plays a song muted and
	// Whisper writes its lyrics down with their times, as a draft.
	s.owner("GET /api/v1/lyrics/listen", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"available": s.Hub.Listener != nil, "job": s.Hub.Listening()}, nil
	})
	s.owner("POST /api/v1/lyrics/listen", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req hub.ListenRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		j, err := s.Hub.Listen(r.Context(), req)
		if err != nil {
			return nil, err
		}
		return map[string]any{"job": j}, nil
	})
	s.owner("DELETE /api/v1/lyrics/listen", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.Hub.StopListening()
		return nil, nil
	})

	list := func(w http.ResponseWriter, r *http.Request) (any, error) {
		l, err := s.Hub.List(r.Context(), r.URL.Query().Get("all") == "true")
		return map[string]any{"flags": l}, err
	}
	add := func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req hub.FlagRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return s.Hub.Flag(r.Context(), req, by(r))
	}
	withdraw := func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct {
			hub.Song
			Resolution string `json:"resolution"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.Unflag(r.Context(), req.Song, req.Resolution, by(r))
	}
	resolve := func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var req struct {
			Resolution string `json:"resolution"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.Resolve(r.Context(), id, req.Resolution, by(r))
	}
	for _, p := range []string{"/api/v1/lyrics/list", "/api/v1/lyrics/flags"} {
		s.owner("GET "+p, list)
		s.owner("POST "+p, add)
		s.owner("DELETE "+p, withdraw)
		s.owner("POST "+p+"/{id}/resolve", resolve)
	}

	s.owner("GET /api/v1/history", func(w http.ResponseWriter, r *http.Request) (any, error) {
		since, until, err := span(r)
		if err != nil {
			return nil, err
		}
		p, err := s.Hub.Store.Plays(r.Context(), since, until)
		return map[string]any{"plays": p}, err
	})
	s.owner("GET /api/v1/history/top", func(w http.ResponseWriter, r *http.Request) (any, error) {
		since, until, err := span(r)
		if err != nil {
			return nil, err
		}
		n := int(queryInt(r, "limit"))
		if n <= 0 || n > 200 {
			n = 20
		}
		songs, err := s.Hub.Store.TopSongs(r.Context(), since, until, n)
		if err != nil {
			return nil, err
		}
		artists, err := s.Hub.Store.TopArtists(r.Context(), since, until, n)
		return map[string]any{"songs": songs, "artists": artists}, err
	})

	s.owner("GET /api/v1/kinds", func(w http.ResponseWriter, r *http.Request) (any, error) { return source.Kinds(), nil })
	s.owner("GET /api/v1/sources", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.Hub.Sources(r.Context()) })
	s.owner("POST /api/v1/sources", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct{ Kind, Label string }
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		id, err := s.Hub.AddSource(r.Context(), req.Kind, req.Label)
		return map[string]int64{"id": id}, err
	})
	s.owner("PATCH /api/v1/sources/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var req struct {
			Label   *string `json:"label"`
			Enabled *bool   `json:"enabled"`
		}
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return nil, s.Hub.UpdateSource(r.Context(), id, req.Label, req.Enabled)
	})
	s.owner("DELETE /api/v1/sources/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		return nil, s.Hub.RemoveSource(r.Context(), id)
	})
	s.owner("POST /api/v1/sources/{id}/setup", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		var input map[string]string
		if err := decode(r, &input); err != nil {
			return nil, err
		}
		return nil, s.Hub.Submit(r.Context(), id, input)
	})
	s.owner("GET /api/v1/sources/{id}/hook", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		secret, err := s.Hub.HookSecret(r.Context(), id)
		return map[string]string{"path": fmt.Sprintf("/api/v1/hooks/%d", id), "secret": secret}, err
	})
	s.mux.HandleFunc("GET /api/v1/sources/{id}/callback", s.callback)
	s.mux.HandleFunc("POST /api/v1/hooks/{id}", s.hook)
	s.mux.HandleFunc("OPTIONS /api/v1/hooks/{id}", s.hook)

	s.owner("GET /api/v1/share", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.Hub.Share(r.Context()) })
	s.owner("PUT /api/v1/share", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req hub.ShareRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return s.Hub.SetShare(r.Context(), req)
	})
	s.owner("DELETE /api/v1/share", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.Hub.StopShare(r.Context())
	})
	// The party screen's QR code: the public page's key (so guests skip its
	// passcode) and lirik's public address, when it was given one.
	s.owner("GET /api/v1/share/invite", func(w http.ResponseWriter, r *http.Request) (any, error) {
		k, err := s.Hub.ShareInvite(r.Context())
		if err != nil {
			return nil, err
		}
		return map[string]string{"key": k, "publicUrl": strings.TrimRight(s.Hub.PublicURL, "/")}, nil
	})

	s.owner("GET /api/v1/tokens", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.Hub.Store.Tokens(r.Context()) })
	s.owner("POST /api/v1/tokens", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct{ Name string }
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		if req.Name == "" {
			return nil, fmt.Errorf("%w: a token needs a name", hub.ErrInvalid)
		}
		tok, err := s.Hub.Store.NewToken(r.Context(), req.Name)
		return map[string]string{"token": tok}, err
	})
	s.owner("DELETE /api/v1/tokens/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		return nil, s.Hub.Store.RemoveToken(r.Context(), id)
	})
	s.open("POST /api/v1/login", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req struct{ Token string }
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		if _, ok := s.Hub.Store.CheckToken(r.Context(), req.Token); !ok {
			return nil, fmt.Errorf("%w: unknown token", hub.ErrForbidden)
		}
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: req.Token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
			Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: 400 * 24 * 3600})
		return nil, nil
	})
	s.open("POST /api/v1/logout", func(w http.ResponseWriter, r *http.Request) (any, error) {
		http.SetCookie(w, &http.Cookie{Name: cookie, Path: "/", MaxAge: -1})
		return nil, nil
	})
	s.open("GET /api/v1/me", func(w http.ResponseWriter, r *http.Request) (any, error) {
		_, ok := s.who(r)
		return map[string]bool{"owner": ok}, nil
	})

	s.mcpRoutes()
	s.publicRoutes()
	s.webRoutes()
}

func (s *Server) art(w http.ResponseWriter, r *http.Request) {
	b, mime, err := s.Hub.Art(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, statusOf(err), err.Error())
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	if v := r.URL.Query().Get("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "size is a number")
			return
		}
		if b, err = art.Scale(b, n); err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		mime = "image/jpeg"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// hook takes a player's report. Any origin may post (the secret is the
// credential), so a page or a browser extension posts straight here.
func (s *Server) hook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Lirik-Key")
	w.Header().Set("Access-Control-Allow-Methods", "POST")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	secret := bearer(r)
	if secret == "" {
		secret = r.Header.Get("X-Lirik-Key")
	}
	if secret == "" {
		secret = r.URL.Query().Get("key")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	out, err := s.Hub.Post(r.Context(), id, secret, body)
	if err != nil {
		writeErr(w, statusOf(err), err.Error())
		return
	}
	if out == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// callback is where a source's sign-in comes back to (Spotify's).
func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	input := map[string]string{}
	for k, v := range r.URL.Query() {
		input[k] = v[0]
	}
	if e := input["error"]; e != "" {
		http.Error(w, "Sign-in refused: "+e, http.StatusBadRequest)
		return
	}
	if err := s.Hub.Submit(r.Context(), id, input); err != nil {
		http.Error(w, "Sign-in failed: "+err.Error(), statusOf(err))
		return
	}
	http.Redirect(w, r, "/#/sources", http.StatusSeeOther)
}

func queryInt(r *http.Request, k string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(k), 10, 64)
	return n
}

// span is the [since, until) a history request asks for: RFC 3339 times
// or dates, the last week by default.
func span(r *http.Request) (time.Time, time.Time, error) {
	parse := func(k string, def time.Time) (time.Time, error) {
		v := r.URL.Query().Get(k)
		if v == "" {
			return def, nil
		}
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t, nil
		}
		t, err := time.ParseInLocation(time.DateOnly, v, time.Local)
		if err != nil {
			return t, fmt.Errorf("%w: %s is a date or an RFC 3339 time", hub.ErrInvalid, k)
		}
		return t, nil
	}
	until, err := parse("until", time.Now().Add(time.Minute))
	if err != nil {
		return until, until, err
	}
	since, err := parse("since", until.AddDate(0, 0, -7))
	return since, until, err
}
