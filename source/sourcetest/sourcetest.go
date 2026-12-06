// Package sourcetest gives a source an Env for tests: values kept in
// memory, and the last report and status held for the test to read.
package sourcetest

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"testing"

	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/source"
)

type KV struct {
	mu sync.Mutex
	m  map[string]string
}

func (kv *KV) Get(_ context.Context, k string) (string, bool, error) {
	kv.mu.Lock()
	defer kv.mu.Unlock()
	v, ok := kv.m[k]
	return v, ok, nil
}

func (kv *KV) Set(_ context.Context, k, v string) error {
	kv.mu.Lock()
	defer kv.mu.Unlock()
	kv.m[k] = v
	return nil
}

func (kv *KV) Delete(_ context.Context, k string) error {
	kv.mu.Lock()
	defer kv.mu.Unlock()
	delete(kv.m, k)
	return nil
}

func (kv *KV) Data() map[string]string {
	kv.mu.Lock()
	defer kv.mu.Unlock()
	out := map[string]string{}
	for k, v := range kv.m {
		out[k] = v
	}
	return out
}

// Seen is what a source said through its Env.
type Seen struct {
	KV      *KV
	mu      sync.Mutex
	reports [][]now.Session
	state   string
	detail  string
}

func (s *Seen) Last() []now.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.reports) == 0 {
		return nil
	}
	return s.reports[len(s.reports)-1]
}

func (s *Seen) Reports() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.reports)
}

func (s *Seen) Status() (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, s.detail
}

func Env(t testing.TB) (source.Env, *Seen) {
	seen := &Seen{KV: &KV{m: map[string]string{}}}
	return source.Env{
		ID: 1, Label: "test", KV: seen.KV, Log: slog.New(slog.DiscardHandler), HTTP: http.DefaultClient,
		Report: func(ss []now.Session) {
			seen.mu.Lock()
			seen.reports = append(seen.reports, ss)
			seen.mu.Unlock()
		},
		Status: func(state, detail string) {
			seen.mu.Lock()
			seen.state, seen.detail = state, detail
			seen.mu.Unlock()
		},
	}, seen
}
