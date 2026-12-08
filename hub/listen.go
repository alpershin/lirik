package hub

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/zcag/lirik/listen"
	"github.com/zcag/lirik/store"
)

// Listener makes timed lyrics of a song by listening to it; listen.Tools
// is the real one.
type Listener interface {
	Run(ctx context.Context, j listen.Job, p listen.Progress) (*listen.Result, error)
}

// Listening is a song lirik listens to, or listened to last: where it is
// (starting, recording, separating, recognizing, done, failed or
// stopped), how much of that stage is done, and when done, the lyrics it
// made, a draft for the owner to check and save.
type Listening struct {
	ID         int64          `json:"id"`
	Title      string         `json:"title"`
	Artist     string         `json:"artist,omitempty"`
	Album      string         `json:"album,omitempty"`
	DurationMs int64          `json:"durationMs,omitempty"`
	Track      string         `json:"track"`
	Stage      string         `json:"stage"`
	Done       float64        `json:"done"`
	Error      string         `json:"error,omitempty"`
	Result     *listen.Result `json:"result,omitempty"`
	Started    time.Time      `json:"started"`
	Ended      *time.Time     `json:"ended,omitempty"`
}

// ListenRequest names the song to listen to: its Spotify link when known
// (else it is searched for), and its words when known, to be timed rather
// than written down.
type ListenRequest struct {
	Song
	Link string `json:"link"`
	Text string `json:"text"`
}

type listenState struct {
	job    *Listening
	cancel context.CancelFunc
	next   int64
}

var spotifyTrack = regexp.MustCompile(`^(?:spotify:track:|https?://open\.spotify\.com/(?:intl-[a-z-]+/)?track/)([A-Za-z0-9]{22})`)

// ErrListenOff is listening asked of a lirik that can't.
var ErrListenOff = errors.New("listening to songs is off on this server")

func finished(st string) bool {
	return st == "done" || st == "failed" || st == "stopped"
}

// Listening is the song being listened to, or the last one; nil when none
// was since lirik started.
func (h *Hub) Listening() *Listening {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lis.job == nil {
		return nil
	}
	j := *h.lis.job
	return &j
}

// Listen starts listening to a song, one at a time: the Spotify app on
// lirik's machine plays it through, muted, so whatever it played stops.
func (h *Hub) Listen(ctx context.Context, r ListenRequest) (*Listening, error) {
	if h.Listener == nil {
		return nil, fmt.Errorf("%w: %w", store.ErrNotFound, ErrListenOff)
	}
	if strings.TrimSpace(r.Title) == "" && r.Link == "" {
		return nil, fmt.Errorf("%w: title or link is required", ErrInvalid)
	}
	h.mu.Lock()
	busy := h.lis.job != nil && !finished(h.lis.job.Stage)
	h.mu.Unlock()
	if busy {
		return nil, fmt.Errorf("%w: lirik is listening to another song", ErrConflict)
	}
	track := ""
	if m := spotifyTrack.FindStringSubmatch(strings.TrimSpace(r.Link)); m != nil {
		track = "spotify:track:" + m[1]
	} else {
		found, err := h.search(ctx, strings.TrimSpace(r.Title+" "+r.Artist), 5)
		if err != nil {
			return nil, fmt.Errorf("finding the song on Spotify: %w", err)
		}
		for _, f := range found {
			if strings.HasPrefix(f.URI, "spotify:track:") {
				track = f.URI
				r.DurationMs = cmp.Or(r.DurationMs, f.DurationMs)
				break
			}
		}
		if track == "" {
			return nil, fmt.Errorf("%w: the song is not on Spotify", store.ErrNotFound)
		}
	}
	lang := ""
	if listen.HasCyrillic(r.Title + r.Artist + r.Text) {
		lang = "ru"
	}
	jctx, cancel := context.WithCancel(h.ctx)
	h.mu.Lock()
	if h.lis.job != nil && !finished(h.lis.job.Stage) {
		h.mu.Unlock()
		cancel()
		return nil, fmt.Errorf("%w: lirik is listening to another song", ErrConflict)
	}
	h.lis.next++
	job := &Listening{ID: h.lis.next, Title: r.Title, Artist: r.Artist, Album: r.Album, DurationMs: r.DurationMs, Track: track,
		Stage: "starting", Started: time.Now().UTC()}
	h.lis.job, h.lis.cancel = job, cancel
	out := *job
	h.mu.Unlock()

	go func() {
		defer cancel()
		res, err := h.Listener.Run(jctx, listen.Job{Track: track, DurationMs: r.DurationMs, Lang: lang, Text: r.Text}, func(stage string, done float64) {
			h.mu.Lock()
			if h.lis.job == job {
				job.Stage, job.Done = stage, done
			}
			h.mu.Unlock()
		})
		h.mu.Lock()
		defer h.mu.Unlock()
		end := time.Now().UTC()
		job.Ended = &end
		switch {
		case errors.Is(err, context.Canceled):
			job.Stage = "stopped"
		case err != nil:
			job.Stage, job.Error = "failed", err.Error()
			h.Log.Warn("listening failed", "title", job.Title, "err", err)
		default:
			job.Stage, job.Done, job.Result = "done", 1, res
		}
	}()
	return &out, nil
}

// StopListening stops the song being listened to, if one is.
func (h *Hub) StopListening() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lis.cancel != nil {
		h.lis.cancel()
	}
}
