package youtubetv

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
	"strconv"
	"strings"
	"sync"
	"time"
)

// The Lounge API is what YouTube's phone app speaks to a TV it is linked
// with: the TV keeps a "lounge" on YouTube's servers, and a remote joins it
// with the lounge token of a screen it paired with, then reads its events
// from a long poll and sends commands into it.

var (
	errUnlinked = errors.New("youtube: the TV no longer knows this link")
	errToken    = errors.New("youtube: the lounge token expired")
	errSession  = errors.New("youtube: the lounge session ended")
)

// screen is a TV Wisp is linked with; Token is the lounge token, renewed
// from the screen id whenever YouTube refuses it.
type screen struct {
	ID     string `json:"screenId"`
	Name   string `json:"name"`
	Device string `json:"deviceId"`
	Token  string `json:"loungeToken,omitempty"`
}

type event struct {
	ID   int64
	Type string
	Arg  map[string]any
}

func (e event) str(k string) string {
	switch v := e.Arg[k].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

func (e event) num(k string) (float64, bool) {
	f, err := strconv.ParseFloat(e.str(k), 64)
	return f, err == nil
}

type lounge struct {
	http *http.Client
	base string
	name string

	mu       sync.Mutex
	sid, gs  string
	aid, ofs int64
}

func (l *lounge) post(ctx context.Context, path string, q, form url.Values) (*http.Response, error) {
	u := l.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return l.http.Do(req)
}

func (l *lounge) decode(ctx context.Context, path string, form url.Values, out any) error {
	res, err := l.post(ctx, path, nil, form)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("youtube %s answered %s", path, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// pair links with the TV showing code in YouTube's "Link with TV code".
func (l *lounge) pair(ctx context.Context, code string) (screen, error) {
	var r struct {
		Screen struct {
			ID    string `json:"screenId"`
			Token string `json:"loungeToken"`
			Name  string `json:"name"`
		} `json:"screen"`
	}
	if err := l.decode(ctx, "/pairing/get_screen", url.Values{"pairing_code": {code}}, &r); err != nil {
		return screen{}, err
	}
	if r.Screen.ID == "" || r.Screen.Token == "" {
		return screen{}, errors.New("youtube: no TV shows that code")
	}
	return screen{ID: r.Screen.ID, Name: r.Screen.Name, Token: r.Screen.Token}, nil
}

// token is a fresh lounge token for the screen.
func (l *lounge) token(ctx context.Context, id string) (string, error) {
	var r struct {
		Screens []struct {
			ID    string `json:"screenId"`
			Token string `json:"loungeToken"`
		} `json:"screens"`
	}
	if err := l.decode(ctx, "/pairing/get_lounge_token_batch", url.Values{"screen_ids": {id}}, &r); err != nil {
		return "", err
	}
	for _, s := range r.Screens {
		if s.ID == id && s.Token != "" {
			return s.Token, nil
		}
	}
	return "", errUnlinked
}

// online tells whether the TV is in its lounge now (on, with YouTube open
// or in the background), without joining it.
func (l *lounge) online(ctx context.Context, token string) (bool, error) {
	var r struct {
		Screens []struct {
			Status string `json:"status"`
		} `json:"screens"`
	}
	if err := l.decode(ctx, "/pairing/get_screen_availability", url.Values{"lounge_token": {token}}, &r); err != nil {
		return false, err
	}
	return len(r.Screens) > 0 && r.Screens[0].Status == "online", nil
}

// connect joins the lounge as a remote and hands on the events it answers
// with (the lounge's state, what plays).
func (l *lounge) connect(ctx context.Context, s screen, on func(event)) error {
	form := url.Values{
		"app": {"web"}, "mdx-version": {"3"}, "name": {l.name}, "id": {s.Device}, "device": {"REMOTE_CONTROL"},
		"capabilities": {"que,dsdtr,atp,vsp"}, "magnaKey": {"cloudPairedDevice"}, "ui": {"false"}, "theme": {"cl"},
		"deviceContext": {"user_agent=dunno&window_width_points=&window_height_points=&os_name=android&ms="},
		"loungeIdToken": {s.Token},
	}
	res, err := l.post(ctx, "/bc/bind", url.Values{"RID": {"1"}, "VER": {"8"}, "CVER": {"1"}, "auth_failure_option": {"send_error"}}, form)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := sessionErr(res); err != nil {
		return err
	}
	l.mu.Lock()
	l.sid, l.gs, l.aid, l.ofs = "", "", 0, 1
	l.mu.Unlock()
	if err := l.read(res.Body, on); err != nil {
		return err
	}
	if !l.joined() {
		return errors.New("youtube: the lounge gave no session")
	}
	return nil
}

func (l *lounge) joined() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sid != "" && l.gs != ""
}

func (l *lounge) leave() {
	l.mu.Lock()
	l.sid, l.gs = "", ""
	l.mu.Unlock()
}

func (l *lounge) params(s screen) url.Values {
	l.mu.Lock()
	defer l.mu.Unlock()
	return url.Values{
		"name": {l.name}, "loungeIdToken": {s.Token}, "SID": {l.sid}, "AID": {strconv.FormatInt(l.aid, 10)}, "gsessionid": {l.gs},
		"device": {"REMOTE_CONTROL"}, "app": {"youtube-desktop"}, "VER": {"8"}, "v": {"2"},
	}
}

// listen reads the lounge's events until YouTube ends the poll, or it
// says nothing for longer than its noops allow (nil: poll again), or the
// session or the connection fails.
func (l *lounge) listen(ctx context.Context, s screen, on func(event)) error {
	q := l.params(s)
	q.Set("RID", "rpc")
	q.Set("CI", "0")
	q.Set("TYPE", "xmlhttp")
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(silent, cancel)
	defer idle.Stop()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, l.base+"/bc/bind?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	res, err := streams.Do(req)
	if err == nil {
		defer res.Body.Close()
		if err = sessionErr(res); err == nil {
			err = l.read(heard{res.Body, idle}, on)
		}
	}
	if pctx.Err() != nil && ctx.Err() == nil {
		return nil
	}
	return err
}

var (
	streams = &http.Client{}
	silent  = 90 * time.Second
)

type heard struct {
	io.Reader
	idle *time.Timer
}

func (h heard) Read(p []byte) (int, error) {
	n, err := h.Reader.Read(p)
	if n > 0 {
		h.idle.Reset(silent)
	}
	return n, err
}

// command sends one command into the lounge (req0__sc and its parameters).
func (l *lounge) command(ctx context.Context, s screen, name string, args map[string]string) error {
	if !l.joined() {
		return errors.New("youtube: not in the TV's lounge right now")
	}
	l.mu.Lock()
	form := url.Values{"count": {"1"}, "ofs": {strconv.FormatInt(l.ofs, 10)}, "req0__sc": {name}}
	l.ofs++
	rid := l.ofs
	l.mu.Unlock()
	for k, v := range args {
		form.Set("req0_"+k, v)
	}
	q := l.params(s)
	q.Set("RID", strconv.FormatInt(rid, 10))
	res, err := l.post(ctx, "/bc/bind", q, form)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, res.Body)
	return sessionErr(res)
}

func sessionErr(res *http.Response) error {
	switch {
	case res.StatusCode == http.StatusOK:
		return nil
	case res.StatusCode == http.StatusUnauthorized:
		return errToken
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusGone || res.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w (%s)", errSession, res.Status)
	}
	return fmt.Errorf("youtube lounge answered %s", res.Status)
}

// read takes the chunks of a bind answer: a length line, then a JSON array
// of [id, [type, args...]] over one or more lines.
func (l *lounge) read(r io.Reader, on func(event)) error {
	br := bufio.NewReader(r)
	var chunk []byte
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			t := bytes.TrimSpace(line)
			switch {
			case len(chunk) == 0 && isLength(t):
			default:
				chunk = append(chunk, line...)
				if json.Valid(chunk) {
					l.events(chunk, on)
					chunk = chunk[:0]
				}
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func isLength(b []byte) bool {
	_, err := strconv.Atoi(string(b))
	return len(b) > 0 && err == nil
}

func (l *lounge) events(chunk []byte, on func(event)) {
	var raw [][]json.RawMessage
	if json.Unmarshal(chunk, &raw) != nil {
		return
	}
	for _, r := range raw {
		if len(r) != 2 {
			continue
		}
		var e event
		var body []json.RawMessage
		if json.Unmarshal(r[0], &e.ID) != nil || json.Unmarshal(r[1], &body) != nil || len(body) == 0 || json.Unmarshal(body[0], &e.Type) != nil {
			continue
		}
		l.mu.Lock()
		l.aid = max(l.aid, e.ID)
		l.mu.Unlock()
		switch e.Type {
		case "c", "S":
			var v string
			if len(body) > 1 && json.Unmarshal(body[1], &v) == nil {
				l.mu.Lock()
				if e.Type == "c" {
					l.sid = v
				} else {
					l.gs = v
				}
				l.mu.Unlock()
			}
			continue
		}
		if len(body) > 1 {
			json.Unmarshal(body[1], &e.Arg)
		}
		on(e)
	}
}

func seconds(ms int64) string { return strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64) }
