// Package now is what plays: the tracks, their lyrics and the sessions
// players report, and the contract a source implements. The JSON shapes
// are the Now API's.
package now

import (
	"context"
	"time"
)

// Track is what a player plays: a song, a podcast episode, an ad or
// someone talking. Art is a public picture address or a data: address; Link
// opens it on the network.
type Track struct {
	ID         string   `json:"id,omitempty"`
	Kind       string   `json:"kind,omitempty"` // "track" (the default), "episode", "ad", "talk"
	Title      string   `json:"title"`
	Artists    []string `json:"artists,omitempty"`
	Album      string   `json:"album,omitempty"`
	DurationMs int64    `json:"durationMs,omitempty"`
	// AudioMs is the length of the song's own recording when the track is
	// a video of it; its lyrics are looked up by both lengths.
	AudioMs int64  `json:"audioMs,omitempty"`
	Art     string `json:"art,omitempty"`
	Link    string `json:"link,omitempty"`
	ISRC    string `json:"isrc,omitempty"`
	// Lyrics are the source's own; without them lirik looks them up.
	Lyrics *Lyrics `json:"lyrics,omitempty"`
}

// Sung tells tracks whose lyrics are worth looking up: songs, not
// episodes, ads or someone talking.
func (t Track) Sung() bool { return t.Kind == "" || t.Kind == "track" }

// Lyrics of one track. Synced lines carry the time they are sung at; plain
// lines all have AtMs 0. An instrumental has no lines.
type Lyrics struct {
	Synced       bool   `json:"synced"`
	Instrumental bool   `json:"instrumental,omitempty"`
	Lines        []Line `json:"lines"`
	Source       string `json:"source,omitempty"`
	// Origin is how they reached lirik: "player" (the source's own),
	// "lookup" (lirik found them) or "manual" (given through the API).
	Origin string `json:"origin,omitempty"`
	// URL is where they can be read: the record they came from.
	URL string `json:"url,omitempty"`
	// Record names that record ("#123 · Artist, Title, 3:41") and Match
	// says what it was matched on.
	Record string    `json:"record,omitempty"`
	Match  string    `json:"match,omitempty"`
	Note   string    `json:"note,omitempty"`
	At     time.Time `json:"at,omitzero"`
	// Extras are what lirik made of the words: the song's language, what
	// it is about, and each line's translation, reading and notes. They
	// are made on request, only with a provider set up.
	Extras *Extras `json:"extras,omitempty"`
}

// Line is one sung line; its extras come with the lyrics' Extras.
type Line struct {
	AtMs int64  `json:"at"`
	Text string `json:"text"`
	LineExtras
}

// LineExtras are one line's extras: its language (ISO 639-1), the line in
// the extras' language (empty when already in it), how it is said (IPA,
// and respelled for an English reader or romanized from another script),
// a note on what a translation loses, and the part of the song it is in.
type LineExtras struct {
	Lang        string `json:"lang,omitempty"`
	Translation string `json:"translation,omitempty"`
	IPA         string `json:"ipa,omitempty"`
	Respell     string `json:"respell,omitempty"`
	Note        string `json:"note,omitempty"`
	Section     string `json:"section,omitempty"`
}

// Extras are made once per set of words and kept. State is "making",
// "ready" or "failed"; the rest is about the song as a whole. Lang is
// what translations are in; By is the model that made them, or who gave
// them (Own).
type Extras struct {
	State      string    `json:"state"`
	Lang       string    `json:"lang,omitempty"`
	Language   string    `json:"language,omitempty"`
	Languages  []string  `json:"languages,omitempty"`
	Title      string    `json:"title,omitempty"`
	About      string    `json:"about,omitempty"`
	Background string    `json:"background,omitempty"`
	Themes     []string  `json:"themes,omitempty"`
	Mood       string    `json:"mood,omitempty"`
	Explicit   bool      `json:"explicit,omitempty"`
	Original   *Original `json:"original,omitempty"`
	By         string    `json:"by,omitempty"`
	Own        bool      `json:"own,omitempty"`
	Error      string    `json:"error,omitempty"`
	At         time.Time `json:"at,omitzero"`
}

// Original is the song another one covers, adapts or translates.
type Original struct {
	Title    string `json:"title"`
	Artist   string `json:"artist,omitempty"`
	Language string `json:"language,omitempty"`
	Note     string `json:"note,omitempty"`
}

