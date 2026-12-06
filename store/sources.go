package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// Source is one player network the user connected: its kind (spotify,
// youtubetv, hook, ...), a label, and its setup, which is sealed.
type Source struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Label     string    `json:"label"`
	Config    string    `json:"-"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
}

func srcAAD(id int64) string            { return fmt.Sprintf("source:%d", id) }
func kvAAD(id int64, key string) string { return fmt.Sprintf("kv:%d:%s", id, key) }

func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, kind, label, config, enabled, created_at FROM sources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var src Source
		var at int64
		if err := rows.Scan(&src.ID, &src.Kind, &src.Label, &src.Config, &src.Enabled, &at); err != nil {
			return nil, err
		}
		src.CreatedAt = fromMs(at)
		if src.Config, err = s.open(src.Config, srcAAD(src.ID)); err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *Store) Source(ctx context.Context, id int64) (Source, error) {
	all, err := s.Sources(ctx)
	if err != nil {
		return Source{}, err
	}
	for _, src := range all {
		if src.ID == id {
			return src, nil
		}
	}
	return Source{}, ErrNotFound
}

func (s *Store) AddSource(ctx context.Context, kind, label, config string) (int64, error) {
	var id int64
	err := s.tx(ctx, func(t *sql.Tx) error {
		if err := t.QueryRowContext(ctx, `INSERT INTO sources (kind, label, created_at) VALUES (?, ?, ?) RETURNING id`, kind, label, ms(time.Now())).Scan(&id); err != nil {
			return err
		}
		_, err := t.ExecContext(ctx, `UPDATE sources SET config = ? WHERE id = ?`, s.seal(config, srcAAD(id)), id)
		return err
	})
	return id, err
}

func (s *Store) UpdateSource(ctx context.Context, id int64, label, config *string, enabled *bool) error {
	return s.tx(ctx, func(t *sql.Tx) error {
		if label != nil {
			if _, err := t.ExecContext(ctx, `UPDATE sources SET label = ? WHERE id = ?`, *label, id); err != nil {
				return err
			}
		}
		if config != nil {
			if _, err := t.ExecContext(ctx, `UPDATE sources SET config = ? WHERE id = ?`, s.seal(*config, srcAAD(id)), id); err != nil {
				return err
			}
		}
		if enabled != nil {
			if _, err := t.ExecContext(ctx, `UPDATE sources SET enabled = ? WHERE id = ?`, *enabled, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) RemoveSource(ctx context.Context, id int64) error {
	_, err := s.w.ExecContext(ctx, `DELETE FROM sources WHERE id = ?`, id)
	return err
}

// KV is one source's own sealed values: tokens, cursors.
type KV struct {
	s  *Store
	id int64
}

func (s *Store) KV(id int64) KV { return KV{s, id} }

func (kv KV) Get(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := kv.s.r.QueryRowContext(ctx, `SELECT value FROM source_kv WHERE source_id = ? AND key = ?`, kv.id, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	v, err = kv.s.open(v, kvAAD(kv.id, key))
	return v, err == nil, err
}

func (kv KV) Set(ctx context.Context, key, value string) error {
	_, err := kv.s.w.ExecContext(ctx, `INSERT INTO source_kv (source_id, key, value) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET value = excluded.value`,
		kv.id, key, kv.s.seal(value, kvAAD(kv.id, key)))
	return err
}

func (kv KV) Delete(ctx context.Context, key string) error {
	_, err := kv.s.w.ExecContext(ctx, `DELETE FROM source_kv WHERE source_id = ? AND key = ?`, kv.id, key)
	return err
}

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return s.open(v, "setting:"+key)
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	if value == "" {
		_, err := s.w.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
		return err
	}
	_, err := s.w.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT DO UPDATE SET value = excluded.value`, key, s.seal(value, "setting:"+key))
	return err
}

// Token is an API token's record; the token itself is shown once, when
// made, and only its hash is kept.
type Token struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"createdAt"`
	UsedAt    *time.Time `json:"usedAt,omitempty"`
}

func tokenHash(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

func (s *Store) NewToken(ctx context.Context, name string) (string, error) {
	b := make([]byte, 24)
	rand.Read(b)
	tok := "lirik_" + hex.EncodeToString(b)
	_, err := s.w.ExecContext(ctx, `INSERT INTO tokens (name, hash, created_at) VALUES (?, ?, ?)`, name, tokenHash(tok), ms(time.Now()))
	return tok, err
}

// CheckToken is the name of the token tok, marking it used.
func (s *Store) CheckToken(ctx context.Context, tok string) (string, bool) {
	var id int64
	var name string
	if err := s.r.QueryRowContext(ctx, `SELECT id, name FROM tokens WHERE hash = ?`, tokenHash(tok)).Scan(&id, &name); err != nil {
		return "", false
	}
	s.w.ExecContext(ctx, `UPDATE tokens SET used_at = ? WHERE id = ?`, ms(time.Now()), id)
	return name, true
}

func (s *Store) Tokens(ctx context.Context) ([]Token, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, name, created_at, used_at FROM tokens ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Token
	for rows.Next() {
		var t Token
		var at int64
		var used sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &at, &used); err != nil {
			return nil, err
		}
		t.CreatedAt, t.UsedAt = fromMs(at), fromNullMs(used)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) RemoveToken(ctx context.Context, id int64) error {
	_, err := s.w.ExecContext(ctx, `DELETE FROM tokens WHERE id = ?`, id)
	return err
}
