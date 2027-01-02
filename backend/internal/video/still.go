package video

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"openregia/internal/audio"
)

// A still is the video of something that has only a sound: one picture, for as long as it lasts. YouTube takes no sound alone.

// Still writes it. Long is in seconds.
func Still(ctx context.Context, picture image.Image, sound string, long float64, out string, progress func(float64)) error {
	pic := out + ".jpg"
	f, err := os.Create(pic)
	if err != nil {
		return err
	}
	defer os.Remove(pic)
	err = jpeg.Encode(f, picture, &jpeg.Options{Quality: 94})
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	// Few pictures a second are enough for a picture that does not move, and take almost no processor.
	return work(ctx, long, out, progress, slices.Concat([]string{"-loop", "1", "-framerate", "5", "-i", pic}, audio.In(sound), []string{"-map", "0:v", "-map", "1:a:0",
		"-vf", "scale=in_range=pc:out_range=tv,format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-tune", "stillimage", "-crf", "22", "-g", "50", "-threads", "2", "-r", "5",
		"-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-ac", "2", "-t", strconv.FormatFloat(long, 'f', 3, 64), "-movflags", "+faststart", "-f", "mp4"}))
}

// Lighter writes a video again so that it weighs less than most bytes.
func Lighter(ctx context.Context, in string, long float64, most int64, out string, progress func(float64)) error {
	rate := int(float64(most)*8*0.94/max(long, 1)) - 128_000
	if rate < 250_000 {
		return ErrTooLong
	}
	k := strconv.Itoa(rate)
	return work(ctx, long, out, progress, []string{"-i", in, "-map", "0:v:0", "-map", "0:a:0", "-c:v", "libx264", "-preset", "veryfast", "-b:v", k, "-maxrate", k, "-bufsize", strconv.Itoa(rate * 2), "-pix_fmt", "yuv420p", "-threads", "3",
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", "-f", "mp4"})
}

// ErrTooLong is for what cannot be made that small.
var ErrTooLong = errors.New("too long for so few bytes")

// Sound writes a sound again as an MP3, so that it weighs less than most bytes.
func Sound(ctx context.Context, in string, long float64, most int64, out string, progress func(float64)) error {
	kbps := SoundRate(long, most)
	if kbps == 0 {
		return ErrTooLong
	}
	ch := "2"
	if kbps < 80 {
		ch = "1"
	}
	return work(ctx, long, out, progress, slices.Concat(audio.In(in), []string{"-vn", "-map_metadata", "-1", "-c:a", "libmp3lame", "-b:a", strconv.Itoa(kbps) + "k", "-ac", ch, "-ar", "44100", "-f", "mp3"}))
}

// SoundRate is the best quality at which a sound fits, in kilobits a second. 0: it does not, not even with just a voice.
func SoundRate(long float64, most int64) int {
	room := int(float64(most) * 8 * 0.97 / max(long, 1) / 1000)
	for _, k := range []int{192, 160, 128, 96, 64, 48} {
		if k <= room {
			return k
		}
	}
	return 0
}

// work runs FFmpeg behind everything else, and says how far it is.
func work(ctx context.Context, long float64, out string, progress func(float64), args []string) error {
	cmd := exec.CommandContext(ctx, "nice", slices.Concat([]string{"-n", "19", "ffmpeg", "-y", "-v", "error", "-nostdin", "-progress", "pipe:1"}, args, []string{out})...)
	var said tail
	cmd.Stderr = &said
	lines, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	for s := bufio.NewScanner(lines); s.Scan(); {
		if v, ok := strings.CutPrefix(s.Text(), "out_time_us="); ok && progress != nil {
			if us, err := strconv.ParseFloat(v, 64); err == nil && us > 0 {
				progress(min(us/1e6/max(long, 1), 1))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		_ = os.Remove(out)
		if msg := said.String(); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}
