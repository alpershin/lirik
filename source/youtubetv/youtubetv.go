// Package youtubetv shows the songs YouTube plays on a TV in Now playing
// and controls them. Wisp links with the TV the way YouTube's phone app
// does ("Link with TV code", the Lounge API), so it learns the video and
// the exact position from YouTube itself, whatever device the TV app runs
// on. Only songs are shown: each video is identified through
// package song, and one that is not a song is left out.
package youtubetv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/song"
	"github.com/zcag/lirik/source"
)

func init() {
	source.Register(source.Kind{Name: "youtubetv", Label: "YouTube on TV",
		Description: "The songs YouTube plays on your TV (any TV with the YouTube app: Android TV, Apple TV, smart TVs), with the controls.",
		Setup:       &form,
		New:         func(env source.Env) (now.Source, error) { return newTV(env, loungeBase), nil }})
}

const (
	loungeBase = "https://www.youtube.com/api/lounge"
	kvScreen   = "screen"
	deaf       = 2 * time.Minute
	offlineFor = 30 * time.Second
	keepSong   = 24 * time.Hour
	retrySong  = 2 * time.Minute
)

var form = source.Form{
	Message: "On the TV, open YouTube, go to Settings, Link with TV code, and enter the code it shows. The TV lists lirik among its linked devices, where it can be removed.",
	Fields:  []source.Field{{Name: "code", Label: "TV code", Type: "text", Required: true, Placeholder: "123 456 789 012"}},
}

type playing struct {
	video      string
	state      string
	positionMs int64
	at         time.Time
	durationMs int64
	volume     *int
	next, prev bool
}

type known struct {
	video song.Video
	song  *song.Song
	until time.Time
}

type TV struct {
	env       source.Env
	l         *lounge
	yt        *song.Client
	submitted chan struct{}
	now       func() time.Time

	mu      sync.Mutex
	scr     *screen
	cur     playing
	songs   map[string]known
	looking map[string]bool
	heard   time.Time
}

func newTV(env source.Env, base string) *TV {
	return &TV{
		env: env, l: &lounge{http: &http.Client{Timeout: 15 * time.Second}, base: base, name: "lirik"},
		yt: song.NewClient(), submitted: make(chan struct{}, 1), now: time.Now,
		songs: map[string]known{}, looking: map[string]bool{},
	}
}

func (tv *TV) load(ctx context.Context) error {
	v, ok, err := tv.env.KV.Get(ctx, kvScreen)
	if err != nil || !ok {
		return err
	}
	var s screen
	if err := json.Unmarshal([]byte(v), &s); err != nil {
		return err
	}
	tv.mu.Lock()
	tv.scr = &s
	tv.mu.Unlock()
	return nil
}

func (tv *TV) screen() (screen, bool) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	if tv.scr == nil {
		return screen{}, false
	}
	return *tv.scr, true
}

func (tv *TV) keep(ctx context.Context, s screen) error {
	b, _ := json.Marshal(s)
	if err := tv.env.KV.Set(ctx, kvScreen, string(b)); err != nil {
		return err
	}
	tv.mu.Lock()
	tv.scr = &s
	tv.mu.Unlock()
	return nil
}

func (tv *TV) Run(ctx context.Context) error {
	defer tv.env.Report(nil)
	for {
		select {
		case <-tv.submitted:
		default:
		}
		if err := tv.load(ctx); err != nil {
			return err
		}
		if _, ok := tv.screen(); !ok {
			tv.env.Status(source.Waiting, "Link with the TV: enter the code from YouTube's Settings, Link with TV code")
		} else if err := tv.follow(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tv.submitted:
		}
	}
}

// follow stays in the TV's lounge until the context ends, the link is gone
// or a new one is set up. While the TV is off it only asks whether it is
// on, since joining a lounge shows a notice on the TV.
func (tv *TV) follow(ctx context.Context) error {
	fails := 0
	for ctx.Err() == nil {
		err := tv.session(ctx)
		tv.l.leave()
		tv.clear()
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, errUnlinked):
			tv.env.Log.Warn("the TV no longer knows the link")
			tv.env.Status(source.Waiting, "The TV no longer knows lirik: link again with a new code")
			s, _ := tv.screen()
			s.Token, s.ID = "", ""
			tv.mu.Lock()
			tv.scr = nil
			tv.mu.Unlock()
			return tv.env.KV.Delete(ctx, kvScreen)
		case errors.Is(err, errToken):
			s, _ := tv.screen()
			s.Token = ""
			if err := tv.keep(ctx, s); err != nil {
				return err
			}
			fails = 0
			continue
		case err != nil:
			fails++
			wait := min(time.Duration(1<<min(fails, 6))*2*time.Second, 2*time.Minute)
			tv.env.Log.Warn("lounge failed", "err", err, "retryIn", wait)
			tv.env.Status(source.Failed, err.Error())
			select {
			case <-ctx.Done():
				return nil
			case <-tv.submitted:
				tv.submitted <- struct{}{}
				return nil
			case <-time.After(wait):
			}
		default:
			fails = 0
		}
		select {
		case <-tv.submitted:
			tv.submitted <- struct{}{}
			return nil
		default:
		}
	}
	return nil
}

