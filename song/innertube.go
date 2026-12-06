package song

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type innerClient struct{ name, version string }

var (
	web   = innerClient{"WEB", "2.20241126.01.00"}
	music = innerClient{"WEB_REMIX", "1.20241127.01.00"}
)

const songsOnly = "EgWKAQIIAWoMEA4QChADEAQQCRAF"

// Client asks YouTube's own web API (InnerTube) about videos, signed out.
type Client struct {
	HTTP *http.Client
	// Web and Music are the hosts, www.youtube.com and music.youtube.com
	// unless a test points them elsewhere.
	Web, Music string
}

func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: 8 * time.Second}, Web: "https://www.youtube.com", Music: "https://music.youtube.com"}
}

func (c *Client) call(ctx context.Context, host string, cl innerClient, endpoint string, body map[string]any) (any, error) {
	body["context"] = map[string]any{"client": map[string]any{"clientName": cl.name, "clientVersion": cl.version, "hl": "en", "gl": "US"}}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/youtubei/v1/"+endpoint+"?prettyPrint=false", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube %s answered %s", endpoint, res.Status)
	}
	var out any
	return out, json.NewDecoder(res.Body).Decode(&out)
}

// Video is what YouTube says of a video itself.
type Video struct {
	ID          string
	Title       string
	Channel     string
	Description string
	Category    string
	DurationMs  int64
}

func (c *Client) Video(ctx context.Context, id string) (Video, error) {
	j, err := c.call(ctx, c.Web, web, "player", map[string]any{"videoId": id})
	if err != nil {
		return Video{}, err
	}
	return parsePlayer(j, id)
}

func parsePlayer(j any, id string) (Video, error) {
	d := dig(j, "videoDetails")
	if d == nil {
		return Video{}, fmt.Errorf("youtube: no details for video %s (%s)", id, str(dig(j, "playabilityStatus", "status")))
	}
	secs, _ := strconv.ParseInt(str(dig(d, "lengthSeconds")), 10, 64)
	return Video{
		ID:          id,
		Title:       str(dig(d, "title")),
		Channel:     str(dig(d, "author")),
		Description: str(dig(d, "shortDescription")),
		Category:    str(dig(j, "microformat", "playerMicroformatRenderer", "category")),
		DurationMs:  secs * 1000,
	}, nil
}

// Find is the id of the video a player names only by its title, channel
// and length (a phone's media session): the first search result with that
// channel whose title holds the one given (or is held by it) and whose
// length is within 2 s; empty when none is.
func (c *Client) Find(ctx context.Context, title, channel string, durationMs int64) (string, error) {
	j, err := c.call(ctx, c.Web, web, "search", map[string]any{"query": channel + " " + title})
	if err != nil {
		return "", err
	}
	return findVideo(j, title, channel, durationMs), nil
}

func findVideo(j any, title, channel string, durationMs int64) string {
	t, ch := fold(title), fold(channel)
	for _, v := range collect(j, "videoRenderer") {
		vt, vch := fold(runsText(dig(v, "title"))), fold(runsText(dig(v, "ownerText")))
		if !within(ch, vch) || t == "" || !within(t, vt) && !within(vt, t) {
			continue
		}
		if d := clock(str(dig(v, "lengthText", "simpleText"))); durationMs > 0 && (d == 0 || max(d-durationMs, durationMs-d) > 2000) {
			continue
		}
		return str(dig(v, "videoId"))
	}
	return ""
}

// Music is YouTube Music's entry for a video: its music type, the song,
// artists and album, and the id of its lyrics page.
type Music struct {
	Type       string
	Title      string
	Artists    []string
	Album      string
	DurationMs int64
	LyricsID   string
}

func (c *Client) MusicNext(ctx context.Context, id string) (*Music, error) {
	j, err := c.call(ctx, c.Music, music, "next", map[string]any{"videoId": id})
	if err != nil {
		return nil, err
	}
	return parseMusicNext(j, id), nil
}

