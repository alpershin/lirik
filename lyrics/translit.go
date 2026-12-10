package lyrics

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var yoReplacer = strings.NewReplacer("ё", "е", "Ё", "Е")

func replaceYo(s string) string { return yoReplacer.Replace(s) }

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func hasLatin(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

var cyrTable = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d",
	'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i",
	'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n",
	'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
	'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch",
	'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "",
	'э': "e", 'ю': "yu", 'я': "ya",
}

// cyrToLat transliterates Russian Cyrillic into ASCII Latin, preserving other
// characters in lowercased NFC form.
func cyrToLat(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(norm.NFC.String(s)) {
		if rep, ok := cyrTable[r]; ok {
			b.WriteString(rep)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var latMulti = []struct {
	from, to string
}{
	{"shch", "щ"},
	{"sch", "щ"},
	{"zh", "ж"},
	{"kh", "х"},
	{"ts", "ц"},
	{"ch", "ч"},
	{"sh", "ш"},
	{"yu", "ю"},
	{"ju", "ю"},
	{"ya", "я"},
	{"ja", "я"},
	{"yo", "е"},
	{"ye", "е"},
	{"iy", "ий"},
	{"yy", "ый"},
	{"ks", "кс"},
}

var latSingle = map[byte]string{
	'a': "а", 'b': "б", 'c': "к", 'd': "д", 'e': "е",
	'f': "ф", 'g': "г", 'h': "х", 'i': "и", 'j': "й",
	'k': "к", 'l': "л", 'm': "м", 'n': "н", 'o': "о",
	'p': "п", 'q': "к", 'r': "р", 's': "с", 't': "т",
	'u': "у", 'v': "в", 'w': "в", 'x': "кс", 'z': "з",
}

func isLatinVowel(c byte) bool {
	switch c {
	case 'a', 'e', 'i', 'o', 'u', 'y':
		return true
	}
	return false
}

// latToCyr transliterates romanized Russian (e.g. "Garik Pogorelov",
// "Gruppa krovi", "Maks Korzh") back into Cyrillic for search fallbacks.
func latToCyr(s string) string {
	low := strings.ToLower(norm.NFC.String(s))
	var b strings.Builder
	b.Grow(len(low) * 2)
	for i := 0; i < len(low); {
		if low[i] < 128 {
			matched := false
			for _, m := range latMulti {
				if strings.HasPrefix(low[i:], m.from) {
					b.WriteString(m.to)
					i += len(m.from)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			if low[i] == 'y' {
				// After a vowel (e.g. "Dubay") -> й; otherwise (e.g. "Byl", "Maly") -> ы.
				if i > 0 && isLatinVowel(low[i-1]) {
					b.WriteString("й")
				} else {
					b.WriteString("ы")
				}
				i++
				continue
			}
			if rep, ok := latSingle[low[i]]; ok {
				b.WriteString(rep)
				i++
				continue
			}
			b.WriteByte(low[i])
			i++
			continue
		}
		// Copy non-ASCII rune verbatim (replacing ё -> е).
		r := []rune(low[i:])[0]
		if r == 'ё' {
			r = 'е'
		}
		b.WriteRune(r)
		i += len(string(r))
	}
	return b.String()
}

// canon turns a title or artist into a script-neutral lowercase ASCII token
// string so Cyrillic and romanized spellings compare equal.
func canon(s string) string {
	s = cyrToLat(Clean(s))
	// Normalize common romanization variants so "scriptonite"/"skriptonit",
	// "max"/"maks", "dubai"/"dubay", "x"/"ks" align when comparing.
	s = strings.NewReplacer(
		"shch", "sh",
		"sch", "sh",
		"kh", "h",
		"ph", "f",
		"ck", "k",
		"x", "ks",
		"c", "k",
		"w", "v",
		"j", "y",
		"y", "i",
	).Replace(s)
	var b strings.Builder
	space := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

// tokensOverlap checks whether two canonical token strings represent the same
// title or artist (exact match, containment, or strong token overlap, allowing
// minor singular/plural differences like "cloud" vs "clouds").
func tokensMatch(want, got string) bool {
	if want == "" || got == "" {
		return false
	}
	if want == got {
		return true
	}
	wt, gt := strings.Fields(want), strings.Fields(got)
	if len(wt) == 0 || len(gt) == 0 {
		return false
	}
	hits := 0
	for _, w := range wt {
		for _, g := range gt {
			if tokenSimilar(w, g) {
				hits++
				break
			}
		}
	}
	if hits == len(wt) && len(gt) <= len(wt)+2 {
		return true
	}
	// Allow if all candidate tokens are in query (e.g. shorter base title) and
	// at least half the query tokens matched.
	rev := 0
	for _, g := range gt {
		for _, w := range wt {
			if tokenSimilar(w, g) {
				rev++
				break
			}
		}
	}
	return rev == len(gt) && hits*2 >= len(wt)
}

func tokenSimilar(a, b string) bool {
	if a == b {
		return true
	}
	// Minor trailing difference like plural 's' or Russian ending on >=4-char words.
	if len(a) >= 4 && len(b) >= 4 {
		shorter, longer := a, b
		if len(shorter) > len(longer) {
			shorter, longer = longer, shorter
		}
		if len(longer)-len(shorter) <= 2 && strings.HasPrefix(longer, shorter) {
			return true
		}
	}
	return false
}

// matchesCandidate checks whether a candidate record from a broad search (such
// as LRCLIB ?q= or NetEase) matches the requested song across Cyrillic/Latin.
func matchesCandidate(qTitle, qArtist, candTitle, candArtist string) bool {
	qt := canon(qTitle)
	qa := canon(firstArtist(qArtist))
	ct := canon(candTitle)
	ca := canon(candArtist)
	if qt == "" {
		return false
	}
	titleOK := tokensMatch(qt, ct)
	if qa == "" {
		return titleOK
	}
	// Some LRCLIB records put both artist and title into trackName
	// (e.g. "скриптонит положение").
	combined := strings.TrimSpace(ca + " " + ct)
	artistOK := tokensMatch(qa, ca) || allTokensIn(qa, combined)
	if !titleOK {
		titleOK = allTokensIn(qt, combined)
	}
	return titleOK && artistOK
}

func allTokensIn(needle, haystack string) bool {
	nt := strings.Fields(needle)
	ht := strings.Fields(haystack)
	if len(nt) == 0 || len(ht) == 0 {
		return false
	}
	for _, n := range nt {
		found := false
		for _, h := range ht {
			if tokenSimilar(n, h) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
