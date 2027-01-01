package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"slices"
	"strconv"
	"time"
)

// Listened is at most how much of a file Print listens to, in seconds.
const Listened = 3 * 3600

// Print writes down what a file sounds like, with Chromaprint: a number for each moment, see the package twin.
func Print(ctx context.Context, p string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	out, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-t", strconv.Itoa(Listened)}, In(p), []string{"-vn", "-ac", "1", "-ar", "11025", "-f", "chromaprint", "-fp_format", "raw", "-"})...)
	return out, err
}

// Top says up to how many kHz a file has any sound. It tells a good copy from one that only looks good: a file saved again at a
// higher quality does not get back what the first one had thrown away.
func Top(ctx context.Context, p string, length float64) (float64, error) {
	const (
		rate = 44100
		long = 20
	)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	from := max(0, length/2-long/2)
	raw, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-ss", strconv.FormatFloat(from, 'f', 1, 64), "-t", strconv.Itoa(long)}, In(p), []string{"-vn", "-ac", "1", "-ar", strconv.Itoa(rate), "-f", "f32le", "-"})...)
	if err != nil {
		return 0, err
	}
	t := newTopper(rate, 0)
	for at := 0; at+4 <= len(raw); at += 4 {
		t.add(math.Float32frombits(binary.LittleEndian.Uint32(raw[at:])))
	}
	return t.top(), nil
}

// topOf finds where a spectrum falls into nothing. Encoders cut everything above a point: up to there something is always heard.
func topOf(sum []float64, khz float64) float64 {
	n := len(sum)
	total := sumOf(sum[n/22:n/4]) / float64(n/4-n/22) // from 1 to 5 kHz
	const wide = 24                                   // 250 Hz at a time: a single whistle is not music
	for i := n - wide; i > 0; i-- {
		if total > 0 && sumOf(sum[i:i+wide])/wide > total*1e-6 {
			return math.Round(float64(i+wide)/float64(n)*khz/100) / 10
		}
	}
	return 0
}

// Recognizable is the fingerprint of the first two minutes, as AcoustID wants it.
func Recognizable(ctx context.Context, p string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	out, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-t", "120"}, In(p), []string{"-map", "0:a:0", "-ac", "1", "-ar", "11025", "-f", "chromaprint", "-fp_format", "base64", "-"})...)
	return string(bytes.TrimSpace(out)), err
}
