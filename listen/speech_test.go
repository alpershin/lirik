package listen

import (
	"math"
	"path/filepath"
	"slices"
	"testing"
)

// voice is rate samples a second: a tone where a span says, hiss elsewhere.
func voice(rate int, total int64, at ...Span) []int16 {
	s := make([]int16, int(total)*rate/1000)
	for i := range s {
		ms := int64(i) * 1000 / int64(rate)
		v := 0.0005 * math.Sin(float64(i)*1.3) // hiss, far below the voice
		for _, sp := range at {
			if ms >= sp.From && ms < sp.To {
				v = 0.3 * math.Sin(2*math.Pi*220*float64(i)/float64(rate))
			}
		}
		s[i] = int16(v * 32767)
	}
	return s
}

func TestVoicedFindsTheStretchesOfVoiceAndTheirStarts(t *testing.T) {
	s := voice(16000, 120_000,
		Span{9000, 14000}, Span{14200, 16000}, // a breath apart: one stretch
		Span{40000, 45000},
		Span{46000, 47000}, // close: heard with the one before
		Span{80000, 80050}, // a click: not voice
		Span{100000, 104000})
	got := Voiced(s, 16000)
	want := []Span{{8800, 16200}, {39800, 47200}, {99800, 104200}}
	if !slices.Equal(got, want) {
		t.Fatalf("spans %v, want %v", got, want)
	}
}

func TestVoicedKeepsStretchesShortEnoughToHearAtOnce(t *testing.T) {
	var at []Span
	for i := int64(0); i < 20; i++ { // a line every 3 s, 1 s apart
		at = append(at, Span{i * 3000, i*3000 + 2000})
	}
	for _, sp := range Voiced(voice(16000, 60_000, at...), 16000) {
		if sp.To-sp.From > joinMax {
			t.Errorf("stretch of %d ms", sp.To-sp.From)
		}
	}
}

func TestWAVRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.wav")
	in := []int16{0, 1, -1, 32767, -32768}
	if err := writeWAV(p, in, 16000); err != nil {
		t.Fatal(err)
	}
	out, rate, err := readWAV(p)
	if err != nil || rate != 16000 || !slices.Equal(in, out) {
		t.Fatalf("read %v at %d: %v", out, rate, err)
	}
}

func TestLinesStartWhereTheirVoiceComesBack(t *testing.T) {
	s := voice(16000, 20_000,
		Span{1000, 3000},
		Span{3300, 6000}, // a 300 ms pause before line 2
		Span{6060, 6120}, // the last consonant of line 2, in the pause
		Span{6400, 9000},
		Span{12000, 14000}) // line 4 after a long rest
	// Whisper starts each line where the one before it ended.
	in := []Line{{1000, "1"}, {3000, "2"}, {6000, "3"}, {9000, "4"}}
	got := Onsets(in, s, 16000)
	want := []int64{1000, 3300, 6400, 12000}
	for i, l := range got {
		if d := l.At - want[i]; d < -20 || d > 20 {
			t.Errorf("line %s at %d, want %d", l.Text, l.At, want[i])
		}
	}
	// Singing straight on, with no pause, a line stays where it was.
	steady := voice(16000, 6000, Span{0, 6000})
	if got := Onsets([]Line{{0, "a"}, {2500, "b"}}, steady, 16000); got[1].At != 2500 {
		t.Errorf("no pause: moved to %d", got[1].At)
	}
}