// Session is one player on one device. ID is stable for as long as the
// device plays. PositionMs is where the track was at At, which is when the
// player said so, not when it was passed on. Can names the ops it takes now.
type Session struct {
	ID         string    `json:"id"`
	Player     string    `json:"player"`
	Device     string    `json:"device,omitempty"`
	DeviceKind string    `json:"deviceKind,omitempty"` // computer, phone, speaker, tv, car, other
	Track      Track     `json:"track"`
	Playing    bool      `json:"playing"`
	PositionMs int64     `json:"positionMs"`
	At         time.Time `json:"at"`
	Volume     *int      `json:"volume,omitempty"` // 0 to 100
	Shuffle    *bool     `json:"shuffle,omitempty"`
	Repeat     string    `json:"repeat,omitempty"` // off, all, one
	From       *From     `json:"from,omitempty"`
	Can        []Op      `json:"can"`
}

// From is what the track plays from: an album, a playlist, an artist.
type From struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	Link string `json:"link,omitempty"`
}

type Op string

const (
	Play     Op = "play"
	Pause    Op = "pause"
	Next     Op = "next"
	Previous Op = "previous"
	Seek     Op = "seek"
	Volume   Op = "volume"
	Shuffle  Op = "shuffle"
	Repeat   Op = "repeat"
)

// Command is one control: PositionMs with seek, Volume with volume,
// Shuffle with shuffle, Repeat (off, all, one) with repeat.
type Command struct {
	Op         Op     `json:"op"`
	PositionMs int64  `json:"positionMs,omitempty"`
	Volume     int    `json:"volume,omitempty"`
	Shuffle    bool   `json:"shuffle,omitempty"`
	Repeat     string `json:"repeat,omitempty"`
}

// Source is a player network lirik reads: Spotify, a TV, a phone, a web
// page. It is made with a report function (see package source) and reports
// every session it has through it, whole each time and again after every
// start, when something changes and often enough to correct drift; an empty
// list says nothing plays. Run returns when ctx ends or the source cannot go
// on.
type Source interface {
	Run(ctx context.Context) error
}

// Refresher asks a source for a report now (a screen showing the player
// opened, a command went through elsewhere); it may return before the
// report comes.
type Refresher interface {
	Refresh(ctx context.Context) error
}

// Controller runs one command on a session and reports the state after it
// as usual; it returns once the network took it.
type Controller interface {
	Control(ctx context.Context, session string, c Command) error
}

// SearchTrack is a track returned by a source's search or playback queue.
type SearchTrack struct {
	URI        string   `json:"uri"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Artists    []string `json:"artists"`
	Album      string   `json:"album,omitempty"`
	DurationMs int64    `json:"durationMs"`
	Art        string   `json:"art,omitempty"`
	Explicit   bool     `json:"explicit,omitempty"`
	HasLyrics  bool     `json:"hasLyrics,omitempty"`
	Synced     bool     `json:"synced,omitempty"`
}

// Queuer is a source that can search tracks and manage a playback queue.
type Queuer interface {
	Search(ctx context.Context, query string, limit int) ([]SearchTrack, error)
	Queue(ctx context.Context) ([]SearchTrack, error)
	Enqueue(ctx context.Context, uri string) error
}

// WebPlayer is a source that can supply a browser playback SDK with a
// short-lived access token and transfer playback to that browser device.
type WebPlayer interface {
	WebToken(ctx context.Context) (token string, expires time.Time, err error)
	Transfer(ctx context.Context, deviceID string, play bool) error
}

// Problems a user can mark lyrics with.
const (
	Missing = "missing"
	Words   = "words"
	Timing  = "timing"
	Other   = "other"
)

// Flag is a song on the lyrics list: lyrics to find or fix. Problem is one
// of the problems above. By is who put it there: the user, or "lirik" for a
// song played a while that had none. Shown is what the lyrics were then,
// without their lines; AtMs where in the track, when given. ResolvedAt is
// nil while it is open.
type Flag struct {
	ID         int64      `json:"id"`
	Title      string     `json:"title"`
	Artist     string     `json:"artist,omitempty"`
	Album      string     `json:"album,omitempty"`
	DurationMs int64      `json:"durationMs,omitempty"`
	AudioMs    int64      `json:"audioMs,omitempty"`
	Link       string     `json:"link,omitempty"`
	Player     string     `json:"player,omitempty"`
	Problem    string     `json:"problem"`
	Note       string     `json:"note,omitempty"`
	AtMs       *int64     `json:"atMs,omitempty"`
	Shown      *Lyrics    `json:"shown,omitempty"`
	By         string     `json:"by,omitempty"`
	At         time.Time  `json:"at"`
	ResolvedAt *time.Time `json:"resolvedAt,omitempty"`
	ResolvedBy string     `json:"resolvedBy,omitempty"`
	Resolution string     `json:"resolution,omitempty"`
}
