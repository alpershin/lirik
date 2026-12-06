package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/zcag/lirik/extras"
	"github.com/zcag/lirik/now"
)

// Extras are the extras kept under key, and whether they were given
// rather than made.
func (s *Store) Extras(ctx context.Context, key string) (*extras.Made, bool, error) {
	var body string
	var own bool
	err := s.r.QueryRowContext(ctx, `SELECT extras, own FROM lyrics_extras WHERE key = ?`, key).Scan(&body, &own)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	m := &extras.Made{}
	if err := json.Unmarshal([]byte(body), m); err != nil {
		return nil, false, nil
	}
	return m, own, nil
}

// PutExtras keeps m under key; made extras never replace given ones.
func (s *Store) PutExtras(ctx context.Context, key, title, artist string, m *extras.Made, own bool, at time.Time) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = s.w.ExecContext(ctx, `INSERT INTO lyrics_extras (key, title, artist, extras, own, made_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET title = excluded.title, artist = excluded.artist, extras = excluded.extras, own = excluded.own, made_at = excluded.made_at
		WHERE excluded.own OR NOT lyrics_extras.own`, key, title, artist, string(b), own, ms(at))
	return err
}

func (s *Store) DropExtras(ctx context.Context, key string) error {
	_, err := s.w.ExecContext(ctx, `DELETE FROM lyrics_extras WHERE key = ?`, key)
	return err
}

// ExtrasSong is a song with extras kept: Key names its words, Song what is
// known of it as a whole, Lines how many distinct lines it has.
type ExtrasSong struct {
	Key    string     `json:"key"`
	Title  string     `json:"title"`
	Artist string     `json:"artist,omitempty"`
	Lines  int        `json:"lines"`
	Song   now.Extras `json:"song"`
}

// ExtrasSongs are every song with extras kept, the newest first, without
// their lines.
func (s *Store) ExtrasSongs(ctx context.Context) ([]ExtrasSong, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT key, title, artist, extras FROM lyrics_extras ORDER BY made_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExtrasSong{}
	for rows.Next() {
		var e ExtrasSong
		var body string
		if err := rows.Scan(&e.Key, &e.Title, &e.Artist, &body); err != nil {
			return nil, err
		}
		var m extras.Made
		if json.Unmarshal([]byte(body), &m) != nil {
			continue
		}
		e.Song, e.Lines = m.Song, len(m.Lines)
		out = append(out, e)
	}
	return out, rows.Err()
}
