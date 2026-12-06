package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zcag/lirik/lyrics"
	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/store"
)

// wisp reads a Wisp Inbox data folder: its database, read only, and the
// key that seals its accounts' secrets.
type wisp struct {
	db   *sql.DB
	aead cipher.AEAD
}

func openWisp(dir string) (*wisp, error) {
	key, err := os.ReadFile(filepath.Join(dir, "secret.key"))
	if err != nil {
		return nil, err
	}
	k, err := hkdf.Key(sha256.New, []byte(strings.TrimSpace(string(key))), nil, "inbox account secrets v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "wisp.db")+"?mode=ro&_pragma=busy_timeout(10000)")
	return &wisp{db, aead}, err
}

func (w *wisp) kv(account int64, key string) (string, bool) {
	var v string
	if w.db.QueryRow(`SELECT value FROM account_kv WHERE account_id = ? AND key = ?`, account, key).Scan(&v) != nil {
		return "", false
	}
	rest, ok := strings.CutPrefix(v, "enc:v1:")
	if !ok {
		return v, true
	}
	b, err := base64.RawStdEncoding.DecodeString(rest)
	if err != nil || len(b) < w.aead.NonceSize() {
		return "", false
	}
	n := w.aead.NonceSize()
	p, err := w.aead.Open(nil, b[:n], b[n:], []byte(fmt.Sprintf("kv:%d:%s", account, key)))
	return string(p), err == nil
}

var wispKinds = map[string]string{"spotify": "spotify", "youtubetv": "youtubetv", "player": "player", "phone": "player"}

// importWisp copies what Wisp's Now playing kept into lirik: the Spotify,
// YouTube on TV and web player accounts with their sign-ins, the lyrics
// given, the lyrics flags and every play. Run it once, on an empty lirik.
func importWisp(ctx context.Context, st *store.Store, dir string) error {
	w, err := openWisp(dir)
	if err != nil {
		return err
	}
	defer w.db.Close()
	if srcs, err := st.Sources(ctx); err != nil || len(srcs) > 0 {
		return errors.Join(err, errors.New("lirik already has sources: import into an empty one"))
	}
	rows, err := w.db.Query(`SELECT id, channel, label FROM accounts WHERE channel IN ('spotify', 'youtubetv', 'player') AND enabled = 1 ORDER BY id`)
	if err != nil {
		return err
	}
	type account struct {
		id             int64
		channel, label string
	}
	var accounts []account
	for rows.Next() {
		var a account
		rows.Scan(&a.id, &a.channel, &a.label)
		accounts = append(accounts, a)
	}
	rows.Close()
	sources := map[int64]int64{}
	for _, a := range accounts {
		id, err := st.AddSource(ctx, wispKinds[a.channel], a.label, "{}")
		if err != nil {
			return err
		}
		sources[a.id] = id
		keys := map[string][]string{"spotify": {"setup", "token"}, "youtubetv": {"screen"}, "player": {"hookSecret"}}[a.channel]
		for _, k := range keys {
			if v, ok := w.kv(a.id, k); ok {
				if err := st.KV(id).Set(ctx, k, v); err != nil {
					return err
				}
			}
		}
		fmt.Printf("source %d: %s %q from account %d\n", id, wispKinds[a.channel], a.label, a.id)
	}

	n, err := copyOwn(ctx, w, st)
	if err != nil {
		return err
	}
	fmt.Printf("lyrics given: %d\n", n)
	if n, err = copyFlags(ctx, w, st); err != nil {
		return err
	}
	fmt.Printf("lyrics list entries: %d\n", n)
	if n, err = copyPlays(ctx, w, st, sources); err != nil {
		return err
	}
	fmt.Printf("plays: %d\n", n)
	var share string
	if w.db.QueryRow(`SELECT value FROM settings WHERE key = 'player.share'`).Scan(&share) == nil && share != "" {
		if err := st.SetSetting(ctx, "share", share); err != nil {
			return err
		}
		fmt.Println("public page: on, with its passcodes")
	}
	return nil
}

func copyOwn(ctx context.Context, w *wisp, st *store.Store) (int, error) {
	rows, err := w.db.Query(`SELECT title, artist, duration_ms, lyrics FROM lyrics_manual ORDER BY set_at`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var o store.Own
		var body string
		if err := rows.Scan(&o.Title, &o.Artist, &o.DurationMs, &body); err != nil {
			return n, err
		}
		o.Lyrics = &now.Lyrics{}
		if json.Unmarshal([]byte(body), o.Lyrics) != nil {
			continue
		}
		k := lyrics.Key(lyrics.Query{Title: o.Title, Artist: o.Artist, DurationMs: o.DurationMs})
		if err := st.PutOwnLyrics(ctx, k, o); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}

func copyFlags(ctx context.Context, w *wisp, st *store.Store) (int, error) {
	rows, err := w.db.Query(`SELECT title, artist, album, duration_ms, audio_ms, link, player, problem, note, at_ms, shown, flagged_by, flagged_at,
		resolved_at, resolved_by, resolution FROM lyrics_flags ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var f now.Flag
		var atMs, resolved sql.NullInt64
		var shown sql.NullString
		var at int64
		if err := rows.Scan(&f.Title, &f.Artist, &f.Album, &f.DurationMs, &f.AudioMs, &f.Link, &f.Player, &f.Problem, &f.Note, &atMs, &shown, &f.By, &at,
			&resolved, &f.ResolvedBy, &f.Resolution); err != nil {
			return n, err
		}
		if atMs.Valid {
			f.AtMs = &atMs.Int64
		}
		if shown.Valid {
			f.Shown = &now.Lyrics{}
			json.Unmarshal([]byte(shown.String), f.Shown)
		}
		f.At = time.Unix(at, 0)
		id, err := st.PutFlag(ctx, f)
		if err != nil {
			return n, err
		}
		if resolved.Valid {
			if err := st.ResolveFlags(ctx, f.ResolvedBy, f.Resolution, time.Unix(resolved.Int64, 0), id); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, rows.Err()
}

func copyPlays(ctx context.Context, w *wisp, st *store.Store, sources map[int64]int64) (int, error) {
	rows, err := w.db.Query(`SELECT account_id, channel, session, player, device, device_kind, track_id, kind, title, artists, album, duration_ms, audio_ms,
		isrc, link, art, from_kind, from_name, from_link, shuffle, repeat, volume, started_at, last_seen_at, ended_at, listened_ms, start_position_ms,
		max_position_ms, pauses, seeks FROM plays ORDER BY started_at, id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var p store.Play
		var account int64
		var channel, artists string
		var started, seen int64
		var ended, volume sql.NullInt64
		var shuffle sql.NullBool
		if err := rows.Scan(&account, &channel, &p.Session, &p.Player, &p.Device, &p.DeviceKind, &p.TrackID, &p.Kind, &p.Title, &artists, &p.Album,
			&p.DurationMs, &p.AudioMs, &p.ISRC, &p.Link, &p.Art, &p.FromKind, &p.FromName, &p.FromLink, &shuffle, &p.Repeat, &volume,
			&started, &seen, &ended, &p.ListenedMs, &p.StartPositionMs, &p.MaxPositionMs, &p.Pauses, &p.Seeks); err != nil {
			return n, err
		}
		json.Unmarshal([]byte(artists), &p.Artists)
		p.SourceID, p.SourceKind = sources[account], wispKinds[channel]
		if p.SourceKind == "" {
			p.SourceKind = channel
		}
		if strings.HasPrefix(p.Art, "data:") {
			p.Art = ""
		}
		p.StartedAt, p.LastSeenAt = time.UnixMilli(started), time.UnixMilli(seen)
		if ended.Valid {
			e := time.UnixMilli(ended.Int64)
			p.EndedAt = &e
		} else {
			p.EndedAt = &p.LastSeenAt
		}
		if shuffle.Valid {
			p.Shuffle = &shuffle.Bool
		}
		if volume.Valid {
			v := int(volume.Int64)
			p.Volume = &v
		}
		if err := st.SavePlay(ctx, &p); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}
