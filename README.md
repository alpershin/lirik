# lirik (Karaoke & Party Fork)

A self-hosted synced lyrics server and karaoke screen built on top of [zcag/lirik](https://github.com/zcag/lirik). Single Go binary + embedded Svelte web app + local SQLite database.

[![License: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

## What this fork adds

- **TV Karaoke & Party Mode** — fullscreen karaoke layout on `/nowplaying` with a guest QR code, live Spotify track search & guest queue, real-time lyrics delay adjustment, and PWA support.
- **Browser Spotify Playback** — Spotify Web Playback SDK integration so the party screen can play Spotify directly when unlocked with a screen PIN, plus one-click Spotify re-authentication in **Sources**.
- **LRC Studio** — built-in editor to paste lyrics, tap-sync timestamps along with playback, preview, and save directly into SQLite.
- **Local Whisper Transcription (macOS)** — record a missing track muted from the Spotify desktop app via Core Audio tap, isolate vocals with Demucs, and generate/align timed `.lrc` locally on Apple Silicon with `whisper.cpp` ([docs/LISTEN.md](docs/LISTEN.md)).
- **Smart Lyrics Lookup** — improved LRCLIB matching (Latin ↔ Cyrillic transliteration, `ё → е` normalization, broad `?q=` fallback), NetEase Cloud Music synced LRC fallback, and an instant **Retry** button in **Lyrics list** to bypass the 24h miss cache.

## Quick Start

Requires **Go 1.27+** and **Node 22+**.

```sh
make build
./bin/lirik token me
./bin/lirik serve --addr 127.0.0.1:8740 --public-url http://127.0.0.1:8740
```

Open `http://127.0.0.1:8740`, sign in with the printed token, and connect Spotify under **Sources**.

> **Tip:** If your Spotify app's redirect URI uses `http://127.0.0.1:8740/api/v1/sources/<id>/callback`, keep `--public-url http://127.0.0.1:8740` and open the TV/party screen via your public URL so guest QR codes use that origin automatically.

## Public Access with Tailscale Funnel

To share `/nowplaying` with phones and TVs over HTTPS without opening router ports:

```sh
tailscale funnel --bg 8740
tailscale funnel status
```

Your public karaoke page will be available at `https://<your-host>.ts.net/nowplaying`.

> **Note:** Running a full-tunnel VPN alongside Tailscale can break incoming Funnel connections. If `/nowplaying` fails externally, exclude `*.ts.net` and `100.64.0.0/10` in your VPN's split-tunneling settings (or pause the VPN).

## Local Song Recognition (macOS Apple Silicon)

For songs missing from online lyrics databases (macOS 14.2+, Spotify desktop app signed in):

```sh
scripts/listen-setup.sh
```

This installs `whisper-cpp`, `ffmpeg`, `uv`, the `large-v3-turbo` model, a Demucs venv, and builds `bin/lirik-listen`. Restart `lirik serve` and use **«Распознать»** in **Lyrics list** (pasting plain words first yields sub-second timestamp accuracy). See [docs/LISTEN.md](docs/LISTEN.md) for details.

## Common Flags

| Flag | Env var | Default / Purpose |
|---|---|---|
| `--addr` | `LIRIK_ADDR` | `:8740` — listen address |
| `--data` | `LIRIK_DATA` | `~/.local/share/lirik` — SQLite DB, secret key, Whisper models |
| `--public-url` | `LIRIK_PUBLIC_URL` | External URL used for OAuth callbacks and guest QR fallback |
| `--trust` | `LIRIK_TRUST` | Comma-separated CIDRs treated as owner without a token |
| `--proxies` | `LIRIK_PROXIES` | Trusted reverse proxy CIDRs for `X-Forwarded-For` |
| `--extras-url` | `LIRIK_EXTRAS_URL` | OpenAI-compatible `/v1` endpoint for lyrics translations & notes |

Useful commands:

```sh
make check                    # gofmt, go vet, go test, svelte-check
make build                    # build web UI + bin/lirik
./bin/lirik backup backup.db  # consistent SQLite snapshot
```

## Docs, Upstream & License

- HTTP API & MCP reference: [docs/API.md](docs/API.md)
- Local Whisper setup: [docs/LISTEN.md](docs/LISTEN.md)
- Browser extension: [extension/README.md](extension/README.md)
- Based on [zcag/lirik](https://github.com/zcag/lirik). Lyrics powered by [LRCLIB](https://lrclib.net) and NetEase Cloud Music.
- Licensed under [AGPL-3.0](LICENSE).
