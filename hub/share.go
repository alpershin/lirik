package hub

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/store"
)

const shareKey = "share"

// ErrLocked is the public page asking for its passcode.
var (
	ErrLocked      = errors.New("locked")
	ErrShareOff    = fmt.Errorf("%w: the public page is off", store.ErrNotFound)
	ErrRateLimited = errors.New("too many tries")
)

// share is the public page while it is on: the bcrypt hashes of the
// passcode it asks for, of the one that opens its controls, and of the
// screen's (the controls and Spotify playing in that browser, for the
// party's TV), each if any.
type share struct {
	Hash    string `json:"hash,omitempty"`
	Control string `json:"control,omitempty"`
	Screen  string `json:"screen,omitempty"`
}

type shareState struct {
	mu     sync.Mutex
	tries  map[string][]time.Time
	loaded bool
	on     bool
	val    share
}

// ShareInfo is the public page as its owner sees it.
type ShareInfo struct {
	On       bool `json:"on"`
	Passcode bool `json:"passcode"`
	Controls bool `json:"controls"`
	Screen   bool `json:"screen"`
}

// ShareRequest turns the page on. Passcode, when given, replaces the one
// it asks for ("" asks for none); ControlPasscode the one that opens its
// controls ("" gives it none); ScreenPasscode the screen's.
type ShareRequest struct {
	Passcode        *string `json:"passcode,omitempty"`
	ControlPasscode *string `json:"controlPasscode,omitempty"`
	ScreenPasscode  *string `json:"screenPasscode,omitempty"`
}

func (h *Hub) shared(ctx context.Context) (share, bool, error) {
	h.share.mu.Lock()
	if h.share.loaded {
		sh, on := h.share.val, h.share.on
		h.share.mu.Unlock()
		return sh, on, nil
	}
	h.share.mu.Unlock()

	var sh share
	v, err := h.Store.Setting(ctx, shareKey)
	if err != nil {
		return sh, false, err
	}
	on := v != ""
	if on {
		if err := json.Unmarshal([]byte(v), &sh); err != nil {
			return sh, false, err
		}
	}
	h.share.mu.Lock()
	h.share.loaded, h.share.on, h.share.val = true, on, sh
	h.share.mu.Unlock()
	return sh, on, nil
}

func (h *Hub) cacheShare(on bool, sh share) {
	h.share.mu.Lock()
	h.share.loaded, h.share.on, h.share.val = true, on, sh
	h.share.mu.Unlock()
}

func (h *Hub) Share(ctx context.Context) (ShareInfo, error) {
	sh, on, err := h.shared(ctx)
	return ShareInfo{On: on, Passcode: sh.Hash != "", Controls: sh.Control != "", Screen: sh.Screen != ""}, err
}

func (h *Hub) SetShare(ctx context.Context, req ShareRequest) (ShareInfo, error) {
	sh, _, err := h.shared(ctx)
	if err != nil {
		return ShareInfo{}, err
	}
	set := func(dst *string, pin *string) error {
		if pin == nil {
			return nil
		}
		if *pin == "" {
			*dst = ""
			return nil
		}
		b, err := bcrypt.GenerateFromPassword([]byte(*pin), bcrypt.DefaultCost)
		*dst = string(b)
		return err
	}
	if err := set(&sh.Hash, req.Passcode); err != nil {
		return ShareInfo{}, err
	}
	if err := set(&sh.Control, req.ControlPasscode); err != nil {
		return ShareInfo{}, err
	}
	if err := set(&sh.Screen, req.ScreenPasscode); err != nil {
		return ShareInfo{}, err
	}
	b, _ := json.Marshal(sh)
	if err := h.Store.SetSetting(ctx, shareKey, string(b)); err != nil {
		return ShareInfo{}, err
	}
	h.cacheShare(true, sh)
	h.changed()
	return h.Share(ctx)
}

func (h *Hub) StopShare(ctx context.Context) error {
	if err := h.Store.SetSetting(ctx, shareKey, ""); err != nil {
		return err
	}
	h.cacheShare(false, share{})
	h.changed()
	return nil
}

// ShareInvite is what the owner's party screen puts in its QR code so that
// guests in the room skip the page's passcode: the key that opening it
// gives, "" while it asks for none. ErrShareOff while the page is off. It
// never gives the controls' key.
func (h *Hub) ShareInvite(ctx context.Context) (string, error) {
	sh, on, err := h.shared(ctx)
	if err != nil {
		return "", err
	}
	if !on {
		return "", ErrShareOff
	}
	return sh.key(), nil
}

func (sh share) key() string        { return derive("view", sh.Hash) }
func (sh share) controlKey() string { return derive("control", sh.Control) }
func (sh share) screenKey() string  { return derive("screen", sh.Screen) }

