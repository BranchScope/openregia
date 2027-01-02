package video

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"openregia/internal/flv"
)

// A platform keeps waiting for a stream that vanished: the next one on the same key would find its place taken. So
// whoever leaves must say so, and only then the next one may come in. Needs ffmpeg.
func TestGoodbye(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	dir := t.TempDir()
	film := filepath.Join(dir, "film.flv")
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=30", "-f", "lavfi", "-i", "sine=r=48000", "-t", "30", "-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-bf", "0",
		"-c:a", "aac", "-flvflags", "no_duration_filesize", "-f", "flv", film).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	x := &encoder{long: longest, log: slog.Default(), away: func() (Look, Card, int) { return Look{}, Card{}, 0 }, out: map[chan []byte]*receiver{}, head: map[byte][]byte{}}
	go func() {
		f, _ := os.Open(film)
		defer f.Close()
		r, from := bufio.NewReader(f), time.Now()
		_, _ = r.Discard(len(flv.Opening))
		for {
			tag, err := flv.Read(r)
			if err != nil {
				return
			}
			at := time.Duration(int(tag[7])<<24|int(tag[4])<<16|int(tag[5])<<8|int(tag[6])) * time.Millisecond
			time.Sleep(time.Until(from.Add(at)))
			x.share(tag)
		}
	}()

	url, look := platform(t)
	o := Output{ID: "platform", URL: url}
	first := newPush(o, x, nil, slog.Default(), nil, nil)
	time.Sleep(7 * time.Second)
	first.close()
	second := newPush(o, x, nil, slog.Default(), first, nil)
	time.Sleep(5 * time.Second)
	second.close()
	<-second.gone
	time.Sleep(200 * time.Millisecond)
	visits := look()
	if len(visits) != 2 {
		t.Fatalf("%d visits", len(visits))
	}
	for i, v := range visits {
		if !bytes.Contains(v.said.Bytes(), []byte("deleteStream")) {
			t.Errorf("visit %d left without a word, after %d bytes", i+1, v.said.Len())
		}
	}
	if visits[1].in.Before(visits[0].out) {
		t.Error("the second came in while the first was still there")
	}
}

// visit is a connection that a platform received.
type visit struct {
	in, out time.Time
	said    bytes.Buffer
}

// platform is ffmpeg. In between, someone writes down when each visitor comes, what it says and when it leaves.
func platform(t *testing.T) (url string, look func() []*visit) {
	var mu sync.Mutex
	var visits []*visit
	door, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { door.Close() })
	go func() {
		for {
			c, err := door.Accept()
			if err != nil {
				return
			}
			v := &visit{in: time.Now()}
			mu.Lock()
			visits = append(visits, v)
			mu.Unlock()
			free, _ := net.Listen("tcp", "127.0.0.1:0")
			addr := free.Addr().String()
			_ = free.Close()
			host := exec.Command("ffmpeg", "-v", "quiet", "-listen", "1", "-i", "rtmp://"+addr+"/live/key", "-c", "copy", "-f", "null", "-")
			_ = host.Start()
			var far net.Conn
			for range 100 {
				if far, err = net.Dial("tcp", addr); err == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			go func() { _, _ = io.Copy(c, far) }()
			go func() {
				_, _ = io.Copy(io.MultiWriter(far, &v.said), c)
				mu.Lock()
				v.out = time.Now()
				mu.Unlock()
				_ = far.Close()
				_ = c.Close()
				_ = host.Process.Kill()
				_ = host.Wait()
			}()
		}
	}()
	return "rtmp://" + door.Addr().String() + "/live/key", func() []*visit { mu.Lock(); defer mu.Unlock(); return slices.Clone(visits) }
}

// The times of a live fit in 24 days and 20 hours. Before they start again from zero the encoder does, and so does the connection with
// the platform: both say goodbye, and the live goes on.
func TestVeryLong(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	defer func(was time.Duration) { longest = was }(longest)
	longest = 8 * time.Second
	url, look := platform(t)
	e := &Engine{Log: slog.Default(), Listen: func() (<-chan []byte, string, func(), bool) { return nil, "", func() {}, false }}
	q := Quality{Size: Size{W: 320, H: 180}, Video: 300, Audio: 64}
	e.Set([]Output{{ID: "a", URL: url, Quality: q}}, false)
	e.mu.Lock()
	x := e.encoders[q]
	e.mu.Unlock()
	watcher, leave := x.join()
	defer leave()
	highest := int64(0)
	for b := range watcher { // until the encoder starts over
		for _, t := range flv.Split(bytes.TrimPrefix(b, []byte(flv.Opening))) {
			highest = max(highest, t.At())
		}
		if highest > 12000 {
			break
		}
	}
	if highest < 4000 || highest > 12000 {
		t.Errorf("an encoder went on for %d ms", highest)
	}
	time.Sleep(14 * time.Second)
	e.Close()
	time.Sleep(300 * time.Millisecond)
	visits := look()
	if len(visits) < 2 {
		t.Fatalf("%d connections", len(visits))
	}
	for i, v := range visits {
		if !bytes.Contains(v.said.Bytes(), []byte("deleteStream")) {
			t.Errorf("connection %d ended without a word", i+1)
		}
		if i > 0 {
			if d := v.in.Sub(visits[i-1].out); d < 0 || d > 8*time.Second {
				t.Errorf("connection %d came %v after the one before", i+1, d)
			}
		}
	}
}
