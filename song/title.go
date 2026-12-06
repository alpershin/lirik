// Package youtube works out the song a YouTube video plays: from YouTube
// Music's own entry for the video, the Music card in its description, an
// auto-generated description, and last its title and channel. The title
// rules follow Web Scrobbler's YouTube connector and its metadata-filter
// (MIT), as extensions/youtube/identify.js does in the browser.
package song

import (
	"regexp"
	"slices"
	"strings"

	"github.com/zcag/lirik/lyrics"
)

// Apps are the Android players that play YouTube, whose sessions name the
// video and the channel rather than the song.
var Apps = map[string]bool{
	"com.google.android.youtube":      true,
	"app.revanced.android.youtube":    true,
	"com.vanced.android.youtube":      true,
	"com.google.android.youtube.tv":   true,
	"com.liskovsoft.smarttubetv.beta": true,
}

var titleSeparators = []string{" -- ", "--", " ~ ", " - ", " \u2013 ", " \u2014 ", " // ", " -", " \u2013", " \u2014", "- ", "\u2013 ", "\u2014 ", ":", "|", "///", "/", "~"}

var titlePatterns = []struct {
	re            *regexp.Regexp
	artist, track int
}{
	{regexp.MustCompile(`(.+?)([\s:\x{2014}-])+\s*"(.+?)"`), 1, 3},
	{regexp.MustCompile(`(.+?)[『｢「](.+?)[」｣』]`), 1, 2},
	{regexp.MustCompile(`(\w[\s\w]*?)\s+\([^)]*\s*by\s*([^)]+)+\)`), 2, 1},
}

var titlePrep = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`(?i)^((\[[^\]]+\])|(【[^】]+】))\s*-*\s*`), ""},
	{regexp.MustCompile(`(?i)^\s*([a-zA-Z]{1,2}|[0-9]{1,2})[1-9]?\.\s+`), ""},
	{regexp.MustCompile(`-\s*([「【『])`), "$1"},
	{regexp.MustCompile(`(?i)[(［【][^(［【]*?((Music Video)|(MV)|(PV)).*?[】］)]`), ""},
	{regexp.MustCompile(`(?i)((?:Music Video)|MV|PV)([「［【『』】］」])`), "$2"},
	{regexp.MustCompile(`(?i)\s+(MV|PV)$`), ""},
}

var youtubeJunk = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`\*+\s?\S+\s?\*+$`), ""},
	{regexp.MustCompile(`\[[^\]]+\]`), ""},
	{regexp.MustCompile(`【[^】]+】`), ""},
	{regexp.MustCompile(`（[^）]+）`), ""},
	{regexp.MustCompile(`(?i)\([^)]*version\)$`), ""},
	{regexp.MustCompile(`(?i)\(.*lyrics?\s*(video)?\)`), ""},
	{regexp.MustCompile(`(?i)\((of+icial\s*)?(track\s*)?(stream|visuali[sz]er)\)`), ""},
	{regexp.MustCompile(`(?i)\((of+icial\s*)?((music|hd|4k|lyric)\s*)?(video|audio)\)`), ""},
	{regexp.MustCompile(`(?i)-\s(of+icial\s*)?(music\s*)?(video|audio)$`), ""},
	{regexp.MustCompile(`(?i)\(.*?original\s*(video|song)\)`), ""},
	{regexp.MustCompile(`(?i)\(\s*of+icial\s*\)`), ""},
	{regexp.MustCompile(`(?i)\(\s*[0-9]{4}\s*\)`), ""},
	{regexp.MustCompile(`\(\s*(HD|HQ|4K)\s*\)$`), ""},
	{regexp.MustCompile(`(?i)\.(avi|wmv|mpg|mpeg|flv|mp4)$`), ""},
	{regexp.MustCompile(`(?i)\(.*Album\sTrack\)`), ""},
	{regexp.MustCompile(`(?i)\s[([][^)\]]*\bremaster(ed)?\b[^)\]]*[)\]]$`), ""},
	{regexp.MustCompile(`\s(HD|HQ|4K)\s?$`), ""},
	{regexp.MustCompile(`(?i)(vid[ée]o)?\s?clip\sof+ici[ae]l`), ""},
	{regexp.MustCompile(`(?i)of+iziel+es\s*video`), ""},
	{regexp.MustCompile(`(?i)vid[ée]o\s?clip`), ""},
	{regexp.MustCompile(`(?i)\((resmi|official)\s*(klip|video)\)`), ""},
	{regexp.MustCompile(`(?i)\s(resmi\s*)?klip$`), ""},
	{regexp.MustCompile(`(?i)\(\s*(sözleri|lyrics|letra)\s*\)`), ""},
	{regexp.MustCompile(`(?i)full\s*album`), ""},
	{regexp.MustCompile(`\|.*$`), ""},
	{regexp.MustCompile(`^(|.*\s)"(.{5,})"(\s.*|)$`), "$2"},
	{regexp.MustCompile(`^(|.*\s)'(.{5,})'(\s.*|)$`), "$2"},
	{regexp.MustCompile(`\(\s*\)`), ""},
	{regexp.MustCompile(`^[/,:;~\s"-]+`), ""},
	{regexp.MustCompile(`[/,:;~\s"-]+$`), ""},
	{regexp.MustCompile(`\s{2,}`), " "},
}

