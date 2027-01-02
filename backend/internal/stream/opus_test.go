package stream

import (
	"bytes"
	"math"
	"os/exec"
	"testing"
	"time"
)

// TestOpus: the calls share one encoder. Whoever comes later gets a file that can be read on its own, with the last
// moments in it; when everybody leaves, the encoder stops.
func TestOpus(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/.master": 1411})
	b := onAir(t, h)
	time.Sleep(2 * time.Second)
	o := &Opus{Master: func() *Mount { return b.master }}
	take := func(ch <-chan Said, pages int) (sound []byte) {
		for range pages {
			select {
			case p, ok := <-ch:
				if !ok {
					t.Fatal("closed")
				}
				sound = append(sound, p.Page...)
			case <-time.After(5 * time.Second):
				t.Fatal("no sound")
			}
		}
		return sound
	}
	first, leave, err := o.Join()
	if err != nil {
		t.Fatal(err)
	}
	one := take(first, 80)
	second, leave2, err := o.Join()
	if err != nil {
		t.Fatal(err)
	}
	two := take(second, 80)
	for i, x := range [][]byte{one, two} {
		if !bytes.Contains(x[:64], []byte("OpusHead")) || !bytes.Contains(x[:400], []byte("OpusTags")) {
			t.Fatalf("listener %d: no beginning", i)
		}
		cmd := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name,channels,sample_rate", "-of", "csv=p=0", "-f", "ogg", "-i", "pipe:0")
		cmd.Stdin = bytes.NewReader(x)
		if out, err := cmd.CombinedOutput(); err != nil || string(bytes.TrimSpace(out)) != "opus,48000,2" {
			t.Fatalf("listener %d: %s %v", i, out, err)
		}
	}
	leave()
	leave2()
	o.mu.Lock()
	o.left = time.Now().Add(-opusRest)
	o.mu.Unlock()
	for i := 0; ; i++ {
		o.mu.Lock()
		asleep := o.stop == nil
		o.mu.Unlock()
		if asleep {
			break
		}
		if i > 50 {
			t.Fatal("the encoder goes on for nobody")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if again, leave, err := o.Join(); err != nil {
		t.Fatal(err)
	} else {
		take(again, 10)
		leave()
	}
}

// What is in a packet is what the station played at the place its number says: what an update prepared has to follow it.
func TestOpusPlaces(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/.master": 1411})
	b := onAir(t, h)
	time.Sleep(2 * time.Second)
	o := &Opus{Master: func() *Mount { return b.master }}
	ch, leave, err := o.Join()
	if err != nil {
		t.Fatal(err)
	}
	defer leave()
	var sound []byte
	from := int64(-1)
	for range 80 {
		p := <-ch
		if sound = append(sound, p.Page...); !p.At.IsZero() && from < 0 {
			from = p.N*opusStep - b.first
		}
	}
	got := decode(t, sound)
	var same, a, c float64
	for i := 2 * masterRate / 10; i < 2*masterRate; i++ {
		x, y := float64(got[i]), float64(b.sound[2*from+int64(i)])
		same, a, c = same+x*y, a+x*x, c+y*y
	}
	if alike := same / math.Sqrt(a*c); alike < 0.9 {
		t.Errorf("another moment of the station: %.2f", alike)
	}
}
