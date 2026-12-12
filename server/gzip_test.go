package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipMiddleware(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/test", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"msg": strings.Repeat("hello ", 50)})
	})
	mux.HandleFunc("GET /nowplaying/live", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {}\n\n"))
	})
	mux.HandleFunc("GET /nowplaying/art/abc", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("raw-jpeg"))
	})
	h := gzipMiddleware(mux)

	t.Run("compresses json", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/test", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		gr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatal(err)
		}
		defer gr.Close()
		b, err := io.ReadAll(gr)
		if err != nil || !strings.Contains(string(b), "hello") {
			t.Fatalf("decoded %q err=%v", string(b), err)
		}
	})

	t.Run("skips sse and art", func(t *testing.T) {
		for _, p := range []string{"/nowplaying/live", "/nowplaying/art/abc"} {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Errorf("%s: unexpected Content-Encoding %q", p, got)
			}
		}
	})
}
