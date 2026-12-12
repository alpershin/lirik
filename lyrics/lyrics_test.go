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

func TestTranslitAndMatch(t *testing.T) {
	for in, want := range map[string]string{
		"Garik Pogorelov": "гарик погорелов",
		"Maks Korzh":      "макс корж",
		"Max Korzh":       "макс корж",
		"Skriptonit":      "скриптонит",
		"Gruppa krovi":    "группа крови",
		"Dubay":           "дубай",
	} {
		if got := latToCyr(in); got != want {
			t.Errorf("latToCyr(%q) = %q, want %q", in, got, want)
		}
	}
	if !matchesCandidate("Дубай", "Garik Pogorelov", "Дубай", "Гарик Погорелов") {
		t.Error("expected Latin artist to match Cyrillic artist")
	}
	if !matchesCandidate("Всё пройдёт", "Алёна", "Все пройдет", "Алена") {
		t.Error("expected ё/е variants to match")
	}
	if !matchesCandidate("Положение", "Скриптонит", "скриптонит положение", "скриптонит положение") {
		t.Error("expected merged trackName candidate to match")
	}
	if matchesCandidate("Дубай", "Гарик Погорелов", "Группа крови", "Кино") {
		t.Error("unrelated track should not match")
	}
}

func TestFindTransliteratedRussian(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("artist_name") == "гарик погорелов" && q.Get("track_name") == "Дубай" {
			json.NewEncoder(w).Encode([]record{
				{ID: 31537957, Name: "Дубай", Artist: "Гарик Погорелов", Duration: 184, Synced: "[00:10.00]Дубай"},
			})
			return
		}
		json.NewEncoder(w).Encode([]record{})
	}))
	defer srv.Close()

	l, err := (Client{Base: srv.URL}).Find(context.Background(), Query{
		Title:      "Дубай",
		Artist:     "Garik Pogorelov",
		DurationMs: 184000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !l.Synced || l.Lines[0].Text != "Дубай" || l.Source != Source {
		t.Fatalf("got %+v", l)
	}
}

func TestFindBroadQueryFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("q") != "" {
			json.NewEncoder(w).Encode([]record{
				{ID: 1, Name: "Другая песня", Artist: "Кто-то", Duration: 283, Synced: "[00:01.00]wrong"},
				{ID: 2, Name: "скриптонит положение", Artist: "скриптонит положение", Duration: 283, Synced: "[00:05.00]положение"},
			})
			return
		}
		json.NewEncoder(w).Encode([]record{})
	}))
	defer srv.Close()

	l, err := (Client{Base: srv.URL}).Find(context.Background(), Query{
		Title:      "Положение",
		Artist:     "Скриптонит",
		DurationMs: 283000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !l.Synced || l.Lines[0].Text != "положение" {
		t.Fatalf("got %+v", l)
	}
}

func TestFindNetEaseFallbackWinsOverLRCLIBPlain(t *testing.T) {
	lrclib := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("track_name") == "Искала" {
			json.NewEncoder(w).Encode([]record{
				{ID: 10, Name: "Искала", Artist: "Земфира", Duration: 213, Plain: "plain line"},
			})
			return
		}
		json.NewEncoder(w).Encode([]record{})
	}))
	defer lrclib.Close()

	netease := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/get":
			json.NewEncoder(w).Encode(map[string]any{
				"result": map[string]any{
					"songs": []map[string]any{
						{"id": 999, "name": "Другая", "duration": 213000, "artists": []map[string]string{{"name": "Другой"}}},
						{"id": 3870814, "name": "Искала", "duration": 213000, "artists": []map[string]string{{"name": "Земфира"}}},
					},
				},
			})
		case "/api/song/lyric":
			if r.URL.Query().Get("id") != "3870814" {
				t.Errorf("unexpected lyric id %q", r.URL.Query().Get("id"))
			}
			json.NewEncoder(w).Encode(map[string]any{
				"lrc": map[string]any{
					"lyric": "[00:12.00]Я искала тебя\n[00:16.50]Годами долгими",
				},
			})
		}
	}))
	defer netease.Close()

	l, err := (Client{Base: lrclib.URL, NetEaseBase: netease.URL}).Find(context.Background(), Query{
		Title:      "Искала",
		Artist:     "Земфира",
		DurationMs: 213000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != NetEaseSource || !l.Synced || len(l.Lines) != 2 || l.Lines[0].Text != "Я искала тебя" {
		t.Fatalf("got %+v", l)
	}
}

func TestFindKeepsLRCLIBPlainWhenNetEaseFails(t *testing.T) {
	lrclib := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/get" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("track_name") == "Песня" {
			json.NewEncoder(w).Encode([]record{
				{ID: 11, Name: "Песня", Artist: "Группа", Duration: 180, Plain: "только текст"},
			})
			return
		}
		json.NewEncoder(w).Encode([]record{})
	}))
	defer lrclib.Close()

	netease := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer netease.Close()

	l, err := (Client{Base: lrclib.URL, NetEaseBase: netease.URL}).Find(context.Background(), Query{
		Title:      "Песня",
		Artist:     "Группа",
		DurationMs: 180000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != Source || l.Synced || l.Lines[0].Text != "только текст" {
		t.Fatalf("got %+v", l)
	}
}

func TestFindFallsBackToNetEaseWhenLRCLIBErrors(t *testing.T) {
	lrclib := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream timeout", http.StatusGatewayTimeout)
	}))
	defer lrclib.Close()

	netease := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search/get":
			json.NewEncoder(w).Encode(map[string]any{
				"result": map[string]any{
					"songs": []map[string]any{
						{"id": 85324642, "name": "Минус на минус", "duration": 183000, "artists": []map[string]string{{"name": "Драгни"}}},
					},
				},
			})
		case "/api/song/lyric":
			json.NewEncoder(w).Encode(map[string]any{
				"lrc": map[string]any{
					"lyric": "[00:08.00]Ты любишь чёрное, я белое",
				},
			})
		}
	}))
	defer netease.Close()

	l, err := (Client{Base: lrclib.URL, NetEaseBase: netease.URL}).Find(context.Background(), Query{
		Title:      "Минус на минус",
		Artist:     "Драгни",
		DurationMs: 183000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != NetEaseSource || !l.Synced || l.Lines[0].Text != "Ты любишь чёрное, я белое" {
		t.Fatalf("got %+v", l)
	}
}
