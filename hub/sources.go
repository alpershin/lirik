package hub

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source"
	"github.com/zcag/lirik/store"
)

// SourceInfo is a source as the user sees it.
type SourceInfo struct {
	store.Source
	Name   string       `json:"name"`
	State  string       `json:"state"`
	Detail string       `json:"detail,omitempty"`
	Setup  *source.Form `json:"setup,omitempty"`
	Hook   bool         `json:"hook,omitempty"`
}

const retryAfter = 30 * time.Second

func (h *Hub) run(src store.Source) {
	k, ok := source.Get(src.Kind)
	if !ok {
		h.Log.Warn("unknown source kind", "kind", src.Kind, "source", src.ID)
		return
	}
	ctx, cancel := context.WithCancel(h.ctx)
	r := &running{src: src, cancel: cancel, done: make(chan struct{})}
	r.state = source.Waiting
	env := source.Env{
		ID: src.ID, Label: src.Label, KV: h.Store.KV(src.ID), Log: h.Log.With("source", src.ID, "kind", src.Kind),
		HTTP: h.HTTP, PublicURL: h.PublicURL,
		Report: func(s []now.Session) { h.report(src.ID, s) },
		Status: func(state, detail string) {
			h.mu.Lock()
			r.state, r.detail = state, detail
			h.mu.Unlock()
		},
	}
	impl, err := k.New(env)
	if err != nil {
		cancel()
		h.Log.Warn("source", "source", src.ID, "err", err)
		return
	}
	r.impl = impl
	h.mu.Lock()
	h.running[src.ID] = r
	h.mu.Unlock()
	go func() {
		defer close(r.done)
		for {
			err := impl.Run(ctx)
			if ctx.Err() != nil {
				return
			}
			h.mu.Lock()
			r.state, r.detail = source.Failed, fmt.Sprint(err)
			h.mu.Unlock()
			h.Log.Warn("source stopped", "source", src.ID, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(retryAfter):
			}
		}
	}()
}

func (h *Hub) stop(id int64) {
	h.mu.Lock()
	r := h.running[id]
	delete(h.running, id)
	delete(h.held, id)
	h.mu.Unlock()
	if r != nil {
		r.cancel()
		<-r.done
		h.logPlays(id, r.src.Kind, nil, time.Now())
		h.changed()
	}
}

func (h *Hub) Sources(ctx context.Context) ([]SourceInfo, error) {
	srcs, err := h.Store.Sources(ctx)
	if err != nil {
		return nil, err
	}
	out := []SourceInfo{}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range srcs {
		k, _ := source.Get(s.Kind)
		info := SourceInfo{Source: s, Name: k.Label, State: "off"}
		if r := h.running[s.ID]; r != nil {
			info.State, info.Detail = r.state, r.detail
			_, info.Hook = r.impl.(source.Hook)
			if _, ok := r.impl.(source.Submitter); ok && r.state == source.Waiting {
				info.Setup = k.Setup
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// AddSource connects a new source of kind; its setup, when it has one, is
// given next with Submit.
func (h *Hub) AddSource(ctx context.Context, kind, label string) (int64, error) {
	k, ok := source.Get(kind)
	if !ok {
		return 0, fmt.Errorf("%w: no source kind %q", ErrInvalid, kind)
	}
	if label == "" {
		label = k.Label
	}
	id, err := h.Store.AddSource(ctx, kind, label, "{}")
	if err != nil {
		return 0, err
	}
	src, err := h.Store.Source(ctx, id)
	if err != nil {
		return 0, err
	}
	h.run(src)
	return id, nil
}

// Submit gives a source the answers to its setup form.
func (h *Hub) Submit(ctx context.Context, id int64, input map[string]string) error {
	h.mu.Lock()
	r := h.running[id]
	h.mu.Unlock()
	if r == nil {
		return fmt.Errorf("%w: source %d is not running", store.ErrNotFound, id)
	}
	s, ok := r.impl.(source.Submitter)
	if !ok {
		return fmt.Errorf("%w: source %d takes no setup", ErrInvalid, id)
	}
	return s.Submit(ctx, input)
}

func (h *Hub) UpdateSource(ctx context.Context, id int64, label *string, enabled *bool) error {
	if err := h.Store.UpdateSource(ctx, id, label, nil, enabled); err != nil {
		return err
	}
	h.stop(id)
	src, err := h.Store.Source(ctx, id)
	if err != nil {
		return err
	}
	if src.Enabled {
		h.run(src)
	}
	return nil
}

func (h *Hub) RemoveSource(ctx context.Context, id int64) error {
	h.stop(id)
	return h.Store.RemoveSource(ctx, id)
}

// Post hands a player's report to the hook source id when secret is its
// own, and gives back the source's answer.
func (h *Hub) Post(ctx context.Context, id int64, secret string, body []byte) (any, error) {
	h.mu.Lock()
	r := h.running[id]
	h.mu.Unlock()
	if r == nil {
		return nil, store.ErrNotFound
	}
	hk, ok := r.impl.(source.Hook)
	if !ok {
		return nil, store.ErrNotFound
	}
	want, err := hk.Secret(ctx)
	if err != nil {
		return nil, err
	}
	if want == "" || !same(secret, want) {
		return nil, fmt.Errorf("%w: wrong secret", ErrForbidden)
	}
	return h.answer(ctx, id, hk, body)
}

// HookSecret is the secret posts to hook source id carry.
func (h *Hub) HookSecret(ctx context.Context, id int64) (string, error) {
	h.mu.Lock()
	r := h.running[id]
	h.mu.Unlock()
	if r == nil {
		return "", store.ErrNotFound
	}
	hk, ok := r.impl.(source.Hook)
	if !ok {
		return "", errors.New("not a hook source")
	}
	return hk.Secret(ctx)
}
