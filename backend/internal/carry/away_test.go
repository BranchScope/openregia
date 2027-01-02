//go:build linux

package carry

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func (h *house) ask(t *testing.T, head string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", h.web.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprint(c, strings.ReplaceAll(head, "\n", "\r\n")+"\r\n")
	return c
}

func (h *house) shorter(wait, read time.Duration) {
	h.p.mu.Lock()
	defer h.p.mu.Unlock()
	h.p.waits, h.p.reads = wait, read
}

func notice() *Notice {
	return &Notice{Stamp: "n", Page: `<html lang="{{lang}}"><h1>{{name}}</h1><p>{{said}}</p><b>{{title}}</b><i>{{listen}}</i>`, Then: map[string]string{"nap": "it"},
		Faces: map[string]Face{"": {Name: "Home"}, "demo": {Name: "Demo <b>", Listen: "/listen/demo"}, "own": {Name: "Own", Said: "Back at noon", Lang: "it"}},
		Words: map[string]map[string]string{"en": {"said": "We are updating", "title": "Back soon", "panel_said": "A few seconds"}, "it": {"said": "Aggiorniamo", "title": "Torniamo subito"}, "nap": {"title": "Turnammo"}}}
}

// Who asks for something while OpenRegia is replaced gets it a moment later, with all that they were sending.
func TestWhoKnocksWhileItIsAwayWaits(t *testing.T) {
	h := build(t)
	d := h.app(t)
	d.Close()
	time.Sleep(50 * time.Millisecond)
	c := h.ask(t, "POST /api/x HTTP/1.1\nHost: x\nContent-Length: 5\n")
	fmt.Fprint(c, "hello")
	page := h.ask(t, "GET /demo HTTP/1.1\nHost: x\nAccept: text/html\n")
	time.Sleep(300 * time.Millisecond)
	h.app(t)
	for range 2 {
		select {
		case in := <-h.in:
			q, err := http.ReadRequest(bufio.NewReader(in))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(q.Body)
			fmt.Fprintf(in, "%s %s %s", q.Method, q.URL.Path, b)
			in.Close()
		case <-time.After(time.Second):
			t.Fatal("they are still at the door")
		}
	}
	if b, _ := io.ReadAll(c); string(b) != "POST /api/x hello" {
		t.Errorf("%q", b)
	}
	if b, _ := io.ReadAll(page); string(b) != "GET /demo " {
		t.Errorf("%q", b)
	}
}

func TestThePageThatSaysWhy(t *testing.T) {
	h := build(t)
	h.shorter(600*time.Millisecond, 200*time.Millisecond)
	if err := Tell(notice()); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ path, lang, want string }{
		{"/demo", "fr;q=0.9, it-IT;q=0.8", `<html lang="it"><h1>Demo &lt;b&gt;</h1><p>Aggiorniamo</p><b>Torniamo subito</b><i>/listen/demo</i>`},
		{"/own/podcasts", "xx", `<html lang="it"><h1>Own</h1><p>Back at noon</p>`},
		{"/station/3/queue", "en", `<html lang="en"><h1>Home</h1><p>A few seconds</p>`},
		{"/", "nap", `<html lang="nap"><h1>Home</h1><p>Aggiorniamo</p><b>Turnammo</b><i></i>`},
		{"/embed/demo", "", `<html lang="en"><h1>Demo`},
	} {
		began := time.Now()
		b, _ := io.ReadAll(h.ask(t, "GET "+x.path+" HTTP/1.1\nHost: x\nAccept: text/html,*/*\nAccept-Language: "+x.lang+"\n"))
		if s := string(b); !strings.HasPrefix(s, "HTTP/1.1 503") || !strings.Contains(s, x.want) || time.Since(began) < 200*time.Millisecond {
			t.Errorf("%s: %s", x.path, s)
		}
	}
	c := h.ask(t, "POST /api/x HTTP/1.1\nHost: x\nContent-Length: 200000\n")
	_, _ = c.Write(make([]byte, 200000))
	if b, _ := io.ReadAll(c); !bytes.Contains(b, []byte("Retry-After: 5")) || !bytes.Contains(b, []byte(`"code":"away"`)) {
		t.Errorf("%q", b)
	}
}

