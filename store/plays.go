package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// Play is one track played in one session: what it was, where from, and
// how it was listened to. ListenedMs counts only time spent playing.
type Play struct {
	ID              int64      `json:"id"`
	SourceID        int64      `json:"sourceId"`
	SourceKind      string     `json:"sourceKind"`
	Session         string     `json:"session"`
	Player          string     `json:"player"`
	Device          string     `json:"device,omitempty"`
	DeviceKind      string     `json:"deviceKind,omitempty"`
	TrackID         string     `json:"trackId,omitempty"`
	Kind            string     `json:"kind"`
	Title           string     `json:"title"`
	Artists         []string   `json:"artists"`
	Album           string     `json:"album,omitempty"`
	DurationMs      int64      `json:"durationMs,omitempty"`
	AudioMs         int64      `json:"audioMs,omitempty"`
	ISRC            string     `json:"isrc,omitempty"`
	Link            string     `json:"link,omitempty"`
	Art             string     `json:"art,omitempty"`
	FromKind        string     `json:"fromKind,omitempty"`
	FromName        string     `json:"fromName,omitempty"`
	FromLink        string     `json:"fromLink,omitempty"`
	Shuffle         *bool      `json:"shuffle,omitempty"`
	Repeat          string     `json:"repeat,omitempty"`
	Volume          *int       `json:"volume,omitempty"`
	StartedAt       time.Time  `json:"startedAt"`
	LastSeenAt      time.Time  `json:"lastSeenAt"`
	EndedAt         *time.Time `json:"endedAt,omitempty"`
	ListenedMs      int64      `json:"listenedMs"`
	StartPositionMs int64      `json:"startPositionMs"`
	MaxPositionMs   int64      `json:"maxPositionMs"`
	Pauses          int        `json:"pauses"`
	Seeks           int        `json:"seeks"`
}

const playCols = `source_id, source_kind, session, player, device, device_kind, track_id, kind, title, artists, album,
	duration_ms, audio_ms, isrc, link, art, from_kind, from_name, from_link, shuffle, repeat, volume,
	started_at, last_seen_at, ended_at, listened_ms, start_position_ms, max_position_ms, pauses, seeks`

var playMarks = strings.TrimSuffix(strings.Repeat("?,", strings.Count(playCols, ",")+1), ",")

func (p *Play) args() []any {
	artists, _ := json.Marshal(p.Artists)
	if p.Artists == nil {
		artists = []byte("[]")
	}
	return []any{p.SourceID, p.SourceKind, p.Session, p.Player, p.Device, p.DeviceKind, p.TrackID, p.Kind, p.Title, string(artists), p.Album,
		p.DurationMs, p.AudioMs, p.ISRC, p.Link, p.Art, p.FromKind, p.FromName, p.FromLink, p.Shuffle, p.Repeat, p.Volume,
		ms(p.StartedAt), ms(p.LastSeenAt), msPtr(p.EndedAt), p.ListenedMs, p.StartPositionMs, p.MaxPositionMs, p.Pauses, p.Seeks}
}

func (s *Store) SavePlay(ctx context.Context, p *Play) error {
	if p.ID == 0 {
		return s.w.QueryRowContext(ctx, `INSERT INTO plays (`+playCols+`) VALUES (`+playMarks+`) RETURNING id`, p.args()...).Scan(&p.ID)
	}
	_, err := s.w.ExecContext(ctx, `UPDATE plays SET (`+playCols+`) = (`+playMarks+`) WHERE id = ?`, append(p.args(), p.ID)...)
	return err
}

// EndOpenPlays ends the plays a stopped lirik left open where they were
// last seen.
func (s *Store) EndOpenPlays(ctx context.Context) error {
	_, err := s.w.ExecContext(ctx, `UPDATE plays SET ended_at = last_seen_at WHERE ended_at IS NULL`)
	return err
}

// Plays are the plays started in [since, until), oldest first.
func (s *Store) Plays(ctx context.Context, since, until time.Time) ([]Play, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, `+playCols+` FROM plays WHERE started_at >= ? AND started_at < ? ORDER BY started_at, id`, ms(since), ms(until))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Play{}
	for rows.Next() {
		var p Play
		var artists string
		var started, seen int64
		var ended, volume sql.NullInt64
		var shuffle sql.NullBool
		if err := rows.Scan(&p.ID, &p.SourceID, &p.SourceKind, &p.Session, &p.Player, &p.Device, &p.DeviceKind, &p.TrackID, &p.Kind, &p.Title, &artists, &p.Album,
			&p.DurationMs, &p.AudioMs, &p.ISRC, &p.Link, &p.Art, &p.FromKind, &p.FromName, &p.FromLink, &shuffle, &p.Repeat, &volume,
			&started, &seen, &ended, &p.ListenedMs, &p.StartPositionMs, &p.MaxPositionMs, &p.Pauses, &p.Seeks); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(artists), &p.Artists)
		p.StartedAt, p.LastSeenAt, p.EndedAt = fromMs(started), fromMs(seen), fromNullMs(ended)
		if shuffle.Valid {
			p.Shuffle = &shuffle.Bool
		}
		if volume.Valid {
			v := int(volume.Int64)
			p.Volume = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Top is one song or artist with how often and how long it was played.
type Top struct {
	Title      string   `json:"title,omitempty"`
	Artists    []string `json:"artists,omitempty"`
	Artist     string   `json:"artist,omitempty"`
	Art        string   `json:"art,omitempty"`
	Plays      int      `json:"plays"`
	ListenedMs int64    `json:"listenedMs"`
}

// TopSongs are the songs listened to longest in [since, until).
func (s *Store) TopSongs(ctx context.Context, since, until time.Time, limit int) ([]Top, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT title, artists, max(art), count(*), sum(listened_ms) FROM plays
		WHERE started_at >= ? AND started_at < ? AND kind = 'track' AND listened_ms >= 30000
		GROUP BY lower(title), lower(artists) ORDER BY sum(listened_ms) DESC LIMIT ?`, ms(since), ms(until), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Top{}
	for rows.Next() {
		var t Top
		var artists string
		if err := rows.Scan(&t.Title, &artists, &t.Art, &t.Plays, &t.ListenedMs); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(artists), &t.Artists)
		out = append(out, t)
	}
	return out, rows.Err()
}

// TopArtists are the first artists listened to longest in [since, until).
func (s *Store) TopArtists(ctx context.Context, since, until time.Time, limit int) ([]Top, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT json_extract(artists, '$[0]') a, count(*), sum(listened_ms) FROM plays
		WHERE started_at >= ? AND started_at < ? AND kind = 'track' AND listened_ms >= 30000 AND a IS NOT NULL
		GROUP BY lower(a) ORDER BY sum(listened_ms) DESC LIMIT ?`, ms(since), ms(until), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Top{}
	for rows.Next() {
		var t Top
		if err := rows.Scan(&t.Artist, &t.Plays, &t.ListenedMs); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
