package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func init() { Rest = 3 * time.Second }

// broadcast is a station on air in real time: noise, where every moment is different from all the others.
type broadcast struct {
	h      *Hub
	master *Mount
	first  int64 // where sound[0] is in the broadcast
	sound  []int16
	sent   atomic.Int64 // samples
}

func onAir(t *testing.T, h *Hub, also ...io.Writer) *broadcast {
	t.Helper()
	for _, x := range []string{"ffmpeg", "/opt/aac/aac"} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip("this test needs", x)
		}
	}
	b := &broadcast{h: h, master: h.Mount("s/.master"), sound: make([]int16, 60*masterRate*2)}
	r, l := rand.New(rand.NewPCG(1, 2)), [2]float64{}
	for i := range b.sound {
		l[i%2] += 0.25 * ((r.Float64()*2-1)*20000 - l[i%2])
		b.sound[i] = int16(l[i%2])
	}
	raw := &bytes.Buffer{}
	_ = binary.Write(raw, binary.LittleEndian, b.sound)
	pr, pw := io.Pipe()
	go func() { _ = h.Publish(b.master, Master, pr, func() {}) }()
	ctx := t.Context()
	go func() {
		defer pw.Close()
		began := time.Now()
		for n := 0; ctx.Err() == nil && raw.Len() > 0; n += 1024 {
			time.Sleep(time.Until(began.Add(time.Duration(n+1024) * time.Second / masterRate)))
			block := raw.Next(4096)
			for _, w := range append([]io.Writer{pw}, also...) {
				if _, err := w.Write(block); err != nil {
					return
				}
			}
			b.sent.Add(1024)
		}
	}()
	time.Sleep(100 * time.Millisecond)
	b.first = b.master.position() - b.sent.Load()
	return b
}

func decode(t *testing.T, sound []byte) []int16 {
	t.Helper()
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", "pipe:0", "-f", "s16le", "-ac", "2", "-ar", "44100", "pipe:1")
	cmd.Stdin = bytes.NewReader(sound)
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal("this does not play:", err)
	}
	out := make([]int16, len(raw)/2)
	_ = binary.Read(bytes.NewReader(raw), binary.LittleEndian, out)
	return out
}

// place finds which moment of the broadcast a piece of sound is, in samples, and how close it stays to it: the worst tenth of a
// second, in dB. A hole, a click or a repetition would make it fall to zero.
func (b *broadcast) place(t *testing.T, got []int16) (at int, worst float64) {
	t.Helper()
	const probe = 2048
	mid := masterRate / 2 * 2 // half a second in
	if len(got) < mid+probe*2 {
		t.Fatalf("only %d samples", len(got)/2)
	}
	best := math.Inf(-1)
	for o := 0; o+probe*2 < min(len(b.sound), int(b.sent.Load())*2); o += 2 {
		sum := 0.0
		for i := 0; i < probe*2; i += 8 {
			sum += float64(b.sound[o+i]) * float64(got[mid+i])
		}
		if sum > best {
			best, at = sum, (o-mid)/2
		}
	}
	worst = math.Inf(1)
	for w := masterRate / 5; w+masterRate/10 < len(got)/2-2048; w += masterRate / 10 { // a decoder needs a few frames to begin
		var same, off float64
		for i := w * 2; i < (w+masterRate/10)*2; i++ {
			x := float64(b.sound[at*2+i])
			same += x * x
			off += (x - float64(got[i])) * (x - float64(got[i]))
		}
		worst = min(worst, 10*math.Log10(same/off))
	}
	return at, worst
}

type heard struct {
	first time.Duration // before the first byte
	data  []byte
	live  int64 // where the broadcast was when we left
}

func (b *broadcast) listen(t *testing.T, url string, sec float64) heard {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(sec*float64(time.Second)))
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	began := time.Now()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return heard{}
	}
	defer res.Body.Close()
	var h heard
	buf := make([]byte, 65536)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 && h.data == nil {
			h.first = time.Since(began)
		}
		h.data = append(h.data, buf[:n]...)
		if err != nil {
			h.live = b.sent.Load()
			return h
		}
	}
}

