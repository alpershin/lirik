package listen

import (
	"os"
	"strings"
	"testing"
)

func heard(t *testing.T) []Word {
	t.Helper()
	b, err := os.ReadFile("testdata/heard.json")
	if err != nil {
		t.Fatal(err)
	}
	words, err := Words(b)
	if err != nil {
		t.Fatal(err)
	}
	return words
}

func TestWordsArePlacedOnTheSongsClockAndMadeUpOnesDropped(t *testing.T) {
	words := heard(t)
	var texts []string
	for _, w := range words {
		texts = append(texts, w.Text)
	}
	if got := strings.Join(texts, " "); got != "Что меняет мысли, любовью таили сон Тут пробы давно окислен, дышке барахлит песок" {
		t.Fatalf("words: %q", got)
	}
	at := map[string]int64{}
	for _, w := range words {
		at[w.Text] = w.At
	}
	// Segment 2 starts at 11.03 s on the song's clock, its first token at
	// 2.0 s on Whisper's: "давно" (2.52 s there) is 11.55 s.
	for w, want := range map[string]int64{"Что": 9030, "меняет": 9240, "Тут": 11030, "давно": 11550} {
		if at[w] != want {
			t.Errorf("%s at %d, want %d", w, at[w], want)
		}
	}
	if !words[0].First || words[1].First || !words[6].First {
		t.Errorf("First marks each segment's first word: %+v", words[:7])
	}
}

func TestHeardWordsGroupIntoLines(t *testing.T) {
	lines := Group(heard(t))
	if len(lines) != 2 || lines[0].At != 9030 || lines[1].At != 11030 {
		t.Fatalf("lines: %+v", lines)
	}
	if lines[0].Text != "Что меняет мысли, любовью таили сон" {
		t.Errorf("line 1: %q", lines[0].Text)
	}
	long := []Word{}
	for i := range 20 {
		long = append(long, Word{Text: "слово", At: int64(i) * 300, End: int64(i)*300 + 250, First: i == 0})
	}
	for _, l := range Group(long) {
		if n := len([]rune(l.Text)); n > lineMax {
			t.Errorf("line of %d runes: %q", n, l.Text)
		}
	}
}

func TestGivenLinesAreTimedByWhatWasHeard(t *testing.T) {
	given := []string{
		"[Куплет 1]",
		"Что меняет мысли, любовью таили сон",
		"[00:12.00]Тут трубы давно окислены, движок барахлит, песок",
		"А эту строку никто не слышал",
	}
	lines, matched := Align(Lines(strings.Join(given, "\n")), heard(t))
	if len(lines) != 3 || matched != 2 {
		t.Fatalf("lines %+v, matched %d", lines, matched)
	}
	if lines[0].At != 9030 || lines[1].At != 11030 {
		t.Errorf("times: %+v", lines)
	}
	if lines[1].Text != "Тут трубы давно окислены, движок барахлит, песок" {
		t.Errorf("the given words stay as given: %q", lines[1].Text)
	}
	if lines[2].At <= lines[1].At {
		t.Errorf("a line not heard comes after the one above: %+v", lines)
	}
}

func TestLinesNotHeardGoBetweenTheirNeighbours(t *testing.T) {
	words := []Word{{Text: "один", At: 1000, First: true}, {Text: "четыре", At: 9000, First: true}}
	lines, matched := Align([]string{"один", "два", "три", "четыре"}, words)
	if matched != 2 {
		t.Fatalf("matched %d", matched)
	}
	if lines[0].At != 1000 || lines[3].At != 9000 || !(lines[1].At > 1000 && lines[1].At < lines[2].At && lines[2].At < 9000) {
		t.Errorf("times: %+v", lines)
	}
	if _, matched := Align([]string{"совсем другое"}, words); matched != 0 {
		t.Errorf("nothing alike matched %d", matched)
	}
}

func TestLRC(t *testing.T) {
	got := LRC([]Line{{At: 9030, Text: "Раз"}, {At: 61_505, Text: "Два"}})
	if got != "[00:09.03]Раз\n[01:01.50]Два\n" {
		t.Errorf("LRC: %q", got)
	}
}
