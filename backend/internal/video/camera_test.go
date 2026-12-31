package video

import (
	"context"
	"encoding/binary"
	"image"
	"math"
	"os/exec"
	"testing"
	"time"
)

// A host is filmed with a sound that goes on air three seconds later: the picture must wait for it. In the middle the
// browser starts a new recording, as it does when somebody else begins to watch.
func TestCamera(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	const noise = "aevalsrc='0.4*sin(2*PI*(200+90*floor(8*t))*t)*(0.3+0.7*random(0))':s=48000"
	film := func(from, long string) []byte { // every second has its own gray
		b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=black:s=320x180:r=30,geq=lum='16+10*floor(T)':cb=128:cr=128", "-f", "lavfi", "-i", noise,
			"-ss", from, "-t", long, "-c:v", "libvpx", "-deadline", "realtime", "-b:v", "1M", "-c:a", "libopus", "-f", "webm", "-live", "1", "pipe:1").Output()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	raw, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", noise, "-t", "16", "-f", "s16le", "-ac", "2", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]int16, len(raw)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(raw[2*i:]))
	}
	air := new(slower).add(pcm, nil)
	asked := make(chan bool, 9)
	c := NewCamera(3, func() { asked <- true })
	defer c.Close()
	c.Start(0)
	c.Write(film("0", "9"))
	c.Show(Turn{At: 0, On: true})
	c.Show(Turn{At: 12, On: false})
	c.Start(9)
	c.Write(film("9", "7"))
	time.Sleep(1500 * time.Millisecond) // both are decoded aside

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := newLens(c, image.Rect(0, 0, 640, 360), FPS)
	defer l.close()
	const late = 3 * FPS
	checked := 0
	for n := int64(late + 3*FPS); n < late+15*FPS; n++ {
		if (n-late)%FPS == 0 {
			c.compare(air[:(n-late)*cameraRate/FPS], n)
			time.Sleep(150 * time.Millisecond)
		}
		at, x := c.moment(n, 0)
		on := x.On
		if _, ok := c.Lag(); !ok {
			continue // still a guess
		}
		if !on {
			if at > 1 && at < 11.9 {
				t.Fatalf("not seen at %.2f", at)
			}
			continue
		}
		if at >= 12.05 {
			t.Fatalf("still seen at %.2f", at)
		}
		time.Sleep(4 * time.Millisecond)
		pic := l.picture(ctx, at)
		if want := float64(n-late) / FPS; at < want-0.02 || at > want+0.02 {
			t.Fatalf("frame %d shows %.3f instead of %.3f", n, at, want)
		}
		if part := at - float64(int(at)); at > 5 && part > 0.3 && part < 0.9 && !(at > 9 && at < 10) {
			if pic == nil {
				t.Fatalf("nothing at %.2f", at)
			}
			if y, want := int(pic.pix[640*180+320]), 16+10*int(at); y < want-4 || y > want+4 {
				t.Fatalf("at %.2f there is the picture of another moment: %d instead of %d", at, y, want)
			}
			checked++
		}
	}
	if lag, ok := c.Lag(); !ok || checked < 80 {
		t.Fatal(lag, ok, checked)
	}
	if d := c.Delay(); d == 0 || d > 14 {
		t.Fatal("no delay was learned", d)
	}
	late2 := newLens(c, image.Rect(0, 0, 64, 36), FPS) // too late for the beginning: a new recording is needed
	defer late2.close()
	late2.picture(ctx, 60)
	select {
	case <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("it did not ask for a new recording")
	}
}

// The sound to compare comes in pieces of one frame, which are not a whole number of slow samples.
func TestSlower(t *testing.T) {
	var s slower
	var out []float32
	for range 10 * FPS {
		out = s.add(make([]int16, PerTick), out)
	}
	if len(out) != 10*cameraRate {
		t.Fatal(len(out))
	}
}

// Nobody talks, or the two sounds do not match yet: the host is seen anyway, with the usual delay and without jumps.
func TestCameraGuess(t *testing.T) {
	c := NewCamera(2, nil)
	defer c.Close()
	c.Show(Turn{At: 0, On: true})
	if _, x := c.moment(0, 0); x.On {
		t.Fatal("seen before anything arrived")
	}
	quiet := func(seconds float64) { c.hear(c.base+int64(len(c.heard)), make([]float32, int(seconds*cameraRate))) }
	quiet(5)
	at, x := c.moment(1000*FPS, 0)
	on := x.On
	if !on || math.Abs(at-3) > 0.001 {
		t.Fatal(at, on)
	}
	for i := int64(1); i <= 10*FPS; i++ { // ten seconds go by
		if i%FPS == 0 {
			quiet(1)
		}
		if at, _ = c.moment(1000*FPS+i, 0); math.Abs(at-3-float64(i)/FPS) > 0.001 {
			t.Fatal("it jumped", i, at)
		}
	}
	for i := int64(1); i <= 4*FPS; i++ { // the connection stops: nothing to go back to
		at, _ = c.moment(1010*FPS+i, 0)
	}
	if math.Abs(at-17) > 0.001 {
		t.Fatal(at)
	}
	quiet(4) // what was missing arrives all together
	if at, x = c.moment(1015*FPS, 0); !x.On || math.Abs(at-17) > 1.1 {
		t.Fatal(at, on)
	}
	silent := NewCamera(2, nil) // a browser that sends no sound at all
	defer silent.Close()
	silent.Show(Turn{At: 7, On: true})
	silent.takes = []*take{{at: 7, born: time.Now().Add(-5 * time.Second), more: make(chan struct{})}}
	if at, x = silent.moment(50, 0); !x.On || math.Abs(at-10) > 0.1 {
		t.Fatal(at, on)
	}
}
