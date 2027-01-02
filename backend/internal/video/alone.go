package video

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/flv"
)

// FFmpeg is the program that reads and makes videos. On the computer of somebody it is not always among the programs of the system.
var FFmpeg = "ffmpeg"

// filmsFrom tells how to open the video of a track. The computer that helps from far away gets it from the server.
var filmsFrom = audio.In

// Codecs are the encoders of the graphics cards, from the best one, and at the end the one that uses the processor.
var Codecs = []string{"h264_nvenc", "h264_qsv", "h264_amf", "h264_videotoolbox", "h264_vaapi", software}

const software = "libx264"

// Newer are the encoders of the newer codecs, from the best one. What uses the processor is not among them, because it takes too much
// of it: it has to be asked for.
var Newer = map[string][]string{
	flv.HEVC: {"hevc_nvenc", "hevc_qsv", "hevc_amf", "hevc_videotoolbox", "hevc_vaapi"},
	flv.AV1:  {"av1_nvenc", "av1_qsv", "av1_amf", "av1_vaapi"},
}

// Slow are those that use the processor.
var Slow = map[string]string{flv.HEVC: "libx265", flv.AV1: "libsvtav1"}

// columns divide an AV1 picture in two. Where nothing is written the card does it as it wants.
var columns = map[string][]string{"av1_nvenc": {"-tile-columns", "2"}, "av1_qsv": {"-tile_cols", "2"}, "av1_vaapi": {"-tiles", "2x1"}}

// FamilyOf is the codec that an encoder makes.
func FamilyOf(encoder string) string {
	for name := range Newer {
		if strings.HasPrefix(encoder, name+"_") || encoder == Slow[name] {
			return name
		}
	}
	return flv.H264
}

// alone is what makes a video without sound. light asks for less work: it is for a server that has to do it in place of a computer
// that went away.
func (q Quality) alone(codec string, light bool) []string {
	fps, gop := strconv.Itoa(q.fps()), strconv.Itoa(q.gop())
	kbps := func(n int) string { return strconv.Itoa(n) + "k" }
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats"}
	add := func(a ...string) { args = append(args, a...) }
	if strings.HasSuffix(codec, "_vaapi") {
		add("-vaapi_device", "/dev/dri/renderD128")
	}
	add("-thread_queue_size", "4", "-probesize", "32", "-analyzeduration", "0")
	if q.Steady {
		add("-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", strconv.Itoa(q.Size.W)+"x"+strconv.Itoa(q.Size.H), "-framerate", fps)
	} else {
		add("-f", "ivf") // every picture says when it goes: see repeats
	}
	add("-i", "pipe:0", "-an")
	more, format, burst := "", "yuv420p", kbps(q.burst())
	var how []string
	switch codec {
	case "h264_nvenc", "hevc_nvenc", "av1_nvenc":
		how = []string{"-preset", "p5", "-tune", "hq", "-rc", "vbr", "-spatial-aq", "1", "-temporal-aq", "1", "-rc-lookahead", strconv.Itoa(q.fps() / 3), "-no-scenecut", "1", "-forced-idr", "1"}
	case "h264_qsv", "hevc_qsv", "av1_qsv":
		how, format = []string{"-preset", "slower", "-forced_idr", "1"}, "nv12"
	case "h264_amf":
		how = []string{"-usage", "transcoding", "-quality", "quality", "-rc", "vbr_peak", "-vbaq", "1", "-forced_idr", "1"}
	case "hevc_amf": // without forced_idr, which the older versions of ffmpeg do not have here
		how = []string{"-usage", "transcoding", "-quality", "quality", "-rc", "vbr_peak", "-vbaq", "1"}
	case "av1_amf":
		how = []string{"-usage", "transcoding", "-quality", "quality", "-rc", "vbr_peak", "-aq_mode", "caq"}
	case "h264_videotoolbox":
		how = []string{"-realtime", "1", "-allow_sw", "1"}
	case "hevc_videotoolbox":
		how = []string{"-realtime", "1"}
	case "libx265":
		how = []string{"-preset", "superfast", "-forced-idr", "1", "-x265-params", "log-level=error:bframes=0:scenecut=0:open-gop=0:rc-lookahead=" + strconv.Itoa(5*q.fps()/FPS)}
	case "libsvtav1":
		how = []string{"-preset", "11", "-svtav1-params", "pred-struct=1:rc=2:scd=0"}
	case "h264_vaapi", "hevc_vaapi", "av1_vaapi":
		how, more, format = []string{"-rc_mode", "VBR"}, ",format=nv12,hwupload", "vaapi"
	default:
		preset, ahead := "superfast", 10
		if light {
			preset, ahead = "ultrafast", 5
		}
		how = []string{"-preset", preset, "-x264-params", "rc-lookahead=" + strconv.Itoa(ahead*q.fps()/FPS) + ":mbtree=1", "-keyint_min", gop, "-sc_threshold", "0", "-threads", strconv.Itoa(q.Size.threads())}
	}
	add(q.asTheyCome(more)...)
	add("-c:v", codec, "-bf", "0")
	switch FamilyOf(codec) {
	case flv.H264:
		add("-profile:v", "high")
	case flv.HEVC:
		add("-profile:v", "main")
	case flv.AV1:
		if q.Size.W*q.Size.H >= 3840*2160 { // YouTube wants the picture in at least two columns
			add(columns[codec]...)
		}
	}
	add(how...)
	if add("-g", gop, "-b:v", kbps(q.Video), "-bufsize", burst); codec != Slow[flv.AV1] { // it does not take a limit together with a rate
		add("-maxrate", kbps(q.Video))
	}
	add(q.colors(format)...)
	add("-flush_packets", "1", "-flvflags", "no_duration_filesize", "-f", "flv", "pipe:1")
	return args
}

