package stream

import (
	"bytes"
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
	take := func(ch <-chan []byte, pages int) (sound []byte) {
		for range pages {
			select {
			case p, ok := <-ch:
				if !ok {
					t.Fatal("closed")
				}
				sound = append(sound, p...)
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