// session waits for the TV to be on, joins its lounge and listens until
// the session ends or the TV leaves.
func (tv *TV) session(ctx context.Context) error {
	s, _ := tv.screen()
	if s.Token == "" {
		t, err := tv.l.token(ctx, s.ID)
		if err != nil {
			return err
		}
		s.Token = t
		if err := tv.keep(ctx, s); err != nil {
			return err
		}
	}
	for waited := false; ; waited = true {
		on, err := tv.l.online(ctx, s.Token)
		if err != nil {
			return err
		}
		if on {
			break
		}
		if !waited {
			tv.env.Log.Info("the TV is off")
			tv.env.Status(source.Connected, "The TV is off")
		}
		tv.hear()
		select {
		case <-ctx.Done():
			return nil
		case <-tv.submitted:
			tv.submitted <- struct{}{}
			return nil
		case <-time.After(offlineFor):
		}
	}
	gone := make(chan struct{})
	var once sync.Once
	on := func(e event) {
		if tv.take(e) {
			once.Do(func() { close(gone) })
		}
	}
	if err := tv.l.connect(ctx, s, on); err != nil {
		return err
	}
	tv.env.Log.Info("joined the TV's lounge")
	tv.env.Status(source.Connected, "")
	tv.hear()
	tv.l.command(ctx, s, "getNowPlaying", nil)
	lctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		select {
		case <-gone:
			stop()
		case <-tv.submitted:
			tv.submitted <- struct{}{}
			stop()
		case <-lctx.Done():
		}
	}()
	for {
		err := tv.l.listen(lctx, s, on)
		select {
		case <-gone:
			tv.env.Log.Info("the TV left the lounge")
			return nil
		default:
		}
		if lctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (tv *TV) hear() {
	tv.mu.Lock()
	tv.heard = tv.now()
	tv.mu.Unlock()
}

func (tv *TV) clear() {
	tv.mu.Lock()
	tv.cur = playing{}
	tv.mu.Unlock()
	tv.report()
}

// take applies one lounge event; it answers true when the TV left.
func (tv *TV) take(e event) bool {
	tv.hear()
	at := tv.now()
	tv.mu.Lock()
	c := &tv.cur
	changed := true
	switch e.Type {
	case "nowPlaying":
		id := e.str("videoId")
		if id == "" {
			*c = playing{volume: c.volume}
			break
		}
		if id != c.video {
			c.next, c.prev = false, false
		}
		c.video = id
		c.state = e.str("state")
		c.position(e, at)
	case "onStateChange":
		if c.video == "" {
			changed = false
			break
		}
		c.state = e.str("state")
		c.position(e, at)
	case "onVolumeChanged":
		if v, ok := e.num("volume"); ok {
			n := int(v)
			if e.str("muted") == "true" {
				n = 0
			}
			c.volume = &n
		}
	case "onHasPreviousNextChanged":
		c.next, c.prev = e.str("hasNext") == "true", e.str("hasPrevious") == "true"
	case "loungeScreenDisconnected":
		tv.mu.Unlock()
		return true
	default:
		changed = false
	}
	video := c.video
	tv.mu.Unlock()
	if changed {
		tv.identify(video)
		tv.report()
	}
	return false
}

func (c *playing) position(e event, at time.Time) {
	if t, ok := e.num("currentTime"); ok {
		c.positionMs, c.at = int64(t*1000), at
	}
	if d, ok := e.num("duration"); ok && d > 0 {
		c.durationMs = int64(d * 1000)
	}
}

// identify looks up the song a video plays once, in the background, and
// reports again when it knows.
func (tv *TV) identify(id string) {
	if id == "" {
		return
	}
	tv.mu.Lock()
	k, ok := tv.songs[id]
	if ok && tv.now().Before(k.until) || tv.looking[id] {
		tv.mu.Unlock()
		return
	}
	tv.looking[id] = true
	tv.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		v, s, retry, err := tv.yt.Identify(ctx, id)
		if err != nil {
			tv.env.Log.Warn("could not look the video up", "err", err)
		}
		until := keepSong
		if retry {
			until = retrySong
		}
		tv.mu.Lock()
		delete(tv.looking, id)
		for vid, k := range tv.songs {
			if tv.now().After(k.until) {
				delete(tv.songs, vid)
			}
		}
		tv.songs[id] = known{video: v, song: s, until: tv.now().Add(until)}
		tv.mu.Unlock()
		tv.report()
	}()
}

