# lirik API

Everything lirik's own screens do goes through this API. JSON in and out; errors are `{"error": "..."}` with a fitting status.

**Auth.** Send a token as `Authorization: Bearer TOKEN` (make one with `lirik token NAME`, or under Settings). The web app signs in
with the same token and keeps it in a cookie. Requests from a network given with `--trust` need none. The public page and the
report hooks have their own credentials, below.

## Now playing

`GET /api/v1/player` is every session, the playing ones first, then the paused ones of the last hour, most recent first:

```json
{
  "now": "2026-05-01T20:15:03.120Z",
  "sessions": [{
    "key": "3:desk", "sourceId": 3, "source": "spotify", "id": "desk",
    "player": "Spotify", "device": "Kitchen", "deviceKind": "speaker",
    "track": {"id": "t1", "title": "Paper Lanterns", "artists": ["The Night Shift"], "album": "Low Tide",
              "durationMs": 48000, "link": "https://open.spotify.com/track/t1"},
    "playing": true, "positionMs": 12000, "at": "2026-05-01T20:15:02.900Z",
    "volume": 60, "shuffle": false, "repeat": "all",
    "from": {"kind": "album", "name": "Low Tide"},
    "can": ["play", "pause", "next", "previous", "seek", "volume", "shuffle", "repeat"],
    "art": "/api/v1/player/art/9f2c...", "artColor": "#6d3fc9",
    "lyrics": {"synced": true, "lines": [{"at": 2000, "text": "Paper lanterns on the water"}],
               "source": "LRCLIB", "origin": "lookup", "url": "https://lrclib.net/api/get/123",
               "record": "#123 · The Night Shift, Paper Lanterns, 0:48", "match": "exact title and artist, the recording's length"},
    "lyricsState": "found",
    "lyricsFlag": null
  }]
}
```

- `positionMs` is where the track was at `at`. While `playing`, a client adds the time since `at` (on the server's clock: `now`
  says what it is) to follow the song between reports.