// pic is a picture ready to go, with its number in the video. Its tag may also say how to read the ones after it: then number is -1.
type pic struct {
	number int64
	tag    flv.Tag
}

// make draws and encodes the moments that arrive, from the one in which that picture begins, until they end or something goes wrong.
func (q Quality) make(ctx context.Context, codec string, light bool, first int64, ticks <-chan tick, said io.Writer, out func(pic) bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := gentle(ctx, 5, FFmpeg, q.alone(codec, light)...)
	cmd.Stderr = said
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	video, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	roomy(in)
	same := repeats{fps: q.fps()}
	go func() {
		defer caught()
		defer in.Close()
		q.draw(ctx, ticks, first, &same, in)
	}()
	base := int64(-1)
	r := bufio.NewReaderSize(video, 1<<16)
	if _, err := r.Discard(len(flv.Opening)); err == nil {
		for going := true; going; {
			tag, err := flv.Read(r)
			if err != nil {
				break
			}
			if tag.Kind() != flv.Picture || !tag.Setup() && !tag.Shown() {
				continue
			}
			same.pass(tag, func(t flv.Tag) {
				p := pic{-1, t}
				if !t.Setup() {
					if base < 0 {
						base = t.At()
					}
					p.number = first + int64(math.Round(float64(t.At()-base)*float64(q.fps())/1000))
				}
				going = going && out(p)
			})
		}
	}
	cancel()
	return cmd.Wait()
}

// inside takes what tells how to read a video in H.264 out of its heading, in the form that goes before a complete picture.
func inside(setup flv.Tag) []byte {
	b := setup.Content()[5:]
	if len(b) < 8 || b[0] != 1 {
		return nil
	}
	var out []byte
	n, rest := int(b[5]&31), b[6:]
	for part := 0; part < 2; part++ {
		for ; n > 0; n-- {
			if len(rest) < 2 {
				return nil
			}
			size := int(binary.BigEndian.Uint16(rest))
			if len(rest) < 2+size {
				return nil
			}
			out = append(binary.BigEndian.AppendUint32(out, uint32(size)), rest[2:2+size]...)
			rest = rest[2+size:]
		}
		if part == 0 {
			if len(rest) < 1 {
				return nil
			}
			n, rest = int(rest[0]), rest[1:]
		}
	}
	return out
}

