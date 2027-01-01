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
	x := &encoder{log: slog.Default(), away: func() (Look, Card, int) { return Look{}, Card{}, 0 }, out: map[chan []byte]*receiver{}, head: map[byte][]byte{}}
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

	// The platform is ffmpeg. In between, someone writes down when each visitor comes, what it says and when it leaves.
	type visit struct {
		in, out time.Time
		said    bytes.Buffer
	}
	var mu sync.Mutex
	var visits []*visit
	door, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer door.Close()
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

	o := Output{ID: "platform", URL: "rtmp://" + door.Addr().String() + "/live/key"}
	first := newPush(o, x, nil, slog.Default(), nil)
	time.Sleep(7 * time.Second)
	first.close()
	second := newPush(o, x, nil, slog.Default(), first)
	time.Sleep(5 * time.Second)
	second.close()
	<-second.gone
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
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
