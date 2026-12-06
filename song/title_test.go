package song

import "testing"

func TestParseTitle(t *testing.T) {
	for _, c := range []struct{ title, channel, artist, track string }{
		{"Some Artist - Some Song (Official Video)", "Some Artist", "Some Artist", "Some Song"},
		{"Some Artist - Some Song (Official Music Video) [4K]", "x", "Some Artist", "Some Song"},
		{"Some Artist | Some Song [Resmi Video]", "x", "Some Artist", "Some Song"},
		{"Some Artist – Some Song (Lyrics)", "x", "Some Artist", "Some Song"},
		{"Band 'Song Name' Official MV", "Band", "Band", "Song Name"},
		{"アーティスト「曲名」", "x", "アーティスト", "曲名"},
		{"Just A Song", "Singer - Topic", "Singer", "Just A Song"},
		{"Just A Song (Official Audio)", "SingerVEVO", "Singer", "Just A Song"},
		{"Some Artist - Some Song (Official Video) (4K Remaster)", "x", "Some Artist", "Some Song"},
	} {
		if a, tr, _ := ParseTitle(c.title, c.channel); a != c.artist || tr != c.track {
			t.Errorf("%q: %q, %q", c.title, a, tr)
		}
	}
}
