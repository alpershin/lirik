#!/bin/sh
# Sets up listening on a Mac (Apple silicon): whisper.cpp and ffmpeg from
# Homebrew, the Whisper model, Demucs in its own
# Python, and lirik-listen next to lirik's binary. Run it from anywhere;
# again to fill in what is missing. Then restart `lirik serve`.
set -eu

DATA="${LIRIK_DATA:-$HOME/.local/share/lirik}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

[ "$(uname)" = Darwin ] || { echo "listening needs macOS" >&2; exit 1; }
command -v brew >/dev/null || { echo "needs Homebrew (https://brew.sh)" >&2; exit 1; }

command -v whisper-cli >/dev/null || brew install whisper-cpp
command -v ffmpeg >/dev/null || brew install ffmpeg
command -v uv >/dev/null || brew install uv

mkdir -p "$DATA/models"
get() {
	if [ ! -s "$DATA/models/$1" ]; then
		echo "downloading $1"
		curl -fL --progress-bar -o "$DATA/models/$1.part" "$2"
		mv "$DATA/models/$1.part" "$DATA/models/$1"
	fi
}
get ggml-large-v3-turbo.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo.bin

# Demucs takes the voice out of the mix, which Whisper hears far better.
if [ ! -x "$DATA/demucs-venv/bin/python" ]; then
	uv venv -q --python 3.12 "$DATA/demucs-venv"
fi
VIRTUAL_ENV="$DATA/demucs-venv" uv pip install -q "torch==2.8.*" "torchaudio==2.8.*" demucs soundfile

mkdir -p "$ROOT/bin"
swiftc -O -o "$ROOT/bin/lirik-listen" "$ROOT/tools/listen/listen.swift"

echo "ready: restart lirik serve, then use «Распознать» in the Lyrics list"
