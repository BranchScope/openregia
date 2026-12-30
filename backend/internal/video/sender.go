package video

import (
	"cmp"
	"context"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// aacProgram makes the sound of the video: see sound/aac.c. At 320 kbps the encoder of ffmpeg takes as much of the
// processor as the picture.
const aacProgram = "/opt/aac/aac"

// aacDelay is how late the sound comes out of it, in samples.
const aacDelay = 2048

// ownSound tells whether that program is there. Without it, ffmpeg makes the sound too.
func ownSound() bool {
	_, err := os.Stat(aacProgram)
	return err == nil
}

// rate is how many samples per second the sound of this video has.
func (q Quality) rate() int { return cmp.Or(q.Rate, Rate) }

// ffmpeg is what turns the pictures and the sound of a station into a video of this quality. The pictures arrive on
// the standard input, the sound on the pipe number 3.
func (q Quality) ffmpeg(ownSound bool) []string {
	size := strconv.Itoa(q.Size.W) + "x" + strconv.Itoa(q.Size.H)
	kbps := func(n int) string { return strconv.Itoa(n) + "k" }
	gop := strconv.Itoa(q.gop())
	// Looking half a second ahead gives the quality of a slower preset for the price of this one.
	x264 := "rc-lookahead=10:mbtree=1"
	pictures := []string{"-f", "ivf"} // every picture says when it goes: see repeats
	if q.Steady {                     // the same weight all the time, so every picture must go through the encoder
		x264 = "rc-lookahead=15:mbtree=1:nal-hrd=cbr:force-cfr=1"
		pictures = []string{"-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", size, "-framerate", strconv.Itoa(FPS)}
	}
	sound := []string{"-probesize", "32", "-f", "s16le", "-ar", strconv.Itoa(Rate), "-ac", "2"}
	made := []string{"-c:a", "aac", "-b:a", kbps(q.Audio), "-ar", strconv.Itoa(q.rate())}
	if ownSound {
		sound = []string{"-probesize", "2048", "-itsoffset", strconv.FormatFloat(-aacDelay/float64(q.rate()), 'f', 6, 64), "-f", "aac"}
		made = []string{"-c:a", "copy"}
	}
	var args []string
	add := func(a ...string) { args = append(args, a...) }
	add("-hide_banner", "-loglevel", "error", "-nostats")
	add("-thread_queue_size", "4", "-probesize", "32", "-analyzeduration", "0")
	add(pictures...)
	add("-i", "pipe:0")
	add("-thread_queue_size", "256", "-analyzeduration", "0")
	add(sound...)
	add("-i", "pipe:3")
	add("-map", "0:v", "-map", "1:a")
	add("-vf", "setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709") // what it already is: otherwise ffmpeg converts it
	add("-fps_mode", "passthrough", "-enc_time_base:v", "1:"+strconv.Itoa(FPS), "-force_key_frames", "expr:gte(t,n_forced*"+strconv.Itoa(q.gop()/FPS)+")")
	add("-c:v", "libx264", "-preset", "superfast", "-x264-params", x264, "-bf", "0", "-profile:v", "high", "-threads", strconv.Itoa(q.Size.threads()))
	add("-g", gop, "-keyint_min", gop, "-sc_threshold", "0", "-b:v", kbps(q.Video), "-maxrate", kbps(q.Video), "-bufsize", kbps(q.burst()))
	add("-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709")
	add(made...)
	add("-flush_packets", "1", "-flvflags", "no_duration_filesize", "-f", "flv", "pipe:1")
	return args
}

// sender is the program that encodes, with its three ends.
type sender struct {
	pictures io.WriteCloser
	sound    io.WriteCloser // plain samples
	video    io.Reader      // FLV
	said     tail
	programs []*exec.Cmd
}

// nice runs a program that gives way to the sound of the stations.
func nice(ctx context.Context, program string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "nice", append([]string{"-n", "5", program}, args...)...)
}

func startSender(ctx context.Context, q Quality) (*sender, error) {
	s := &sender{}
	own := ownSound()
	cmd := nice(ctx, "ffmpeg", q.ffmpeg(own)...)
	cmd.Stderr = &s.said
	pictures, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if s.video, err = cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	out, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{out}
	s.pictures, s.sound, s.programs = pictures, in, []*exec.Cmd{cmd}
	if own {
		aac := nice(ctx, aacProgram, strconv.Itoa(Rate), strconv.Itoa(q.Audio), strconv.Itoa(q.rate()))
		aac.Stdout, aac.Stderr = in, &s.said
		if s.sound, err = aac.StdinPipe(); err == nil {
			err = aac.Start()
		}
		_ = in.Close() // it has its own copy
		if err == nil {
			s.programs = append(s.programs, aac)
		}
	}
	if err == nil {
		err = cmd.Start()
	}
	_ = out.Close()
	if err != nil {
		_ = s.sound.Close()
		return nil, err
	}
	roomy(pictures)
	return s, nil
}

func (s *sender) wait() (err error) {
	for _, p := range s.programs {
		if e := p.Wait(); err == nil {
			err = e
		}
	}
	return err
}

// roomy makes a pipe as big as the system allows, so that a picture goes through in a couple of steps instead of twenty.
func roomy(p io.Writer) {
	const setPipeSize = 1031 // F_SETPIPE_SZ
	f, ok := p.(syscall.Conn)
	if !ok {
		return
	}
	if c, err := f.SyscallConn(); err == nil {
		_ = c.Control(func(fd uintptr) { _, _, _ = syscall.Syscall(syscall.SYS_FCNTL, fd, setPipeSize, 1<<20) })
	}
}

// ivfOpening is the beginning of a stream of plain pictures, each with its own time.
func ivfOpening(s Size) []byte {
	b := []byte("DKIF\x00\x00\x20\x00I420")
	b = binary.LittleEndian.AppendUint16(b, uint16(s.W))
	b = binary.LittleEndian.AppendUint16(b, uint16(s.H))
	b = binary.LittleEndian.AppendUint32(b, FPS)
	b = binary.LittleEndian.AppendUint32(b, 1)
	return binary.LittleEndian.AppendUint64(b, 0)
}

// ivfHeading goes before every picture.
func ivfHeading(size int, n int64) []byte {
	return binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint32(nil, uint32(size)), uint64(n))
}
