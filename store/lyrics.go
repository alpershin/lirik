package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/zcag/lirik/now"
)

// Lyrics is what the last lookup of key found, nil when it found none; ok
// is false when the track was never looked up.
func (s *Store) Lyrics(ctx context.Context, key string) (l *now.Lyrics, at time.Time, ok bool, err error) {
	var body sql.NullString
	var t int64
	err = s.r.QueryRowContext(ctx, `SELECT lyrics, fetched_at FROM lyrics WHERE key = ?`, key).Scan(&body, &t)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, at, false, nil
	}
	if err != nil {
		return nil, at, false, err
	}
	if body.Valid {
		l = &now.Lyrics{}
		if json.Unmarshal([]byte(body.String), l) != nil {
			return nil, at, false, nil
		}
	}
	return l, fromMs(t), true, nil
}

func (s *Store) PutLyrics(ctx context.Context, key string, l *now.Lyrics, at time.Time) error {
	var body any
	if l != nil {
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		body = string(b)
	}
	_, err := s.w.ExecContext(ctx, `INSERT INTO lyrics (key, lyrics, fetched_at) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET lyrics = excluded.lyrics, fetched_at = excluded.fetched_at`,
		key, body, ms(at))
	return err
}

// Own is lyrics the user gave for a song: they win over the player's and a
// lookup, and never expire.
// Album, AudioMs, Link and Player are where the song was heard, when
// known.
type Own struct {
	Title, Artist, Album string
	DurationMs, AudioMs  int64
	Link, Player         string
	Lyrics               *now.Lyrics
}

func (s *Store) OwnLyrics(ctx context.Context) (map[string]Own, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT key, title, artist, album, duration_ms, audio_ms, link, player, lyrics FROM lyrics_own`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Own{}
	for rows.Next() {
		var k, body string
		var o Own
		if err := rows.Scan(&k, &o.Title, &o.Artist, &o.Album, &o.DurationMs, &o.AudioMs, &o.Link, &o.Player, &body); err != nil {
			return nil, err
		}
		o.Lyrics = &now.Lyrics{}
		if json.Unmarshal([]byte(body), o.Lyrics) == nil {
			out[k] = o
		}
	}
	return out, rows.Err()
}

// PutOwnLyrics keeps o under key, dropping the rows in drop first.
func (s *Store) PutOwnLyrics(ctx context.Context, key string, o Own, drop ...string) error {
	b, err := json.Marshal(o.Lyrics)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(t *sql.Tx) error {
		if err := dropOwn(ctx, t, drop); err != nil {
			return err
		}
		_, err := t.ExecContext(ctx, `INSERT INTO lyrics_own (key, title, artist, album, duration_ms, audio_ms, link, player, lyrics, set_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO UPDATE SET title = excluded.title, artist = excluded.artist, album = excluded.album, duration_ms = excluded.duration_ms,
			audio_ms = excluded.audio_ms, link = excluded.link, player = excluded.player, lyrics = excluded.lyrics, set_at = excluded.set_at`,
			key, o.Title, o.Artist, o.Album, o.DurationMs, o.AudioMs, o.Link, o.Player, string(b), ms(time.Now()))
		return err
	})
}

// HeardOwn notes where the song under key was heard.
func (s *Store) HeardOwn(ctx context.Context, key string, o Own) error {
	_, err := s.w.ExecContext(ctx, `UPDATE lyrics_own SET album = ?, audio_ms = ?, link = ?, player = ? WHERE key = ?`, o.Album, o.AudioMs, o.Link, o.Player, key)
	return err
}

func (s *Store) DropOwnLyrics(ctx context.Context, keys ...string) error {
	return s.tx(ctx, func(t *sql.Tx) error { return dropOwn(ctx, t, keys) })
}

func dropOwn(ctx context.Context, t *sql.Tx, keys []string) error {
	for _, k := range keys {
		if _, err := t.ExecContext(ctx, `DELETE FROM lyrics_own WHERE key = ?`, k); err != nil {
			return err
		}
	}
	return nil
}

const listCols = `id, title, artist, album, duration_ms, audio_ms, link, player, problem, note, at_ms, shown, by, at, resolved_at, resolved_by, resolution`

// List is the lyrics list, open entries only unless all, newest first.
func (s *Store) List(ctx context.Context, all bool) ([]now.Flag, error) {
	q := `SELECT ` + listCols + ` FROM lyrics_list`
	if !all {
		q += ` WHERE resolved_at IS NULL`
	}
	rows, err := s.r.QueryContext(ctx, q+` ORDER BY at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []now.Flag{}
	for rows.Next() {
		var f now.Flag
		var atMs, resolved sql.NullInt64
		var shown sql.NullString
		var at int64
		if err := rows.Scan(&f.ID, &f.Title, &f.Artist, &f.Album, &f.DurationMs, &f.AudioMs, &f.Link, &f.Player, &f.Problem, &f.Note,
			&atMs, &shown, &f.By, &at, &resolved, &f.ResolvedBy, &f.Resolution); err != nil {
			return nil, err
		}
		if atMs.Valid {
			f.AtMs = &atMs.Int64
		}
		if shown.Valid {
			f.Shown = &now.Lyrics{}
			if json.Unmarshal([]byte(shown.String), f.Shown) != nil {
				f.Shown = nil
			}
		}
		f.At, f.ResolvedAt = fromMs(at), fromNullMs(resolved)
		out = append(out, f)
	}
	return out, rows.Err()
}

// PutFlag adds f to the list, or changes entry f.ID.
func (s *Store) PutFlag(ctx context.Context, f now.Flag) (int64, error) {
	var shown any
	if f.Shown != nil {
		b, _ := json.Marshal(f.Shown)
		shown = string(b)
	}
	if f.ID != 0 {
		_, err := s.w.ExecContext(ctx, `UPDATE lyrics_list SET problem = ?, note = ?, at_ms = ?, shown = ?, by = ?, at = ? WHERE id = ?`,
			f.Problem, f.Note, f.AtMs, shown, f.By, ms(f.At), f.ID)
		return f.ID, err
	}
	var id int64
	err := s.w.QueryRowContext(ctx, `INSERT INTO lyrics_list (title, artist, album, duration_ms, audio_ms, link, player, problem, note, at_ms, shown, by, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		f.Title, f.Artist, f.Album, f.DurationMs, f.AudioMs, f.Link, f.Player, f.Problem, f.Note, f.AtMs, shown, f.By, ms(f.At)).Scan(&id)
	return id, err
}

func (s *Store) ResolveFlags(ctx context.Context, by, resolution string, at time.Time, ids ...int64) error {
	return s.tx(ctx, func(t *sql.Tx) error {
		for _, id := range ids {
			if _, err := t.ExecContext(ctx, `UPDATE lyrics_list SET resolved_at = ?, resolved_by = ?, resolution = ? WHERE id = ? AND resolved_at IS NULL`,
				ms(at), by, strings.TrimSpace(resolution), id); err != nil {
				return err
			}
		}
		return nil
	})
}