func TestTheLineAtTheDoorHasAnEnd(t *testing.T) {
	h := build(t)
	h.shorter(3*time.Second, 3*time.Second)
	if err := Tell(notice()); err != nil {
		t.Fatal(err)
	}
	const head = "GET /demo HTTP/1.1\nHost: x\nAccept: text/html\n"
	for range mostAlike {
		h.ask(t, head+"X-Real-IP: 9.9.9.9\n")
	}
	time.Sleep(300 * time.Millisecond)
	quick := func(who string) bool {
		began := time.Now()
		b, _ := io.ReadAll(h.ask(t, head+"X-Real-IP: "+who+"\n"))
		return bytes.Contains(b, []byte("We are updating")) && time.Since(began) < time.Second
	}
	if !quick("9.9.9.9") {
		t.Error("one address can fill the line")
	}
	if quick("9.9.9.8") {
		t.Error("somebody else does not find a place")
	}
	for i := range mostLine {
		h.ask(t, fmt.Sprintf("%sX-Real-IP: 9.9.%d.%d\n", head, i/50, i%50))
	}
	time.Sleep(300 * time.Millisecond)
	if !quick("8.8.8.8") {
		t.Error("the line has no end")
	}
	time.Sleep(3200 * time.Millisecond)
	h.p.mu.Lock()
	defer h.p.mu.Unlock()
	if len(h.p.line) != 1 || h.p.line[""] != 0 {
		t.Error("somebody is still counted", h.p.line)
	}
}

func spare(mark string) *Spare {
	s := &Spare{Station: "demo", Main: "demo/a", Stamp: mark, Long: 12 * time.Second}
	r := &Reel{Head: "HTTP/1.1 200 OK\r\n\r\n"}
	for i := range 120 {
		r.Pieces = append(r.Pieces, Piece{At: time.Duration(i) * 100 * time.Millisecond, Data: fmt.Appendf(nil, "[%s%03d]", mark, i)})
	}
	s.Reels = map[string]*Reel{"demo/a": r}
	return s
}

// After a crash who listens connects again: there is the spare music, until the station is on air.
func TestTheSpareMusic(t *testing.T) {
	h := build(t)
	if err := StoreSpare(spare("s")); err != nil {
		t.Fatal(err)
	}
	if s, err := Stamps(); err != nil || s["demo"] != "s" {
		t.Fatal(s, err)
	}
	d := h.app(t)
	_ = d.Sounds("demo", true)
	time.Sleep(50 * time.Millisecond)
	listen := "GET /listen/demo HTTP/1.1\nHost: x\n"
	h.ask(t, listen)
	(<-h.in).Close() // as always
	d.Close()
	time.Sleep(50 * time.Millisecond)
	c := h.ask(t, listen)
	time.Sleep(300 * time.Millisecond)
	if all, _ := Stored(); len(all) != 0 {
		t.Error("nobody prepared that")
	}
	d = h.app(t)
	late := h.ask(t, listen) // OpenRegia is here, and the station not yet
	time.Sleep(300 * time.Millisecond)
	h.ask(t, "GET /hls/demo/live.m3u8 HTTP/1.1\nHost: x\n")
	(<-h.in).Close()
	_ = d.Sounds("demo", true)
	for range 2 {
		x := <-h.back
		if !x.l.New || x.l.Mount != "demo/a" {
			t.Errorf("%+v", x.l)
		}
		io.WriteString(x.c, " live")
		x.c.Close()
	}
	<-h.all
	for _, c := range []net.Conn{c, late} {
		if b, _ := io.ReadAll(c); !strings.Contains(string(b), "\r\n\r\n[s00") || !strings.HasSuffix(string(b), "] live") {
			t.Errorf("%q", b)
		}
	}
	h.ask(t, listen)
	(<-h.in).Close()
}

