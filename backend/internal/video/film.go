package video

import (
	"context"
	"image"
	"io"
	"os/exec"
	"slices"
	"strconv"
)

// film reads the video of a track, already at the right size, and gives the picture for each frame of the broadcast.
type film struct {
	from   int64 // the frame of the broadcast where the first picture goes
	pics   chan *frame
	last   *frame
	count  int64
	cancel context.CancelFunc
	ended  bool
}

func newFilm(ctx context.Context, c *located, box image.Rectangle, t *tick, fps int) *film {
	ctx, cancel := context.WithCancel(ctx)
	f := &film{from: t.picture(fps) + int64(2*fps), pics: make(chan *frame, 6), cancel: cancel} // two seconds to open the file
	at := c.at + float64(f.from)/float64(fps) - float64(c.n)/FPS
	w, h := strconv.Itoa(box.Dx()), strconv.Itoa(box.Dy())
	cmd := gentle(ctx, 5, FFmpeg, slices.Concat([]string{"-v", "error", "-threads", "2", "-ss", strconv.FormatFloat(at, 'f', 3, 64)}, filmsFrom(c.path), []string{"-map", "0:v:0", "-an", "-sn",
		"-vf", "fps=" + strconv.Itoa(fps) + ",scale=" + w + ":" + h + ":force_original_aspect_ratio=decrease:force_divisible_by=2:out_color_matrix=bt709:out_range=tv,pad=" + w + ":" + h + ":(ow-iw)/2:(oh-ih)/2,setsar=1",
		"-pix_fmt", "yuv420p", "-f", "rawvideo", "pipe:1"})...)
	f.read(ctx, cmd, box, nil)
	return f
}

// read starts the program and takes its pictures as they are needed.
func (f *film) read(ctx context.Context, cmd *exec.Cmd, box image.Rectangle, feed func()) {
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		close(f.pics)
		return
	}
	if feed != nil {
		go feed()
	}
	used := make(chan *frame, cap(f.pics)+4)
	go func() {
		defer func() { close(f.pics); f.cancel(); _ = cmd.Wait() }()
		for {
			var p *frame
			select {
			case p = <-used:
			default:
				p = bare(box.Dx(), box.Dy())
				p.home = used
			}
			if _, err := io.ReadFull(out, p.pix); err != nil {
				return
			}
			select {
			case f.pics <- p:
			case <-ctx.Done():
				return
			}
		}
	}()
}

// at returns the picture for frame n, nil while it is too early, and whether the video is over.
func (f *film) at(n int64) (pic *frame, end bool) {
	for !f.ended && f.count <= n-f.from {
		select {
		case p, ok := <-f.pics:
			if !ok {
				f.ended = true
				break
			}
			keep(&f.last, p)
			f.count++
			continue
		default: // not ready yet: the last picture stays a little longer
		}
		break
	}
	if n < f.from {
		return nil, false
	}
	return f.last, f.ended
}

func (f *film) close() {
	if f != nil {
		f.cancel()
	}
}