func (h *Hub) serve(t *testing.T, burst float64) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Serve(w, r, h.Mount(r.URL.Path[1:]), "1.2.3.4", Meta{Name: "S", Burst: burst})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// Whoever wakes an address hears the same thing, at the same moment, as if its encoder had never slept.
func TestOnDemand(t *testing.T) {
	for _, x := range []struct {
		format string
		kbps   int
		enough float64 // dB
	}{{"mp3", 320, 12}, {"mp3", 128, 3}, {"aac", 256, 12}, {"aacplus", 64, -20}} {
		t.Run(fmt.Sprint(x.format, x.kbps), func(t *testing.T) {
			t.Parallel()
			h := NewHub()
			lazy := &Lazy{Format: x.format, Encode: Encode, Reserve: 2, Master: func() *Mount { return h.Mount("s/.master") }}
			h.Sync(1, map[string]int{"s/.master": 1411, "s/lazy": x.kbps, "s/on": x.kbps}, map[string]*Lazy{"s/lazy": lazy})
			in, out, err := Encode(t.Context(), x.format, x.kbps, 0)
			if err != nil {
				t.Skip(err)
			}
			go func() { _ = h.Publish(h.Mount("s/on"), LazyFormats[x.format], out, func() {}) }()
			b := onAir(t, h, in)
			url := h.serve(t, 2)
			time.Sleep(5 * time.Second)
			for round := range 2 {
				m := h.Mount("s/lazy")
				if f := m.Flow(); !f.Asleep || !f.Online {
					t.Fatalf("round %d: it should sleep, ready to start: %+v", round, f)
				}
				var on, lz heard
				var wg sync.WaitGroup
				wg.Go(func() { on = b.listen(t, url+"/s/on", 6) })
				wg.Go(func() { lz = b.listen(t, url+"/s/lazy", 6) })
				wg.Wait()
				a, c := decode(t, on.data), decode(t, lz.data)
				atA, worstA := b.place(t, a)
				atC, worstC := b.place(t, c)
				far := func(at int, s []int16, live int64) float64 { return float64(live-int64(at+len(s)/2)) / masterRate }
				t.Logf("round %d  always on: first byte %v, reserve %.2f s, behind %.2f s, worst %.1f dB", round, on.first.Round(time.Millisecond), 6-far(atA, a, on.live)-6+float64(len(a)/2)/masterRate-6, far(atA, a, on.live), worstA)
				t.Logf("round %d  on demand: first byte %v, reserve %.2f s, behind %.2f s, worst %.1f dB", round, lz.first.Round(time.Millisecond), 6-far(atC, c, lz.live)-6+float64(len(c)/2)/masterRate-6, far(atC, c, lz.live), worstC)
				if d := float64(atC-atA) / masterRate; math.Abs(d) > 0.35 {
					t.Errorf("it starts %.2f s away from where it would", d)
				}
				if d := far(atC, c, lz.live) - far(atA, a, on.live); d > 0.3 {
					t.Errorf("it is %.2f s later", d)
				}
				if worstC < x.enough || worstC < worstA-3 {
					t.Errorf("a hole: %.1f dB, %.1f when it is always on", worstC, worstA)
				}
				if lz.first > time.Second {
					t.Errorf("the first byte takes %v", lz.first)
				}
				time.Sleep(Rest + Rest/5 + 200*time.Millisecond)
			}
		})
	}
}

// An encoder that stops is started again from where it was: nobody hears it.
func TestEncoderDies(t *testing.T) {
	h := NewHub()
	starts := atomic.Int32{}
	lazy := &Lazy{Format: "aac", Reserve: 2, Master: func() *Mount { return h.Mount("s/.master") }, Encode: func(ctx context.Context, format string, kbps int, hz Hz) (io.WriteCloser, io.ReadCloser, error) {
		if starts.Add(1) == 1 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 2500*time.Millisecond)
			t.Cleanup(cancel)
		}
		return Encode(ctx, format, kbps, hz)
	}}
	h.Sync(1, map[string]int{"s/.master": 1411, "s/lazy": 256}, map[string]*Lazy{"s/lazy": lazy})
	b := onAir(t, h)
	url := h.serve(t, 2)
	time.Sleep(4 * time.Second)
	got := b.listen(t, url+"/s/lazy", 7)
	at, worst := b.place(t, decode(t, got.data))
	t.Logf("started %d times, from %.2f s, worst %.1f dB", starts.Load(), float64(at)/masterRate, worst)
	if starts.Load() != 2 || worst < 3 {
		t.Errorf("started %d times, worst %.1f dB", starts.Load(), worst)
	}
}

