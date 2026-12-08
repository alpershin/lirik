package hub

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zcag/lirik/listen"
	"github.com/zcag/lirik/store"
)

// fakeListener records what it was asked and waits to be let go.
type fakeListener struct {
	jobs chan listen.Job
	go_  chan struct{}
}

func (f *fakeListener) Run(ctx context.Context, j listen.Job, p listen.Progress) (*listen.Result, error) {
	f.jobs <- j
	p(listen.Recording, 0.5)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.go_:
		return &listen.Result{LRC: "[00:01.00]Раз\n", Lines: 1}, nil
	}
}

func waitListening(t *testing.T, h *Hub, stage string) *Listening {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if j := h.Listening(); j != nil && j.Stage == stage {
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("listening never got to %s: %+v", stage, h.Listening())
	return nil
}

func TestListeningIsOneSongAtATimeAndEndsInADraft(t *testing.T) {
	h := start(t)
	ctx := context.Background()
	if _, err := h.Listen(ctx, ListenRequest{Song: Song{Title: "Темно"}}); !errors.Is(err, store.ErrNotFound) || !errors.Is(err, ErrListenOff) {
		t.Fatalf("without a listener: %v", err)
	}

	f := &fakeListener{jobs: make(chan listen.Job, 2), go_: make(chan struct{})}
	h.Listener = f
	j, err := h.Listen(ctx, ListenRequest{Song: Song{Title: "Темно", Artist: "ХХОС", DurationMs: 122045}, Link: "https://open.spotify.com/track/582w8zZmTZniu0d1tY2OI5?si=x", Text: "Раз"})
	if err != nil {
		t.Fatal(err)
	}
	got := <-f.jobs
	if got.Track != "spotify:track:582w8zZmTZniu0d1tY2OI5" || got.Lang != "ru" || got.DurationMs != 122045 || got.Text != "Раз" {
		t.Fatalf("job: %+v", got)
	}
	if j.Track != got.Track {
		t.Errorf("listening names its track: %+v", j)
	}
	waitListening(t, h, listen.Recording)
	if _, err := h.Listen(ctx, ListenRequest{Song: Song{Title: "Тело"}, Link: "spotify:track:0Hx9nPMKwsWLyg0rqsqmgo"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a second song while one plays: %v", err)
	}
	close(f.go_)
	done := waitListening(t, h, "done")
	if done.Result == nil || done.Result.LRC != "[00:01.00]Раз\n" || done.Ended == nil {
		t.Fatalf("done: %+v", done)
	}

	f.go_ = make(chan struct{})
	if _, err := h.Listen(ctx, ListenRequest{Song: Song{Title: "Тело"}, Link: "spotify:track:0Hx9nPMKwsWLyg0rqsqmgo"}); err != nil {
		t.Fatalf("the next song once one is done: %v", err)
	}
	<-f.jobs
	h.StopListening()
	if j := waitListening(t, h, "stopped"); j.Title != "Тело" || j.Result != nil {
		t.Fatalf("stopped: %+v", j)
	}
}
