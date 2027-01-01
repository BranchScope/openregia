package eye

import (
	"bytes"
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

// Below this nobody hears anything: the same level at which the station itself speaks of silence. In dB, of the loudest moment.
const hush = -50

var loudest = regexp.MustCompile(`max_volume: (-?[\d.]+|-inf) dB`)

// quiet tells whether there is nothing but silence in a piece of a stream. FFmpeg decodes it, where there is one. Without it
// an MP3 still shows when it is completely empty; of the other formats nothing is known.
func quiet(ctx context.Context, b []byte, ffmpeg string) (silent, known bool) {
	if ffmpeg != "" {
		ctx, done := context.WithTimeout(ctx, 20*time.Second)
		defer done()
		c := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-threads", "1", "-i", "pipe:0", "-vn", "-af", "volumedetect", "-f", "null", "-")
		c.Stdin = bytes.NewReader(b)
		said, _ := c.CombinedOutput()
		if m := loudest.FindSubmatch(said); m != nil {
			v, err := strconv.ParseFloat(string(m[1]), 64)
			return err != nil || v < hush, true // not a number: -inf
		}
	}
	return emptyMP3(b)
}

var (
	rates   = [2][15]int{{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}, {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}}
	samples = [3]int{44100, 48000, 32000}
)

// emptyMP3 looks at the headers of the frames. How loud a frame is, only who decodes it knows: measured, a soft tone looks like the
// hiss of a mixer. But one that carries no sound at all says so.
func emptyMP3(b []byte) (silent, known bool) {
	frames, full := 0, 0
	for i := 0; i+40 < len(b); {
		n, sound := frame(b[i:])
		if n == 0 {
			i++
			continue
		}
		if m, _ := frame(b[min(i+n, len(b)):]); m == 0 && i+n+40 < len(b) { // it only looks like one, in the middle of another
			i++
			continue
		}
		if frames++; sound {
			full++
		}
		i += n
	}
	return full <= frames/50, frames >= 50 // the first ones may still carry what came before
}

// frame reads the header of an MPEG layer III frame: how long it is, and whether there is any sound in it.
func frame(b []byte) (size int, sound bool) {
	if len(b) < 40 || b[0] != 0xff || b[1]&0xe6 != 0xe2 {
		return 0, false
	}
	v, rate, hz := b[1]>>3&3, int(b[2]>>4), int(b[2]>>2&3) // v: 3 is MPEG 1, 2 is MPEG 2, 0 is MPEG 2.5
	if v == 1 || rate == 0 || rate == 15 || hz == 3 {
		return 0, false
	}
	channels, at := 2, 32
	if b[3]>>6 == 3 {
		channels = 1
	}
	if b[1]&1 == 0 { // a checksum
		at += 16
	}
	parts, each := 2, 59
	if v == 3 {
		size = 144000*rates[0][rate]/samples[hz] + int(b[2]>>1&1)
		at += map[int]int{2: 9 + 3 + 8, 1: 9 + 5 + 4}[channels]
	} else {
		size = 72000*rates[1][rate]/(samples[hz]/map[byte]int{2: 2, 0: 4}[v]) + int(b[2]>>1&1)
		at, parts, each = at+8+channels, 1, 63
	}
	for range parts * channels {
		for i := at; i < at+12; i++ { // how many bits the sound takes
			sound = sound || b[i/8]>>(7-i%8)&1 == 1
		}
		at += each
	}
	return size, sound
}