// When the minutes that were prepared are over, it goes on with the spare music.
func TestTheSpareMusicAfterTheRest(t *testing.T) {
	h := build(t)
	if err := StoreSpare(spare("s")); err != nil {
		t.Fatal(err)
	}
	d := h.app(t)
	c, _ := net.Dial("tcp", h.web.Addr().String())
	in := <-h.in
	s := sound(130)
	s.Began = s.Began.Add(-12500 * time.Millisecond)
	if err := Store(s); err != nil {
		t.Fatal(err)
	}
	_ = d.Keep(Listener{Station: "demo", Mount: "demo/a"}, in.(*net.TCPConn))
	in.Close()
	d.Close()
	_ = c.SetReadDeadline(time.Now().Add(1200 * time.Millisecond))
	if b, _ := io.ReadAll(c); !strings.Contains(string(b), "[129][s000][s001]") {
		t.Errorf("%q", b)
	}
}

func TestTheSpareMusicHasALimit(t *testing.T) {
	p := &Porter{}
	big := func(name string, n int) *Spare {
		return &Spare{Station: name, Calls: [][]byte{make([]byte, n)}}
	}
	if !p.PutSpare(big("a", SpareRoom/2)) || p.PutSpare(big("b", SpareRoom/2)) || !p.PutSpare(big("b", SpareRoom/3)) || !p.PutSpare(big("a", SpareRoom/2)) {
		t.Error("the limit is not there")
	}
	if p.PutSpare(&Spare{Station: "a"}); len(p.spares) != 1 {
		t.Error("it is still there")
	}
}

// packets encodes a tone in Opus, a packet every 20 milliseconds.
func packets(t *testing.T, hz int, seconds float64) (out [][]byte) {
	t.Helper()
	b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=%d:r=48000:d=%f,aformat=channel_layouts=stereo", hz, seconds), "-c:a", "libopus", "-b:a", "128k", "-page_duration", "20000", "-f", "ogg", "-").Output()
	if err != nil {
		t.Skip("ffmpeg is missing")
	}
	for n := 0; len(b) > 27; n++ {
		size, k := 0, int(b[26])
		for _, x := range b[27 : 27+k] {
			size += int(x)
		}
		if n > 1 {
			out = append(out, b[27+k:27+k+size])
		}
		b = b[27+k+size:]
	}
	return
}

