package lyrics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zcag/lirik/now"
)

func TestParseLRC(t *testing.T) {
	got := ParseLRC("[ar:Someone]\n[offset:+250]\n[00:12.5]first <00:12.80>line\n[01:02.345][00:20.00]  chorus  \nno stamp\n[00:30.00]\n")
	want := []now.Line{{AtMs: 12250, Text: "first line"}, {AtMs: 19750, Text: "chorus"}, {AtMs: 29750, Text: ""}, {AtMs: 62095, Text: "chorus"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestAt(t *testing.T) {
	lines := []now.Line{{AtMs: 1000}, {AtMs: 2000}, {AtMs: 3000}}
	for ms, want := range map[int64]int{0: -1, 999: -1, 1000: 0, 1999: 0, 2000: 1, 9000: 2} {
		if got := At(lines, ms); got != want {
			t.Errorf("At(%d) = %d, want %d", ms, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"Song - Remastered 2011":       "Song",
		"Song (feat. Other Singer)":    "Song",
		"Song - Live at Somewhere":     "Song",
		"Song - 2004":                  "Song",
		"Hyphen-ated - Single Version": "Hyphen-ated",
		"Plain":                        "Plain",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
	if Key(Query{Title: "Song - Remastered", Artist: "A, B", DurationMs: 200400}) != Key(Query{Title: "song", Artist: "a", DurationMs: 199600}) {
		t.Error("keys of one recording differ")
	}
}

func TestFind(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.URL.Query().Get("track_name"))
		switch r.URL.Path {
		case "/api/get":
			http.NotFound(w, r)
		case "/api/search":
			json.NewEncoder(w).Encode([]record{
				{Name: "Song", Duration: 300, Synced: "[00:01.00]too long"},
				{Name: "Song", Duration: 201, Plain: "plain only"},
				{Name: "Song", Duration: 203, Synced: "[00:01.00]right one"},
			})
		}
	}))
	defer srv.Close()
	l, err := Client{Base: srv.URL}.Find(context.Background(), Query{Title: "Song - Remastered", Artist: "Band", DurationMs: 200000})
	if err != nil {
		t.Fatal(err)
	}
	if !l.Synced || l.Lines[0].Text != "right one" {
		t.Errorf("got %+v", l)
	}
	if len(asked) != 3 || asked[1] != "/api/get Song" || asked[2] != "/api/search Song" {
		t.Errorf("asked %v", asked)
	}
}

func TestFindByTheRecordingsLength(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode([]record{
			{Name: "Song", Duration: 175, Synced: "[00:01.00]the recording"},
			{Name: "Song", Duration: 240, Synced: "[00:01.00]a live take"},
		})
	}))
	defer srv.Close()
	video := Query{Title: "Song", Artist: "Band", DurationMs: 185000}
	if _, err := (Client{Base: srv.URL}).Find(context.Background(), video); err != ErrNotFound {
		t.Fatalf("the video's length alone: %v", err)
	}
	video.AudioMs = 175000
	l, err := Client{Base: srv.URL}.Find(context.Background(), video)
	if err != nil || l.Lines[0].Text != "the recording" {
		t.Fatalf("%+v %v", l, err)
	}
	if Key(video) == Key(Query{Title: "Song", Artist: "Band", DurationMs: 185000}) {
		t.Error("a lookup with the recording's length is kept apart from one without")
	}
}

func TestKeyNormalizesUnicode(t *testing.T) {
	nfd, nfc := "Şarkı", "Şarkı"
	if Key(Query{Title: nfd, Artist: "A", DurationMs: 1000}) != Key(Query{Title: nfc, Artist: "A", DurationMs: 1000}) {
		t.Fatal("NFD and NFC titles should share a key")
	}
}
