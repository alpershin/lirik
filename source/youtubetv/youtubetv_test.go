package youtubetv

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zcag/wisp/internal/connector"
	"github.com/zcag/wisp/internal/connector/connectortest"
	"github.com/zcag/wisp/internal/core"
	"github.com/zcag/wisp/internal/youtube"
)

func chunk(events string) string {
	body := "[" + events + "]\n"
	return fmt.Sprintf("%d\n%s", len(body), body)
}

type fakeLounge struct {
	mu       sync.Mutex
	commands []string
}

func (f *fakeLounge) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		switch r.URL.Path {
		case "/pairing/get_screen":
			if r.PostForm.Get("pairing_code") != "123456789012" {
				io.WriteString(w, `{}`)
				return
			}
			io.WriteString(w, `{"screen":{"screenId":"scr1","loungeToken":"tok1","name":"YouTube on TV"}}`)
		case "/pairing/get_lounge_token_batch":
			io.WriteString(w, `{"screens":[{"screenId":"scr1","loungeToken":"tok2"}]}`)
		case "/pairing/get_screen_availability":
			io.WriteString(w, `{"screens":[{"status":"online"}]}`)
		case "/bc/bind":
			switch {
			case r.Method == http.MethodPost && r.URL.Query().Get("RID") == "1":
				io.WriteString(w, chunk(`[0,["c","SID1","",8]],[1,["S","GS1"]],[2,["loungeStatus",{"devices":"[]"}]],
[3,["nowPlaying",{"videoId":"vid1","currentTime":"12.5","duration":"292.181","state":"1"}]]`))
			case r.Method == http.MethodGet:
				if r.URL.Query().Get("SID") != "SID1" || r.URL.Query().Get("gsessionid") != "GS1" {
					http.Error(w, "Unknown SID", http.StatusBadRequest)
					return
				}
				io.WriteString(w, chunk(`[4,["onHasPreviousNextChanged",{"hasPrevious":"false","hasNext":"true"}]],[5,["onVolumeChanged",{"volume":"40","muted":"false"}]]`))
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			default:
				f.mu.Lock()
				f.commands = append(f.commands, r.PostForm.Get("req0__sc")+" "+r.PostForm.Get("req0_newTime"))
				f.mu.Unlock()
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
}

func fakeYouTube() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/youtubei/v1/player" {
			io.WriteString(w, `{"videoDetails":{"title":"Some Band - Some Song (Official Video)","author":"Some Band","lengthSeconds":"292"},"microformat":{"playerMicroformatRenderer":{"category":"Music"}}}`)
			return
		}
		io.WriteString(w, `{}`)
	}))
}

func TestPairFollowAndControl(t *testing.T) {
	f := &fakeLounge{}
	lsrv := httptest.NewServer(f.handler(t))
	defer lsrv.Close()
	ysrv := fakeYouTube()
	defer ysrv.Close()
	env, rec := connectortest.Env(t, core.Account{ID: 1, Channel: core.YouTubeTV, Label: "Bedroom TV"})
	tv := newTV(env, lsrv.URL)
	tv.yt = &youtube.Client{HTTP: ysrv.Client(), Web: ysrv.URL, Music: ysrv.URL}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := tv.Submit(ctx, map[string]string{"code": "999"}); err == nil {
		t.Fatal("an unknown code links nothing")
	}
	if err := tv.Submit(ctx, map[string]string{"code": "123 456 789 012"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.KVData[kvScreen], `"screenId":"scr1"`) {
		t.Fatalf("screen kept: %v", rec.KVData)
	}
	done := make(chan error, 1)
	go func() { done <- tv.Run(ctx) }()

	var s connector.MediaSession
	deadline := time.Now().Add(5 * time.Second)
	for {
		all := connectortest.TransientOf[connector.NowPlaying](rec)
		var np connector.NowPlaying
		if len(all) > 0 {
			np = all[len(all)-1]
		}
		if len(np.Sessions) == 1 && np.Sessions[0].Volume != nil && len(np.Sessions[0].Can) == 5 {
			s = np.Sessions[0]
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no session: %+v", np)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s.Track.Title != "Some Song" || s.Track.Artists[0] != "Some Band" || s.Track.DurationMs != 292181 || s.PositionMs != 12500 || !s.Playing ||
		s.Device != "Bedroom TV" || s.DeviceKind != "tv" || *s.Volume != 40 || s.Track.Art != "https://i.ytimg.com/vi/vid1/hqdefault.jpg" {
		t.Fatalf("session: %+v", s)
	}
	if err := tv.Control(ctx, s.ID, connector.MediaCommand{Op: connector.MediaSeek, PositionMs: 61000}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	got := strings.Join(f.commands, ",")
	f.mu.Unlock()
	if got != "getNowPlaying ,seekTo 61.000" {
		t.Fatalf("commands: %s", got)
	}
	if err := tv.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNotASongIsLeftOut(t *testing.T) {
	c := playing{video: "vid1", state: "1"}
	if _, ok := session(c, known{video: youtube.Video{Title: "My day at the zoo"}}, "TV"); ok {
		t.Fatal("a video that is not a song shows")
	}
	if _, ok := session(playing{video: "vid1", state: "-1"}, known{song: &youtube.Song{Title: "x"}}, "TV"); ok {
		t.Fatal("a stopped video shows")
	}
}

func TestChunksAcrossLines(t *testing.T) {
	l := &lounge{}
	var got []string
	body := "40\n[[0,[\"c\",\"S1\"]]\n,[1,[\"S\",\"G1\"]]\n]\n57\n[[2,[\"onStateChange\",{\"state\":\"2\",\"currentTime\":\"3\"}]]]\n"
	if err := l.read(strings.NewReader(body), func(e event) { got = append(got, e.Type+e.str("state")) }); err != nil {
		t.Fatal(err)
	}
	if !l.joined() || strings.Join(got, ",") != "onStateChange2" || l.aid != 2 {
		t.Fatalf("%v %v %d", l.joined(), got, l.aid)
	}
}

func TestASilentPollIsDropped(t *testing.T) {
	silent = 100 * time.Millisecond
	defer func() { silent = 90 * time.Second }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, chunk(`[7,["noop"]]`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	l := &lounge{base: srv.URL}
	start := time.Now()
	if err := l.listen(context.Background(), screen{}, func(event) {}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*time.Second || l.aid != 7 {
		t.Fatalf("took %s, aid %d", took, l.aid)
	}
}