// dressed gives a picture its moment, and to a complete one what is needed to read it: the pictures before it may be the work of
// somebody else. The newer codecs have only one who makes them, from the beginning to the end.
func dressed(t flv.Tag, at int64, setup []byte) flv.Tag {
	if t.Codec() != flv.H264 {
		return t.Moved(at)
	}
	data := t.Content()[5:]
	if t.Whole() {
		data = append(append(make([]byte, 0, len(setup)+len(data)), setup...), data...)
	}
	return newTag(t[11], 1, at, data)
}

// aacOf starts the program that makes the sound of a video. It returns where the plain samples go, and the pieces with their moment
// in milliseconds from the first sample.
func (q Quality) aacOf(ctx context.Context, said io.Writer) (io.WriteCloser, <-chan flv.Tag, error) {
	var cmd *exec.Cmd
	delay := int64(aacDelay)
	if ownSound() {
		cmd = gentle(ctx, 5, audio.AAC, strconv.Itoa(Rate), strconv.Itoa(q.Audio), strconv.Itoa(q.rate()))
	} else {
		delay = 1024
		cmd = gentle(ctx, 5, "ffmpeg", "-v", "error", "-probesize", "32", "-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2", "-i", "pipe:0", "-c:a", "aac", "-b:a", strconv.Itoa(q.Audio)+"k", "-ar", strconv.Itoa(q.rate()), "-flush_packets", "1", "-f", "adts", "pipe:1")
	}
	cmd.Stderr = said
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
	tags := make(chan flv.Tag, 512)
	go func() {
		defer func() { _ = cmd.Wait() }()
		defer close(tags)
		r := bufio.NewReader(out)
		var h [7]byte
		for i := int64(0); ; i++ {
			if _, err := io.ReadFull(r, h[:]); err != nil || h[0] != 0xff || h[1]&0xf0 != 0xf0 {
				return
			}
			n := int(h[3]&3)<<11 | int(h[4])<<3 | int(h[5])>>5
			if h[1]&1 == 0 {
				if _, err := r.Discard(2); err != nil {
					return
				}
				n -= 2
			}
			if n < 7 {
				return
			}
			b := make([]byte, 2+n-7)
			b[0], b[1] = 0xaf, 1
			if _, err := io.ReadFull(r, b[2:]); err != nil {
				return
			}
			at := lead + int64(math.Round(float64(i*1024-delay)*1000/float64(q.rate())-float64(q.pad)*1000/Rate))
			if at < 0 {
				continue
			}
			select {
			case tags <- soundTag(at, b):
			case <-ctx.Done():
				return
			}
		}
	}()
	return in, tags, nil
}

func soundTag(at int64, content []byte) flv.Tag {
	n := len(content)
	t := make(flv.Tag, 0, n+15)
	t = append(t, flv.Sound, byte(n>>16), byte(n>>8), byte(n), byte(at>>16), byte(at>>8), byte(at), byte(at>>24), 0, 0, 0)
	return binary.BigEndian.AppendUint32(append(t, content...), uint32(n+11))
}

// Try makes a second of video with an encoder, to see if it works on this computer.
func Try(ctx context.Context, codec string) error {
	ctx, done := context.WithTimeout(ctx, 30*time.Second)
	defer done()
	q := Quality{Size: Size{W: 1280, H: 720}, Video: 3000, Audio: 128, Steady: true}
	ticks := make(chan tick, FPS)
	s := &shown{card: Card{Title: "OpenRegia"}}
	for n := range int64(FPS) {
		ticks <- tick{n: n, at: time.Now(), show: s}
	}
	close(ticks)
	var said tail
	made := 0
	err := q.make(ctx, codec, false, 0, ticks, &said, func(p pic) bool {
		if p.number >= 0 && p.tag.Codec() == FamilyOf(codec) {
			made++
		}
		return true
	})
	if made < FPS-3 {
		return errors.Join(fmt.Errorf("%s: %d pictures. %s", codec, made, said.String()), err)
	}
	return nil
}
