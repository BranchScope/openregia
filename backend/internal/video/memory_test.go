package video

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// photo is a picture with something in every point, as they come: in JPEG.
func photo(w, h, seed int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := 90 + 60*math.Sin(float64(x+40*seed)/90)*math.Cos(float64(y)/70) + float64((x*7919+y*104729+seed)%23)
			m.SetRGBA(x, y, color.RGBA{uint8(v), uint8(v * 0.8), uint8(200 - v/2), 255})
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, &jpeg.Options{Quality: 90})
	return b.Bytes()
}

// evening is what a computer shows while it makes a video: a track after the other, each with its cover, over the photo of the station.
func evening(tracks int) (out []*shown) {
	behind := came(photo(4000, 2250, 0))
	for i := range tracks {
		look := Look{Station: "Radio Milky Way", Tagline: "Testing, one, two", Address: "radio.example.com", Accent: color.RGBA{0xe4, 0x57, 0x2e, 255}, Bars: true, Photo: behind}
		out = append(out, &shown{version: i + 1, look: look, card: Card{Label: "On air now", Title: "Rain in the Tunnel, part " + strconv.Itoa(i+1), Artist: "Binary Quartet", Next: "Next: The Generators, Coffee at Seven", Length: 214, Started: time.Now(), Cover: came(photo(1500, 1500, i+1))}})
	}
	return out
}

func came(file []byte) image.Image { p, _ := pack(file); return p }

// stageMoment is a tick with the bars that move.
func stageMoment(n int64, at time.Time, s *shown) tick {
	var v [3][Bands]float32
	for k := range v {
		for i := range v[k] {
			v[k][i] = float32(0.5 + 0.4*math.Sin(float64(i)/5+float64(n+int64(k))/6))
		}
	}
	return tick{n: n, at: at, show: s, levels: &v[0], smooth: [2]*[Bands]float32{&v[1], &v[2]}}
}

// MEMORY=encoder measures the program and ffmpeg while they make a video, for some time each: SIZES=3840x2160x60x1,1920x1080x30x3 (the last
// number is how many at the same time), SECONDS=25, PACE=0.5 for half the speed. KEEP=folder writes the videos, MAPS=1 tells
// what the memory of ffmpeg is made of, FFMPEG=program takes its place.
func TestMemory(t *testing.T) {
	codec := os.Getenv("MEMORY")
	if codec == "" {
		t.Skip("only when it is asked for")
	}
	seconds, pace := 25.0, 1.0
	if v, err := strconv.ParseFloat(os.Getenv("SECONDS"), 64); err == nil {
		seconds = v
	}
	if v, err := strconv.ParseFloat(os.Getenv("PACE"), 64); err == nil {
		pace = v
	}
	if p := os.Getenv("FFMPEG"); p != "" {
		FFmpeg = p
	}
	defer debug.SetGCPercent(debug.SetGCPercent(Cleaning)) // as the program does
	defer func(f func()) { Spare = f }(Spare)
	Spare = func() { time.AfterFunc(time.Second, debug.FreeOSMemory) }
	shows := evening(3)
	t.Logf("%-16s %27s   %35s   %s", "", "this program: now  most", "ffmpeg: now  most  of it its own", "pictures, late by (ms): in the second half the middle and 99 of 100, and the most of all")
	for _, what := range strings.Split(os.Getenv("SIZES"), ",") {
		var w, h, fps, many int
		if _, err := fmt.Sscanf(what, "%dx%dx%dx%d", &w, &h, &fps, &many); err != nil {
			t.Fatal(what, err)
		}
		q := Quality{Size: Size{w, h}, Video: 11250 * w * h / (3840 * 2160) * fps / 60, Audio: 128, Seconds: true, Even: true, Frames: fps, Steady: true}
		if q.Video < 1500 {
			q.Video = 1500
		}
		ctx, stop := context.WithCancel(t.Context())
		var all sync.WaitGroup
		var mu sync.Mutex
		var late []float64
		made := 0
		card := [2]int{onCard(), 0}
		queues := make([]chan tick, many)
		began := time.Now()
		for i := range queues {
			queues[i] = make(chan tick, 5*FPS)
			var file *os.File
			if d := os.Getenv("KEEP"); d != "" {
				file, _ = os.Create(filepath.Join(d, strings.ReplaceAll(what, "x", "-")+"-"+strconv.Itoa(i)+".flv"))
				_, _ = file.WriteString("FLV\x01\x01\x00\x00\x00\x09\x00\x00\x00\x00")
			}
			all.Go(func() {
				var said tail
				q := q
				q.Video += i // three outputs that are not the same one
				if err := q.make(ctx, codec, false, 0, queues[i], &said, func(p pic) bool {
					if file != nil {
						_, _ = file.Write(p.tag)
					}
					if p.number >= 0 {
						mu.Lock()
						made++
						late = append(late, 1000*(time.Since(began).Seconds()-float64(p.number)/float64(fps)/pace))
						mu.Unlock()
					}
					return true
				}); said.String() != "" {
					t.Error(what, err, said.String())
				}
			})
		}
		var mine, theirs, own [2]int
		var cpu [2]float64
		for n := int64(0); float64(n)/FPS < seconds; n++ {
			time.Sleep(time.Until(began.Add(time.Duration(float64(n) / FPS / pace * float64(time.Second)))))
			for _, c := range queues {
				select {
				case c <- stageMoment(n, began.Add(time.Duration(n)*time.Second/FPS), shows[int(float64(n)/FPS/seconds*float64(len(shows)))]):
				default:
					t.Fatal(what, "too slow")
				}
			}
			if n%(FPS*2) == 0 {
				card[1] = max(card[1], onCard()-card[0])
			}
			if n%10 == 0 {
				mine[0], theirs[0], own[0] = resident(os.Getpid(), "Rss"), 0, 0
				cpu = [2]float64{spent(os.Getpid()), 0}
				for _, p := range children() {
					theirs[0] += resident(p, "Rss")
					own[0] += resident(p, "Anonymous")
					cpu[1] += spent(p)
				}
				mine[1], theirs[1], own[1] = max(mine[1], mine[0]), max(theirs[1], theirs[0]), max(own[1], own[0])
			}
		}
		if os.Getenv("MAPS") != "" {
			for _, p := range children() {
				t.Log(largest(p))
			}
		}
		for _, c := range queues {
			close(c)
		}
		all.Wait()
		stop()
		last := slices.Clone(late[len(late)/2:])
		sort.Float64s(last)
		sort.Float64s(late)
		t.Logf("%-16s %18d %5d   %12d %5d %8d %5d   %d of %d, %.0f %.0f %.0f; processor %.1f and %.1f s; %d MB of the card", what, mine[0], mine[1], theirs[0], theirs[1], own[0], own[1], made, many*int(math.Round(seconds*float64(fps))), last[len(last)/2], last[len(last)*99/100], late[len(late)-1], cpu[0], cpu[1], card[1])
	}
}

