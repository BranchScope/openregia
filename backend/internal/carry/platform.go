package carry

import (
	"bufio"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/flv"
)

// platform is the other end of a line.
type platform interface {
	write(b []byte) bool // false when it cannot keep up
	onAir() <-chan struct{}
	ended() <-chan string // what it said, once it is over
	close(wait time.Duration) string
}

// program sends the video with ffmpeg, without touching it.
type program struct {
	cmd   *exec.Cmd
	lane  chan []byte
	air   chan struct{}
	over  chan string
	once  sync.Once
	words tail
}

func connect(to, codec string) (platform, error) {
	p := &program{lane: make(chan []byte, queue), air: make(chan struct{}), over: make(chan string, 1)}
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-stats_period", "1",
		"-f", "flv", "-probesize", "4M", "-analyzeduration", "3M", "-i", "pipe:0", "-map", "0:v:0", "-map", "0:a:0", "-c", "copy",
		"-rw_timeout", "20000000", "-flvflags", "no_duration_filesize"}
	if code := flv.FourCC[codec]; code != "" { // some platforms want to know before it arrives
		args = append(args, "-rtmp_enhanced_codecs", code)
	}
	p.cmd = exec.Command("ffmpeg", append(args, "-f", "flv", to)...)
	p.cmd.Stderr = &p.words
	in, err := p.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	progress, err := p.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		// The end of the input makes ffmpeg tell the platform that the stream is over. Killing it does not.
		defer in.Close()
		for b := range p.lane {
			if _, err := in.Write(b); err != nil {
				for range p.lane {
				}
				return
			}
		}
	}()
	go func() {
		live := false
		for r := bufio.NewScanner(progress); r.Scan(); {
			k, v, _ := strings.Cut(r.Text(), "=")
			if n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64); k == "out_time_us" && n > 4_000_000 && !live {
				live = true
				close(p.air)
			}
		}
		_, _ = io.Copy(io.Discard, progress)
		err := p.cmd.Wait()
		said := p.words.String()
		if said == "" && err != nil {
			said = err.Error()
		}
		p.over <- said
	}()
	return p, nil
}

func (p *program) write(b []byte) bool {
	select {
	case p.lane <- b:
		return true
	default:
		return false
	}
}

func (p *program) onAir() <-chan struct{} { return p.air }
func (p *program) ended() <-chan string   { return p.over }

func (p *program) close(wait time.Duration) string {
	p.once.Do(func() { close(p.lane) })
	if wait == 0 { // it has already ended
		return ""
	}
	select {
	case said := <-p.over:
		return said
	case <-time.After(wait):
		_ = p.cmd.Process.Kill()
		return <-p.over
	}
}

// tail keeps the last words of a program.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b...)
	if over := len(t.b) - 600; over > 0 {
		t.b = t.b[over:]
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}
