package listen

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Word is a word Whisper heard and when, in ms from the track's start.
// First marks the first of a stretch Whisper heard in one go.
type Word struct {
	Text  string
	At    int64
	End   int64
	First bool
}

// Line is a line of lyrics and when it is sung, in ms.
type Line struct {
	At   int64
	Text string
}

type whisperOut struct {
	Transcription []struct {
		Offsets struct{ From, To int64 } `json:"offsets"`
		Text    string                   `json:"text"`
		Tokens  []struct {
			Text    string                   `json:"text"`
			Offsets struct{ From, To int64 } `json:"offsets"`
			DTW     *int64                   `json:"t_dtw"` // in 10 ms; -1 without -dtw
		} `json:"tokens"`
	} `json:"transcription"`
}

// Phrases Whisper is known to make up over music and silence, from the
// subtitles it learnt on.
var madeUp = []string{
	"субтитр", "продолжение следует", "спасибо за просмотр", "подписывайтесь", "ставьте лайк",
	"dimatorzok", "amara.org", "редактор субтитров", "корректор", "thank you for watching", "thanks for watching",
}

// Words are the words in whisper-cli's full JSON (-ojf), in ms from the
// start of what it heard. A word starts where DTW (-dtw) heard its first
// token when it ran: segment and token times only roughly follow the
// voice, and a segment starts where the one before it ended, pause or not.
func Words(b []byte) ([]Word, error) {
	var out whisperOut
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("reading whisper's output: %w", err)
	}
	var words []Word
	for _, seg := range out.Transcription {
		low := strings.ToLower(seg.Text)
		if strings.TrimSpace(low) == "" || containsAny(low, madeUp) {
			continue
		}
		if len(seg.Tokens) == 0 {
			continue
		}
		// With Whisper's own voice detection, token times are on a clock
		// that skips what it cut; each is placed from its segment's start.
		base := seg.Tokens[0].Offsets.From
		at := func(t int64) int64 { return min(seg.Offsets.From+max(t-base, 0), seg.Offsets.To) }
		first := true
		for _, tok := range seg.Tokens {
			if strings.HasPrefix(tok.Text, "[_") || tok.Text == "" {
				continue
			}
			start, end := at(tok.Offsets.From), at(tok.Offsets.To)
			if tok.DTW != nil && *tok.DTW >= 0 {
				start = *tok.DTW * 10
				end = max(end, start)
			}
			text := tok.Text
			if len(words) > 0 && !first && !strings.HasPrefix(text, " ") {
				w := &words[len(words)-1]
				w.Text += text
				w.End = max(end, w.At)
				continue
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			words = append(words, Word{Text: strings.TrimSpace(text), At: start, End: end, First: first})
			first = false
		}
	}
	return words, nil
}

func containsAny(s string, subs []string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

var (
	stampRE = regexp.MustCompile(`^\[\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?\]`)
	tagRE   = regexp.MustCompile(`^\[[a-zA-Z#]+:.*\]$`)
	partRE  = regexp.MustCompile(`^\[[^\]]*\]$`) // [Припев], [Verse 2]
)

// Lines are the lines of given words: no blank lines, LRC tags, section
// labels or time stamps.
func Lines(text string) []string {
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		for m := stampRE.FindString(l); m != ""; m = stampRE.FindString(l) {
			l = strings.TrimSpace(l[len(m):])
		}
		if l == "" || tagRE.MatchString(l) || partRE.MatchString(l) {
			continue
		}
		out = append(out, l)
	}
	return out
}

const (
	lineMax  = 46
	lineGap  = 700 // ms of quiet that ends a line
	wordTime = 250 // ms a sung word takes, about, to place words not heard
)

// Group makes lines of what was heard: a line ends where Whisper's stretch
// does, at a pause, after a sentence, or when it grows long.
func Group(words []Word) []Line {
	var out []Line
	var cur []Word
	flush := func() {
		if len(cur) == 0 {
			return
		}
		parts := make([]string, len(cur))
		for i, w := range cur {
			parts[i] = w.Text
		}
		text := strings.TrimRight(strings.Join(parts, " "), ",;:—– ")
		out = append(out, Line{At: cur[0].At, Text: capital(text)})
		cur = nil
	}
	length := func() int {
		n := 0
		for _, w := range cur {
			n += utf8.RuneCountInString(w.Text) + 1
		}
		return n
	}
	for _, w := range words {
		if len(cur) > 0 {
			prev := cur[len(cur)-1]
			n := length()
			end := strings.TrimRight(prev.Text, `"»”)`)
			switch {
			case w.First, w.At-prev.End >= lineGap,
				n+utf8.RuneCountInString(w.Text) > lineMax,
				strings.ContainsAny(lastRune(end), ".!?…") && n >= 12,
				strings.ContainsAny(lastRune(end), ",;:") && n >= 30:
				flush()
			}
		}
		cur = append(cur, w)
	}
	flush()
	return out
}

