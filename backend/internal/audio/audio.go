// Package audio uses ffmpeg and ffprobe to read, analyze and convert files.
package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
)

// AAC is the program that makes AAC sound: see sound/aac.c. At 320 kbps the encoder of ffmpeg takes as much of the processor as
// the picture of a video.
const AAC = "/opt/aac/aac"

var Extensions = map[string]string{
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".mp4": "audio/mp4", ".aac": "audio/aac", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".flac": "audio/flac", ".wav": "audio/wav", ".aif": "audio/aiff", ".aiff": "audio/aiff", ".wma": "audio/x-ms-wma",
	".wv": "audio/x-wavpack", ".mpc": "audio/x-musepack", ".ape": "audio/x-ape",
	".m4v": "video/mp4", ".mov": "video/quicktime", ".mkv": "video/x-matroska", ".webm": "video/webm",
}

func IsAudio(p string) bool { _, ok := Extensions[strings.ToLower(filepath.Ext(p))]; return ok }

func Mime(p string) string {
	if m, ok := Extensions[strings.ToLower(filepath.Ext(p))]; ok {
		return m
	}
	return "application/octet-stream"
}

type Info struct {
	Duration float64
	Tags     map[string]string
	HasArt   bool
	HasVideo bool // moving pictures, not a cover
	cover    int  // stream the cover is in
	Codec    string
}

// quietly runs a program that takes only the processor time nobody else wants: studying new music must never disturb what
// is on air, nor the live video.
func quietly(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "nice", append([]string{"-n", "19", name}, args...)...)
}

type aside struct{}

// asideMost is how long a program stands still in all: less than the time it is given to finish.
const asideMost = time.Minute

// Aside is for long works that can wait: their programs stand still as long as needed says so. To stay behind is not enough when the one
// who needs the processor is in another container, where nice counts for nothing.
func Aside(ctx context.Context, needed func() bool) context.Context {
	return context.WithValue(ctx, aside{}, needed)
}

// standsAside does it for a program that has just started. over is for when it has ended.
func standsAside(ctx context.Context, p *os.Process) (over func()) {
	needed, _ := ctx.Value(aside{}).(func() bool)
	if needed == nil {
		return func() {}
	}
	end := make(chan struct{})
	go func() {
		const look = 100 * time.Millisecond
		t := time.NewTicker(look)
		defer t.Stop()
		still := time.Duration(0)
		for stopped := false; ; {
			if now := still < asideMost && needed(); now != stopped {
				stopped = now
				hold(p, stopped)
			}
			select {
			case <-end:
				return
			case <-t.C:
			}
			if stopped {
				still += look
			}
		}
	}()
	return func() { close(end) }
}

type behind struct{}

// Behind is for what is needed soon, but never at the expense of what is on air: see Command.
func Behind(ctx context.Context) context.Context { return context.WithValue(ctx, behind{}, true) }

// Command is exec.CommandContext, and looks at whether the program has to stay behind.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	if ctx.Value(behind{}) != nil {
		name, args = "nice", append([]string{"-n", "10", name}, args...)
	}
	return exec.CommandContext(ctx, name, args...)
}

