package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/zcag/lirik/extras"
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
