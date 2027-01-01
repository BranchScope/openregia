package stream

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// When the station changes its rate the automatic quality goes on: the numbers follow, and the list says where the new sound begins.
func TestHLSRate(t *testing.T) {
	for _, x := range []string{"ffmpeg", "ffprobe", "/opt/aac/aac"} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip("this test needs", x)
		}
	}
	for _, low := range []bool{false, true} {
		t.Run(fmt.Sprint("low=", low), func(t *testing.T) {
			t.Parallel()
			h := NewHub()
			h.Sync(1, map[string]int{"s/.master": 1411})
			m := h.Mount("s/.master")
			x := &HLS{Lazy: &Lazy{Format: "aac", Encode: Encode, Master: func() *Mount { return h.Mount("s/.master") }}, Seconds: 2, List: 4, Low: low, Aside: 20, Qualities: []Quality{{"low", 64}, {"high", 128}}}
			m.Keep(x.Reserve())
			play := func(hz Hz, d time.Duration) {
				r, w := io.Pipe()
				go func() { _ = h.Publish(m, hz.Kind(), r, func() {}) }()
				for began, n := time.Now(), 0; time.Since(began) < d; n += 1024 {
					time.Sleep(time.Until(began.Add(hz.Time(int64(n + 1024)))))
					if _, err := w.Write(tone(440, 1024)); err != nil {
						t.Error(err)
						return
					}
				}
				_ = w.Close()
			}
			over := make(chan struct{})
			go func() {
				defer close(over)
				for _, hz := range []Hz{44100, 48000, 44100} {
					play(hz, 9*time.Second)
					time.Sleep(500 * time.Millisecond)
				}
			}()
			go func() { // here the encoders go to sleep after three seconds
				for t.Context().Err() == nil {
					x.File(t.Context(), "live.m3u8", nil)
					time.Sleep(time.Second)
				}
			}()
			last, turns, list := int64(0), 0, ""
			for going := true; going; {
				select {
				case <-over:
					going = false
				case <-time.After(400 * time.Millisecond):
				}
				if !m.Online() {
					continue
				}
				list = string(x.File(t.Context(), "high.m3u8", url.Values{"aside": {"1"}}))
				first, n := int64(-1), int64(0)
				for l := range strings.Lines(list) {
					if k := int64(0); strings.HasPrefix(l, "high_") {
						if _, err := fmt.Sscanf(l, "high_%d.", &k); err != nil {
							t.Fatal(l)
						}
						if first < 0 {
							first = k
						} else if k != n+1 {
							t.Fatalf("after %d comes %d", n, k)
						}
						n = k
					}
				}
				if n < last {
					t.Fatalf("it goes back from %d to %d:\n%s", last, n, list)
				}
				last, turns = n, max(turns, strings.Count(list, "#EXT-X-DISCONTINUITY\n"))
			}
			if turns != 2 {
				t.Errorf("the rate changed twice, and the list says %d:\n%s", turns, list)
			}
			head, at, seen := []byte(nil), 0, 0
			for l := range strings.Lines(list) { // every piece has the rate the list says
				l = strings.TrimSpace(l)
				if s, ok := strings.CutPrefix(l, `#EXT-X-MAP:URI="`); ok {
					if head = x.File(t.Context(), strings.TrimSuffix(s, `"`), nil); head == nil {
						t.Error("there is no", s)
					}
				}
				if l == "#EXT-X-DISCONTINUITY" {
					at++
				}
				if strings.HasPrefix(l, "high_") {
					b := x.File(t.Context(), l, nil)
					if b == nil {
						t.Error(l, "is not there")
						continue
					}
					if got := rateOf(t, append(append([]byte{}, head...), b...)); got != [...]string{"44100", "48000", "44100"}[at] {
						t.Errorf("%s is at %s, after %d changes", l, got, at)
					}
					seen++
				}
			}
			if seen < 8 {
				t.Error("only", seen, "pieces")
			}
			a, b := x.Ready()["low"], x.Ready()["high"]
			for i, j := len(a)-1, len(b)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
				if d := a[i].number - b[j].number; d == 0 && a[i].pos != b[j].pos {
					t.Error("the qualities do not agree on", a[i].number)
				}
			}
		})
	}
}

func rateOf(t *testing.T, sound []byte) string {
	t.Helper()
	cmd := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=sample_rate", "-of", "csv=p=0", "-i", "pipe:0")
	cmd.Stdin = bytes.NewReader(sound)
	out, err := cmd.Output()
	if err != nil {
		t.Error(err)
	}
	return strings.TrimSpace(string(out))
}
