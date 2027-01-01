package ingest

import (
	"bytes"
	"net"
	"os/exec"
	"sync"
	"testing"
)

// paper writes down what a program sends.
type paper struct {
	mu    sync.Mutex
	heads int
	sound bytes.Buffer
	list  []Piece
}

func (p *paper) Head([]byte, string) { p.mu.Lock(); defer p.mu.Unlock(); p.heads++ }
func (p *paper) Sound(b []byte)      { p.mu.Lock(); defer p.mu.Unlock(); p.sound.Write(b) }
func (p *paper) Piece(x Piece) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, Piece{At: x.At, Video: x.Video, Key: x.Key})
}

// look checks that the times go on, without jumps, for as long as they should.
func (p *paper) look(t *testing.T, least int64) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.list) == 0 || p.heads == 0 {
		t.Fatal("nothing arrived")
	}
	last, worst, first := map[bool]int64{}, map[bool]int64{}, p.list[0].At
	for _, x := range p.list {
		at := x.At - first
		if was, ok := last[x.Video]; ok {
			if at < was {
				t.Errorf("video %v: from %d back to %d ms", x.Video, was, at)
			}
			worst[x.Video] = max(worst[x.Video], at-was)
		}
		last[x.Video] = at
	}
	for _, v := range []bool{true, false} {
		t.Logf("video %v: until %d ms, in steps of %d at most", v, last[v], worst[v])
		if last[v] < least || last[v] > 10300 || worst[v] > 300 {
			t.Error("they should go on without jumps")
		}
	}
}

func source(extra ...string) []string {
	return append([]string{"-v", "error", "-re", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30", "-f", "lavfi", "-i", "sine=r=48000", "-t", "10", "-pix_fmt", "yuv420p", "-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-c:a", "aac"}, extra...)
}

// The times of RTMP stop fitting in three bytes after 4 hours and 39 minutes, and go on in four.
func TestRTMPAfterHours(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	t.Parallel()
	at, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer at.Close()
	p, done := &paper{}, make(chan error, 1)
	go func() {
		c, err := at.Accept()
		if err == nil {
			err = RTMP(c, func(string, string, net.Conn) (Feed, func(), error) { return p, func() {}, nil })
		}
		done <- err
	}()
	if b, err := exec.Command("ffmpeg", source("-output_ts_offset", "16771", "-f", "flv", "rtmp://"+at.Addr().String()+"/radio/key")...).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
	p.look(t, 9500)
}

// The times of SRT start again from zero after 26 hours and a half.
func TestSRTAfterADay(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	t.Parallel()
	cmd := exec.Command("ffmpeg", source("-output_ts_offset", "95438", "-f", "mpegts", "pipe:1")...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &paper{}
	if err := unpack(out, p); err != nil {
		t.Error(err)
	}
	_ = cmd.Wait()
	p.look(t, 6000) // it takes the first seconds to understand what comes
}
