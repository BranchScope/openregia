package audio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
)

// A track sent by somebody nobody knows. Here the file is not asked what it is: we look at how it begins, and it is opened only as that.
// What is kept is written again by us, so that nothing of what arrived is left but the sound.

// Sent is a track that arrived and is music.
type Sent struct {
	Kind   string // wav, flac, mp3
	Kbps   int
	Rate   int
	Bits   int
	Length float64
	File   string // our copy
	Light  string // the same for who listens on a phone. Empty: the copy is light already
}

const mp3Look = 64 << 10 // some files have zeros, or a tag that lies about its length, before the first frame

// KindOf says what a file is by how it begins: wav, flac, mp3, or nothing of these.
func KindOf(r io.ReadSeeker) string {
	b := make([]byte, 12)
	at := int64(0)
	for range 4 { // tags can be more than one
		if _, err := r.Seek(at, io.SeekStart); err != nil {
			return ""
		}
		if _, err := io.ReadFull(r, b); err != nil {
			return ""
		}
		if string(b[:3]) != "ID3" {
			break
		}
		at += 10 + int64(synchsafe(b[6:10]))
		if b[5]&0x10 != 0 {
			at += 10
		}
	}
	switch {
	case at == 0 && (string(b[:4]) == "RIFF" || string(b[:4]) == "RF64") && string(b[8:12]) == "WAVE":
		return "wav"
	case string(b[:4]) == "fLaC":
		return "flac"
	}
	if _, err := r.Seek(at, io.SeekStart); err != nil {
		return ""
	}
	l, _ := io.ReadAll(io.LimitReader(r, mp3Look))
	for i := 0; i+4 <= len(l); i++ { // three in a row: two bytes alone are found in any file
		n := i
		for k := 0; ; k++ {
			if k == 3 {
				return "mp3"
			}
			long := 0
			if n+4 <= len(l) {
				long = mp3Frame(l[n:])
			}
			if long == 0 {
				break
			}
			n += long
		}
	}
	return ""
}

var (
	mp3Kbps = [2][16]int{{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}, {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}}
	mp3Rate = [4]int{44100, 48000, 32000, 0}
)

// mp3Frame is how many bytes the frame that begins here has. 0: nothing begins here.
func mp3Frame(b []byte) int {
	if b[0] != 0xff || b[1]&0xe0 != 0xe0 || b[1]>>1&3 != 1 { // layer III only
		return 0
	}
	version := b[1] >> 3 & 3
	if version == 1 {
		return 0
	}
	old, samples, rate := 0, 144, mp3Rate[b[2]>>2&3]
	if version != 3 {
		old, samples = 1, 72
		rate /= 2
		if version == 0 {
			rate /= 2
		}
	}
	kbps := mp3Kbps[old][b[2]>>4]
	if rate == 0 || kbps == 0 {
		return 0
	}
	return samples*kbps*1000/rate + int(b[2]>>1&1)
}

// decoders are the only ones that may open what was sent.
var decoders = map[string]string{"wav": "pcm_u8,pcm_s16le,pcm_s24le,pcm_s32le,pcm_f32le,pcm_f64le", "flac": "flac", "mp3": "mp3float,mp3"}

func opened(kind, p string) []string {
	return []string{"-f", kind, "-protocol_whitelist", "file", "-codec_whitelist", decoders[kind], "-i", arg(p)}
}

var errNoMusic = i18n.Err("this_is_not_a_wav_flac_or_mp3")

// Receive checks a file and writes our copy of it at dst, without an extension. longest is in seconds: of a small file that unfolds
// into a day of sound, no more than that is opened.
func Receive(ctx context.Context, src, dst string, longest float64) (*Sent, error) {
	f, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	s := &Sent{Kind: KindOf(f)}
	f.Close()
	if s.Kind == "" {
		return nil, errNoMusic
	}
	out, _, err := run(ctx, "ffprobe", "-v", "error", "-f", s.Kind, "-protocol_whitelist", "file", "-codec_whitelist", decoders[s.Kind], "-select_streams", "a:0",
		"-show_entries", "stream=codec_name,sample_rate,channels,bits_per_sample,bits_per_raw_sample,bit_rate", "-of", "json", arg(src))
	if err != nil {
		return nil, gone(ctx, errNoMusic)
	}
	var r struct {
		Streams []struct {
			Codec    string `json:"codec_name"`
			Rate     string `json:"sample_rate"`
			Channels int    `json:"channels"`
			Bits     int    `json:"bits_per_sample"`
			RawBits  string `json:"bits_per_raw_sample"`
			BitRate  string `json:"bit_rate"`
		} `json:"streams"`
	}
	if json.Unmarshal(out, &r) != nil || len(r.Streams) != 1 {
		return nil, errNoMusic
	}
	x := r.Streams[0]
	if !slices.Contains(strings.Split(decoders[s.Kind], ","), x.Codec) {
		return nil, errNoMusic
	}
	s.Rate, _ = strconv.Atoi(x.Rate)
	s.Bits = x.Bits
	if n, _ := strconv.Atoi(x.RawBits); n > 0 {
		s.Bits = n
	}
	bps, _ := strconv.Atoi(x.BitRate)
	s.Kbps = (bps + 500) / 1000
	if s.Rate < 8000 || s.Rate > 192000 || x.Channels < 1 || x.Channels > 8 {
		return nil, errNoMusic
	}
	most := strconv.FormatFloat(longest+1, 'f', -1, 64)
	plain := []string{"-map", "0:a:0", "-t", most, "-map_metadata", "-1", "-map_chapters", "-1", "-fflags", "+bitexact", "-flags", "+bitexact"}
	a := append([]string{"-v", "error", "-y", "-nostdin", "-threads", "1"}, opened(s.Kind, src)...)
	if s.Kind == "mp3" { // another encoding would only take something away
		s.File = dst + ".mp3"
		a = slices.Concat(a, plain, []string{"-c:a", "copy", "-id3v2_version", "3", "-f", "mp3", arg(s.File)})
	} else {
		s.File, s.Light = dst+".flac", dst+".light.mp3"
		ch := strconv.Itoa(min(x.Channels, 2))
		a = slices.Concat(a, plain, []string{"-ac", ch, "-c:a", "flac", "-f", "flac", arg(s.File)}, plain, []string{"-ac", ch, "-ar", "44100", "-c:a", "libmp3lame", "-b:a", "160k", "-f", "mp3", arg(s.Light)})
	}
	drop := func(err error) (*Sent, error) {
		_ = os.Remove(s.File)
		if s.Light != "" {
			_ = os.Remove(s.Light)
		}
		return nil, gone(ctx, err)
	}
	if _, _, err := run(ctx, "ffmpeg", a...); err != nil {
		return drop(errNoMusic)
	}
	l, err := Loud(ctx, s.File) // and it is heard whole: what a file says of itself is not always true
	if err != nil {
		return drop(errNoMusic)
	}
	s.Length = float64(len(l)) / loudness
	if slices.Max(l) < 32768*0.003 { // -50 dB: nobody hears anything
		return drop(i18n.Err("there_is_no_sound_in_the_recording"))
	}
	return s, nil
}

// gone tells when it is the time that ran out, and not the file that is wrong.
func gone(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return i18n.Err("the_file_takes_too_long_to_read")
	}
	return err
}

// ReceiveWait is enough for the longest track on a slow computer.
const ReceiveWait = 4 * time.Minute
