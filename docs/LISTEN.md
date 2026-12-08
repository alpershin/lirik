# Listening to songs for their lyrics

For songs no lyrics source has, lirik can listen and write the words down with their times. In the web app's
**Lyrics list**, «Распознать» on a song: the Spotify app on lirik's Mac plays it through, muted, while lirik records only
that app's sound; Demucs takes the voice out of the mix and Whisper (whisper.cpp, on the Mac's GPU) hears the words. The
lirik finds the stretches of voice itself and has Whisper hear each on its own, so times hold to the end of the
song (Whisper's own voice detection drifts seconds early with every pause). The
result opens in LRC Studio as a draft to check and save. Paste the song's words first if you have them, and Whisper only
times them, which is far more exact than what it hears over a beat.

Everything runs on the Mac; nothing is sent anywhere, and the recording is deleted once heard.

## Setup

macOS 14.2 or later on Apple silicon, with the Spotify app signed in:

    scripts/listen-setup.sh

It installs whisper-cpp, ffmpeg and uv with Homebrew, downloads the Whisper model (large-v3-turbo, 1.6 GB) into
`~/.local/share/lirik/models`, makes a Python with Demucs in `~/.local/share/lirik/demucs-venv`
(about 1 GB more), and builds `bin/lirik-listen` (`make listen`). Restart `lirik serve`; its log says
`listening to songs is on`, or what is missing.

The first time, macOS asks the app that runs lirik (your terminal) for leave to record system audio and to control
Spotify; allow both (System Settings → Privacy & Security → Screen & System Audio Recording, and → Automation).

## What to expect

A song takes its own length to record, then about a quarter of that to separate and hear. Rap over a loud beat comes out
roughly; with the words pasted, lines are timed to within a few tenths of a second. While it listens, Spotify plays
nothing else on any of your devices: it is one account, so avoid it during a party.

`tools/listen/listen.swift` is the recorder: a Core Audio process tap on the Spotify app, muted, driven over AppleScript.
`lirik-listen --track spotify:track:ID --out song.wav` runs it alone.
