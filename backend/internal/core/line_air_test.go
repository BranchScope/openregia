package core

import (
	"bufio"
	"io"
	"net"
	"os/exec"
	"testing"
	"time"

	"openregia/internal/model"
)

// harbor stands in for the audio engine: it takes every show. What arrives of each goes to hear, when there is one.
func (e *Engine) harbor(t *testing.T, hear func(io.Reader)) {
	t.Helper()
	if hear == nil {
		hear = func(r io.Reader) { _, _ = io.Copy(io.Discard, r) }
	}
	door, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { door.Close() })
	e.app.Cfg.HarborBase = door.Addr().(*net.TCPAddr).Port - int(e.id)
	e.on.Store(true)
	go func() {
		for {
			c, err := door.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for s := ""; s != "\r\n"; {
					if s, err = r.ReadString('\n'); err != nil {
						return
					}
				}
				_, _ = io.WriteString(c, "HTTP/1.0 200 OK\r\n\r\n")
				hear(r)
			}()
		}
	}()
}

func (e *Engine) host(t *testing.T) *model.Streamer {
	t.Helper()
	s := &model.Streamer{StationID: e.id, Username: "mary", IsActive: true}
	if err := e.app.DB.Create(s).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

// What a host says over a shaky line goes out as it comes: the first seconds do not wait to go out all together.
func TestLineGoesOutAsItComes(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	_, e := trial(t)
	second := make(chan time.Time, 1)
	e.harbor(t, func(r io.Reader) {
		if _, err := io.CopyN(io.Discard, r, 320000/8); err == nil {
			second <- time.Now()
		}
		_, _ = io.Copy(io.Discard, r)
	})
	l := &Line{Held: 3, e: e, dj: e.host(t), dir: t.TempDir(), news: make(chan struct{}), seen: time.Now()}
	l.now = lineState{Station: e.id, DJ: l.dj.ID, Hz: 44100}
	l.sound = make([]byte, l.bytes(6))
	began, over := time.Now(), make(chan error, 1)
	go func() { over <- l.Air(nil) }()
	select {
	case at := <-second:
		if d := at.Sub(began); d > 2500*time.Millisecond {
			t.Errorf("the first second of the show was there after %s", d)
		}
	case <-time.After(15 * time.Second):
		t.Error("nothing went out")
	}
	l.fold()
	if err := <-over; err != nil {
		t.Error(err)
	}
}