// A call hears one sound that never stops: OpenRegia, what it prepared, OpenRegia again, a crash, the spare music, and OpenRegia.
func TestTheSoundOfACall(t *testing.T) {
	h := build(t)
	tone, other := packets(t, 440, 20), packets(t, 660, 3)
	if err := StoreSpare(&Spare{Station: "demo", Calls: other}); err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(h.p.Voices())
	defer web.Close()
	zero := time.Now().Add(-time.Second)
	// OpenRegia says the tone from a moment to another.
	count := 7000 // it goes on after an update, and not after a crash
	talk := func(from, to time.Duration) {
		v, err := Speak("demo", "key/1")
		if err != nil {
			t.Error(err)
			return
		}
		defer v.Close()
		for i := int(from / opusStep); i < int(to/opusStep); i++ {
			at := zero.Add(time.Duration(i) * opusStep)
			time.Sleep(time.Until(at.Add(60 * time.Millisecond)))
			_ = v.Say(at, int64(count+i), tone[i])
			if i == 60 { // its encoder begins again
				for k := i - 50; k < i; k++ {
					_ = v.Say(zero.Add(time.Duration(k)*opusStep), int64(count+k), tone[k])
				}
			}
		}
	}
	d := h.app(t)
	_ = d.Sounds("demo", true)
	go func() {
		talk(0, 3*time.Second)
		_ = Store(&Stock{Station: "demo", Began: zero.Add(2500 * time.Millisecond), Calls: tone[100:], CallsAt: zero.Add(2*time.Second + 30*time.Millisecond), CallsN: 7100})
		d.Close()
		time.Sleep(2 * time.Second)
		d = h.app(t)
		_ = d.Sounds("demo", true)
		_ = d.GiveBack("demo", -1) // who listened elsewhere is back before the call has something to hear
		time.Sleep(700 * time.Millisecond)
		talk(5*time.Second, 8*time.Second)
		time.Sleep(100 * time.Millisecond)
		d.Close() // a crash
		time.Sleep(2 * time.Second)
		d = h.app(t)
		_ = d.Sounds("demo", true)
		count = 90000
		talk(11*time.Second, 14*time.Second)
	}()
	q, _ := http.NewRequest("GET", web.URL+"/voice/key/1", nil)
	r, err := http.DefaultClient.Do(q)
	if err != nil || r.StatusCode != 200 {
		t.Fatal(r, err)
	}
	var sound []byte
	first, last, granule, longest := time.Now(), time.Now(), int64(0), time.Duration(0)
	head := make([]byte, 27)
	in := bufio.NewReader(r.Body)
	for n := uint32(0); time.Since(first) < 12*time.Second; n++ {
		if _, err := io.ReadFull(in, head); err != nil {
			t.Fatal(err)
		}
		rest := make([]byte, head[26])
		_, _ = io.ReadFull(in, rest)
		size := 0
		for _, x := range rest {
			size += int(x)
		}
		body := make([]byte, size)
		_, _ = io.ReadFull(in, body)
		sound = append(append(append(sound, head...), rest...), body...)
		if now := time.Now(); n > 1 {
			longest, last = max(longest, now.Sub(last)), now
		}
		g := int64(binary.LittleEndian.Uint64(head[6:]))
		if binary.LittleEndian.Uint32(head[18:]) != n || n > 1 && g-granule != samples && g-granule != samples/2 {
			t.Fatalf("page %d: from %d to %d", binary.LittleEndian.Uint32(head[18:]), granule, g)
		}
		granule = g
	}
	r.Body.Close()
	if longest > 700*time.Millisecond { // who arrives has two seconds aside
		t.Error("nothing for", longest)
	}
	if late := time.Duration(granule)*time.Second/48000 - time.Since(first); late < 0 || late > 2100*time.Millisecond {
		t.Error("it does not keep the time:", late)
	}
	cmd := exec.Command("ffmpeg", "-v", "warning", "-i", "pipe:0", "-f", "s16le", "-ac", "1", "-ar", "8000", "pipe:1")
	cmd.Stdin = bytes.NewReader(sound)
	var said bytes.Buffer
	cmd.Stderr = &said
	pcm, _ := cmd.Output()
	if said.Len() > 0 {
		t.Error(said.String())
	}
	// What one hears, a fiftieth of a second at a time: which tone, and whether there is one.
	heard, quiet := "", 0
	const w = 160
	for i := 0; i+w*2 <= len(pcm); i += w * 2 {
		turns, top, was := 0, 0, 0
		for k := i; k < i+w*2; k += 2 {
			v := int(int16(binary.LittleEndian.Uint16(pcm[k:])))
			top = max(top, v, -v)
			if v*was < 0 {
				turns++
			}
			if v != 0 {
				was = v
			}
		}
		x := "a"
		if top > 9000 {
			t.Errorf("a click at %.2f s: %d", float64(i)/16000, top)
		}
		if top < 800 {
			quiet++
			continue
		} else if turns > 21 {
			x = "b"
		}
		if !strings.HasSuffix(heard, x) {
			heard += x
		}
	}
	if quiet > 5 || heard != "aba" {
		t.Errorf("%d moments of silence, and then %s", quiet, heard)
	}
	q.Header.Set("X-Real-IP", "1.2.3.4")
	if r, _ := http.DefaultClient.Do(q); r.StatusCode != 404 {
		t.Error("somebody from outside can listen")
	}
}
