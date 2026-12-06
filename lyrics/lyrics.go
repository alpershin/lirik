// Package lyrics finds a track's lyrics on LRCLIB (lrclib.net: free, no key,
// time-synced where it has them) and reads the LRC format they come in.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/zcag/lirik/now"
	"golang.org/x/text/unicode/norm"
)

const (
	Source    = "LRCLIB"
	userAgent = "lirik (https://github.com/zcag/lirik)"
)

// Query is what is known of the track; DurationMs narrows the match to the
// recording, since one song has many lengths (radio edit, live, remaster).
// AudioMs is the length of the song's own recording when the track is a
// video of it: lyrics timed to the video come first, then ones timed to
// the recording.
type Query struct {
	Title, Artist, Album string
	DurationMs, AudioMs  int64
}

// Client asks LRCLIB. Base defaults to https://lrclib.net.
type Client struct {
	HTTP *http.Client
	Base string
}

var ErrNotFound = errors.New("lyrics: not found")

type record struct {
	ID           int64   `json:"id"`
	Name         string  `json:"trackName"`
	Artist       string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	Plain        string  `json:"plainLyrics"`
	Synced       string  `json:"syncedLyrics"`
}

// Find tries the exact signature, then the title without its edition
// ("- Remastered 2011", "(feat. ...)") and the first artist, then a search,
// taking the closest length with synced lines first. The lyrics name the
// record and what it was matched on.
func (c Client) Find(ctx context.Context, q Query) (*now.Lyrics, error) {
	title, artist := Clean(q.Title), firstArtist(q.Artist)
	lengths := []int64{q.DurationMs}
	if q.AudioMs > 0 && q.DurationMs > 0 && abs(q.AudioMs-q.DurationMs) > 2000 {
		lengths = append(lengths, q.AudioMs)
	}
	type try struct {
		v     url.Values
		match string
	}
	var tries []try
	for i, ms := range lengths {
		tries = append(tries, try{sig(q.Title, q.Artist, q.Album, ms), "exact title and artist, " + lengthOf(i, ms, len(lengths))})
		if title != q.Title || artist != q.Artist {
			tries = append(tries, try{sig(title, artist, "", ms), "title as filed and first artist, " + lengthOf(i, ms, len(lengths))})
		}
	}
	for _, t := range tries {
		var r record
		err := c.get(ctx, "/api/get", t.v, &r)
		if err == nil {
			if l := r.lyrics(c.base(), t.match); l != nil {
				return l, nil
			}
			continue
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	var found []record
	if err := c.get(ctx, "/api/search", url.Values{"track_name": {title}, "artist_name": {artist}}, &found); err != nil {
		return nil, err
	}
	for i, ms := range lengths {
		if r, ok := best(found, ms); ok {
			match := "search, any length"
			if ms > 0 {
				match = "search, closest to " + lengthOf(i, ms, len(lengths))
			}
			if l := r.lyrics(c.base(), match); l != nil {
				return l, nil
			}
		}
	}
	return nil, ErrNotFound
}

// lengthOf names the i-th of n lengths tried: the track's, or with two,
// the video's and then the recording's.
func lengthOf(i int, ms int64, n int) string {
	switch {
	case ms <= 0:
		return "no length"
	case n == 1:
		return "length " + clock(ms)
	case i == 0:
		return "the video's length " + clock(ms)
	}
	return "the recording's length " + clock(ms)
}

func clock(ms int64) string {
	s := (ms + 500) / 1000
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func sig(title, artist, album string, ms int64) url.Values {
	v := url.Values{"track_name": {title}, "artist_name": {artist}}
	if album != "" {
		v.Set("album_name", album)
	}
	if ms > 0 {
		v.Set("duration", strconv.FormatInt((ms+500)/1000, 10))
	}
	return v
}

// best is the record within 4 seconds of the length (any length when it is
// unknown) with synced lines, else with any lyrics, closest first.
func best(rs []record, ms int64) (record, bool) {
	var fit []record
	for _, r := range rs {
		if r.Plain == "" && r.Synced == "" && !r.Instrumental {
			continue
		}
		if ms > 0 && math.Abs(r.Duration-float64(ms)/1000) > 4 {
			continue
		}
		fit = append(fit, r)
	}
	if len(fit) == 0 {
		return record{}, false
	}
	slices.SortStableFunc(fit, func(a, b record) int {
		if (a.Synced != "") != (b.Synced != "") {
			if a.Synced != "" {
				return -1
			}
			return 1
		}
		da, db := math.Abs(a.Duration-float64(ms)/1000), math.Abs(b.Duration-float64(ms)/1000)
		switch {
		case da < db:
			return -1
		case da > db:
			return 1
		}
		return 0
	})
	return fit[0], true
}

func (r record) lyrics(base, match string) *now.Lyrics {
	var l *now.Lyrics
	if r.Instrumental {
		l = &now.Lyrics{Instrumental: true, Lines: []now.Line{}}
	} else if lines := ParseLRC(r.Synced); len(lines) > 0 {
		l = &now.Lyrics{Synced: true, Lines: lines}
	} else if lines := Plain(r.Plain); len(lines) > 0 {
		l = &now.Lyrics{Lines: lines}
	} else {
		return nil
	}
	l.Source, l.Origin, l.Match = Source, "lookup", match
	if r.ID > 0 {
		l.URL = fmt.Sprintf("%s/api/get/%d", base, r.ID)
		l.Record = fmt.Sprintf("#%d · %s, %s", r.ID, r.Artist, r.Name)
		if r.Duration > 0 {
			l.Record += ", " + clock(int64(r.Duration*1000))
		}
	}
	return l
}

func (c Client) base() string {
	if c.Base == "" {
		return "https://lrclib.net"
	}
	return c.Base
}

func (c Client) get(ctx context.Context, path string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode >= 300:
		return fmt.Errorf("lyrics: %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

var (
	stamp    = regexp.MustCompile(`^\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)
	wordTime = regexp.MustCompile(`<\d{1,3}:\d{1,2}(?:[.:]\d{1,3})?>`)
	offsetTg = regexp.MustCompile(`(?i)^\[offset:\s*([+-]?\d+)\]`)
)

// ParseLRC reads LRC lines, a line with several stamps once per stamp, the
// word stamps of enhanced LRC dropped, and the [offset:] tag applied
// (positive is earlier). Lines come out in time order.
func ParseLRC(s string) []now.Line {
	var out []now.Line
	var offset int64
	for raw := range strings.Lines(s) {
		line := strings.TrimSpace(raw)
		if m := offsetTg.FindStringSubmatch(line); m != nil {
			offset, _ = strconv.ParseInt(m[1], 10, 64)
			continue
		}
		var at []int64
		for {
			m := stamp.FindStringSubmatch(line)
			if m == nil {
				break
			}
			at = append(at, ms(m[1], m[2], m[3]))
			line = line[len(m[0]):]
		}
		if len(at) == 0 {
			continue
		}
		text := strings.TrimSpace(strings.Join(strings.Fields(wordTime.ReplaceAllString(line, "")), " "))
		for _, t := range at {
			out = append(out, now.Line{AtMs: max(t-offset, 0), Text: text})
		}
	}
	slices.SortStableFunc(out, func(a, b now.Line) int { return int(a.AtMs - b.AtMs) })
	return out
}

func ms(min, sec, frac string) int64 {
	m, _ := strconv.ParseInt(min, 10, 64)
	s, _ := strconv.ParseInt(sec, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	switch len(frac) {
	case 1:
		f *= 100
	case 2:
		f *= 10
	}
	return m*60000 + s*1000 + f
}

// Plain is unsynced lyrics as lines, blank edges trimmed.
func Plain(s string) []now.Line {
	var out []now.Line
	for l := range strings.Lines(strings.TrimSpace(s)) {
		out = append(out, now.Line{Text: strings.TrimSpace(l)})
	}
	return out
}

var (
	edition = regexp.MustCompile(`(?i)\s+-\s+(.*\b(remaster(ed)?|live|version|edit|mix|mono|stereo|acoustic|demo|instrumental|from|bonus)\b.*|\d{4})$`)
	feat    = regexp.MustCompile(`(?i)\s*[(\[](feat\.?|ft\.?|with)\s[^)\]]*[)\]]`)
)

// Clean is a title without its edition and featured artists, as lyrics
// sites file it.
func Clean(title string) string {
	t := feat.ReplaceAllString(title, "")
	t = edition.ReplaceAllString(t, "")
	if t = strings.TrimSpace(t); t == "" {
		return title
	}
	return t
}

func firstArtist(a string) string {
	for _, sep := range []string{", ", " & ", " feat. ", " ft. ", " x "} {
		if i := strings.Index(a, sep); i > 0 {
			a = a[:i]
		}
	}
	return strings.TrimSpace(a)
}

// Song names a track the way every player reports it alike: its folded
// title and first artist.
func Song(q Query) string { return fold(Clean(q.Title)) + "\x1f" + fold(firstArtist(q.Artist)) }

// SameRecording says whether two lengths of one song are one recording:
// both known and within 2 seconds, so lyrics timed to one fit the other.
func SameRecording(a, b int64) bool { return a > 0 && b > 0 && abs(a-b) <= 2000 }

// Key names a track's lyrics across sources: its Song, and its length to
// the nearest 2 seconds.
func Key(q Query) string {
	k := Song(q) + "\x1f" + strconv.FormatInt((q.DurationMs+1000)/2000, 10)
	if q.AudioMs > 0 {
		k += "\x1f" + strconv.FormatInt((q.AudioMs+1000)/2000, 10)
	}
	return k
}

func abs(n int64) int64 { return max(n, -n) }

func fold(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(norm.NFC.String(s))), " ")
}

// At is the index of the line sung at ms, -1 before the first.
func At(lines []now.Line, ms int64) int {
	i, _ := slices.BinarySearchFunc(lines, ms+1, func(l now.Line, t int64) int {
		if l.AtMs < t {
			return -1
		}
		return 1
	})
	return i - 1
}