func parseMusicNext(j any, id string) *Music {
	tabs, _ := dig(j, "contents", "singleColumnMusicWatchNextResultsRenderer", "tabbedRenderer", "watchNextTabbedResultsRenderer", "tabs").([]any)
	items, _ := dig(tabs, 0, "tabRenderer", "content", "musicQueueRenderer", "content", "playlistPanelRenderer", "contents").([]any)
	var rows []any
	for _, it := range items {
		r := dig(it, "playlistPanelVideoRenderer")
		if r == nil {
			r = dig(it, "playlistPanelVideoWrapperRenderer", "primaryRenderer", "playlistPanelVideoRenderer")
		}
		if r != nil {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	v := rows[0]
	for _, r := range rows {
		if str(dig(r, "videoId")) == id {
			v = r
			break
		}
	}
	m := &Music{
		Type:       str(dig(v, "navigationEndpoint", "watchEndpoint", "watchEndpointMusicSupportedConfigs", "watchEndpointMusicConfig", "musicVideoType")),
		Title:      runsText(dig(v, "title")),
		DurationMs: clock(runsText(dig(v, "lengthText"))),
	}
	m.Artists, m.Album = byline(dig(v, "longBylineText", "runs"))
	for _, t := range tabs {
		e := dig(t, "tabRenderer", "endpoint", "browseEndpoint")
		if pageType(map[string]any{"navigationEndpoint": map[string]any{"browseEndpoint": e}}) == "MUSIC_PAGE_TYPE_TRACK_LYRICS" {
			m.LyricsID = str(dig(e, "browseId"))
		}
	}
	return m
}

// Card is the Music card YouTube puts in a video's description.
type Card struct {
	Title   string
	Artists []string
	Album   string
	Art     string
}

func (c *Client) MusicCard(ctx context.Context, id string) (*Card, error) {
	j, err := c.call(ctx, c.Web, web, "next", map[string]any{"videoId": id})
	if err != nil {
		return nil, err
	}
	return parseMusicCard(j), nil
}

func parseMusicCard(j any) *Card {
	var cards []any
	for _, s := range collect(j, "horizontalCardListRenderer") {
		if str(dig(s, "header", "richListHeaderRenderer", "title", "simpleText")) == "Music" {
			cards = append(cards, collect(s, "videoAttributeViewModel")...)
		}
	}
	var found *Card
	for _, c := range cards {
		title, sub := str(dig(c, "title")), str(dig(c, "subtitle"))
		if title == "" || sub == "" {
			continue
		}
		if found != nil {
			if found.Title != title || strings.Join(found.Artists, ", ") != strings.Join(splitArtists(sub), ", ") {
				return nil
			}
			continue
		}
		found = &Card{Title: title, Artists: splitArtists(sub), Album: str(dig(c, "secondarySubtitle", "content")), Art: bigArt(str(dig(c, "image", "sources", -1, "url")))}
	}
	return found
}

// Audio is one of YouTube Music's song search results.
type Audio struct {
	VideoID    string
	Title      string
	Artists    []string
	Album      string
	DurationMs int64
	Art        string
}

func (c *Client) Songs(ctx context.Context, query string) ([]Audio, error) {
	j, err := c.call(ctx, c.Music, music, "search", map[string]any{"query": query, "params": songsOnly})
	if err != nil {
		return nil, err
	}
	return parseSongSearch(j), nil
}

var clockRe = regexp.MustCompile(`^\d+(:\d+)+$`)

func parseSongSearch(j any) []Audio {
	var out []Audio
	for _, r := range collect(j, "musicResponsiveListItemRenderer") {
		cols, _ := dig(r, "flexColumns").([]any)
		col := func(i int) []any {
			runs, _ := dig(cols, i, "musicResponsiveListItemFlexColumnRenderer", "text", "runs").([]any)
			return runs
		}
		a := Audio{VideoID: str(dig(r, "playlistItemData", "videoId")), Title: joinRuns(col(0)), Art: bigArt(str(dig(r, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails", -1, "url")))}
		runs := col(1)
		a.Artists, a.Album = byline(runs)
		if last := str(dig(runs, -1, "text")); clockRe.MatchString(last) {
			a.DurationMs = clock(last)
		}
		if a.Title != "" {
			out = append(out, a)
		}
	}
	return out
}

func byline(v any) (artists []string, album string) {
	runs, _ := v.([]any)
	for _, r := range runs {
		switch pageType(r) {
		case "MUSIC_PAGE_TYPE_ARTIST":
			artists = append(artists, str(dig(r, "text")))
		case "MUSIC_PAGE_TYPE_ALBUM":
			if album == "" {
				album = str(dig(r, "text"))
			}
		}
	}
	if len(artists) == 0 {
		if first, _, _ := strings.Cut(joinRuns(runs), " • "); first != "" {
			artists = splitArtists(first)
		}
	}
	return artists, album
}

var artistSep = regexp.MustCompile(`\s*(?:,|&)\s*`)

func splitArtists(s string) []string {
	var out []string
	for _, a := range artistSep.Split(s, -1) {
		if a != "" {
			out = append(out, a)
		}
	}
	return out
}

func pageType(run any) string {
	return str(dig(run, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType"))
}

var sizedArt = regexp.MustCompile(`=[a-z]\d+.*$`)

func bigArt(u string) string {
	if !strings.Contains(u, "googleusercontent.com") {
		return u
	}
	return sizedArt.ReplaceAllString(u, "") + "=w544-h544"
}

func clock(s string) int64 {
	if s == "" {
		return 0
	}
	var t int64
	for _, p := range strings.Split(s, ":") {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return 0
		}
		t = t*60 + n
	}
	return t * 1000
}

func dig(v any, path ...any) any {
	for _, k := range path {
		switch k := k.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k < 0 {
				k += len(a)
			}
			if k < 0 || k >= len(a) {
				return nil
			}
			v = a[k]
		}
		if v == nil {
			return nil
		}
	}
	return v
}

func str(v any) string { s, _ := v.(string); return s }

func runsText(v any) string {
	runs, _ := dig(v, "runs").([]any)
	return joinRuns(runs)
}

func joinRuns(runs []any) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(str(dig(r, "text")))
	}
	return b.String()
}

func collect(v any, key string) []any {
	var out []any
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if x, ok := v[key]; ok && x != nil {
				out = append(out, x)
				return
			}
			for _, k := range slices.Sorted(maps.Keys(v)) {
				walk(v[k])
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(v)
	return out
}
