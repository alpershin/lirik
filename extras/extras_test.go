package extras

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zcag/lirik/now"
)

func model(t *testing.T, answers ...string) (*Maker, *int) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("asked %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		a := answers[min(calls, len(answers)-1)]
		calls++
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": a}}}})
	}))
	t.Cleanup(srv.Close)
	return &Maker{URL: srv.URL + "/v1", Model: "m", Key: "k", Lang: "en"}, &calls
}

func reply(n int) string {
	var lines []string
	for i := range n {
		lines = append(lines, fmt.Sprintf(`{"i": %d, "lang": "fr", "translation": "line %d", "ipa": "ipa %d", "respell": null, "note": null, "section": "verse"}`, i, i, i))
	}
	return "Here it is:\n```json\n" + `{"song": {"language": "fr", "languages": ["fr"], "title": null, "about": "A river.", "background": null,
		"themes": ["home"], "mood": "wistful", "explicit": false, "original": {"title": ""}}, "lines": [` + strings.Join(lines, ",") + "]}\n```"
}

func TestMake(t *testing.T) {
	m, calls := model(t, reply(2))
	made, err := m.Make(context.Background(), "La Maritza", "Sylvie Vartan", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if *calls != 1 || made.Lines["b"].Translation != "line 1" || made.Lines["a"].Respell != "" || made.Song.About != "A river." ||
		made.Song.Original != nil || made.Song.By != "m" || made.Song.Lang != "en" {
		t.Fatalf("%d calls, %+v", *calls, made)
	}
}

func TestMakeAsksAgainWhenMisaligned(t *testing.T) {
	m, calls := model(t, reply(1), reply(2))
	if _, err := m.Make(context.Background(), "t", "a", []string{"a", "b"}); err != nil || *calls != 2 {
		t.Fatalf("%v after %d calls", err, *calls)
	}
	m, _ = model(t, reply(3))
	if _, err := m.Make(context.Background(), "t", "a", []string{"a", "b"}); err == nil {
		t.Fatal("a misaligned answer was taken")
	}
}

func TestKeyAndApply(t *testing.T) {
	lines := []now.Line{{AtMs: 0, Text: "a"}, {AtMs: 1000, Text: " b "}, {AtMs: 2000, Text: ""}, {AtMs: 3000, Text: "a"}}
	retimed := []now.Line{{AtMs: 500, Text: "a"}, {AtMs: 1500, Text: "b"}, {AtMs: 2500, Text: ""}, {AtMs: 3500, Text: "a"}}
	if Key(lines, "en") != Key(retimed, "en") || Key(lines, "en") == Key(lines, "tr") || Key(lines, "en") == Key(lines[:3], "en") {
		t.Fatal("keys")
	}
	if d := Distinct(lines); strings.Join(d, "|") != "a|b" {
		t.Fatalf("distinct %q", d)
	}
	l := &now.Lyrics{Lines: lines}
	m := &Made{Lines: map[string]now.LineExtras{"a": {Translation: "A"}, "b": {Translation: "B"}}}
	got := Apply(l, m, now.Extras{State: "ready"})
	if got.Lines[3].Translation != "A" || got.Lines[1].Translation != "B" || got.Lines[2].Translation != "" || l.Lines[0].Translation != "" || got.Extras.State != "ready" {
		t.Fatalf("%+v", got.Lines)
	}
}

func TestAnEmptyAnswerIsAskedAgain(t *testing.T) {
	empty := `{"song": {"language": "fr", "about": "Known by its title."}, "lines": [{"i": 0, "lang": "fr", "section": "verse"}, {"i": 1, "lang": "fr", "section": "verse"}]}`
	m, calls := model(t, empty, reply(2))
	made, err := m.Make(context.Background(), "t", "a", []string{"a", "b"})
	if err != nil || *calls != 2 || made.Lines["a"].Translation == "" || made.Song.About != "Known by its title." {
		t.Fatalf("%v after %d calls: %+v", err, *calls, made)
	}
	m, _ = model(t, empty)
	if _, err := m.Make(context.Background(), "t", "a", []string{"a", "b"}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("an empty answer was taken: %v", err)
	}
}

func TestLinesInTheReadersLanguageGetOnlyNotes(t *testing.T) {
	m, _ := model(t, `{"song": {"language": "en"}, "lines": [{"i": 0, "lang": "en", "translation": "same", "ipa": "seɪm", "respell": "SAYM", "note": "a pun", "section": "hook"}]}`)
	made, err := m.Make(context.Background(), "t", "a", []string{"same"})
	if err != nil {
		t.Fatal(err)
	}
	if x := made.Lines["same"]; x.Translation != "" || x.IPA != "" || x.Respell != "" || x.Note != "a pun" || x.Section != "hook" {
		t.Fatalf("%+v", x)
	}
}
