package server

import (
	"context"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/zcag/lirik/hub"
	"github.com/zcag/lirik/now"
	"github.com/zcag/lirik/store"
)

type (
	none    struct{}
	viewOut struct{ hub.View }
	listIn  struct {
		All bool `json:"all,omitempty" jsonschema:"include closed entries too"`
	}
	listOut struct {
		Songs []now.Flag `json:"songs"`
	}
	lyricsIn struct {
		Title      string `json:"title" jsonschema:"the song's title as the player reports it"`
		Artist     string `json:"artist,omitempty"`
		DurationMs int64  `json:"durationMs,omitempty" jsonschema:"the recording's length; lyrics are kept per recording"`
		AudioMs    int64  `json:"audioMs,omitempty" jsonschema:"for a video of a song: the song's own recording's length"`
	}
	lyricsOut struct {
		Lyrics *now.Lyrics `json:"lyrics,omitempty"`
		State  string      `json:"state" jsonschema:"found, none or looking (ask again in a moment)"`
	}
	setIn struct {
		hub.Given
	}
	setOut struct {
		Lyrics *now.Lyrics `json:"lyrics,omitempty"`
	}
	makeExtrasIn struct {
		hub.Song
	}
	setExtrasIn struct {
		hub.GivenExtras
	}
	flagIn struct {
		hub.FlagRequest
	}
	resolveIn struct {
		ID         int64  `json:"id"`
		Resolution string `json:"resolution" jsonschema:"what was done or found: fixed, no lyrics exist, instrumental, could not find them, ..."`
	}
	historyIn struct {
		Since string `json:"since,omitempty" jsonschema:"RFC 3339 time or date; a week ago by default"`
		Until string `json:"until,omitempty"`
	}
	historyOut struct {
		Plays []store.Play `json:"plays"`
	}
)

func (s *Server) mcpServer(by string) *mcp.Server {
	m := mcp.NewServer(&mcp.Implementation{Name: "lirik", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: "lirik knows what plays on the user's players, with its lyrics, and keeps a list of songs whose lyrics are missing or wrong. " +
			"To fix one: find the real words, time them to the recording, and give them with set_lyrics (LRC or plain lines); that closes its entries. " +
			"Never invent words: give only lyrics from a real source.",
	})
	mcp.AddTool(m, &mcp.Tool{Name: "now_playing", Description: "Every player's session now: the track, position, whether it plays, and the lyrics shown with their state."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, viewOut, error) {
			return nil, viewOut{s.Hub.View()}, nil
		})
	mcp.AddTool(m, &mcp.Tool{Name: "lyrics_list", Description: "Songs whose lyrics are to be found or fixed: flagged by the user (missing, words, timing, other, with a note and the moment) or played a minute with none (by lirik). Each has the track as the player reported it: give title, artist, durationMs and audioMs back to set_lyrics."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, listOut, error) {
			l, err := s.Hub.List(ctx, in.All)
			return nil, listOut{l}, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: "get_lyrics", Description: "The lyrics lirik shows for a song: the user's own, the player's, or a lookup, with where they came from."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in lyricsIn) (*mcp.CallToolResult, lyricsOut, error) {
			t := now.Track{Title: in.Title, DurationMs: in.DurationMs, AudioMs: in.AudioMs}
			if in.Artist != "" {
				t.Artists = []string{in.Artist}
			}
			l, st, err := s.Hub.LyricsFor(ctx, t)
			return nil, lyricsOut{l, st}, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: "set_lyrics", Description: "Give a song lyrics: LRC lines ([mm:ss.xx]text) timed to the recording that plays, or plain lines. They win over the player's and any lookup, show wherever the song plays at that length, and close its list entries. Name the song by session (a playing session's key, with its title as a check) or by title, artist and durationMs. Say where the words came from in source, url and note. Empty text drops lyrics given before."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in setIn) (*mcp.CallToolResult, setOut, error) {
			l, err := s.Hub.SetLyrics(ctx, in.Given, by)
			return nil, setOut{l}, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: "make_extras", Description: "Make the extras of the lyrics a song shows (its language, what it is about, and each line's translation, IPA, respelling, note and section), with the provider lirik is set up with. It answers at once with state making; get_lyrics shows them once ready (lyrics.extras.state)."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in makeExtrasIn) (*mcp.CallToolResult, setOut, error) {
			l, err := s.Hub.MakeExtras(ctx, in.Song)
			return nil, setOut{l}, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: "set_extras", Description: "Give or fix a song's extras: song (language, title, about, background, themes, mood, explicit, original) and lines, exactly one per line of the lyrics get_lyrics shows, in order (lang, translation, ipa, respell, note, section). Given extras win over made ones. Empty lines drop them, so they are made again."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in setExtrasIn) (*mcp.CallToolResult, setOut, error) {
			if len(in.Lines) == 0 {
				in.Lines = nil
			}
			l, err := s.Hub.SetExtras(ctx, in.GivenExtras, by)
			return nil, setOut{l}, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: "flag_lyrics", Description: "Put a song on the lyrics list on the user's word: problem is missing, words, timing or other."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in flagIn) (*mcp.CallToolResult, now.Flag, error) {
			f, err := s.Hub.Flag(ctx, in.FlagRequest, by)
			return nil, f, err
		})
	mcp.AddTool(m, &mcp.Tool{Name: "resolve_lyrics", Description: "Close an open list entry when there are no lyrics to give (none exist, instrumental, a mistake), saying why."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in resolveIn) (*mcp.CallToolResult, none, error) {
			return nil, none{}, s.Hub.Resolve(ctx, in.ID, in.Resolution, by)
		})
	mcp.AddTool(m, &mcp.Tool{Name: "history", Description: "Every play in a time span, oldest first: song, source, device, when, how long it really played."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in historyIn) (*mcp.CallToolResult, historyOut, error) {
			parse := func(v string, def time.Time) time.Time {
				if t, err := time.Parse(time.RFC3339, v); err == nil {
					return t
				}
				if t, err := time.ParseInLocation(time.DateOnly, v, time.Local); err == nil {
					return t
				}
				return def
			}
			until := parse(in.Until, time.Now().Add(time.Minute))
			p, err := s.Hub.Store.Plays(ctx, parse(in.Since, until.AddDate(0, 0, -7)), until)
			return nil, historyOut{p}, err
		})
	return m
}

func (s *Server) mcpRoutes() {
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		who, _ := s.who(r)
		return s.mcpServer(who)
	}, nil)
	serve := func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.who(r); !ok {
			writeErr(w, http.StatusUnauthorized, "sign in with a token")
			return
		}
		h.ServeHTTP(w, r)
	}
	for _, m := range []string{"GET", "POST", "DELETE"} {
		s.mux.HandleFunc(m+" /mcp", serve)
	}
}