// The automatic quality: right numbers, the same in every quality, no holes, and ready at once.
func TestOnDemandHLS(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/.master": 1411})
	x := &HLS{Lazy: &Lazy{Format: "aac", Encode: Encode, Master: func() *Mount { return h.Mount("s/.master") }}, Seconds: 2, List: 6, Qualities: []Quality{{"low", 128}, {"high", 256}}}
	h.Mount("s/.master").Keep(x.Reserve())
	b := onAir(t, h)
	time.Sleep(12 * time.Second)
	for round := range 2 {
		began := time.Now()
		if !strings.Contains(string(x.File(t.Context(), "live.m3u8", nil)), "high.m3u8") {
			t.Fatal("no list of the qualities")
		}
		list := string(x.File(t.Context(), "high.m3u8", nil))
		took := time.Since(began)
		if took > time.Second {
			t.Errorf("the first list takes %v", took)
		}
		live := b.sent.Load()
		var sound []byte
		files := func(l string) (out []string) {
			for s := range strings.Lines(l) {
				if !strings.HasPrefix(s, "#") {
					out = append(out, strings.TrimSpace(s))
				}
			}
			return
		}
		all := files(list)
		if len(all) < 3 {
			t.Fatalf("only %d pieces:\n%s", len(all), list)
		}
		for range 5 { // as a player does
			time.Sleep(time.Second)
			for _, f := range files(string(x.File(t.Context(), "high.m3u8", nil))) {
				if f > all[len(all)-1] {
					all = append(all, f)
				}
			}
		}
		for i, f := range all {
			p := x.File(t.Context(), f, nil)
			if p == nil || i == 1 && x.File(t.Context(), strings.Replace(f, "high", "low", 1), nil) == nil {
				t.Fatalf("%s is not there, in both qualities", f)
			}
			sound = append(sound, p[10+int(p[8])<<7+int(p[9]):]...)
		}
		if kbps, asleep := x.Kbps("high"); asleep || kbps < 230 || kbps > 280 {
			t.Errorf("asleep: %v, %d kbps", asleep, kbps)
		}
		at, worst := b.place(t, decode(t, sound))
		var n int64
		fmt.Sscanf(all[0], "high_%d.aac", &n)
		label := float64(n*x.frames()*1024-b.first)/masterRate - float64(at)/masterRate
		end := float64(int64(at)+int64(len(files(list)))*x.frames()*1024) / masterRate
		t.Logf("round %d: list in %v, %d pieces then %d, last one ends %.2f s before the live moment, worst %.1f dB, %.3f s from what its number says", round, took.Round(time.Millisecond), len(files(list)), len(all), float64(live)/masterRate-end, worst, label)
		if worst < 6 || math.Abs(label) > 0.2 || float64(live)/masterRate-end > x.Seconds+0.3 {
			t.Error("not as if it had always been on")
		}
		time.Sleep(Rest + Rest/5 + 200*time.Millisecond)
		if _, asleep := x.Kbps("high"); !asleep {
			t.Error("nobody listens, and it goes on")
		}
	}
}

