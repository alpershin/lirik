package lyrics

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/zcag/lirik/now"
)

const (
	NetEaseSource    = "NetEase"
	neteaseUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

type neteaseSearch struct {
	Result struct {
		Songs []neteaseSong `json:"songs"`
	} `json:"result"`
}

type neteaseSong struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Duration int64  `json:"duration"`
	Artists  []struct {
		Name string `json:"name"`
	} `json:"artists"`
}

type neteaseLyric struct {
	LRC struct {
		Lyric string `json:"lyric"`
	} `json:"lrc"`
}

func (s neteaseSong) artistNames() string {
	names := make([]string, 0, len(s.Artists))
	for _, a := range s.Artists {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}
	return strings.Join(names, ", ")
}

func (c Client) neteaseBase() string {
	if c.NetEaseBase != "" {
		return strings.TrimRight(c.NetEaseBase, "/")
	}
	if c.Base != "" {
		// Custom LRCLIB base (typically httptest): stay offline unless NetEaseBase is also set.
		return ""
	}
	return "https://music.163.com"
}

func (c Client) getNetEase(ctx context.Context, path string, q url.Values, out any) error {
	base := c.neteaseBase()
	if base == "" {
		return ErrNotFound
	}
	rctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", neteaseUserAgent)
	req.Header.Set("Referer", "https://music.163.com/")
	hc := c.httpClient()
	res, err := hc.Do(req)
	if err != nil {
		hc.CloseIdleConnections()
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("lyrics: netease %s: %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (c Client) findNetEase(ctx context.Context, q Query, lengths []int64, queries []string) (*now.Lyrics, error) {
	if c.neteaseBase() == "" {
		return nil, ErrNotFound
	}
	title, artist := Clean(q.Title), firstArtist(q.Artist)
	seenID := map[int64]bool{}
	var candidates []neteaseSong
	for _, qs := range queries {
		var resp neteaseSearch
		err := c.getNetEase(ctx, "/api/search/get", url.Values{
			"s":     {qs},
			"type":  {"1"},
			"limit": {"5"},
		}, &resp)
		if err != nil {
			if len(candidates) == 0 {
				return nil, err
			}
			break
		}
		for _, s := range resp.Result.Songs {
			if seenID[s.ID] {
				continue
			}
			if !matchesCandidate(title, artist, s.Name, s.artistNames()) {
				continue
			}
			seenID[s.ID] = true
			candidates = append(candidates, s)
		}
		if len(candidates) > 0 {
			break
		}
	}
	if len(candidates) == 0 {
		return nil, ErrNotFound
	}

	var plainFallback *now.Lyrics
	checked := map[int64]bool{}
	for i, ms := range lengths {
		fit := filterNetEase(candidates, ms)
		for _, s := range fit {
			if checked[s.ID] {
				continue
			}
			checked[s.ID] = true
			if len(checked) > 3 {
				break
			}
			var lr neteaseLyric
			if err := c.getNetEase(ctx, "/api/song/lyric", url.Values{
				"id": {strconv.FormatInt(s.ID, 10)},
				"lv": {"1"},
			}, &lr); err != nil {
				continue
			}
			l := parseNetEaseLyric(s, lr.LRC.Lyric, lengthOf(i, ms, len(lengths)))
			if l == nil {
				continue
			}
			if l.Synced || l.Instrumental {
				return l, nil
			}
			if plainFallback == nil {
				plainFallback = l
			}
		}
	}
	if plainFallback != nil {
		return plainFallback, nil
	}
	return nil, ErrNotFound
}

func filterNetEase(songs []neteaseSong, ms int64) []neteaseSong {
	var fit []neteaseSong
	for _, s := range songs {
		if ms > 0 && s.Duration > 0 && math.Abs(float64(s.Duration-ms)/1000) > 4 {
			continue
		}
		fit = append(fit, s)
	}
	slices.SortStableFunc(fit, func(a, b neteaseSong) int {
		if ms <= 0 {
			return 0
		}
		da := math.Abs(float64(a.Duration - ms))
		db := math.Abs(float64(b.Duration - ms))
		switch {
		case da < db:
			return -1
		case da > db:
			return 1
		}
		return 0
	})
	return fit
}

func parseNetEaseLyric(s neteaseSong, raw, lenDesc string) *now.Lyrics {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var l *now.Lyrics
	if strings.Contains(raw, "纯音乐，请欣赏") {
		l = &now.Lyrics{Instrumental: true, Lines: []now.Line{}}
	} else if lines := ParseLRC(raw); len(lines) > 0 {
		l = &now.Lyrics{Synced: true, Lines: lines}
	} else if lines := Plain(raw); len(lines) > 0 {
		l = &now.Lyrics{Lines: lines}
	} else {
		return nil
	}
	l.Source = NetEaseSource
	l.Origin = "lookup"
	l.Match = "NetEase search, " + lenDesc
	if s.ID > 0 {
		l.URL = fmt.Sprintf("https://music.163.com/#/song?id=%d", s.ID)
		l.Record = fmt.Sprintf("#%d · %s, %s", s.ID, s.artistNames(), s.Name)
		if s.Duration > 0 {
			l.Record += ", " + clock(s.Duration)
		}
	}
	return l
}
