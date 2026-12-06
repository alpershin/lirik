# lirik

**What plays on every player you have, with its lyrics in time, on every screen you look at.**

lirik follows Spotify on any device, YouTube on your TV, in Chrome and on your phone, and anything else that can say what it
plays. It finds the song, finds its lyrics and scrolls them as they are sung, lets you play, pause, skip and seek from wherever
you are, and keeps every play for good. It is one Go binary and one SQLite file on your own machine.

<picture>
  <img src="docs/img/now.webp" alt="lirik's player: on the left the cover of Scarborough Fair by The Night Shift, Van Gogh's The Starry Night, with the progress bar, previous, pause, next, shuffle and repeat, and the desk speaker it plays on. On the right the lyrics, large, the line sung now lit and the ones around it fading, over a backdrop tinted by the cover.">
</picture>

- **[Every player, one place](#players).** Spotify, YouTube on any TV, YouTube and YouTube Music in Chrome, every app on your Android phone, and your own players through a small hook.
- **[The right song](#the-right-song).** A music video, a live take or a cover is matched to the song it is, so its lyrics are the song's.
- **[Lyrics in time](#lyrics).** Synced lyrics from [LRCLIB](https://lrclib.net), the player's own, or yours, timed to the recording that plays.
- **[A list of what to fix](#the-lyrics-list).** Flag lyrics that are wrong or missing while they play; songs that played a minute with none join on their own. Your tools or agents work through it over the API.
- **[Big, readable screens](#screens).** A player for the desk, the phone and the car (Android Auto), a public page to share, lyrics beside the YouTube video, a line in your terminal or menu bar.
- **[Everything you played](#history).** Every play from every player, kept for good, with your top songs and artists.
- **[Yours to build on](#api).** A small HTTP API, a live event stream and an MCP endpoint for agents.

```sh
git clone https://github.com/zcag/lirik && cd lirik && make build
./bin/lirik token me      # a token to sign in with
./bin/lirik serve         # then open http://localhost:8740
```

## Players

Connect them under **Sources**. Each one reports what plays on it; lirik shows them all, the one playing first.

| Player | How | Controls |
|---|---|---|
| **Spotify** | your own app at developer.spotify.com, signed in through lirik | play, pause, skip, seek, volume, shuffle, repeat (Premium) |
| **YouTube on a TV** | linked like YouTube's phone app, with the TV's "Link with TV code": any TV with the YouTube app (Android TV, Apple TV, smart TVs) | play, pause, skip, seek, volume |
| **YouTube in Chrome** | the [extension](extension) in this repo, for YouTube and YouTube Music tabs | play, pause, skip, seek |
| **Your Android phone** | the [app](android) in this repo reads every app's player (Spotify, YouTube, podcasts, radio) | what the app takes |
| **Anything else** | a report hook: post what plays as JSON, get commands back ([API](docs/API.md#report-hook)) | what you implement |
| **Demo** | two made-up songs on a loop, to try lirik out | everything |

## The right song

A YouTube video's title is not a song: "Artist - Song (Official Video)", "Song | Live at ...", a channel named "ArtistVEVO", a
title in the wrong order. lirik reads the video the way YouTube Music files it (its entry for the video, the music card in the
description, an auto-generated "Provided to YouTube by" description) and only then the title, and shows nothing for videos that
are not songs. A video of a song carries the length of the song's own recording too, so lyrics timed to the album still fit.

## Lyrics

For each song lirik shows, in order: lyrics you gave it, the player's own, or what LRCLIB has, matched on title, artist and the
recording's length (a radio edit, a live take and a remaster all differ). Lyrics timed to the video that plays win over ones timed
to the album. A small credit says where they came from and opens the record.

Lyrics you give (`PUT /api/v1/lyrics`, LRC or plain lines) are kept for good and follow the song to every player that plays the
same recording. The web app's Your lyrics page lists them, newest first, to search, read with their times, and drop.

## The lyrics list

<picture>
  <img src="docs/img/list.webp" alt="The lyrics list: Slow Fireworks by Ada Lune, no lyrics; Concrete Garden by Mira Vale, wrong words, with the note Second verse is from another song; Kite Season by Juniper & Co, out of sync at 1:01, with the note The chorus comes in about a second late. Each has a Close button.">
</picture>

Flag a song from the player, the public page or the YouTube page: no lyrics, wrong words, out of sync, with a note and the moment.
A song that played a minute with none joins the list on its own. lirik does not try to fix them itself: giving a song lyrics
closes its entries, and anything can do that, by hand or through the [API](docs/API.md#lyrics) and the MCP endpoint, so an agent
of yours can find the words, time them to the recording and set them.

## Screens

- **The player** (above): cover, controls, the device and its volume, and the lyrics large, with sizes, a car style for reading
  from a distance and a lyrics-only view. On a phone it keeps the screen on.
- **The public page** at `/nowplaying`: the song playing now and its lyrics, live, for anyone with the address, nothing about
  where it plays. A passcode if you want one, and a second passcode that also opens the controls.
- **Android Auto**: the same stage on the car's screen, lyrics over the whole area.
- **On YouTube**: the extension puts the synced lyrics beside the video and the sung line over it.
- **In a terminal**: `lirik` prints the song and the line sung now; `lirik -w` streams a line per lyric line, for a status
  or menu bar; `lirik -pcr` prints the rest of the song.

<picture>
  <img src="docs/img/public-phone.webp" width="300" alt="The public page on a phone: the lyrics of Scarborough Fair large over a dark tinted backdrop, the line sung now lit, the title, artist and progress under them.">
</picture>

## History

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/history-dark.webp">
  <img src="docs/img/history-light.webp" alt="History for the last 7 days: 5 h 54 min listened, 118 plays, 5 artists; top songs with covers and play counts, top artists with time listened, and every play by day with the time and the device.">
</picture>

Every track any player played, from its first second to the next song: where, on what, how long it really played, how far it got,
its pauses and seeks. The same song reported by two players at once counts once. Nothing expires; `lirik backup FILE` writes a
consistent copy of the database for your backups, and the API hands the plays to anything that wants them.

## Install

lirik needs Go 1.27 and Node 22 to build. `make build` builds the web app into the binary; `make android` builds the Android app
(JDK 17 and the Android SDK, signed with your own key in `~/.config/lirik/android`).

```sh
lirik serve --addr :8740 --data ~/.local/share/lirik --public-url https://lirik.example.com
```

| Flag | Environment | |
|---|---|---|
| `--addr` | `LIRIK_ADDR` | where to listen, `:8740` by default |
| `--data` | `LIRIK_DATA` | the database and its key, `~/.local/share/lirik` by default |
| `--public-url` | `LIRIK_PUBLIC_URL` | lirik's address as your browser reaches it; Spotify's sign-in comes back there |
| `--trust` | `LIRIK_TRUST` | networks that count as you without a token (your home network, a tailnet), comma-separated CIDRs |
| `--proxies` | `LIRIK_PROXIES` | reverse proxies whose `X-Forwarded-For` lirik believes |

Sign in to the web app with a token from `lirik token NAME`. Everything but the public page and the hooks needs one. Put lirik
behind a reverse proxy with TLS before you let it out of your network, and expose only `/nowplaying` there if the public page is
all the world should see.

## API

Every screen is built on the same API, so anything you write gets what they get. The full reference is [docs/API.md](docs/API.md).

```sh
curl -H "Authorization: Bearer $TOKEN" localhost:8740/api/v1/player          # what plays, everywhere
curl -N -H "Authorization: Bearer $TOKEN" localhost:8740/api/v1/player/live  # the same, live, as server-sent events
```

Agents connect to `/mcp` (streamable HTTP, with a token) for `now_playing`, `lyrics_list`, `get_lyrics`, `set_lyrics`,
`flag_lyrics`, `resolve_lyrics` and `history`.

## Credits

lirik began as a Spotify lyrics TUI in Rust, inspired by [sptlrx](https://github.com/raitonoberu/sptlrx); that version lives on
the [`rust`](https://github.com/zcag/lirik/tree/rust) branch. Lyrics come from [LRCLIB](https://lrclib.net), a free, open lyrics
database: if lirik shows you lyrics it had to find elsewhere, consider giving them back there.
