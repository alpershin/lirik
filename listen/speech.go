package listen

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
)

// Whisper's own voice detection cuts the quiet out before it listens and
// puts its times back afterwards, and gets that wrong by more with every
// pause: a song's lines drift seconds early by its end. So lirik finds
// where the voice is itself, in the voice Demucs took out, and has Whisper
// hear each stretch on its own, whose start it knows.

// Span is a stretch of a recording, in ms.
type Span struct{ From, To int64 }

const (
	frameMs     = 20
	quietMin    = 400   // ms of quiet that parts two stretches of voice
	voiceMin    = 150   // ms of voice that count
	spanPad     = 200   // ms kept either side of a stretch
	joinGap     = 1500  // stretches this close are heard together…
	joinMax     = 25000 // …while that keeps them this short
	floorDB     = -55.0
	belowLoudDB = 30.0
)

// Voiced are the stretches of samples (mono, at rate) with voice in them:
// frames within 30 dB of the loud ones, joined across short pauses,
// padded, and put together while they stay short enough for Whisper to
// hear at once.
func Voiced(samples []int16, rate int) []Span {
	db, limit := levels(samples, rate)
	if db == nil {
		return nil
	}

	var runs []Span
	for i := 0; i < len(db); {
		if db[i] <= limit {
			i++
			continue
		}
		j := i
		for j < len(db) && db[j] > limit {
			j++
		}
		r := Span{int64(i * frameMs), int64(j * frameMs)}
		if n := len(runs); n > 0 && r.From-runs[n-1].To < quietMin {
			runs[n-1].To = r.To
		} else {
			runs = append(runs, r)
		}
		i = j
	}
	end := int64(len(samples)) * 1000 / int64(rate)
	var out []Span
	for _, r := range runs {
		if r.To-r.From < voiceMin {
			continue
		}
		r = Span{max(r.From-spanPad, 0), min(r.To+spanPad, end)}
		if n := len(out); n > 0 && (r.From-out[n-1].To < joinGap && r.To-out[n-1].From <= joinMax || r.From <= out[n-1].To) {
			out[n-1].To = r.To
		} else {
			out = append(out, r)
		}
	}
	return out
}

// levels is the loudness of each frame, in dB, and the level above which a
// frame has voice: within 30 dB of the loud ones.
func levels(samples []int16, rate int) ([]float64, float64) {
	per := rate * frameMs / 1000
	if per == 0 || len(samples) < per {
		return nil, 0
	}
	db := make([]float64, len(samples)/per)
	for i := range db {
		var sum float64
		for _, s := range samples[i*per : (i+1)*per] {
			v := float64(s) / 32768
			sum += v * v
		}
		db[i] = 10 * math.Log10(sum/float64(per)+1e-12)
	}
	sorted := slices.Clone(db)
	slices.Sort(sorted)
	loud := sorted[len(sorted)*95/100]
	return db, max(loud-belowLoudDB, floorDB)
}

const (
	lateMax   = 4000 // ms a line may start before its voice and be moved up to it
	nearPause = 350  // ms either side of a line's start to look for the pause before it
	pauseMs   = 60   // ms a dip must last to be a pause, not a consonant
	pauseDB   = 12.0 // dB a pause is below the voice after it
	// frames (of 20 ms) the voice stays up where a line begins
	sustainFrames = 4
)

// Onsets moves each line's start to where its voice begins, in the voice
// at rate: Whisper starts a line where the one before it ended, so a line
// would show before it is sung. Where the line's start is quiet, it moves
// up to the voice (by up to lateMax); where it falls in or near singing, it
// moves to the end of the pause just before, if there is one: the
// quietest 60 ms around it, 12 dB below what follows. A line never moves
// past the next one, nor back onto the one before.
func Onsets(lines []Line, samples []int16, rate int) []Line {
	db, limit := levels(samples, rate)
	if db == nil {
		return lines
	}
	out := slices.Clone(lines)
	frame := func(ms int64) int { return min(max(int(ms/frameMs), 0), len(db)-1) }
	for i := range out {
		lo := int64(0)
		if i > 0 {
			lo = out[i-1].At + 300
		}
		hi := int64(len(db)) * frameMs
		if i+1 < len(out) {
			hi = out[i+1].At - 200
		}
		at := out[i].At
		if hi-lo < 100 || at < lo || at > hi {
			continue
		}
		// Quiet where it starts: up to the voice.
		if db[frame(at)] <= limit {
			for k := frame(at); k <= frame(min(at+lateMax, hi)); k++ {
				if db[k] > limit {
					at = int64(k) * frameMs
					break
				}
			}
		}
		// The pause just before the voice, if one is near.
		from, to := frame(max(at-nearPause, lo)), frame(min(at+nearPause, hi))
		quiet := func(k int) float64 { return max(db[max(k-1, 0)], db[k], db[min(k+1, len(db)-1)]) }
		best := -1
		for k := from; k <= to; k++ {
			if best < 0 || quiet(k) < quiet(best) {
				best = k
			}
		}
		if best >= 0 {
			peak := math.Inf(-1)
			for k := best; k < min(best+15, len(db)); k++ {
				peak = max(peak, db[k])
			}
			// The voice comes back where it stays up a while: a consonant
			// ending the line before is heard as a short burst in the pause.
			if floor := quiet(best); peak-floor >= pauseDB {
				mid := floor + (peak-floor)/2
				for k, run := best, 0; k < min(best+25, len(db)); k++ {
					if db[k] < mid {
						run = 0
						continue
					}
					if run++; run == sustainFrames {
						at = int64(k-sustainFrames+1) * frameMs
						break
					}
				}
			}
		}
		out[i].At = min(max(at, lo), hi)
	}
	return out
}

// readWAV reads a 16-bit PCM WAV as ffmpeg writes it (pcm_s16le, mono).
func readWAV(path string) ([]int16, int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, errors.New("not a WAV file")
	}
	rate, bits, chans := 0, 0, 0
	for p := 12; p+8 <= len(b); {
		id, size := string(b[p:p+4]), int(binary.LittleEndian.Uint32(b[p+4:p+8]))
		body := b[p+8 : min(p+8+size, len(b))]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return nil, 0, errors.New("short WAV format")
			}
			chans = int(binary.LittleEndian.Uint16(body[2:4]))
			rate = int(binary.LittleEndian.Uint32(body[4:8]))
			bits = int(binary.LittleEndian.Uint16(body[14:16]))
		case "data":
			if bits != 16 || chans != 1 {
				return nil, 0, fmt.Errorf("WAV is %d-bit with %d channels, not 16-bit mono", bits, chans)
			}
			s := make([]int16, len(body)/2)
			for i := range s {
				s[i] = int16(binary.LittleEndian.Uint16(body[2*i:]))
			}
			return s, rate, nil
		}
		p += 8 + size + size%2
	}
	return nil, 0, errors.New("WAV has no data")
}

// writeWAV writes 16-bit PCM mono.
func writeWAV(path string, s []int16, rate int) error {
	b := make([]byte, 44+2*len(s))
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+2*len(s)))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(2*len(s)))
	for i, v := range s {
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(v))
	}
	return os.WriteFile(path, b, 0o600)
}
