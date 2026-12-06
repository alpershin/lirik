package lyrics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFindNamesItsRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode([]record{{ID: 42, Name: "Song", Artist: "Band", Duration: 175, Synced: "[00:01.00]the recording"}})
	}))
	defer srv.Close()
	l, err := Client{Base: srv.URL}.Find(context.Background(), Query{Title: "Song", Artist: "Band", DurationMs: 185000, AudioMs: 175000})
	if err != nil {
		t.Fatal(err)
	}
	if l.Origin != "lookup" || l.URL != srv.URL+"/api/get/42" || l.Record != "#42 · Band, Song, 2:55" || l.Match != "search, closest to the recording's length 2:55" {
		t.Errorf("got %q %q %q %q", l.Origin, l.URL, l.Record, l.Match)
	}
}
