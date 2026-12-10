<p align="center">
  <img src="web/public/icon-512.png" width="144" alt="lirik icon with three white lyric lines and a warm gold highlight dot on a purple rounded square">
</p>

<h1 align="center">lirik · Караоке</h1>
<p align="center"><strong>Synced lyrics and a party karaoke screen for your Spotify, on every TV and phone.</strong></p>
<p align="center">A self-hosted karaoke fork of <a href="https://github.com/zcag/lirik">zcag/lirik</a> — single Go binary, embedded Svelte app, and local SQLite.</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-D4C8E8" alt="AGPL-3.0 license"></a>
  <img src="https://img.shields.io/badge/stack-Go%20%2B%20Svelte-B7D9C9" alt="Go and Svelte">
  <img src="https://img.shields.io/badge/platform-macOS%20%C2%B7%20Web%20%C2%B7%20PWA-E1EDF5" alt="macOS, Web, and PWA">
  <img src="https://img.shields.io/badge/lyrics-LRCLIB%20%2B%20NetEase%20%2B%20Whisper-F2DEC2" alt="LRCLIB, NetEase, and local Whisper">
</p>

<p align="center">
  <a href="#in-action">Screenshots</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#public-access-with-tailscale-funnel">Tailscale Funnel</a> ·
  <a href="#local-whisper-recognition-macos">Local Whisper</a> ·
  <a href="docs/API.md">API</a>
</p>

> Tested on macOS Apple Silicon with the Spotify desktop app, Tailscale Funnel, and mobile Safari/Chrome guests. Everything runs locally on your Mac with no cloud account.

## Why this fork?

- **TV karaoke & guest QR.** Turn any screen into a fullscreen karaoke display with live synced lines, adjustable lyrics delay, and a corner QR code so guests can scan and queue tracks from their phones.
- **Browser Spotify playback.** Unlock `/nowplaying` with a screen PIN to play Spotify directly in the browser via the Web Playback SDK, or search and add songs to the queue on the fly.
- **LRC Studio.** Paste lyrics, tap-sync timestamps while the song plays, preview every line, and save timed `.lrc` straight into your local database.
- **Smart lyrics lookup.** Extends LRCLIB with Russian-aware matching (Latin ↔ Cyrillic transliteration, `ё → е` normalization, broad `?q=` search), falls back to NetEase Cloud Music for synced LRC, and adds a one-click **Retry** button in **Lyrics list**.
- **Local Whisper transcription.** Missing a track completely? On macOS, `lirik` plays it muted in Spotify, isolates vocals with Demucs, and aligns or transcribes timed lyrics locally on Apple Silicon with `whisper.cpp`.

## In action

<p align="center">
  <img src="docs/img/tv-karaoke.png" width="900" alt="Fullscreen TV karaoke screen with large synced lyrics, current track cover, and a guest QR code card">
</p>

| Desktop player | LRC Studio | Lyrics list & Retry |
| --- | --- | --- |
| ![Desktop player with album cover, playback controls, and synced lyrics](docs/img/now.webp) | ![LRC Studio modal with timed LRC lines and sync button](docs/img/lrc-studio.png) | ![Lyrics list showing flagged tracks with one-click retry lookup](docs/img/lyrics-list.png) |

<details>
<summary>More screens (guest mobile view &amp; listening history)</summary>

| Guest phone (`/nowplaying` PWA) | Listening history |
| --- | --- |
| <img src="docs/img/public-phone.webp" width="260" alt="Mobile guest karaoke screen with synced lyrics and track progress"> | ![Dark-mode listening history dashboard with top songs and artists](docs/img/history-dark.webp) |

</details>

## Quick start

Requires **Go 1.27+** and **Node 22+**.

1. Build the embedded web app and Go binary:
   ```sh
   make build
   ```
2. Generate an owner sign-in token:
   ```sh
   ./bin/lirik token me
   ```
3. Start the server:
   ```sh
   ./bin/lirik serve --addr 127.0.0.1:8740 --public-url http://127.0.0.1:8740
   ```
4. Open `http://127.0.0.1:8740`, sign in with the token, and connect **Spotify** (or the built-in **Demo** player) under **Sources**.

> **Tip:** If your Spotify app redirect URI points to `http://127.0.0.1:8740/api/v1/sources/<id>/callback`, keep `--public-url http://127.0.0.1:8740` and open the TV screen through your public URL so guest QR codes automatically use the public address.

### Public access with Tailscale Funnel

Share `/nowplaying` with phones and TVs over HTTPS without opening router ports:

```sh
tailscale funnel --bg 8740
tailscale funnel status
```

Your public karaoke page will be reachable at `https://<your-host>.ts.net/nowplaying`.

### Local Whisper recognition (macOS)

For songs absent from online lyrics databases (macOS 14.2+, Apple Silicon, Spotify desktop app signed in):

```sh
scripts/listen-setup.sh
```

This installs `whisper-cpp`, `ffmpeg`, `uv`, the `large-v3-turbo` model, a Demucs environment, and builds `bin/lirik-listen`. Restart `lirik serve` and click **«Распознать»** on any track in **Lyrics list** (pasting plain words first yields sub-second timestamp alignment). See [docs/LISTEN.md](docs/LISTEN.md) for details.

<details>
<summary>Server flags &amp; useful commands</summary>

| Flag | Env var | Purpose |
| --- | --- | --- |
| `--addr` | `LIRIK_ADDR` | Listen address (default `:8740`) |
| `--data` | `LIRIK_DATA` | SQLite DB, secret key, and Whisper models (default `~/.local/share/lirik`) |
| `--public-url` | `LIRIK_PUBLIC_URL` | External URL for OAuth callbacks and guest QR fallback |
| `--trust` | `LIRIK_TRUST` | Comma-separated CIDRs treated as owner without a token |
| `--proxies` | `LIRIK_PROXIES` | Trusted reverse proxy CIDRs for `X-Forwarded-For` |
| `--extras-url` | `LIRIK_EXTRAS_URL` | OpenAI-compatible `/v1` endpoint for lyrics translations &amp; notes |

```sh
make check                    # gofmt, go vet, go test, svelte-check
make build                    # build web app + bin/lirik
./bin/lirik backup backup.db  # consistent SQLite snapshot
```

</details>

## Known limitations

- **VPN + Tailscale Funnel:** running a full-tunnel VPN alongside Tailscale can drop incoming Funnel connections. Exclude `*.ts.net` and `100.64.0.0/10` in your VPN's split tunneling (or pause the VPN) while sharing `/nowplaying`.
- **Spotify playback control & Web Playback SDK** require a Spotify Premium account.
- **Local Whisper recognition** currently targets macOS 14.2+ on Apple Silicon with the Spotify desktop app.
- Parts of the karaoke, LRC Studio, and recognition UI are in Russian.

## Upstream & license

- Forked from [zcag/lirik](https://github.com/zcag/lirik). Full HTTP &amp; MCP reference in [docs/API.md](docs/API.md); Chrome extension in [extension/](extension/README.md).
- Lyrics lookups use [LRCLIB](https://lrclib.net) and NetEase Cloud Music.
- Licensed under [AGPL-3.0](LICENSE).
