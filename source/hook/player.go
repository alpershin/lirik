// Package player shows what a player of the user's own plays (a web page,
// an app, a desktop agent) in Now playing. The player posts a report to
// the account's webhook whenever something changes and every half minute;
// each report replaces that reporter's sessions, and a session not reported
// again within its ttl is gone, since a closed tab never says goodbye.
// A reporter that names a control address and what each session can do is
// sent the user's commands there, signed with the same secret. One that has
// no address to be reached at (a browser extension, a phone) asks for its
// commands instead: a report with waitS is answered once a command for it
// comes or the wait is over, and a newer report releases the one waiting.
package player

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zcag/wisp/internal/connector"
	"github.com/zcag/wisp/internal/core"
)

func init() {
	connector.Register(connector.Info{
		Channel:     core.Player,
		Name:        "Web player",
		Color:       "#8B5CF6",
		Mark:        connector.Mark{Path: "M4 5h16v11H4zM9 20h6M12 16v4M10 8.5v4l3.5-2z", Line: true},
		Description: "A player of your own (a web page, an app) reports what it plays: the song, its cover and its lyrics in Now playing.",
		Factory: func(env connector.Env) (connector.Connector, error) {
			return &Player{env: env, held: map[string][]held{}, pulls: map[string]*pull{}}, nil
		},
	})
}

const (
	kvSecret   = "hookSecret"
	defaultTTL = 90 * time.Second
	maxTTL     = 6 * time.Hour
	maxLines   = 2000
	maxWait    = 25 * time.Second
	pullFresh  = time.Minute
	queueFor   = 10 * time.Second
)

var now = time.Now

type held struct {
	session  connector.MediaSession
	reporter string
	control  string
	until    time.Time
}

type command struct {
	Session string `json:"session"`
	connector.MediaCommand
}

type queued struct {
	command
	at time.Time
}

type pull struct {
	waiting chan struct{}
	ready   chan struct{}
	queue   []queued
	seen    time.Time
}

type reply struct {
	Commands []command `json:"commands"`
}

var controlClient = &http.Client{Timeout: 5 * time.Second}

type Player struct {
	env   connector.Env
	mu    sync.Mutex
	held  map[string][]held
	pulls map[string]*pull
	kick  chan struct{}
}

func (p *Player) Run(ctx context.Context) error {
	if _, err := p.HookSecret(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	p.kick = make(chan struct{}, 1)
	p.mu.Unlock()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	p.report()
	for {
		select {
		case <-ctx.Done():
			p.env.Sink.Ephemeral(connector.NowPlaying{})
			return nil
		case <-p.kick:
			p.report()
		case <-t.C:
			if p.expire(now()) {
				p.report()
			}
		}
	}
}

func (p *Player) HookSecret(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok, err := p.env.KV.Get(ctx, kvSecret); err != nil || ok {
		return v, err
	}
	v, err := connector.NewSecret()
	if err != nil {
		return "", err
	}
	return v, p.env.KV.Set(ctx, kvSecret, v)
}

// Logout forgets the secret, so the old address stops taking reports.
func (p *Player) Logout(ctx context.Context) error {
	return p.env.KV.Delete(ctx, kvSecret)
}

func (p *Player) Push(ctx context.Context, post connector.HookPost) error {
	_, err := p.take(ctx, post.Body)
	return err
}

// PushReply takes a report like Push and, when it asks to wait, answers it
// with the commands that came for its reporter.
func (p *Player) PushReply(ctx context.Context, post connector.HookPost) (any, error) {
	r, err := p.take(ctx, post.Body)
	if err != nil || r.Wait <= 0 {
		return nil, err
	}
	return p.await(ctx, r.Reporter, min(time.Duration(r.Wait*float64(time.Second)), maxWait)), nil
}

func (p *Player) take(ctx context.Context, body []byte) (report, error) {
	r, err := parse(body)
	if err != nil {
		return r, err
	}
	at := now()
	hs := make([]held, 0, len(r.Sessions))
	for _, s := range r.Sessions {
		hs = append(hs, held{session: s.media(at, r.Control != "" || r.Wait > 0), reporter: r.Reporter, control: r.Control, until: at.Add(s.ttl(r.TTL))})
	}
	p.mu.Lock()
	if len(hs) == 0 {
		delete(p.held, r.Reporter)
	} else {
		p.held[r.Reporter] = hs
	}
	if r.Wait > 0 {
		pl := p.pulls[r.Reporter]
		if pl == nil {
			pl = &pull{ready: make(chan struct{}, 1)}
			p.pulls[r.Reporter] = pl
		}
		pl.seen = at
	}
	p.mu.Unlock()
	return r, p.RefreshPlayer(ctx)
}

func (p *Player) await(ctx context.Context, reporter string, d time.Duration) reply {
	p.mu.Lock()
	pl := p.pulls[reporter]
	if pl.waiting != nil {
		close(pl.waiting)
	}
	mine := make(chan struct{})
	pl.waiting = mine
	p.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		p.mu.Lock()
		if pl.waiting != mine {
			p.mu.Unlock()
			return reply{Commands: []command{}}
		}
		cs := []command{}
		for _, q := range pl.queue {
			if now().Sub(q.at) < queueFor {
				cs = append(cs, q.command)
			}
		}
		pl.queue = nil
		if len(cs) > 0 {
			p.mu.Unlock()
			return reply{Commands: cs}
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return reply{Commands: cs}
		case <-t.C:
			return reply{Commands: cs}
		case <-mine:
		case <-pl.ready:
		}
	}
}