// onCard is how much memory of the card is taken, by everybody.
func onCard() int {
	b, _ := exec.Command("nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits").Output()
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

var sized = map[string]*regexp.Regexp{"Rss": regexp.MustCompile(`(?m)^Rss:\s+(\d+)`), "Anonymous": regexp.MustCompile(`(?m)^Anonymous:\s+(\d+)`)}

// resident is how much of a program is in memory, in MB. Only on Linux.
func resident(pid int, what string) int {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/smaps_rollup", pid))
	if m := sized[what].FindSubmatch(b); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		return n / 1024
	}
	return 0
}

// spent is the time of the processor that a program used, in seconds.
func spent(pid int) float64 {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	if len(f) < 13 {
		return 0
	}
	u, _ := strconv.Atoi(f[11])
	s, _ := strconv.Atoi(f[12])
	return float64(u+s) / 100
}

func children() (out []int) {
	list, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, p := range list {
		b, _ := os.ReadFile(p)
		if f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:])); len(f) > 1 && f[1] == strconv.Itoa(os.Getpid()) {
			n, _ := strconv.Atoi(filepath.Base(filepath.Dir(p)))
			out = append(out, n)
		}
	}
	return out
}

// largest are the largest parts of the memory of a program.
func largest(pid int) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/smaps", pid))
	type part struct {
		name string
		size int
		n    int
	}
	all := map[string]*part{}
	name := ""
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) > 4 && strings.Contains(f[0], "-") {
			name = "anonymous"
			if len(f) > 5 {
				name = f[5]
			}
			if name == "anonymous" {
				var from, to uint64
				_, _ = fmt.Sscanf(f[0], "%x-%x", &from, &to)
				name = fmt.Sprintf("anonymous, %.1f MB each", float64(to-from)/(1<<20))
			}
		} else if len(f) > 1 && f[0] == "Rss:" {
			n, _ := strconv.Atoi(f[1])
			p := all[name]
			if p == nil {
				p = &part{name: name}
				all[name] = p
			}
			p.size, p.n = p.size+n, p.n+1
		}
	}
	var list []*part
	for _, p := range all {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].size > list[j].size })
	out := "\n"
	for _, p := range list[:min(len(list), 25)] {
		out += fmt.Sprintf("%7.1f MB in %3d: %s\n", float64(p.size)/1024, p.n, p.name)
	}
	return out
}

// A video in 4K at 60 goes through three tracks, each with its cover over a photo, and the program must not take more memory than it needs
// for that: a few pictures. It was 850 MB before version 1.17.0. In 4K a picture is 12 MB, and one more for each frame is soon a lot.
func TestMemoryOfThePictures(t *testing.T) {
	shows := evening(3)
	defer debug.SetGCPercent(debug.SetGCPercent(Cleaning))
	debug.FreeOSMemory()
	ctx, stop := context.WithCancel(t.Context())
	most := make(chan uint64)
	go func() {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/unused:bytes"}, {Name: "/memory/classes/heap/free:bytes"}}
		top := uint64(0)
		for ctx.Err() == nil {
			metrics.Read(s)
			top = max(top, s[0].Value.Uint64()+s[1].Value.Uint64()+s[2].Value.Uint64())
			time.Sleep(time.Millisecond)
		}
		most <- top
	}()
	q := Quality{Size: Size{3840, 2160}, Frames: 60, Steady: true}
	frames := make(chan tick)
	go func() {
		defer close(frames)
		n := int64(0)
		for _, s := range shows {
			for i := range 40 {
				frames <- stageMoment(n, time.Now(), s)
				if n++; i == 1 {
					time.Sleep(time.Second) // the next scene is laid out
				}
			}
		}
	}()
	var out written4K
	q.draw(ctx, frames, 0, &repeats{fps: 60}, &out)
	stop()
	top := <-most >> 20
	t.Logf("%d MB at most, %d pictures", top, out/(3840*2160*3/2))
	if out != 240*3840*2160*3/2 {
		t.Errorf("%d bytes of pictures", out)
	}
	if top > 250 {
		t.Errorf("%d MB for the pictures of a video in 4K", top)
	}
}

type written4K int64

func (w *written4K) Write(b []byte) (int, error) { *w += written4K(len(b)); return len(b), nil }