func derive(kind, hash string) string {
	if hash == "" {
		return ""
	}
	s := sha256.Sum256([]byte("lirik share " + kind + "\x00" + hash))
	return hex.EncodeToString(s[:16])
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// Access is what a public page may do: Controls when it holds the
// controls' key or the screen's, Screen when the screen's (Spotify may play
// in that browser), ControlPIN when the page has a PIN for either.
type Access struct {
	Controls   bool `json:"controls"`
	Screen     bool `json:"screen"`
	ControlPIN bool `json:"controlPin"`
}

// ShareOpen says whether a page holding key and control may see what plays:
// ErrShareOff, or ErrLocked when it asks for a passcode the page has not
// given.
func (h *Hub) ShareOpen(ctx context.Context, key, control string) (Access, error) {
	sh, on, err := h.shared(ctx)
	if err != nil {
		return Access{}, err
	}
	if !on {
		return Access{}, ErrShareOff
	}
	acc := Access{ControlPIN: sh.Control != "" || sh.Screen != ""}
	acc.Screen = sh.Screen != "" && same(control, sh.screenKey())
	acc.Controls = acc.Screen || (sh.Control != "" && same(control, sh.controlKey()))
	if !acc.Controls && sh.Hash != "" && !same(key, sh.key()) {
		return acc, ErrLocked
	}
	return acc, nil
}

// Keys is what unlocking gives a page: Key to see, and Control when the
// passcode was the controls' one or the screen's (the screen's key stands
// for both).
type Keys struct {
	Key     string `json:"key"`
	Control string `json:"control,omitempty"`
}

const (
	triesWindow = 10 * time.Minute
	triesMax    = 10
)

func (s *shareState) allow(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tries == nil {
		s.tries = map[string][]time.Time{}
	}
	t := time.Now()
	if len(s.tries) > 64 {
		for k, times := range s.tries {
			if len(times) == 0 || t.Sub(times[len(times)-1]) >= triesWindow {
				delete(s.tries, k)
			}
		}
	}
	var kept []time.Time
	for _, at := range s.tries[ip] {
		if t.Sub(at) < triesWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= triesMax {
		s.tries[ip] = kept
		return false
	}
	s.tries[ip] = append(kept, t)
	return true
}

// Unlock checks pin against the page's passcode and its controls', and
// gives the keys it opens.
func (h *Hub) Unlock(ctx context.Context, pin, ip string) (Keys, error) {
	sh, on, err := h.shared(ctx)
	switch {
	case err != nil:
		return Keys{}, err
	case !on:
		return Keys{}, ErrShareOff
	case sh.Hash == "" && sh.Control == "" && sh.Screen == "":
		return Keys{}, nil
	case !h.share.allow(ip):
		return Keys{}, ErrRateLimited
	case sh.Screen != "" && bcrypt.CompareHashAndPassword([]byte(sh.Screen), []byte(pin)) == nil:
		return Keys{Key: sh.key(), Control: sh.screenKey()}, nil
	case sh.Control != "" && bcrypt.CompareHashAndPassword([]byte(sh.Control), []byte(pin)) == nil:
		return Keys{Key: sh.key(), Control: sh.controlKey()}, nil
	case sh.Hash != "" && bcrypt.CompareHashAndPassword([]byte(sh.Hash), []byte(pin)) == nil:
		return Keys{Key: sh.key()}, nil
	}
	return Keys{}, fmt.Errorf("%w: wrong passcode", ErrForbidden)
}

// SharedControl runs a command from a page holding the controls' key, on
// the session that page shows.
func (h *Hub) SharedControl(ctx context.Context, control string, c now.Command) error {
	key, err := h.sharedSession(ctx, control)
	if err != nil {
		return err
	}
	return h.Control(ctx, key, c)
}

// SharedFlag puts what the page shows on the lyrics list, or takes it off
// when clear; like the controls, it needs their key.
func (h *Hub) SharedFlag(ctx context.Context, control string, req FlagRequest, clear bool) error {
	key, err := h.sharedSession(ctx, control)
	if err != nil {
		return err
	}
	req.Session = key
	if clear {
		return h.Unflag(ctx, req.Song, "", "public page")
	}
	_, err = h.Flag(ctx, req, "public page")
	return err
}

// SharedExtras makes the extras of what the page shows, for anyone the
// page is open to: it is one song, the one playing.
func (h *Hub) SharedExtras(ctx context.Context, key, control string) error {
	acc, err := h.ShareOpen(ctx, key, control)
	if err != nil {
		return err
	}
	for _, p := range h.View().Sessions {
		if p.Playing || acc.Controls {
			_, err := h.MakeExtras(ctx, Song{Session: p.Key})
			return err
		}
	}
	return fmt.Errorf("%w: nothing is playing", store.ErrNotFound)
}

func (h *Hub) sharedSession(ctx context.Context, control string) (string, error) {
	acc, err := h.ShareOpen(ctx, "", control)
	if err != nil && !errors.Is(err, ErrLocked) {
		return "", err
	}
	if !acc.Controls {
		return "", fmt.Errorf("%w: this needs the controls' passcode", ErrForbidden)
	}
	for _, p := range h.View().Sessions {
		return p.Key, nil
	}
	return "", fmt.Errorf("%w: nothing is playing", store.ErrNotFound)
}

// SharedView is what the public page shows: the track playing now with its
// lyrics, and nothing that says where or on what (device, volume,
// playlist), nothing paused and no controls. A page holding the controls
// sees the session whole, paused too.
//
// A screen (holding the screen's key) may also play Spotify itself.
func (h *Hub) SharedView(artPath string, acc Access) View {
	controls := acc.Controls
	v := h.View()
	out := View{Sessions: []Playing{}, Now: v.Now, Extras: v.Extras, Queue: v.Queue, WebPlay: v.WebPlay && acc.Screen}
	for _, p := range v.Sessions {
		if !p.Playing && !controls {
			continue
		}
		s := Playing{
			Session:  now.Session{Player: p.Player, Track: p.Track, Playing: true, PositionMs: p.PositionMs, At: p.At, Can: []now.Op{}},
			ArtColor: p.ArtColor, Lyrics: p.Lyrics, LyricsState: p.LyricsState,
		}
		if controls {
			s.Session, s.LyricsFlag = p.Session, p.LyricsFlag
		}
		s.ID, s.Key = "now", "now"
		if id, ok := strings.CutPrefix(p.Art, h.ArtPath); ok {
			s.Art = artPath + id
		}
		out.Sessions = append(out.Sessions, s)
		break
	}
	return out
}
