package song

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func foldText(s string) string { return strings.Map(foldRune, s) }

func foldRune(r rune) rune {
	switch r {
	case 'ı', 'İ':
		return 'i'
	}
	r = unicode.ToLower(r)
	if r < 0x80 {
		return r
	}
	if d := norm.NFD.String(string(r)); d != "" {
		return []rune(d)[0]
	}
	return r
}