func (tv *TV) report() {
	tv.mu.Lock()
	c := tv.cur
	k := tv.songs[c.video]
	device := tv.env.Label
	if tv.scr != nil && device == "" {
		device = tv.scr.Name
	}
	tv.mu.Unlock()
	var sessions []now.Session
	if s, ok := session(c, k, device); ok {
		sessions = append(sessions, s)
	}
	tv.env.Report(sessions)
}

// session is what plays as Now playing shows it; ok is false when nothing
// plays or what plays is not a song.
func session(c playing, k known, device string) (now.Session, bool) {
	if c.video == "" || k.song == nil || !slices.Contains([]string{"1", "2", "3"}, c.state) {
		return now.Session{}, false
	}
	dur := c.durationMs
	if dur == 0 {
		dur = k.video.DurationMs
	}
	t := now.Track{
		ID: c.video, Title: k.song.Title, Artists: k.song.Artists, Album: k.song.Album, DurationMs: dur, AudioMs: k.song.AudioMs,
		Art: k.song.Art, Link: "https://www.youtube.com/watch?v=" + c.video,
	}
	if t.Art == "" {
		t.Art = "https://i.ytimg.com/vi/" + c.video + "/hqdefault.jpg"
	}
	pos := max(c.positionMs, 0)
	if dur > 0 {
		pos = min(pos, dur)
	}
	can := []now.Op{now.Play, now.Pause, now.Seek, now.Volume}
	if c.next {
		can = append(can, now.Next)
	}
	if c.prev {
		can = append(can, now.Previous)
	}
	return now.Session{
		ID: "tv", Player: "YouTube", Device: device, DeviceKind: "tv", Track: t,
		Playing: c.state == "1", PositionMs: pos, At: c.at, Volume: c.volume, Can: can,
	}, true
}

func (tv *TV) Refresh(ctx context.Context) error {
	s, ok := tv.screen()
	if !ok || !tv.l.joined() {
		return nil
	}
	return tv.l.command(ctx, s, "getNowPlaying", nil)
}

func (tv *TV) Control(ctx context.Context, session string, c now.Command) error {
	s, ok := tv.screen()
	if !ok {
		return errors.New("youtube: not linked with a TV")
	}
	switch c.Op {
	case now.Play:
		return tv.l.command(ctx, s, "play", nil)
	case now.Pause:
		return tv.l.command(ctx, s, "pause", nil)
	case now.Next:
		return tv.l.command(ctx, s, "next", nil)
	case now.Previous:
		return tv.l.command(ctx, s, "previous", nil)
	case now.Seek:
		return tv.l.command(ctx, s, "seekTo", map[string]string{"newTime": seconds(max(c.PositionMs, 0))})
	case now.Volume:
		return tv.l.command(ctx, s, "setVolume", map[string]string{"volume": strconv.Itoa(min(max(c.Volume, 0), 100))})
	}
	return errors.New("youtube on TV does not take " + string(c.Op))
}

// Probe fails when the lounge has said nothing for a while: YouTube sends a
// noop every half minute, and the TV-off wait asks every half minute too.
func (tv *TV) Probe(ctx context.Context) error {
	if _, ok := tv.screen(); !ok {
		return nil
	}
	tv.mu.Lock()
	quiet := tv.now().Sub(tv.heard)
	tv.mu.Unlock()
	if quiet > deaf {
		return errors.New("youtube: nothing from the TV's lounge for " + quiet.Round(time.Second).String())
	}
	return nil
}

func (tv *TV) Submit(ctx context.Context, input map[string]string) error {
	code := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, input["code"])
	if code == "" {
		return errors.New("youtube: the code the TV shows is needed")
	}
	s, err := tv.l.pair(ctx, code)
	if err != nil {
		return err
	}
	s.Device = deviceID()
	if err := tv.keep(ctx, s); err != nil {
		return err
	}
	tv.env.Log.Info("linked with a TV")
	select {
	case tv.submitted <- struct{}{}:
	default:
	}
	return nil
}

func deviceID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Logout forgets the link; the TV still lists lirik until it is removed there.
func (tv *TV) Logout(ctx context.Context) error {
	tv.mu.Lock()
	tv.scr = nil
	tv.mu.Unlock()
	tv.l.leave()
	return tv.env.KV.Delete(ctx, kvScreen)
}
