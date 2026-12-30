package video

import (
	"log/slog"
	"net"
	"os/exec"
	"testing"
	"time"
)

// A platform that refuses the video (an expired key, a live that is over) must not keep the encoder at work. As soon as
// it accepts again, the video leaves by itself. Needs ffmpeg.
func TestDoze(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is missing")
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	_ = free.Close()
	e := &Engine{Log: slog.Default(), Listen: func() (<-chan []byte, string, func(), bool) { return nil, "", func() {}, false }}
	e.Set([]Output{{ID: "a", URL: "rtmp://" + addr + "/live/key", Quality: Quality{Size: Size{W: 320, H: 180}, Video: 300, Audio: 64}}}, false)
	defer e.Close()
	wait := func(what string, limit time.Duration, f func() bool) {
		t.Helper()
		for end := time.Now().Add(limit); !f(); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: %+v", what, e.States())
			}
		}
	}
	working := func() bool { return len(e.Encoders()) > 0 }
	wait("it starts", 5*time.Second, working)
	wait("nobody answers", 15*time.Second, func() bool { return e.States()["a"].Status == Failed })
	wait("it rests between one try and the next", 25*time.Second, func() bool { return !working() })
	host := exec.Command("ffmpeg", "-v", "quiet", "-listen", "1", "-i", "rtmp://"+addr+"/live/key", "-c", "copy", "-f", "null", "-")
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = host.Process.Kill(); _ = host.Wait() }()
	wait("on air when the platform is back", 60*time.Second, func() bool { return e.States()["a"].Status == OnAir })
	if n := e.Late(); n > FPS {
		t.Errorf("%d frames late", n)
	}
}
