package clean

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
)

const (
	target = -16.0 // LUFS: what podcasts are made for
	peak   = 0.84  // no sample goes beyond: a compressed file adds a little
)

// made is where the new recording waits for its loudness.
func made(j Job) string { return filepath.Join(j.Dir, "made.flac") }

var integrated = regexp.MustCompile(`I:\s+(-?[\d.]+) LUFS`)

// finish brings the whole to its loudness, in the format it has to have. before is what ffmpeg does first. It says how many dB it took.
func finish(ctx context.Context, j Job, before string) (float64, error) {
	defer os.Remove(made(j))
	out, err := ffmpeg(ctx, "-v", "info", "-nostats", "-i", "file:"+made(j), "-af", "ebur128=framelog=quiet", "-f", "null", "-").CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("loudness: %w: %.300s", err, out)
	}
	gain := 0.0
	if m := integrated.FindAllSubmatch(out, -1); m != nil {
		if l, err := strconv.ParseFloat(string(m[len(m)-1][1]), 64); err == nil && l > -60 {
			gain = min(target-l, 20)
		}
	}
	out, err = ffmpeg(ctx, slices.Concat([]string{"-y", "-i", "file:" + made(j), "-af", before + fmt.Sprintf("volume=%.2fdB,alimiter=limit=%g:attack=4:release=60:level=0:latency=1,aresample=%d", gain, peak, rate)}, j.Encoder, []string{"file:" + j.Out})...).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("%w: %.300s", err, out)
	}
	return gain, nil
}