func (p *Player) enqueue(reporter string, c command) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pl := p.pulls[reporter]
	if pl == nil || now().Sub(pl.seen) > pullFresh {
		return errors.New("that player is not asking for commands")
	}
	pl.queue = append(pl.queue, queued{command: c, at: now()})
	select {
	case pl.ready <- struct{}{}:
	default:
	}
	return nil
}

func (p *Player) RefreshPlayer(ctx context.Context) error {
	p.mu.Lock()
	kick := p.kick
	p.mu.Unlock()
	if kick != nil {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	return nil
}

func (p *Player) Control(ctx context.Context, session string, c connector.MediaCommand) error {
	h, ok := p.find(session)
	if !ok {
		return errors.New("that player is no longer playing")
	}
	if !slices.Contains(h.session.Can, c.Op) {
		return fmt.Errorf("%s does not take %s", h.session.Player, c.Op)
	}
	if h.control == "" {
		return p.enqueue(h.reporter, command{session, c})
	}
	secret, err := p.HookSecret(ctx)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(command{session, c})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.control, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := controlClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s did not answer: %w", h.session.Player, err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		line, _ := bufio.NewReader(io.LimitReader(res.Body, 512)).ReadString('\n')
		return fmt.Errorf("%s: %s", h.session.Player, cmpOr(strings.TrimSpace(line), res.Status))
	}
	return nil
}

func (p *Player) find(session string) (held, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, hs := range p.held {
		for _, h := range hs {
			if h.session.ID == session {
				return h, true
			}
		}
	}
	return held{}, false
}

func (p *Player) expire(at time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	gone := false
	for r, hs := range p.held {
		kept := slices.DeleteFunc(hs, func(h held) bool { return at.After(h.until) })
		gone = gone || len(kept) != len(hs)
		if len(kept) == 0 {
			delete(p.held, r)
		} else {
			p.held[r] = kept
		}
	}
	return gone
}

func (p *Player) sessions() []connector.MediaSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	reporters := make([]string, 0, len(p.held))
	for r := range p.held {
		reporters = append(reporters, r)
	}
	slices.Sort(reporters)
	var out []connector.MediaSession
	for _, r := range reporters {
		for _, h := range p.held[r] {
			out = append(out, h.session)
		}
	}
	return out
}

