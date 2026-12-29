// Package audio usa ffmpeg e ffprobe per leggere, analizzare e convertire i file.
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
	"strconv"
	"strings"
	"time"
)

var Extensions = map[string]string{
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".mp4": "audio/mp4", ".aac": "audio/aac", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".opus": "audio/ogg", ".flac": "audio/flac", ".wav": "audio/wav", ".aif": "audio/aiff", ".aiff": "audio/aiff", ".wma": "audio/x-ms-wma",
	".wv": "audio/x-wavpack", ".mpc": "audio/x-musepack", ".ape": "audio/x-ape",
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
	Codec    string
}

func run(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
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

// file: obbliga ffmpeg a trattare l'argomento come file anche se contiene ":" o "%".
func arg(p string) string { return "file:" + p }

func Probe(p string) (*Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, _, err := run(ctx, "ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", arg(p))
	if err != nil {
		return nil, err
	}
	var r struct {
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			Type     string            `json:"codec_type"`
			Codec    string            `json:"codec_name"`
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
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
				for k, v := range s.Tags { // Ogg e Opus mettono i tag nello stream
					inf.Tags[strings.ToLower(k)] = v
				}
			}
		case "video":
			inf.HasArt = true
		}
	}
	for k, v := range r.Format.Tags {
		inf.Tags[strings.ToLower(k)] = v
	}
	if inf.Codec == "" {
		return nil, errors.New("il file non contiene audio")
	}
	if inf.Duration <= 0 { // FLAC senza durata nell'intestazione: si misura decodificando
		if d, err := decodeLength(p); err == nil {
			inf.Duration = d
		}
	}
	if inf.Duration <= 0 {
		return nil, errors.New("durata nulla: file vuoto o danneggiato")
	}
	return inf, nil
}

func decodeLength(p string) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out, _, err := run(ctx, "ffmpeg", "-v", "error", "-i", arg(p), "-vn", "-f", "null", "-progress", "pipe:1", "-")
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

// ExtractArt salva la copertina incorporata come JPEG (lato massimo 1200px).
func ExtractArt(src, dst string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, _, err := run(ctx, "ffmpeg", "-v", "error", "-y", "-i", arg(src), "-an", "-map", "0:v:0", "-frames:v", "1",
		"-vf", "scale='min(1200,iw)':'min(1200,ih)':force_original_aspect_ratio=decrease", "-f", "image2", "-c:v", "mjpeg", "-q:v", "3", arg(dst))
	return err
}

// NormalizeImage converte qualsiasi immagine caricata in un JPEG pulito.
func NormalizeImage(src, dst string, max int) error { return convertImage(src, dst, max, "mjpeg") }

// NormalizePNG fa lo stesso conservando la trasparenza (loghi).
func NormalizePNG(src, dst string, max int) error { return convertImage(src, dst, max, "png") }

func convertImage(src, dst string, max int, codec string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	m := strconv.Itoa(max)
	a := []string{"-v", "error", "-y", "-i", arg(src), "-frames:v", "1", "-vf",
		"scale='min(" + m + ",iw)':'min(" + m + ",ih)':force_original_aspect_ratio=decrease", "-f", "image2", "-c:v", codec}
	if codec == "mjpeg" {
		a = append(a, "-q:v", "3")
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

// Analyze misura volume percepito (EBU R128) e silenzi iniziali e finali in un solo passaggio.
func Analyze(p string, duration float64) (*Analysis, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	_, errb, err := run(ctx, "ffmpeg", "-hide_banner", "-nostats", "-i", arg(p), "-vn", "-af",
		"silencedetect=noise=-48dB:d=0.25,ebur128=peak=true:framelog=quiet", "-f", "null", "-")
	if err != nil {
		return nil, err
	}
	return parseAnalysis(string(errb), duration), nil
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
	if a.CueOut-a.CueIn < math.Min(3, duration/2) { // brano quasi tutto silenzioso: non toccare nulla
		a.CueIn, a.CueOut = 0, duration
	}
	return a
}

// Waveform calcola i picchi (0-100) per disegnare la forma d'onda.
func Waveform(p string, points int, duration float64) ([]int, error) {
	const rate = 8000
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", arg(p), "-vn", "-ac", "1", "-ar", strconv.Itoa(rate), "-f", "s16le", "-")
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

// WriteTags riscrive i tag indicati conservando tutti gli altri (ReplayGain,
// MusicBrainz, date…). Il risultato va in dst; l'originale non viene toccato.
func WriteTags(src, dst string, tags map[string]string, art string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ext := strings.ToLower(filepath.Ext(src))
	inStream := ext == ".ogg" || ext == ".oga" || ext == ".opus"
	a := []string{"-v", "error", "-y", "-i", arg(src)}
	withArt := art != "" && (ext == ".mp3" || ext == ".m4a" || ext == ".flac")
	if withArt {
		a = append(a, "-i", arg(art), "-map", "0:a", "-map", "1:v")
	} else {
		a = append(a, "-map", "0")
	}
	a = append(a, "-c", "copy", "-map_metadata", "0")
	if withArt {
		a = append(a, "-disposition:v:0", "attached_pic", "-metadata:s:v", "title=Album cover", "-metadata:s:v", "comment=Cover (front)")
	}
	if ext == ".mp3" {
		a = append(a, "-id3v2_version", "3", "-write_id3v1", "1")
	}
	for k, v := range tags {
		if inStream {
			a = append(a, "-metadata:s:a:0", k+"="+v)
		} else {
			a = append(a, "-metadata", k+"="+v)
		}
	}
	if _, _, err := run(ctx, "ffmpeg", append(a, arg(dst))...); err != nil {
		return err
	}
	before, err1 := Probe(src)
	after, err2 := Probe(dst)
	if err1 != nil || err2 != nil || math.Abs(before.Duration-after.Duration) > 1 {
		os.Remove(dst)
		return errors.New("il file riscritto non è integro: lascio l'originale com'era")
	}
	return nil
}

// Codec restituisce argomenti ffmpeg, estensione e tipo MIME per un formato di diretta.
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

func Convert(src, dst, format string, bitrate int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	args, _, _ := Codec(format, bitrate)
	a := append([]string{"-v", "error", "-y", "-i", arg(src), "-vn", "-ar", "44100", "-ac", "2"}, args...)
	if format == "opus" {
		a[8] = "48000"
	}
	_, _, err := run(ctx, "ffmpeg", append(a, arg(dst))...)
	return err
}
