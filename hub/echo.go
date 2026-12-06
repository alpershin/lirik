package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source"
)

// Echo is one session a hook source's player reported, as lirik shows it:
// the lyrics that won (the user's own over the player's), their state, the
// cover's colour and its entry on the lyrics list. The answer to a report
// carries them, so a player shows what lirik shows without a token.
type Echo struct {
	ID          string      `json:"id"`
	TrackID     string      `json:"trackId"`
	Lyrics      *now.Lyrics `json:"lyrics,omitempty"`
	LyricsState string      `json:"lyricsState"`
	ArtColor    string      `json:"artColor,omitempty"`
	LyricsFlag  *now.Flag   `json:"lyricsFlag,omitempty"`
}

func (h *Hub) echo(id int64, ids []string) []Echo {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []Echo{}
	r := h.running[id]
	if r == nil {
		return out
	}
	for _, s := range h.held[id] {
		if slices.Contains(ids, s.ID) {
			p := h.playing(r.src, s)
			out = append(out, Echo{ID: s.ID, TrackID: s.Track.ID, Lyrics: p.Lyrics, LyricsState: p.LyricsState, ArtColor: p.ArtColor, LyricsFlag: p.LyricsFlag})
		}
	}
	return out
}

// hookFlag is a player putting one of its sessions (Session is its own
// id) on the lyrics list, or taking it off when Clear.
type hookFlag struct {
	Session string `json:"session"`
	Clear   bool   `json:"clear"`
	FlagRequest
}

// answer runs a report through hk and answers it with the commands for its
// player and its sessions as lirik shows them. A report that waits is
// answered early when what lirik shows for them changes, so the player has
// it at once. A report's flagLyrics is taken after the wait read what was
// shown, so the answer brings the entry back at once.
func (h *Hub) answer(ctx context.Context, id int64, hk source.Hook, body []byte) (any, error) {
	var asked struct {
		Wait     float64 `json:"waitS"`
		Sessions []struct {
			ID    string `json:"id"`
			Track struct {
				Title string `json:"title"`
			} `json:"track"`
		} `json:"sessions"`
		Flag   *hookFlag `json:"flagLyrics"`
		Extras []string  `json:"makeExtras"`
	}
	json.Unmarshal(body, &asked)
	var ids []string
	for _, s := range asked.Sessions {
		if s.ID != "" {
			ids = append(ids, s.ID)
		}
	}
	for _, s := range asked.Sessions {
		if slices.Contains(asked.Extras, s.ID) {
			h.makeSessionExtras(id, s.ID, s.Track.Title)
		}
	}
	flag := func() {
		if asked.Flag != nil {
			if err := h.hookFlag(ctx, id, *asked.Flag); err != nil {
				h.Log.Warn("hook: flag lyrics", "err", err)
			}
		}
	}
	if asked.Wait <= 0 || len(ids) == 0 {
		flag()
		return hk.Post(ctx, body)
	}
	changes, unsub := h.Subscribe()
	defer unsub()
	before, _ := json.Marshal(h.echo(id, ids))
	flag()
	wait, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		out any
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := hk.Post(wait, body)
		done <- result{out, err}
	}()
	for {
		select {
		case res := <-done:
			if res.err != nil {
				return nil, res.err
			}
			return withEcho(res.out, h.echo(id, ids), h.Extras != nil), nil
		case <-changes:
			if b, _ := json.Marshal(h.echo(id, ids)); string(b) != string(before) {
				cancel()
			}
		}
	}
}

func withEcho(out any, echo []Echo, extras bool) map[string]any {
	m := map[string]any{}
	if out != nil {
		b, _ := json.Marshal(out)
		json.Unmarshal(b, &m)
	}
	if _, ok := m["commands"]; !ok {
		m["commands"] = []any{}
	}
	m["sessions"] = echo
	if extras {
		m["extras"] = true
	}
	return m
}

func (h *Hub) hookFlag(ctx context.Context, id int64, f hookFlag) error {
	h.mu.Lock()
	i := slices.IndexFunc(h.held[id], func(s now.Session) bool { return s.ID == f.Session })
	var player string
	if i >= 0 {
		player = h.held[id][i].Player
	}
	h.mu.Unlock()
	if i < 0 {
		return fmt.Errorf("%w: session %q is not playing", ErrInvalid, f.Session)
	}
	f.FlagRequest.Session = fmt.Sprintf("%d:%s", id, f.Session)
	by := cmp.Or(player, "a player")
	if f.Clear {
		return h.Unflag(ctx, f.FlagRequest.Song, "", by)
	}
	_, err := h.Flag(ctx, f.FlagRequest, by)
	return err
}
