package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/zcag/lirik/extras"
	"github.com/zcag/lirik/hub"
	"github.com/zcag/lirik/listen"
	"github.com/zcag/lirik/server"
	_ "github.com/zcag/lirik/source/demo"
	_ "github.com/zcag/lirik/source/hook"
	_ "github.com/zcag/lirik/source/spotify"
	_ "github.com/zcag/lirik/source/youtubetv"
	"github.com/zcag/lirik/store"
	"github.com/zcag/lirik/web"
)

const usage = `lirik: what plays on every player you have, with its lyrics in time.

  lirik [now]            what plays now (lirik now -h for the stream and print modes)
  lirik toggle|next|...  control what plays (play, pause, toggle, next, prev, vol N)
  lirik serve            run the server (web app, API, public page)
  lirik token NAME       make an API token called NAME and print it
  lirik backup FILE      write a consistent copy of the database to FILE
  lirik identify         YouTube video ids on stdin, each video and the song it is as JSON lines on stdout
  lirik import-wisp DIR  bring Wisp's Now playing over (sources, lyrics, the list, plays) from its data folder

Settings come from flags or the environment:
  --addr / LIRIK_ADDR              where to listen (default :8740)
  --data / LIRIK_DATA              data folder (default ~/.local/share/lirik)
  --public-url / LIRIK_PUBLIC_URL  lirik's address as others reach it, for sign-in callbacks
  --trust / LIRIK_TRUST            networks treated as the owner without a token, comma separated CIDRs
  --proxies / LIRIK_PROXIES        reverse proxies whose X-Forwarded-For is believed, comma separated CIDRs
  --extras-url / LIRIK_EXTRAS_URL  an OpenAI-compatible endpoint (up to /v1) that makes translations, readings and notes of
                                   lyrics on request; off without one
  --extras-model / LIRIK_EXTRAS_MODEL  the model it runs
  --extras-key / LIRIK_EXTRAS_KEY  its API key, if it needs one
  --extras-lang / LIRIK_EXTRAS_LANG  what lyrics are translated into, ISO 639-1 (default en)

On a Mac with the Spotify app, lirik can listen to a song and write its lyrics down with their times
(Lyrics list → «Распознать»): set it up with scripts/listen-setup.sh (docs/LISTEN.md).
`

func main() {
	cmd, args := "now", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	if cmd == "help" || slices.Contains(args, "-h") && cmd != "now" {
		fmt.Print(usage)
		return
	}
	if slices.Contains([]string{"play", "pause", "toggle", "next", "prev", "vol"}, cmd) {
		if err := control(context.Background(), cmd, args); err != nil {
			fail(err)
		}
		return
	}
	if cmd == "identify" {
		identify()
		return
	}
	if cmd == "now" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := runNow(ctx, args); err != nil {
			fail(err)
		}
		return
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	home, _ := os.UserHomeDir()
	addr := fs.String("addr", env("LIRIK_ADDR", ":8740"), "")
	data := fs.String("data", env("LIRIK_DATA", filepath.Join(home, ".local/share/lirik")), "")
	public := fs.String("public-url", env("LIRIK_PUBLIC_URL", ""), "")
	trust := fs.String("trust", env("LIRIK_TRUST", ""), "")
	proxies := fs.String("proxies", env("LIRIK_PROXIES", ""), "")
	ex := &extras.Maker{}
	fs.StringVar(&ex.URL, "extras-url", env("LIRIK_EXTRAS_URL", ""), "")
	fs.StringVar(&ex.Model, "extras-model", env("LIRIK_EXTRAS_MODEL", ""), "")
	fs.StringVar(&ex.Key, "extras-key", env("LIRIK_EXTRAS_KEY", ""), "")
	fs.StringVar(&ex.Lang, "extras-lang", env("LIRIK_EXTRAS_LANG", "en"), "")
	fs.Usage = func() { fmt.Print(usage) }
	fs.Parse(args)
	if err := os.MkdirAll(*data, 0o700); err != nil {
		fail(err)
	}
	st, err := store.Open(filepath.Join(*data, "lirik.db"), filepath.Join(*data, "secret.key"))
	if err != nil {
		fail(err)
	}
	defer st.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "serve":
		if ex.URL == "" {
			ex = nil
		} else if ex.Model == "" {
			fail(errors.New("--extras-url needs --extras-model"))
		}
		err = serve(ctx, st, *addr, *public, prefixes(*trust), prefixes(*proxies), ex, *data)
	case "token":
		if fs.NArg() != 1 {
			fail(errors.New("lirik token NAME"))
		}
		var tok string
		if tok, err = st.NewToken(ctx, fs.Arg(0)); err == nil {
			fmt.Println(tok)
		}
	case "import-wisp":
		if fs.NArg() != 1 {
			fail(errors.New("lirik import-wisp WISP_DATA_DIR"))
		}
		err = importWisp(ctx, st, fs.Arg(0))
	case "backup":
		if fs.NArg() != 1 {
			fail(errors.New("lirik backup FILE"))
		}
		err = st.Backup(ctx, fs.Arg(0))
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func serve(ctx context.Context, st *store.Store, addr, public string, trust, proxies []netip.Prefix, ex *extras.Maker, data string) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if toks, err := st.Tokens(ctx); err == nil && len(toks) == 0 && len(trust) == 0 {
		log.Info("no tokens yet: make one with `lirik token NAME` and sign in to the web app with it")
	}
	h := &hub.Hub{Store: st, Log: log, PublicURL: public, Extras: ex}
	if tools, err := listen.Find(data); err != nil {
		log.Info("listening to songs is off", "why", err)
	} else {
		h.Listener = tools
		log.Info("listening to songs is on", "demucs", tools.Python != "", "model", filepath.Base(tools.Model))
	}
	if err := h.Start(ctx); err != nil {
		return err
	}
	srv := &server.Server{Hub: h, Log: log, Trusted: trust, Proxies: proxies, Web: web.Dist()}
	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	log.Info("listening", "addr", addr)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func prefixes(list string) []netip.Prefix {
	var out []netip.Prefix
	for _, p := range strings.Split(list, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		pf, err := netip.ParsePrefix(p)
		if err != nil {
			fail(fmt.Errorf("%s is not a CIDR: %w", p, err))
		}
		out = append(out, pf)
	}
	return out
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "lirik:", err)
	os.Exit(1)
}