func (p *Player) report() {
	ss := p.sessions()
	p.env.Sink.Ephemeral(connector.NowPlaying{Sessions: ss})
	switch {
	case len(ss) == 0:
		p.env.Status.Set(connector.StateConnected, "Waiting for a player to report")
	case ss[0].Playing:
		p.env.Status.Set(connector.StateConnected, "Playing on "+cmpOr(ss[0].Device, ss[0].Player))
	default:
		p.env.Status.Set(connector.StateConnected, "Paused on "+cmpOr(ss[0].Device, ss[0].Player))
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

type report struct {
	Reporter string    `json:"reporter"`
	TTL      float64   `json:"ttlS"`
	Control  string    `json:"control"`
	Wait     float64   `json:"waitS"`
	Sessions []session `json:"sessions"`
}

type session struct {
	ID         string               `json:"id"`
	Player     string               `json:"player"`
	Device     string               `json:"device"`
	DeviceKind string               `json:"deviceKind"`
	Playing    bool                 `json:"playing"`
	PositionMs float64              `json:"positionMs"`
	At         *time.Time           `json:"at"`
	TTL        float64              `json:"ttlS"`
	Volume     *int                 `json:"volume"`
	Track      core.Track           `json:"track"`
	From       *connector.MediaFrom `json:"from"`
	Lyrics     *core.Lyrics         `json:"lyrics"`
	Can        []connector.MediaOp  `json:"can"`
}

var deviceKinds = []string{"computer", "phone", "speaker", "tv", "car", "other"}

func parse(body []byte) (report, error) {
	var r report
	if err := json.Unmarshal(body, &r); err != nil {
		return r, fmt.Errorf("not a player report: %w", err)
	}
	if r.Reporter == "" {
		r.Reporter = "default"
	}
	if r.Control != "" {
		if u, err := url.Parse(r.Control); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return r, fmt.Errorf("control %q is not an http address", r.Control)
		}
	}
	seen := map[string]bool{}
	for i := range r.Sessions {
		s := &r.Sessions[i]
		if s.ID == "" {
			s.ID = fmt.Sprintf("%s-%d", r.Reporter, i+1)
		}
		if seen[s.ID] {
			return r, fmt.Errorf("session %q is reported twice", s.ID)
		}
		seen[s.ID] = true
		if strings.TrimSpace(s.Track.Title) == "" {
			return r, errors.New("a session's track has no title")
		}
		if s.Lyrics == nil {
			s.Lyrics = s.Track.Lyrics
		}
		if l := s.Lyrics; l != nil && len(l.Lines) > maxLines {
			return r, fmt.Errorf("lyrics have %d lines, at most %d", len(l.Lines), maxLines)
		}
	}
	return r, nil
}

func (s session) ttl(def float64) time.Duration {
	v := s.TTL
	if v <= 0 {
		v = def
	}
	if v <= 0 {
		return defaultTTL
	}
	return min(time.Duration(v*float64(time.Second)), maxTTL)
}

var mediaOps = []connector.MediaOp{connector.MediaPlay, connector.MediaPause, connector.MediaNext, connector.MediaPrevious,
	connector.MediaSeek, connector.MediaVolume, connector.MediaShuffle, connector.MediaRepeat}

func (s session) media(received time.Time, controlled bool) connector.MediaSession {
	at := received
	if s.At != nil && !s.At.IsZero() && s.At.Before(received.Add(time.Minute)) {
		at = *s.At
	}
	t := s.Track
	t.Artists = slices.DeleteFunc(slices.Clone(t.Artists), func(a string) bool { return strings.TrimSpace(a) == "" })
	t.Lyrics = nil
	if l := s.Lyrics; l != nil {
		c := *l
		if c.Lines == nil {
			c.Lines = []core.LyricLine{}
		}
		if c.Synced {
			c.Lines = slices.Clone(c.Lines)
			slices.SortStableFunc(c.Lines, func(a, b core.LyricLine) int { return int(a.AtMs - b.AtMs) })
		}
		c.Instrumental = c.Instrumental && len(c.Lines) == 0
		t.Lyrics = &c
	}
	if t.ID == "" {
		t.ID = strings.Join(append([]string{t.Title}, t.Artists...), "|")
	}
	kind := s.DeviceKind
	if !slices.Contains(deviceKinds, kind) {
		kind = "other"
	}
	var vol *int
	if s.Volume != nil {
		v := min(max(*s.Volume, 0), 100)
		vol = &v
	}
	pos := max(int64(s.PositionMs), 0)
	if t.DurationMs > 0 {
		pos = min(pos, t.DurationMs)
	}
	can := []connector.MediaOp{}
	if controlled {
		for _, op := range mediaOps {
			if slices.Contains(s.Can, op) {
				can = append(can, op)
			}
		}
	}
	return connector.MediaSession{
		ID: s.ID, Player: cmpOr(s.Player, "Web player"), Device: s.Device, DeviceKind: kind,
		Track: t, Playing: s.Playing, PositionMs: pos, At: at, Volume: vol, From: s.From, Can: can,
	}
}
