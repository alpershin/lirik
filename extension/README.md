# YouTube now playing

A Chrome extension that reports what plays on YouTube and YouTube Music to a report hook source's address, so
lirik shows the song with its synced lyrics, and shows on the YouTube page what lirik shows for it. It is a reporter like any other: lirik's code knows
nothing about YouTube, the extension speaks the report hook's format ([docs/API.md](../docs/API.md#report-hook)).

## Install

1. In lirik, open Sources, Connect a player, **Report hook**; it shows the hook address and secret.
2. In Chrome, `chrome://extensions`, Developer mode, **Load unpacked**, pick this folder.
3. In the extension's options, give the hook address, the secret and a name for the computer, then Save. It needs
   no access to lirik's host: hooks answer any origin, since the secret is what lets a report in.

The popup shows what each tab plays, where the song and the lyrics came from, and moves the lyrics earlier or
later for that video (a music video's intro is not in the album's timing), remembered per video. Look again
looks the video up anew, keeping what it found on show until the new answer comes. Its top line says when the last report went to lirik, or why lirik refused it: lirik answers a refusal at once and holds a report it took until it has a command for it, so a report still open after 2 s counts as taken.

## How it works

- `page.js` runs in the page and reads YouTube's own player (`#movie_player`: the video, its position, playing or
  not, an ad showing, the player response's category and description) twice a second, and passes it on when
  something changed and every 15 s. `relay.js` hands that to the worker.
- `background.js` keeps the tabs, finds each video's song once (kept for 30 days), and posts every tab as one
  report (`ttlS` 120, one session per tab) after each change and again whenever the last one is answered. YouTube's internal API refuses requests from an
  extension's origin, so a session rule (`declarativeNetRequest`) gives the worker's own requests YouTube's.
- **Which song** (`identify.js`, strongest first): YouTube Music's entry for the video (`next`, no sign-in;
  official videos and audio tracks carry the song, its artists and album), the Music card in the video's
  description (YouTube's `next`), an auto-generated "Provided to YouTube by" description, and last the title
  and channel, parsed like Web Scrobbler does, but only for videos YouTube files under Music. A bare "A - B" is as
  often track - artist, so the side that is the artist is the one the channel names, then the one YouTube Music's
  song search has as the other side's artist, then the one the description names ("Artist: ...", "Song: ...");
  when none tells, the title stays whole with no artist rather than a guess. Anything else is
  not reported at all (nor an ad before it): Now playing is for music. The song's audio track from YouTube Music's song search adds the
  album, the album's length and a square cover.
- **Lyrics** (`lyrics.js`): LRCLIB by title and artist, then a free search. A record must name the same song and
  artist; one timed to the video itself (its length within 2 s of the video's) wins, then one timed to the album,
  then the closest within 15 s, synced before plain. Without one, YouTube Music's own lyrics, untimed (it gives
  timings only to signed-in apps). Lyrics always go with the report, so lirik does not look them up again; LRCLIB's
  name their record (`url`, `record`) and the length they matched (`match`), which Now playing shows in its credit.
- **On the page** (`stage.js`, `stage.css`, `stage-view.js`): the answer to every report carries each tab as
  lirik shows it (its lyrics, the user's own given in lirik winning over the extension's, and the
  cover's colour), and lirik answers a waiting report early when that changes, so lyrics set in lirik reach the page
  within a moment. The worker sends each tab its view when it changes. On a watch page a panel sits above the
  recommendations (below the title in a narrow window): the song, its cover, a card tinted by the cover's colour,
  the synced lyrics following the video (a line seeks there, a scroll holds them for a few seconds; before the
  first line, how long until it and that line lit), where they came from (click for the record, the match and the
  note), the offset, and a fold. While a video YouTube files under Music is still being identified the panel shows
  it waiting. The sung line, with the next one, also shows over the video (in full screen and the mini player too),
  above the controls while they show and at the top while captions are on, and the first line after a pause shows
  3 s ahead; the caption button in the panel turns that off. On YouTube Music, synced lyrics take over its Lyrics
  tab (its own untimed ones stay when there are none). The dot on the lirik mark is green while reports reach lirik,
  and the mark opens Now playing.
  The flag in the panel marks the song's lyrics in lirik as missing, wrong words, out of sync or something else,
  with a note and the moment in the video, for an agent to fix (the report's `flagLyrics`); it shows without a
  hover, next to "Look again" when there are no lyrics, and stays lit, and the popup says so, until the flag is closed.
  Shift L turns the line over the video on and off. The popup's offset moves whichever lyrics show, lirik's
  too (on the page only; the extension's own also go to lirik moved).
- **Controls.** Each report asks lirik to wait (`waitS` 25) and the answer carries the commands for it, so the
  worker always has one report open and sends the next as soon as it returns. A command goes to its tab and
  `page.js` runs it on the player: play, pause, seek and volume through the player's own calls, next and previous
  with YouTube's buttons (offered while the player has them: next to the video up next, previous in a playlist or
  on YouTube Music). A video that has not started yet (the one after a skip, before it plays) is reported paused,
  so it can be started from lirik.

## Develop

`node --test extensions/youtube/test/` runs the unit tests (also in `make check`). `node
extensions/youtube/scripts/try.mjs [videoId title channel seconds category]` resolves videos against the live
services and prints the song and lyrics it would report.

Title parsing follows [Web Scrobbler](https://github.com/web-scrobbler/web-scrobbler) and its metadata-filter
(MIT).