- `deviceKind` is computer, phone, speaker, tv, car or other. `track.kind` is track (the default), episode, ad or talk.
- `lyrics.origin` is `manual` (given through this API), `player` (the source's own) or `lookup`. `lyricsState` is `found`,
  `none` or `looking`. An instrumental has `instrumental: true` and no lines.
- `lyricsFlag` is the song's open entry on the lyrics list.
- `extras` (top level) is true when lirik can make translations and readings ([Extras](#extras)); `lyrics.extras` and the
  extra fields on each line are there once they are asked for.

`GET /api/v1/player/live` streams the same view as server-sent events: now, then whole every time it changes, with a comment every
25 s.

`POST /api/v1/player/control` `{"session": "3:desk", "op": "seek", "positionMs": 61000}` runs one command: `play`, `pause`,
`next`, `previous`, `seek` (`positionMs`), `volume` (`volume`, 0 to 100), `shuffle` (`shuffle`), `repeat` (`repeat`: off, all,
one). Only what the session's `can` lists.

`POST /api/v1/player/refresh` asks every source for its state now.

`GET /api/v1/player/art/{id}` is a session's cover, from lirik's own origin; `?size=N` scales it to fit N by N as a JPEG.

## Lyrics

`GET /api/v1/lyrics?title=&artist=&durationMs=&audioMs=` is what lirik shows for any song, with `state`; `looking` means ask again
in a moment.

`PUT /api/v1/lyrics` gives a song lyrics. They win over the player's and any lookup, never expire, show wherever the same
recording plays (same title and first artist, length within 2 s), and close the song's entries on the list.

```json
{"title": "Paper Lanterns", "artist": "The Night Shift", "durationMs": 48000,
 "text": "[00:02.00]Paper lanterns on the water\n[00:07.00]Drifting where the river bends",
 "source": "LRCLIB", "url": "https://lrclib.net/api/get/123", "note": "words from LRCLIB #123, timed to this recording"}
```

Name the song by `title`, `artist`, `durationMs` (and `audioMs` for a video of it), or by `session` (a key from the player,
with `title` as a check: it is refused when that session has moved on to another song). `text` is LRC (`[mm:ss.xx]`) or plain
lines. `source`, `url` and `note` show in the lyrics' credit, the public page's too. `DELETE /api/v1/lyrics` with the same song
drops lyrics given before.

`GET /api/v1/lyrics/own` is every song given lyrics, `{"songs": [...]}`, newest first: `title`, `artist`, `album`,
`durationMs`, `audioMs`, where it was heard when lirik knows (`link`, the track on Spotify or YouTube, and `player`) and
`lyrics` (with `lines`, `synced`, `source`, `url`, `note` and `at`, when they were given). Where it was heard comes from the
session the lyrics were set for, else the song's entry on the list, else the next time it plays. Drop one with `DELETE /api/v1/lyrics`
and its `title`, `artist` and `durationMs`.

### Extras

With a provider set up (`--extras-url`, below), lirik makes what goes beside a song's words, once per set of words, when a
screen asks for it: one call to the model for the whole song, kept for good. A re-timing keeps them; changed words make new
ones on the next ask.

```json
"lyrics": {"synced": true,
  "lines": [{"at": 2000, "text": "La Maritza, c'est ma rivière", "lang": "fr", "translation": "The Maritza is my river",
             "ipa": "la ma.ʁit.za sɛ ma ʁi.vjɛʁ", "respell": "lah mah-REET-sah, seh mah ree-VYAIR", "section": "verse",
             "note": "The Maritza is the main river of Bulgaria, where the singer was born."}],
  "extras": {"state": "ready", "lang": "en", "language": "fr", "languages": ["fr"], "title": "",
             "about": "The singer remembers the river of her childhood...", "background": "Sylvie Vartan was born in Bulgaria...",
             "themes": ["exile", "memory"], "mood": "nostalgic", "explicit": false, "original": null,
             "by": "claude-sonnet-5-5", "at": "2026-12-06T19:07:28Z"}}
```

- On each line: `lang`, `translation` (empty when the line is already in `extras.lang`), `ipa`, `respell` (how to say it for
  an English reader; a standard romanization for a non-Latin script), `note` (only where a translation loses something) and
  `section` (verse, chorus, ...). A line repeated gets the same every time.
- `extras.state` is `making`, `ready` or `failed` (with `error`; asked again it tries again after ten minutes). No `extras`
  means none were asked for these words yet. `original` names the song this one covers or adapts, when it does. `own` is
  true for extras given by hand.

`POST /api/v1/lyrics/extras` with the song (`session`, or `title`, `artist`, `durationMs`) makes them and answers at once with
the lyrics, `making`; the live view has them when they are ready. `GET /api/v1/lyrics?...&extras=make` does the same.
`PUT /api/v1/lyrics/extras` gives them by hand: the song, `song` (the fields of `extras`) and `lines`, exactly one per line of
the lyrics shown, in order; they win over made ones and are never made over. `DELETE /api/v1/lyrics/extras` with the song
drops what is kept, so the next ask makes them again.

`GET /api/v1/lyrics/extras` is every song with extras kept, `{"songs": [...]}`, newest first: `key` (names its words),
`title`, `artist`, `lines` (distinct lines) and `song` (the fields of `extras`). `GET /api/v1/lyrics/extras/{key}` is one
whole: `song`, `lines` (each distinct line's extras by its text) and `order` (those texts as first sung).
`DELETE /api/v1/lyrics/extras/{key}` drops it. The web app's **Translations** page reads these.

### The lyrics list

`GET /api/v1/lyrics/list` (`?all=true` for closed ones too) is `{"flags": [...]}`, newest first: `id`, the song as the player
reported it (`title`, `artist`, `album`, `durationMs`, `audioMs`, `link`, `player`), `problem` (missing, words, timing, other),
`note`, `atMs` (where in the track), `shown` (the lyrics shown then, without lines), `by` (`lirik` for a song that played a
minute with none) and `at`, then `resolvedAt`, `resolvedBy` and `resolution` once closed.

`POST /api/v1/lyrics/list` puts a song on it: the song as above (or `session`), `problem`, `note`, `atMs`. A song already on it
has its entry changed. `DELETE /api/v1/lyrics/list` with the song closes its entries. `POST /api/v1/lyrics/list/{id}/resolve`
`{"resolution": "instrumental"}` closes one when there is nothing to give.

### Listening

On a Mac set up for it ([LISTEN.md](LISTEN.md)), lirik listens to a song and writes its lyrics down with their times: the
Spotify app on lirik's machine plays it through, muted, Demucs takes the voice out and Whisper does the rest. One song at a
time; whatever Spotify played stops.

`GET /api/v1/lyrics/listen` is `{"available": true, "job": {...}}`: whether this server can, and the song being listened to or
the last one (`null` when none was since it started): `id`, `title`, `artist`, `album`, `durationMs`, `track` (the Spotify URI),
`stage` (starting, recording, separating, recognizing, then done, failed or stopped), `done` (how much of the stage, 0–1),
`error`, `started`, `ended`, and once done `result`: `lrc`, `lines`, and with words given `given` and `matched` (lines heard).
`POST /api/v1/lyrics/listen` starts one: the song (`title`, `artist`, `album`, `durationMs`), `link` (its Spotify link or URI;
without one it is searched for) and `text` (its words, when known: they are timed rather than written down). 409 while another
runs, 404 when the server can't listen. `DELETE /api/v1/lyrics/listen` stops it. The LRC is a draft: nothing is saved until
it is given with `PUT /api/v1/lyrics`.

## History

`GET /api/v1/history?since=&until=` is every play started in the span (RFC 3339 times or dates; the last week by default),
oldest first: the source, player, device, the track, what it played from, `startedAt`, `endedAt`, `listenedMs` (time really
playing), `startPositionMs`, `maxPositionMs`, `pauses` and `seeks`.

`GET /api/v1/history/top?since=&until=&limit=` is `{"songs": [...], "artists": [...]}`, by time listened.

## Sources

`GET /api/v1/kinds` lists what lirik can read, with each one's setup form. `GET /api/v1/sources` lists the connected ones with
`state` (connected, waiting, failed, off) and `detail`; a source waiting on you has `setup`.

`POST /api/v1/sources` `{"kind": "spotify", "label": "Spotify"}` connects one. `POST /api/v1/sources/{id}/setup` answers its
form. `PATCH /api/v1/sources/{id}` `{"label": "...", "enabled": false}`, `DELETE /api/v1/sources/{id}`.

`GET /api/v1/sources/{id}/hook` is a report hook's `path` and `secret`.

## Report hook

Any player of your own reports to a **Report hook** source. Post to its path with its secret as `Authorization: Bearer SECRET`
(or `X-Lirik-Key`, or `?key=`); any origin may post, so a web page or a browser extension can.

```json
{"reporter": "laptop", "ttlS": 90, "waitS": 25,
 "sessions": [{"id": "tab-1", "player": "My radio", "device": "Laptop", "deviceKind": "computer",
   "playing": true, "positionMs": 61000, "at": "2026-05-01T20:15:02Z",
   "track": {"title": "Paper Lanterns", "artists": ["The Night Shift"], "durationMs": 48000, "art": "https://..."},
   "lyrics": {"synced": true, "lines": [{"at": 2000, "text": "..."}]},
   "can": ["play", "pause", "seek"]}]}
```

- Each post replaces what the same `reporter` said. A session not reported again within its ttl (90 s by default, at most 6 h)
  is gone, since a closed tab never says goodbye. An empty list says nothing plays.
- `track.art` is a public address or a `data:` address. `app` names an Android app: a YouTube app's video is identified as the
  song it is.
- **Commands.** A reporter with an address of its own names it as `control`, and gets `POST {"session", "op", ...}` there with
  the same secret. One nothing can reach sets `waitS`: the answer comes when lirik has a command for it or the wait is over, as
  `{"commands": [...], "sessions": [...]}`, where `sessions` is each of its sessions as lirik shows it (`lyrics`, `lyricsState`,
  `artColor`, `lyricsFlag`). It is answered early when that changes, so a player shows lyrics set elsewhere within a moment.
- `flagLyrics: {"session", "problem", "note", "atMs"}` puts one of its sessions on the lyrics list; `{"session", "clear": true}`
  takes it off.
- `makeExtras: ["tab-1"]` asks lirik to make the [extras](#extras) of what those sessions show, while it can (the answer says
  `"extras": true`); they come back in `sessions` like the rest.

## The public page

`/nowplaying` is the page; it reads `GET /nowplaying/state` and `GET /nowplaying/live` (`?k=&c=`, the keys unlocking gave).
`POST /nowplaying/unlock` `{"passcode"}` gives `{"key", "control"}`; `POST /nowplaying/control` and `/nowplaying/flag` take
`control`. `POST /nowplaying/extras` `{"k", "c"}` makes the [extras](#extras) of the song the page shows. The owner turns it on with `PUT /api/v1/share` `{"passcode": "...", "controlPasscode": "..."}` (`""` for none) and
off with `DELETE /api/v1/share`.

`GET /api/v1/share/invite` gives the party screen what its QR code needs: `{"key", "publicUrl"}`, the key that opening the page
gives (`""` while it asks for no passcode, never the controls' key) and `--public-url`. The QR code opens
`/nowplaying?order=1#k=KEY`: the page keeps the key as if its passcode had been entered, takes it out of the address, and opens the
song search. 404 while the page is off.

The page can also have a screen's PIN (`"screenPasscode"` in `PUT /api/v1/share`), for the party's TV: unlocking with it gives
`control` like the controls' PIN does, and that key also lets the page play Spotify in its own browser:
`POST /nowplaying/web-token` `{"c"}` gives the Web Playback SDK its token and `POST /nowplaying/transfer`
`{"c", "deviceId", "play"}` moves the playback there. The page's view says `webPlay` only to a page holding it; the view's and
the controls' PINs never get a token (403).

## MCP

`/mcp` is a streamable HTTP MCP server, with a token like the rest. Tools: `now_playing`, `lyrics_list`, `get_lyrics`,
`set_lyrics`, `flag_lyrics`, `resolve_lyrics`, `make_extras`, `set_extras`, `history`.
