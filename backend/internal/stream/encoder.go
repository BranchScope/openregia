package stream

import (
	"context"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

// encoding is the program behind an address that somebody listens to.
type encoding struct {
	io.ReadCloser
	cmd *exec.Cmd
}

func (e *encoding) Close() error {
	_ = e.cmd.Process.Kill()
	return e.cmd.Wait() // it closes the pipes too
}

// ToFile starts a program that writes a file while the samples arrive. What is in it can be read at any moment. wait is for after
// closing it.
func ToFile(format string, kbps int, file string) (in io.WriteCloser, wait func() error, err error) {
	how := []string{"-c:a", "libmp3lame", "-write_xing", "0", "-id3v2_version", "0", "-f", "mp3"}
	if format == "opus" {
		how = []string{"-c:a", "libopus", "-page_duration", "1000000", "-f", "ogg"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := audio.Command(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-f", "s16le", "-ar", strconv.Itoa(masterRate), "-ac", "2", "-i", "pipe:0", "-b:a", strconv.Itoa(kbps) + "k", "-flush_packets", "1"}, how, []string{"-y", "file:" + file})...)
	together(cmd)
	if in, err = cmd.StdinPipe(); err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return in, func() error {
		defer cancel()
		defer time.AfterFunc(30*time.Second, cancel).Stop()
		return cmd.Wait()
	}, nil
}

// Encode starts a program that makes the same sound Liquidsoap would: same libraries, same settings (see liq.encoder).
func Encode(ctx context.Context, format string, kbps int) (io.WriteCloser, io.ReadCloser, error) {
	rate := strconv.Itoa(masterRate)
	kbps = model.Bitrate(strings.TrimSuffix(format, " alone"), kbps)
	var cmd *exec.Cmd
	switch format {
	case "aac":
		cmd = audio.Command(ctx, audio.AAC, rate, strconv.Itoa(kbps))
	case "aacplus":
		cmd = audio.Command(ctx, audio.AAC, rate, strconv.Itoa(kbps), rate, "plus")
	default:
		effort := "2"
		if kbps >= 256 {
			effort = "5"
		}
		reservoir := "1"
		if format == "mp3 alone" { // every frame has all it needs
			reservoir = "0"
		}
		cmd = audio.Command(ctx, "ffmpeg", "-v", "error", "-probesize", "32", "-analyzeduration", "0", "-f", "s16le", "-ar", rate, "-ac", "2", "-i", "pipe:0",
			"-c:a", "libmp3lame", "-b:a", strconv.Itoa(kbps)+"k", "-compression_level", effort, "-reservoir", reservoir, "-write_xing", "0", "-id3v2_version", "0", "-flush_packets", "1", "-f", "mp3", "pipe:1")
	}
	together(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return in, &encoding{out, cmd}, nil
}