func run(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	var out, errb bytes.Buffer
	cmd := quietly(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Start()
	if err == nil {
		over := standsAside(ctx, cmd.Process)
		err = cmd.Wait()
		over()
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg != "" {
			err = fmt.Errorf("%s: %s", name, msg)
		}
	}
	return out.Bytes(), errb.Bytes(), err
}

// file: forces ffmpeg to treat the argument as a file even if it contains ":" or "%".
func arg(p string) string { return "file:" + p }

func Probe(p string) (*Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, _, err := run(ctx, "ffprobe", "-v", "error", "-format_whitelist", sounds, "-protocol_whitelist", "file", "-show_format", "-show_streams", "-of", "json", arg(p))
	if err != nil {
		return nil, err
	}
	var r struct {
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			Index    int               `json:"index"`
			Type     string            `json:"codec_type"`
			Codec    string            `json:"codec_name"`
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
			Rate     string            `json:"avg_frame_rate"`
			Is       struct {
				Cover int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, err
	}
	inf := &Info{Tags: map[string]string{}}
	inf.Duration, _ = strconv.ParseFloat(r.Format.Duration, 64)
	for _, s := range r.Streams {
		switch s.Type {
		case "audio":
			if inf.Codec == "" {
				inf.Codec = s.Codec
				if d, _ := strconv.ParseFloat(s.Duration, 64); inf.Duration == 0 {
					inf.Duration = d
				}
				for k, v := range s.Tags { // Ogg and Opus keep the tags in the stream
					inf.Tags[strings.ToLower(k)] = v
				}
			}
		case "video":
			if s.Is.Cover == 1 || s.Codec == "mjpeg" || s.Codec == "png" || s.Codec == "gif" || strings.HasPrefix(s.Rate, "0/") {
				if !inf.HasArt {
					inf.HasArt, inf.cover = true, s.Index
				}
			} else {
				inf.HasVideo = true
			}
		}
	}
	for k, v := range r.Format.Tags {
		inf.Tags[strings.ToLower(k)] = v
	}
	if artist, artists := id3Artists(p); len(artist) > 1 || len(artists) > 1 {
		if len(artist) > 1 {
			inf.Tags["artist"] = strings.Join(artist, ";")
		}
		if len(artists) > 1 {
			inf.Tags["artists"] = strings.Join(artists, ";")
		}
	}
	if inf.Codec == "" {
		return nil, i18n.Err("the_file_has_no_audio")
	}
	if inf.Duration <= 0 { // FLAC without a length in its header: it is measured by decoding
		if d, err := decodeLength(p); err == nil {
			inf.Duration = d
		}
	}
	if inf.Duration <= 0 {
		return nil, i18n.Err("no_length_the_file_is_empty")
	}
	return inf, nil
}

// Format is how the sound of a file is stored.
type Format struct {
	Codec    string `json:"codec"`
	Kbps     int    `json:"kbps"`
	Rate     int    `json:"rate"`
	Channels int    `json:"channels"`
	Bits     int    `json:"bits"` // of each sample, 0 where it makes no sense
	Lossless bool   `json:"lossless"`
}

func ProbeFormat(p string) (*Format, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, _, err := run(ctx, "ffprobe", "-v", "error", "-format_whitelist", sounds, "-protocol_whitelist", "file", "-select_streams", "a:0", "-show_entries",
		"stream=codec_name,sample_rate,channels,bits_per_sample,bits_per_raw_sample,bit_rate:format=bit_rate", "-of", "json", arg(p))
	if err != nil {
		return nil, err
	}
	var r struct {
		Format struct {
			Rate string `json:"bit_rate"`
		} `json:"format"`
		Streams []struct {
			Codec    string `json:"codec_name"`
			Rate     string `json:"sample_rate"`
			Channels int    `json:"channels"`
			Bits     int    `json:"bits_per_sample"`
			RawBits  string `json:"bits_per_raw_sample"`
			BitRate  string `json:"bit_rate"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, err
	}
	if len(r.Streams) == 0 {
		return nil, i18n.Err("the_file_has_no_audio")
	}
	s := r.Streams[0]
	f := &Format{Codec: s.Codec, Channels: s.Channels, Bits: s.Bits}
	switch s.Codec {
	case "flac", "alac", "wavpack", "ape":
		f.Lossless = true
	default:
		if strings.HasPrefix(s.Codec, "pcm_") {
			f.Codec, f.Lossless = "wav", true
		}
	}
	if n, _ := strconv.Atoi(s.RawBits); n > 0 {
		f.Bits = n
	}
	f.Rate, _ = strconv.Atoi(s.Rate)
	bps, _ := strconv.Atoi(s.BitRate)
	if bps == 0 {
		bps, _ = strconv.Atoi(r.Format.Rate)
	}
	f.Kbps = (bps + 500) / 1000
	return f, nil
}

func decodeLength(p string) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-v", "error"}, In(p), []string{"-vn", "-f", "null", "-progress", "pipe:1", "-"})...)
	if err != nil {
		return 0, err
	}
	var us float64
	for _, l := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(l, "out_time_us="); ok {
			if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				us = n
			}
		}
	}
	return us / 1e6, nil
}

// ExtractArt saves the cover inside a file. A video has none: a moment of it will do.
func ExtractArt(src, dst string, inf *Info) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// Seeking, even to zero, skips the cover of the files whose sound starts a little later.
	in := append(In(src), "-map", "0:"+strconv.Itoa(inf.cover))
	if !inf.HasArt {
		in = slices.Concat([]string{"-ss", strconv.FormatFloat(inf.Duration/4, 'f', 1, 64)}, In(src), []string{"-map", "0:v:0"})
	}
	_, _, err := run(ctx, "ffmpeg", append(append([]string{"-v", "error", "-y"}, in...), "-an", "-frames:v", "1",
		"-vf", "scale='min(1200,iw)':'min(1200,ih)':force_original_aspect_ratio=decrease", "-f", "image2", "-c:v", "mjpeg", "-q:v", "3", arg(dst))...)
	return err
}

// NormalizeImage converts any uploaded image to a clean JPEG.
func NormalizeImage(src, dst string, max int) error { return convertImage(src, dst, max, "mjpeg") }

// NormalizePNG does the same but keeps transparency (logos).
func NormalizePNG(src, dst string, max int) error { return convertImage(src, dst, max, "png") }

// NormalizeWebP keeps transparency too, in a file as small as a JPEG.
func NormalizeWebP(src, dst string, max int) error { return convertImage(src, dst, max, "libwebp") }

func convertImage(src, dst string, max int, codec string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	m := strconv.Itoa(max)
	a := slices.Concat([]string{"-v", "error", "-y"}, picture(src), []string{"-frames:v", "1", "-vf",
		"scale='min(" + m + ",iw)':'min(" + m + ",ih)':force_original_aspect_ratio=decrease", "-f", "image2", "-c:v", codec})
	switch codec {
	case "mjpeg":
		a = append(a, "-q:v", "3")
	case "libwebp":
		a = append(a, "-quality", "86")
	}
	_, _, err := run(ctx, "ffmpeg", append(a, arg(dst))...)
	return err
}

type Analysis struct {
	Loudness, TruePeak float64
	CueIn, CueOut      float64
}

var (
	reI     = regexp.MustCompile(`I:\s+(-?[\d.]+|-inf|nan) LUFS`)
	rePeak  = regexp.MustCompile(`Peak:\s+(-?[\d.]+|-inf|nan) dBFS`)
	reStart = regexp.MustCompile(`silence_start: (-?[\d.]+)`)
	reEnd   = regexp.MustCompile(`silence_end: (-?[\d.]+)`)
)

const analysis = "silencedetect=noise=-48dB:d=0.25,ebur128=peak=true:framelog=quiet"

// Analyze measures perceived loudness (EBU R128) and leading and trailing silence in one pass.
func Analyze(ctx context.Context, p string, duration float64) (*Analysis, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	_, errb, err := run(ctx, "ffmpeg", slices.Concat([]string{"-hide_banner", "-nostats", "-threads", "1"}, In(p), []string{"-vn", "-af", analysis, "-f", "null", "-"})...)
	if err != nil {
		return nil, err
	}
	return parseAnalysis(string(errb), duration), nil
}

// Hear listens to a stream for a while and says how loud it is, in LUFS.
func Hear(ctx context.Context, u string, d time.Duration) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, d+20*time.Second)
	defer cancel()
	_, errb, err := run(ctx, "ffmpeg", "-hide_banner", "-nostats", "-user_agent", "OpenRegia-checkup-bot", "-i", u, "-t", strconv.FormatFloat(d.Seconds(), 'f', 1, 64), "-vn", "-af", "ebur128=framelog=quiet", "-f", "null", "-")
	if err != nil {
		return 0, err
	}
	m := reI.FindAllStringSubmatch(string(errb), -1)
	if len(m) == 0 {
		return 0, errors.New("no sound")
	}
	return strconv.ParseFloat(m[len(m)-1][1], 64)
}

func parseAnalysis(s string, duration float64) *Analysis {
	a := &Analysis{Loudness: -16, CueOut: duration}
	if m := reI.FindAllStringSubmatch(s, -1); len(m) > 0 {
		if v, err := strconv.ParseFloat(m[len(m)-1][1], 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			a.Loudness = v
		}
	}
	if m := rePeak.FindAllStringSubmatch(s, -1); len(m) > 0 {
		if v, err := strconv.ParseFloat(m[len(m)-1][1], 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			a.TruePeak = v
		}
	}
	starts, ends := reStart.FindAllStringSubmatch(s, -1), reEnd.FindAllStringSubmatch(s, -1)
	f := func(m []string) float64 { v, _ := strconv.ParseFloat(m[1], 64); return v }
	if len(starts) > 0 && f(starts[0]) <= 0.05 && len(ends) > 0 {
		a.CueIn = math.Max(0, f(ends[0])-0.05)
	}
	if n := len(starts); n > 0 {
		last := f(starts[n-1])
		if len(ends) < n || f(ends[len(ends)-1]) >= duration-0.1 {
			a.CueOut = math.Min(duration, last+0.15)
		}
	}
	if a.CueOut-a.CueIn < math.Min(3, duration/2) { // track that is almost all silence: leave it alone
		a.CueIn, a.CueOut = 0, duration
	}
	return a
}

// Waveform computes the peaks (0-100) used to draw the waveform.
func Waveform(p string, points int, duration float64) ([]int, error) {
	const rate = 8000
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := quietly(ctx, "ffmpeg", slices.Concat([]string{"-v", "error"}, In(p), []string{"-vn", "-ac", "1", "-ar", strconv.Itoa(rate), "-f", "s16le", "-"})...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	per := max(1, int(duration*rate)/points)
	out := make([]int, 0, points+1)
	buf := make([]byte, per*2)
	for {
		n, err := io.ReadFull(pipe, buf)
		var peak int
		for i := 0; i+1 < n; i += 2 {
			v := int(int16(binary.LittleEndian.Uint16(buf[i:])))
			if v < 0 {
				v = -v
			}
			peak = max(peak, v)
		}
		if n > 1 {
			out = append(out, peak*100/32768)
		}
		if err != nil {
			break
		}
	}
	return out, cmd.Wait()
}

// Rewrap moves the sound of a file into another kind of file, without compressing it again.
func Rewrap(src, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	_, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y"}, In(src), []string{"-vn", "-map", "0:a:0", "-c", "copy", arg(dst)})...)
	return err
}

// Codec returns ffmpeg arguments, extension and MIME type for a live format.
func Codec(format string, bitrate int) (args []string, ext, mime string) {
	b := strconv.Itoa(max(bitrate, 32)) + "k"
	switch format {
	case "aac", "aacplus":
		return []string{"-c:a", "aac", "-b:a", b, "-f", "adts"}, "aac", "audio/aac"
	case "ogg":
		return []string{"-c:a", "libvorbis", "-b:a", b, "-f", "ogg"}, "ogg", "audio/ogg"
	case "opus":
		return []string{"-c:a", "libopus", "-b:a", b, "-f", "ogg"}, "opus", "audio/ogg"
	case "flac":
		return []string{"-c:a", "flac", "-f", "ogg"}, "flac", "audio/ogg"
	}
	return []string{"-c:a", "libmp3lame", "-b:a", b, "-f", "mp3"}, "mp3", "audio/mpeg"
}

func Convert(src, dst, format string, bitrate int, more ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	args, _, _ := Codec(format, bitrate)
	hz := "44100"
	if format == "opus" {
		hz = "48000"
	}
	a := slices.Concat([]string{"-v", "error", "-y"}, In(src), []string{"-vn", "-ar", hz, "-ac", "2"}, more, args, []string{arg(dst)})
	_, _, err := run(ctx, "ffmpeg", a...)
	return err
}

// Loop makes a small MP3, in mono, that can be sent again and again as it is: no heading, no piece that leans on the one before, and a
// breath at the end.
func Loop(src, dst string, kbps int, longest float64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	a := slices.Concat([]string{"-v", "error", "-y"}, In(src), []string{"-vn", "-t", strconv.FormatFloat(longest, 'f', -1, 64), "-af", "loudnorm=I=-16:TP=-1.5,apad=pad_dur=1.5", "-ar", "24000", "-ac", "1",
		"-c:a", "libmp3lame", "-b:a", strconv.Itoa(kbps) + "k", "-reservoir", "0", "-write_xing", "0", "-id3v2_version", "0", "-f", "mp3", arg(dst)})
	_, _, err := run(ctx, "ffmpeg", a...)
	return err
}
