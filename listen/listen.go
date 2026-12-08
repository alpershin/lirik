// Package listen makes timed lyrics of a song by listening to it: the
// Spotify app on this Mac plays it muted while lirik-listen records it,
// Demucs takes the voice out of the mix, and Whisper writes down what is
// sung and when. Given the words, it only times them.
//
// Everything runs on this machine: lirik-listen (tools/listen, macOS 14.2+),
// whisper-cli from whisper.cpp with a ggml model, ffmpeg, and optionally a
// Python with demucs. Without Demucs Whisper hears the whole mix, which it
// does far worse.
package listen

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Tools are the programs and models listening takes.
type Tools struct {
	Helper  string // lirik-listen
	Whisper string // whisper-cli
	FFmpeg  string
	Model   string // a ggml Whisper model
	Python  string // a Python with demucs; empty goes without
}

// Find looks for the tools where lirik's setup puts them: lirik-listen next
// to lirik's binary or in data/bin, the models in data/models, Demucs in
// data/demucs-venv, the rest on PATH or in Homebrew's folder. It says what
// is missing when listening can't run.
func Find(data string) (*Tools, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("listening needs macOS")
	}
	t := &Tools{}
	var missing []string
	look := func(name string, dirs ...string) string {
		for _, d := range dirs {
			if p := filepath.Join(d, name); isFile(p) {
				return p
			}
		}
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
		return ""
	}
	exe, _ := os.Executable()
	brew := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if t.Helper = look("lirik-listen", filepath.Dir(exe), filepath.Join(data, "bin")); t.Helper == "" {
		missing = append(missing, "lirik-listen (make listen)")
	}
	if t.Whisper = look("whisper-cli", brew...); t.Whisper == "" {
		missing = append(missing, "whisper-cli (brew install whisper-cpp)")
	}
	if t.FFmpeg = look("ffmpeg", brew...); t.FFmpeg == "" {
		missing = append(missing, "ffmpeg (brew install ffmpeg)")
	}
	models := filepath.Join(data, "models")
	if t.Model = firstFile(filepath.Join(models, "ggml-large-v3-turbo.bin"), glob(filepath.Join(models, "ggml-*.bin"), "silero")); t.Model == "" {
		missing = append(missing, "a Whisper model in "+models)
	}
	if p := filepath.Join(data, "demucs-venv", "bin", "python"); isFile(p) {
		t.Python = p
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing %s", strings.Join(missing, ", "))
	}
	return t, nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func glob(pattern, without string) string {
	ms, _ := filepath.Glob(pattern)
	for _, m := range ms {
		if without == "" || !strings.Contains(filepath.Base(m), without) {
			return m
		}
	}
	return ""
}

func firstFile(ps ...string) string {
	for _, p := range ps {
		if p != "" && isFile(p) {
			return p
		}
	}
	return ""
}

// Job is a song to listen to. Text is its words, when known: they are
// timed rather than written down.
type Job struct {
	Track      string // spotify:track:ID
	DurationMs int64
	Lang       string // ISO 639-1; empty lets Whisper tell
	Text       string
}

// Stages of a job, in order.
const (
	Recording   = "recording"
	Separating  = "separating"
	Recognizing = "recognizing"
)

// Progress hears how far a job is: its stage and how much of it is done,
// 0 to 1.
type Progress func(stage string, done float64)

// Result is what listening made: LRC, how many lines it has, and with the
// words given, how many of them were heard (the rest are placed between).
type Result struct {
	LRC     string `json:"lrc"`
	Lines   int    `json:"lines"`
	Matched int    `json:"matched,omitempty"`
	Given   bool   `json:"given,omitempty"`
}

