// Package source is how lirik reads a player network: each kind registers
// itself with a setup form and a constructor, and is handed an Env to keep
// its secrets in, report what plays and say how it is doing.
package source

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/zcag/lirik/now"
)

// KV keeps one source's own values: tokens, cursors. They are sealed at
// rest.
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string) error
	Delete(ctx context.Context, key string) error
}

// States a source can be in.
const (
	Connected = "connected"
	Waiting   = "waiting" // on the user: a form to fill, a code to enter
	Failed    = "failed"
)

type Env struct {
	ID    int64
	Label string
	KV    KV
	Log   *slog.Logger
	HTTP  *http.Client
	// Report says what plays now: every session, whole.
	Report func([]now.Session)
	// Status says how the source is doing and, when it waits on the user,
	// what to do.
	Status func(state, detail string)
	// PublicURL is lirik's external address, empty when unknown.
	PublicURL string
}

// Field is one input of a setup form.
type Field struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Type        string `json:"type"` // text, secret
	Required    bool   `json:"required,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Help        string `json:"help,omitempty"`
}

type Form struct {
	Message string  `json:"message"`
	Fields  []Field `json:"fields"`
}

// Kind is one kind of source.
type Kind struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	// Setup is what the user gives to connect it; nil when it needs nothing.
	Setup *Form                         `json:"setup,omitempty"`
	New   func(Env) (now.Source, error) `json:"-"`
}

// Submitter takes the setup form's answers.
type Submitter interface {
	Submit(ctx context.Context, input map[string]string) error
}

// Hook is a source players post their reports to (a browser extension, a
// phone, a web page): Post takes one report and answers it; Secret is what
// a post must carry.
type Hook interface {
	Post(ctx context.Context, body []byte) (any, error)
	Secret(ctx context.Context) (string, error)
}

var (
	mu    sync.Mutex
	kinds = map[string]Kind{}
)

func Register(k Kind) {
	mu.Lock()
	defer mu.Unlock()
	kinds[k.Name] = k
}

func Get(name string) (Kind, bool) {
	mu.Lock()
	defer mu.Unlock()
	k, ok := kinds[name]
	return k, ok
}

func Kinds() []Kind {
	mu.Lock()
	defer mu.Unlock()
	var out []Kind
	for _, k := range kinds {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b Kind) int { return strings.Compare(a.Label, b.Label) })
	return out
}
