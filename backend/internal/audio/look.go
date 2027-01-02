package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Look is a sound as an editing desk needs to see it: fine enough to cut between two words.
type Look struct {
	Length   float64 `json:"length"`
	Loudness float64 `json:"loudness"` // LUFS: -70 when it is too short or too soft to tell
	Rate     int     `json:"rate"`     // peaks in a second
	Peaks    []byte  `json:"peaks"`    // from 0 to 255, on a scale that shows what is soft too
}

const lookRate = 50

// LookAt reads a file once, behind everything else: an hour takes some seconds.
func LookAt(ctx context.Context, p string) (*Look, error) {
	const hz = 8000
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	cmd := quietly(ctx, "ffmpeg", slices.Concat([]string{"-hide_banner", "-nostats"}, In(p), []string{"-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(hz), "-f", "s16le", "pipe:1",
		"-map", "0:a:0", "-af", "ebur128=framelog=quiet", "-f", "null", "-"})...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var said strings.Builder
	cmd.Stderr = &said
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	l := &Look{Rate: lookRate}
	buf := make([]byte, hz/lookRate*2)
	n := 0
	for {
		k, err := io.ReadFull(out, buf)
		top := 0
		for i := 0; i+1 < k; i += 2 {
			v := int(int16(binary.LittleEndian.Uint16(buf[i:])))
			top = max(top, v, -v)
		}
		if k > 1 {
			n += k / 2
			l.Peaks = append(l.Peaks, PeakByte(float64(top)/32768))
		}
		if err != nil {
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errors.New("no sound")
	}
	l.Length, l.Loudness = float64(n)/hz, lufs(said.String())
	return l, nil
}

// PeakByte is the square root of a peak: on a line it is what the eye expects.
func PeakByte(v float64) byte { return byte(math.Round(255 * math.Sqrt(min(1, max(0, v))))) }

func lufs(said string) float64 {
	if m := reI.FindAllStringSubmatch(said, -1); len(m) > 0 {
		if v, err := strconv.ParseFloat(m[len(m)-1][1], 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			return max(v, -70)
		}
	}
	return -70
}

// LoudnessOf measures a sound while somebody writes it, as stereo floats.
func LoudnessOf(ctx context.Context, hz int, write func(io.Writer) error) (float64, error) {
	cmd := Command(ctx, "ffmpeg", "-hide_banner", "-nostats", "-f", "f32le", "-ar", strconv.Itoa(hz), "-ac", "2", "-i", "pipe:0", "-af", "ebur128=framelog=quiet", "-f", "null", "-")
	in, err := cmd.StdinPipe()
	if err != nil {
		return 0, err
	}
	var said strings.Builder
	cmd.Stderr = &said
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	err = errors.Join(write(in), in.Close())
	if e := cmd.Wait(); err == nil {
		err = e
	}
	return lufs(said.String()), err
}

// exactly are the arguments that take some seconds out of a file, to the very sample: a little before, so that the decoder is
// already running, and then the rest of the way one sample at a time. Past the end of the file there is silence.
func exactly(p string, from, long float64, hz int) []string {
	pre, n := min(from, 0.5), strconv.Itoa(int(math.Round(long*float64(hz))))
	return slices.Concat([]string{"-v", "error", "-ss", fmt.Sprintf("%.3f", from-pre), "-t", fmt.Sprintf("%.3f", long+pre+0.1)}, In(p), []string{"-vn", "-map_metadata", "-1",
		"-af", fmt.Sprintf("aresample=%d,atrim=start_sample=%d,asetpts=PTS-STARTPTS,apad=whole_len=%s,atrim=end_sample=%s", hz, int(math.Round(pre*float64(hz))), n, n), "-ar", strconv.Itoa(hz), "-ac", "2"})
}

// Piece is some seconds of a file, for a page that plays them together with others. Opus weighs little; not every browser can read
// it, and FLAC is for the others.
func Piece(ctx context.Context, w io.Writer, p string, from, long float64, opus bool) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := append(exactly(p, from, long, 44100), "-c:a", "flac", "-compression_level", "3", "-sample_fmt", "s16", "-f", "flac", "pipe:1")
	if opus {
		args = append(exactly(p, from, long, 48000), "-c:a", "libopus", "-b:a", "128k", "-f", "ogg", "pipe:1")
	}
	cmd := Command(ctx, "ffmpeg", args...)
	cmd.Stdout = w
	return cmd.Run()
}

// Part is the same as stereo floats. Whoever reads it has to call the function in the end.
func Part(ctx context.Context, p string, from, long float64, hz int) (io.Reader, func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := Command(ctx, "ffmpeg", append(exactly(p, from, long, hz), "-f", "f32le", "pipe:1")...)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return out, func() { cancel(); _ = cmd.Wait() }, nil
}
