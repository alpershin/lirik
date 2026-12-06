// Package extras makes what lirik shows beside a song's words: the song's
// language and what it is about, and for every line its language, a
// translation, how it is said and a note where a translation loses
// something. One call to an OpenAI-compatible chat endpoint (a hosted
// model, Ollama, LM Studio) makes all of it for a song; a line repeated
// is sent once and gets the same answer every time it is sung.
package extras

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/zcag/lirik/now"
)

// Version changes when the prompt or the shape of what it makes does, so
// extras made before are made again on request.
const Version = 1

// Maker calls the model. URL is the endpoint's base, the part before
// /chat/completions; Lang is what translations are in (ISO 639-1).
type Maker struct {
	URL   string
	Model string
	Key   string
	Lang  string
	HTTP  *http.Client
}

// Made is a song's extras: Song is about the song, Lines each distinct
// line's, by its text, and Order those texts as first sung.
type Made struct {
	Song  now.Extras                `json:"song"`
	Lines map[string]now.LineExtras `json:"lines"`
	Order []string                  `json:"order,omitempty"`
}

// Key names the extras of these words in this language: a re-timing keeps
// them, a changed word makes new ones.
func Key(lines []now.Line, lang string) string {
	h := sha256.New()
	fmt.Fprintf(h, "v%d\n%s\n", Version, lang)
	for _, l := range lines {
		h.Write([]byte(strings.TrimSpace(l.Text)))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// Distinct is each line's text once, in the order first sung, without
// empty ones.
func Distinct(lines []now.Line) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// Apply gives each line its extras, on copies: the lyrics shown are
// shared.
func Apply(l *now.Lyrics, m *Made, song now.Extras) *now.Lyrics {
	c := *l
	c.Extras = &song
	if m != nil {
		c.Lines = make([]now.Line, len(l.Lines))
		for i, line := range l.Lines {
			line.LineExtras = m.Lines[strings.TrimSpace(line.Text)]
			c.Lines[i] = line
		}
	}
	return &c
}

const system = `You enrich a song's lyrics for a listener. You get the song's title and artist, the language to translate into
("lang") and its distinct lines, numbered. Answer with one JSON object and nothing else:

{"song": {
  "language": "<ISO 639-1 code of the main language sung>",
  "languages": ["<every language sung, ISO 639-1, main first>"],
  "title": "<the title translated into lang, or null when it is already in lang or a name>",
  "about": "<two or three sentences in lang: what the song says, plainly>",
  "background": "<one or two sentences in lang on who wrote it, when, and anything worth knowing; null if you do not know>",
  "themes": ["<up to four one- or two-word themes, lowercase, in lang>"],
  "mood": "<one or two words, lowercase, in lang>",
  "explicit": <true when the words are sexually explicit or use strong profanity>,
  "original": <when this song covers, adapts or translates another: {"title", "artist", "language", "note": "<one sentence>"}; else null>
 },
 "lines": [{"i": <the line's number>,
   "lang": "<ISO 639-1 of this line>",
   "translation": "<the line in lang, natural and true to the song; null when the line is already in lang>",
   "ipa": "<the line as sung, broad IPA without slashes; null when the line is already in lang>",
   "respell": "<how to say it, respelled for an English reader: English letters only (no ü, ö or accents: French u is ew), hyphens between syllables, stressed syllable in CAPITALS; for a non-Latin script, its standard romanization instead; null when the line is already in lang>",
   "note": "<only where needed: an idiom, slang, a name, a reference or wordplay the translation loses, one short sentence in lang; else null>",
   "section": "<verse, pre-chorus, chorus, bridge, intro, outro, refrain or hook>"}]}

"lang" is an ISO 639-1 code: every field written in words (title, about, background, themes, mood, translation, note)
is in that language ("en" is English), never in the song's own.
Exactly one entry per given line, with its number, in order: never merge, split, skip or add lines. Translate with the
whole song as context; when a sentence runs over lines, carry its meaning across them line by line. Do not invent facts:
leave background and original null when unsure, and never write that you do not know something.`

type ask struct {
	Title  string    `json:"title"`
	Artist string    `json:"artist"`
	Lang   string    `json:"lang"`
	Lines  []askLine `json:"lines"`
}

type askLine struct {
	I    int    `json:"i"`
	Text string `json:"text"`
}

type answer struct {
	Song struct {
		Language   string        `json:"language"`
		Languages  []string      `json:"languages"`
		Title      *string       `json:"title"`
		About      string        `json:"about"`
		Background *string       `json:"background"`
		Themes     []string      `json:"themes"`
		Mood       string        `json:"mood"`
		Explicit   bool          `json:"explicit"`
		Original   *now.Original `json:"original"`
	} `json:"song"`
	Lines []struct {
		I           int     `json:"i"`
		Lang        string  `json:"lang"`
		Translation *string `json:"translation"`
		IPA         *string `json:"ipa"`
		Respell     *string `json:"respell"`
		Note        *string `json:"note"`
		Section     string  `json:"section"`
	} `json:"lines"`
}

var (
	ErrMisaligned = errors.New("the answer does not have one entry per line")
	ErrEmpty      = errors.New("the answer left every line empty")
)

// Make asks the model for the extras of a song's distinct lines; an answer
// that does not keep to one entry per line is asked for once more, one
// that leaves every line empty once more without the song's title.
func (m *Maker) Make(ctx context.Context, title, artist string, lines []string) (*Made, error) {
	q := ask{Title: title, Artist: artist, Lang: m.Lang}
	for i, t := range lines {
		q.Lines = append(q.Lines, askLine{i, t})
	}
	made, err := m.try(ctx, q, lines)
	if errors.Is(err, ErrEmpty) {
		bare := q
		bare.Title, bare.Artist = "", ""
		var lined *Made
		if lined, err = m.try(ctx, bare, lines); err == nil {
			lined.Song = made.Song
			return lined, nil
		}
	} else if err != nil && ctx.Err() == nil {
		made, err = m.try(ctx, q, lines)
	}
	if err != nil {
		return nil, err
	}
	return made, nil
}

func (m *Maker) try(ctx context.Context, q ask, lines []string) (*Made, error) {
	user, _ := json.Marshal(q)
	text, err := m.chat(ctx, string(user))
	if err != nil {
		return nil, err
	}
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j < i {
		return nil, fmt.Errorf("the answer is not JSON: %.80q", text)
	}
	var a answer
	if err := json.Unmarshal([]byte(text[i:j+1]), &a); err != nil {
		return nil, fmt.Errorf("the answer is not the JSON asked for: %w", err)
	}
	if len(a.Lines) != len(lines) {
		return nil, fmt.Errorf("%w: %d for %d", ErrMisaligned, len(a.Lines), len(lines))
	}
	made := &Made{Lines: map[string]now.LineExtras{}, Order: lines}
	for k, l := range a.Lines {
		if l.I != k {
			return nil, fmt.Errorf("%w: entry %d is line %d", ErrMisaligned, k, l.I)
		}
		x := now.LineExtras{Lang: l.Lang, Translation: str(l.Translation), IPA: str(l.IPA), Respell: str(l.Respell), Note: str(l.Note), Section: l.Section}
		if x.Lang == m.Lang {
			x.Translation, x.IPA, x.Respell = "", "", ""
		}
		made.Lines[lines[k]] = x
	}
	s := a.Song
	made.Song = now.Extras{Lang: m.Lang, Language: s.Language, Languages: s.Languages, Title: str(s.Title), About: s.About,
		Background: str(s.Background), Themes: s.Themes, Mood: s.Mood, Explicit: s.Explicit, Original: s.Original, By: m.Model}
	if made.Song.Original != nil && strings.TrimSpace(made.Song.Original.Title) == "" {
		made.Song.Original = nil
	}
	if empty(made, m.Lang) {
		return made, ErrEmpty
	}
	return made, nil
}

// empty says whether lines in another language came back with nothing
// at all on them. A model that knows the song by its title now and then
// answers so for its lines, while it answers them given the lines alone;
// so the lines are asked for again without the title.
func empty(made *Made, lang string) bool {
	foreign := false
	for _, x := range made.Lines {
		if x.Lang != "" && x.Lang != lang {
			if x.Translation != "" || x.IPA != "" || x.Respell != "" {
				return false
			}
			foreign = true
		}
	}
	return foreign
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func (m *Maker) chat(ctx context.Context, user string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model": m.Model, "temperature": 0.2,
		"messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": user}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(m.URL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if m.Key != "" {
		req.Header.Set("Authorization", "Bearer "+m.Key)
	}
	hc := m.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(b[:min(len(b), 200)])))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("not a chat completion: %.120s", b)
	}
	return out.Choices[0].Message.Content, nil
}