// Run listens to the song and makes its lyrics. The recording goes with
// the temporary folder it was made in.
func (t *Tools) Run(ctx context.Context, j Job, p Progress) (*Result, error) {
	if p == nil {
		p = func(string, float64) {}
	}
	dir, err := os.MkdirTemp("", "lirik-listen-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	rec := filepath.Join(dir, "song.wav")
	offset, err := t.record(ctx, j, rec, p)
	if err != nil {
		return nil, err
	}
	voice := rec
	if t.Python != "" {
		p(Separating, 0)
		if voice, err = t.separate(ctx, dir, rec, p); err != nil {
			return nil, err
		}
	}
	p(Recognizing, 0)
	clip := filepath.Join(dir, "voice16k.wav")
	if err := t.clip(ctx, voice, clip, offset, j.DurationMs); err != nil {
		return nil, err
	}
	shift := int64(max(-offset, 0) * 1000)
	words, err := t.recognize(ctx, j, clip, dir, p)
	if err != nil {
		return nil, err
	}
	for i := range words {
		words[i].At += shift
		words[i].End += shift
	}
	var lines []Line
	res := &Result{}
	if known := Lines(j.Text); len(known) > 0 {
		lines, res.Matched = Align(known, words)
		res.Given = true
	} else {
		lines = Group(words)
	}
	if len(lines) == 0 {
		return nil, errors.New("no words were heard in the song")
	}
	// Each line from where its voice begins, on the clip's clock.
	if samples, rate, err := readWAV(clip); err == nil {
		for i := range lines {
			lines[i].At -= shift
		}
		lines = Onsets(lines, samples, rate)
		for i := range lines {
			lines[i].At += shift
		}
	}
	res.LRC, res.Lines = LRC(lines), len(lines)
	return res, nil
}

// command runs name with args; cancelling ctx asks it to stop (SIGTERM),
// which lirik-listen needs to pause the player before it lets go.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

type helperEvent struct {
	Event    string  `json:"event"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Offset   float64 `json:"offset"`
	Message  string  `json:"message"`
}

func (t *Tools) record(ctx context.Context, j Job, out string, p Progress) (float64, error) {
	p(Recording, 0)
	most := 900.0
	if j.DurationMs > 0 {
		most = float64(j.DurationMs)/1000 + 30
	}
	cmd := command(ctx, t.Helper, "--track", j.Track, "--out", out, "--max", strconv.FormatFloat(most, 'f', 0, 64))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("starting lirik-listen: %w", err)
	}
	var done *helperEvent
	var failed string
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		var e helperEvent
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch e.Event {
		case "progress":
			if e.Duration > 0 {
				p(Recording, min(e.Position/e.Duration, 1))
			}
		case "done":
			done = &e
		case "error":
			failed = e.Message
		}
	}
	werr := cmd.Wait()
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if failed != "" {
		return 0, errors.New(failed)
	}
	if werr != nil || done == nil {
		return 0, fmt.Errorf("lirik-listen: %v %s", werr, strings.TrimSpace(stderr.String()))
	}
	p(Recording, 1)
	return done.Offset, nil
}

var percent = regexp.MustCompile(`(\d{1,3})%`)

// progressOf hears percentages in what a program prints (progress bars
// redraw with \r) and passes them on.
func progressOf(r io.Reader, stage string, p Progress, keep *strings.Builder, each ...func(string)) {
	sc := bufio.NewScanner(r)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		for i, b := range data {
			if b == '\n' || b == '\r' {
				return i + 1, data[:i], nil
			}
		}
		if atEOF && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		line := sc.Text()
		for _, f := range each {
			f(line)
		}
		if m := percent.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			p(stage, min(float64(n)/100, 1))
		} else if keep != nil && keep.Len() < 4000 && strings.TrimSpace(line) != "" {
			keep.WriteString(line + "\n")
		}
	}
}

func (t *Tools) separate(ctx context.Context, dir, rec string, p Progress) (string, error) {
	out := filepath.Join(dir, "sep")
	var last error
	// Metal first; the CPU when it is not there.
	for _, dev := range []string{"mps", "cpu"} {
		cmd := command(ctx, t.Python, "-m", "demucs", "--two-stems=vocals", "-n", "htdemucs", "-d", dev, "-o", out, rec)
		stderr, err := cmd.StderrPipe()
		if err != nil {
			return "", err
		}
		var log strings.Builder
		if err := cmd.Start(); err != nil {
			return "", fmt.Errorf("starting demucs: %w", err)
		}
		progressOf(stderr, Separating, p, &log)
		err = cmd.Wait()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		voice := filepath.Join(out, "htdemucs", strings.TrimSuffix(filepath.Base(rec), ".wav"), "vocals.wav")
		if err == nil && isFile(voice) {
			return voice, nil
		}
		last = fmt.Errorf("demucs: %v: %s", err, tail(log.String(), 300))
	}
	return "", last
}

// clip is the voice from the track's start, as Whisper takes it: 16 kHz
// mono.
func (t *Tools) clip(ctx context.Context, in, out string, offset float64, durMs int64) error {
	args := []string{"-nostdin", "-loglevel", "error", "-y"}
	if offset > 0 {
		args = append(args, "-ss", strconv.FormatFloat(offset, 'f', 3, 64))
	}
	args = append(args, "-i", in)
	if durMs > 0 {
		args = append(args, "-t", strconv.FormatFloat(float64(durMs)/1000+1, 'f', 3, 64))
	}
	args = append(args, "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", out)
	if b, err := command(ctx, t.FFmpeg, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, tail(string(b), 300))
	}
	return nil
}

// recognize has Whisper hear each stretch of voice in the clip on its own
// (see Voiced), all in one run so the model loads once, and places the
// words on the song's clock by each stretch's start.
func (t *Tools) recognize(ctx context.Context, j Job, clip, dir string, p Progress) ([]Word, error) {
	samples, rate, err := readWAV(clip)
	if err != nil {
		return nil, err
	}
	spans := Voiced(samples, rate)
	if len(spans) == 0 {
		return nil, errors.New("no voice was heard in the song")
	}
	files := make([]string, len(spans))
	args := []string{"-m", t.Model, "-l", cmpOr(j.Lang, "auto"), "-ojf", "-pp"}
	// DTW times each token by where the model listened (not with flash
	// attention); it needs the model's name, which large-v3-turbo has.
	if m := dtwModel(t.Model); m != "" {
		args = append(args, "-nfa", "-dtw", m)
	}
	for i, sp := range spans {
		files[i] = filepath.Join(dir, fmt.Sprintf("voice-%03d.wav", i))
		from, to := int(sp.From)*rate/1000, min(int(sp.To)*rate/1000, len(samples))
		if err := writeWAV(files[i], samples[from:to], rate); err != nil {
			return nil, err
		}
		args = append(args, "-f", files[i])
	}
	cmd := command(ctx, t.Whisper, args...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	var log strings.Builder
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting whisper-cli: %w", err)
	}
	// It names each file as it starts on it, then counts to 100% in it.
	n, at := float64(len(files)), -1.0
	progressOf(stderr, Recognizing, func(stage string, done float64) {
		p(stage, min((max(at, 0)+done)/n, 1))
	}, &log, func(line string) {
		if strings.Contains(line, "processing '") {
			at++
		}
	})
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("whisper-cli: %v: %s", err, tail(log.String(), 300))
	}
	var words []Word
	for i, f := range files {
		b, err := os.ReadFile(f + ".json")
		if err != nil {
			return nil, err
		}
		heard, err := Words(b)
		if err != nil {
			return nil, err
		}
		for _, w := range heard {
			w.At += spans[i].From
			w.End += spans[i].From
			words = append(words, w)
		}
	}
	p(Recognizing, 1)
	return words, nil
}

// dtwModel is whisper-cli's name for the model's attention heads, for
// -dtw; empty for a model it has none for.
func dtwModel(path string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "ggml-"), ".bin")
	name = strings.TrimSuffix(strings.TrimSuffix(name, "-q5_0"), "-q8_0")
	switch name {
	case "tiny", "tiny.en", "base", "base.en", "small", "small.en", "medium", "medium.en", "large-v1", "large-v2", "large-v3", "large-v3-turbo":
		return strings.ReplaceAll(name, "-", ".")
	}
	return ""
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "…" + s[len(s)-n:]
	}
	return s
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// HasCyrillic tells Russian (and kin) titles, so Whisper is told the
// language rather than guessing it over the music.
func HasCyrillic(s string) bool {
	return slices.ContainsFunc([]rune(s), func(r rune) bool { return r >= 0x400 && r <= 0x4FF })
}