var topicChannel = regexp.MustCompile(`^(.+?)\s+-\s+Topic$`)
var channelSuffix = regexp.MustCompile(`(?i)\s*(VEVO|Official|Resmi)$`)

// ChannelArtist is a channel as an artist: "Name - Topic" and "NameVEVO" are
// the artist's own.
func ChannelArtist(channel string) string {
	if m := topicChannel.FindStringSubmatch(channel); m != nil {
		return m[1]
	}
	return strings.TrimSpace(channelSuffix.ReplaceAllString(channel, ""))
}

func filterTrack(s string) string {
	for _, r := range youtubeJunk {
		s = r.re.ReplaceAllString(s, r.to)
	}
	return strings.TrimSpace(s)
}

// ParseTitle is the artist and song a video title names, the channel
// standing in for the artist when the title names none. Either is set when a
// bare separator split it: "A - B" is as often track - artist.
func ParseTitle(title, channel string) (artist, track string, either bool) {
	t := title
	for _, r := range titlePrep {
		t = r.re.ReplaceAllString(t, r.to)
	}
	found := false
	for _, p := range titlePatterns {
		if m := p.re.FindStringSubmatch(t); m != nil {
			artist, track, found = m[p.artist], m[p.track], true
			break
		}
	}
	if !found {
		for _, sep := range titleSeparators {
			if i := strings.Index(t, sep); i > 0 {
				artist, track, found, either = strings.TrimSpace(t[:i]), strings.TrimSpace(t[i+len(sep):]), true, true
				break
			}
		}
	}
	if !found {
		track = t
	}
	artist, track = filterTrack(artist), filterTrack(track)
	either = either && artist != "" && track != ""
	if artist == "" {
		artist = ChannelArtist(channel)
	}
	if track == "" {
		track = title
	}
	return artist, track, either
}

var (
	artistLine = regexp.MustCompile(`(?im)^\s*(?:artist|singer|vocals?|performed by|sung by|song by|music by|by)\s*:?\s+(.+)$`)
	trackLine  = regexp.MustCompile(`(?im)^\s*(?:song|track|title|song title)\s*:\s*(.+)$`)
)

// ArtistSide is which of a title's two sides is the artist: 0, 1, or -1 when
// nothing tells. The channel naming one side, then YouTube Music having one
// side as a song by the other, then the description naming one side as the
// artist or the song.
func ArtistSide(sides [2]string, channel, description string, results []Audio) int {
	decide := func(hit func(i int) bool) int {
		a, b := hit(0), hit(1)
		switch {
		case a && !b:
			return 0
		case b && !a:
			return 1
		}
		return -1
	}
	named := func(re *regexp.Regexp, side string) bool {
		for _, m := range re.FindAllStringSubmatch(description, -1) {
			if SameArtist([]string{side}, m[1]) {
				return true
			}
		}
		return false
	}
	ch := ChannelArtist(channel)
	if i := decide(func(i int) bool { return SameArtist([]string{sides[i]}, ch) }); i >= 0 {
		return i
	}
	if i := decide(func(i int) bool {
		return slices.ContainsFunc(results, func(r Audio) bool { return SameArtist(r.Artists, sides[i]) && SameTitle(r.Title, sides[1-i]) })
	}); i >= 0 {
		return i
	}
	if i := decide(func(i int) bool { return named(artistLine, sides[i]) }); i >= 0 {
		return i
	}
	if i := decide(func(i int) bool { return named(trackLine, sides[i]) }); i >= 0 {
		return 1 - i
	}
	return -1
}

// fromSides sets the song from the title's two sides once one is known to be
// the artist; while neither is, the title stays whole with no artist rather
// than a guess, and the sides stay for a song search to settle.
func (s *Song) fromSides(sides [2]string, i int) {
	if i < 0 {
		s.Title, s.Artists, s.sides = sides[0]+" - "+sides[1], nil, &sides
		return
	}
	s.Title, s.Artists, s.sides = lyrics.Clean(sides[1-i]), []string{sides[i]}, nil
}