func lastRune(s string) string {
	r, _ := utf8.DecodeLastRuneInString(s)
	if r == utf8.RuneError {
		return ""
	}
	return string(r)
}

func capital(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// norm is a word as compared: lower case, ё as е, letters and digits only.
func norm(w string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(w) {
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// like is how alike two words are, 0 to 1, by edit distance.
func like(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := prev[j-1]
			if ra[i-1] != rb[j-1] {
				c++
			}
			cur[j] = min(c, prev[j]+1, cur[j-1]+1)
		}
		prev, cur = cur, prev
	}
	return 1 - float64(prev[len(rb)])/float64(max(len(ra), len(rb)))
}

const (
	alike   = 0.5 // words at least this alike are the same word misheard
	gapCost = 0.4
)

// Align times the given lines by the words heard: the two runs of words
// are lined up (the given in order, as sung), and each line starts where
// its first word heard was, less the words before it. Lines with none
// heard are spread between their neighbours by their length. It says how
// many lines had a word heard.
func Align(lines []string, heard []Word) ([]Line, int) {
	type kw struct {
		w    string
		line int
		pos  int // the word's place in its line
	}
	var known []kw
	count := make([]int, len(lines))
	for i, l := range lines {
		for _, f := range strings.Fields(l) {
			if w := norm(f); w != "" {
				known = append(known, kw{w, i, count[i]})
				count[i]++
			}
		}
	}
	rw := make([]string, len(heard))
	for i, w := range heard {
		rw[i] = norm(w.Text)
	}

	// Needleman–Wunsch: a word heard and given that are alike gains, a word
	// on either side left out costs.
	n, m := len(known), len(rw)
	score := make([][]float64, n+1)
	for i := range score {
		score[i] = make([]float64, m+1)
		score[i][0] = -gapCost * float64(i)
	}
	for j := 0; j <= m; j++ {
		score[0][j] = -gapCost * float64(j)
	}
	sim := func(i, j int) float64 { return like(known[i].w, rw[j]) }
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			best := max(score[i-1][j], score[i][j-1]) - gapCost
			if s := sim(i-1, j-1); s >= alike {
				best = max(best, score[i-1][j-1]+2*s-0.5)
			}
			score[i][j] = best
		}
	}
	at := make([]int64, len(lines))
	timed := make([]bool, len(lines))
	for i, j := n, m; i > 0 && j > 0; {
		if s := sim(i-1, j-1); s >= alike && score[i][j] == score[i-1][j-1]+2*s-0.5 {
			k := known[i-1]
			// The earliest word heard in a line sets it, less the words
			// sung before that one.
			at[k.line] = max(heard[j-1].At-int64(k.pos)*wordTime, 0)
			timed[k.line] = true
			i--
			j--
		} else if score[i][j] == score[i-1][j]-gapCost {
			i--
		} else {
			j--
		}
	}

	matched := 0
	for _, t := range timed {
		if t {
			matched++
		}
	}
	if matched == 0 {
		return nil, 0
	}
	// Lines with nothing heard go between the timed ones around them, by
	// how many words come before; at either end, a word's time apart.
	for i := 0; i < len(lines); {
		if timed[i] {
			i++
			continue
		}
		j := i
		for j < len(lines) && !timed[j] {
			j++
		}
		switch {
		case i == 0:
			for k := j - 1; k >= 0; k-- {
				at[k] = max(at[k+1]-int64(max(count[k], 1))*wordTime, 0)
			}
		case j == len(lines):
			for k := i; k < j; k++ {
				at[k] = at[k-1] + int64(max(count[k-1], 1))*wordTime
			}
		default:
			from, to := at[i-1], at[j]
			total := 0
			for k := i - 1; k < j; k++ {
				total += max(count[k], 1)
			}
			sofar := 0
			for k := i; k < j; k++ {
				sofar += max(count[k-1], 1)
				at[k] = from + (to-from)*int64(sofar)/int64(total)
			}
		}
		i = j
	}
	out := make([]Line, len(lines))
	for i, l := range lines {
		// Never before the line above it.
		if i > 0 && at[i] <= out[i-1].At {
			at[i] = out[i-1].At + 100
		}
		out[i] = Line{At: at[i], Text: l}
	}
	return out, matched
}

// LRC is the lines as LRC, [mm:ss.xx] each.
func LRC(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		cs := max(l.At, 0) / 10
		fmt.Fprintf(&b, "[%02d:%02d.%02d]%s\n", cs/6000, cs%6000/100, cs%100, l.Text)
	}
	return b.String()
}