// With a short delay each piece is given out in bits, and a player that asks for the next one gets it as soon as it is there.
func TestLowDelay(t *testing.T) {
	h := NewHub()
	h.Sync(1, map[string]int{"s/.master": 1411})
	x := &HLS{Lazy: &Lazy{Format: "aac", Encode: Encode, Master: func() *Mount { return h.Mount("s/.master") }}, Seconds: 4, List: 6, Low: true, Qualities: []Quality{{"low", 128}, {"high", 256}}}
	defer x.Stop()
	h.Mount("s/.master").Keep(x.Reserve())
	b := onAir(t, h)
	time.Sleep(20 * time.Second)
	ask := func(name, q string) string {
		v, _ := url.ParseQuery(q)
		return string(x.File(t.Context(), name, v))
	}
	if !strings.Contains(ask("live.m3u8", ""), "high.m3u8") {
		t.Fatal("no list of the qualities")
	}
	list := ask("high.m3u8", "")
	hint := regexp.MustCompile(`PRELOAD-HINT:TYPE=PART,URI="(high_(\d+)\.(\d+)\.m4s)"`)
	hold := regexp.MustCompile(`PART-HOLD-BACK=([\d.]+)`).FindStringSubmatch(list)
	m := hint.FindStringSubmatch(list)
	if m == nil || hold == nil {
		t.Fatal(list)
	}
	back, _ := strconv.ParseFloat(hold[1], 64)
	if ask("high_"+m[2]+".99.m4s", "") != "" || ask("high_9999999999999.0.m4s", "") != "" || ask("other_1.0.m4s", "") != "" {
		t.Error("something that does not exist is there")
	}
	// It plays what is hinted, from there on. Each bit must arrive right after its last sample is on air.
	n, _ := strconv.ParseInt(m[2], 10, 64)
	k, _ := strconv.Atoi(m[3])
	per := int(x.frames() / bitFrames)
	sound := []byte(ask("high_init.mp4", ""))
	if len(sound) < 300 || ask("low_init.mp4", "") == "" {
		t.Fatal("nothing to begin with")
	}
	worst := 0.0
	for i := range 14 {
		before := ask("high.m3u8", fmt.Sprintf("_HLS_msn=%d&_HLS_part=%d", n, k))
		if !strings.Contains(before, fmt.Sprintf("high_%d.%d.m4s", n, k)) {
			t.Fatalf("%d.%d is not in the list that was waited for:\n%s", n, k, before)
		}
		p := ask(fmt.Sprintf("high_%d.%d.m4s", n, k), "")
		if p == "" {
			t.Fatalf("no %d.%d", n, k)
		}
		end := (n*x.frames() + int64(k+1)*bitFrames) * 1024
		if late := float64(b.first+b.sent.Load()-end) / masterRate; i > 1 { // the first ones may be there already
			worst = max(worst, late)
		}
		sound = append(sound, p...)
		if k++; k == per {
			n, k = n+1, 0
		}
	}
	at, db := b.place(t, decode(t, sound))
	whole := ask(fmt.Sprintf("high_%d.m4s", n-1), "")
	if whole == "" || ask(fmt.Sprintf("high_%d.0.m4s", n-1), "") != whole[:len(ask(fmt.Sprintf("high_%d.0.m4s", n-1), ""))] {
		t.Error("a whole piece is not made of its bits")
	}
	t.Logf("from %.2f s, worst %.1f dB; a bit is there at most %.2f s after its sound, a player stays %.2f s behind", float64(at)/masterRate, db, worst, back)
	if db < 6 || worst > 0.3 || back+worst > 3 {
		t.Error("too late, or not what went on air")
	}
}

// A station that restarts while people listen: the lists keep coming at once, and not after waiting for what will never be true.
func TestLowDelayAfterStop(t *testing.T) {
	for _, x := range []string{"ffmpeg", "/opt/aac/aac"} {
		if _, err := exec.LookPath(x); err != nil {
			t.Skip("this test needs", x)
		}
	}
	h := NewHub()
	h.Sync(1, map[string]int{"s/.master": 1411})
	master := h.Mount("s/.master")
	x := &HLS{Lazy: &Lazy{Format: "aac", Encode: Encode, Master: func() *Mount { return master }}, Seconds: 4, List: 6, Low: true, Qualities: []Quality{{"high", 256}}}
	defer x.Stop()
	master.Keep(x.Reserve())
	on := func(long time.Duration) {
		pr, pw := io.Pipe()
		defer pw.Close()
		go func() { _ = h.Publish(master, Master, pr, func() {}) }()
		for began, n := time.Now(), 0; time.Since(began) < long; n++ {
			time.Sleep(time.Until(began.Add(time.Duration(n) * 1024 * time.Second / masterRate)))
			_, _ = pw.Write(make([]byte, 4096))
		}
	}
	go func() {
		on(20 * time.Second)
		time.Sleep(2500 * time.Millisecond)
		on(20 * time.Second)
	}()
	time.Sleep(18 * time.Second)
	x.File(t.Context(), "high.m3u8", nil)
	for began := time.Now(); time.Since(began) < 15*time.Second; time.Sleep(500 * time.Millisecond) {
		asked := time.Now()
		x.File(t.Context(), "high.m3u8", nil)
		if took := time.Since(asked); took > 4*time.Second { // the sound was off for two and a half
			t.Fatalf("%v after the start, the list took %v", time.Since(began).Round(time.Second), took.Round(time.Millisecond))
		}
	}
}
