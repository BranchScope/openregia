package video

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openregia/internal/flv"
)

// Hardware is what makes the videos on a computer: its graphics card or, where there is none, its processor.
type Hardware struct {
	Codec string            // the encoder of H.264
	Card  string            // the graphics card, as it calls itself. CPU: there is none
	Newer map[string]string // the newer codecs, each with its encoder
}

// Real tells whether it is a graphics card.
func (h Hardware) Real() bool { return h.Codec != "" && h.Codec != software }

var cards = map[string]string{"h264_nvenc": "NVIDIA", "h264_qsv": "Intel Quick Sync", "h264_amf": "AMD", "h264_videotoolbox": "Apple", "h264_vaapi": "VA-API"}

// vaapi is the door of the card on Linux. A computer with two cards has two doors, and maybe only one of them makes videos.
var vaapi = "/dev/dri/renderD128"

func doors() []string { l, _ := filepath.Glob("/dev/dri/renderD*"); return l }

// CardInside tells whether there seems to be a graphics card, without trying it.
func CardInside() bool {
	for _, p := range append(doors(), "/dev/nvidiactl", "/dev/dxg") {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// Find tries the encoders, from the best one, until one works, each with a second of video. wanted are those that somebody chose, by
// codec: then nothing else is tried, and failed hears why they do not work. Without any encoder that works, Codec is empty.
func Find(ctx context.Context, wanted map[string]string, failed func(error)) (h Hardware) {
	first := func(codec string, list []string) string {
		one := wanted[codec]
		if one != "" {
			list = []string{one}
		}
		for _, c := range list {
			err := Try(ctx, c)
			if c == "h264_vaapi" {
				for _, p := range doors() {
					if err != nil && p != vaapi {
						vaapi = p
						err = Try(ctx, c)
					}
				}
			}
			if err == nil {
				return c
			}
			if one != "" {
				failed(err)
			}
		}
		return ""
	}
	if h.Codec = first(flv.H264, Codecs); h.Codec == "" {
		return h
	}
	h.Card, h.Newer = cards[h.Codec], map[string]string{}
	if h.Codec == "h264_nvenc" {
		short, done := context.WithTimeout(ctx, 5*time.Second)
		if b, err := exec.CommandContext(short, "nvidia-smi", "--query-gpu=name", "--format=csv,noheader").Output(); err == nil {
			if name, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n"); name != "" {
				h.Card = strings.TrimSpace(name)
			}
		}
		done()
	}
	if h.Card == "" {
		h.Card = "CPU"
	}
	var mu sync.Mutex
	var all sync.WaitGroup
	for codec, list := range Newer {
		all.Go(func() {
			if c := first(codec, list); c != "" {
				mu.Lock()
				h.Newer[codec] = c
				mu.Unlock()
			}
		})
	}
	all.Wait()
	return h
}

// memory is a Pipe between two parts of the same program.
type memory struct {
	in  <-chan []byte
	out chan<- []byte
}

func (m memory) Send(ctx context.Context, b []byte) error {
	select {
	case m.out <- b:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m memory) Receive(ctx context.Context) ([]byte, error) {
	select {
	case b := <-m.in:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (memory) Alive(context.Context) bool { return true }

// UseCard gives the videos of the station to the graphics card of this very server, until ctx ends or a computer takes its place. For
// who makes them it is a computer like those far away: if the card fails, the processor goes on from the very next picture.
func (e *Engine) UseCard(ctx context.Context, h Hardware, failed func(why string)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	there, here := make(chan []byte, 256), make(chan []byte, 256)
	t := &There{Pipe: memory{there, here}, Codec: h.Codec, Newer: h.Newer, Clip: func(name string) string {
		if f := e.Helper(); f != nil {
			p, _ := f.Clip(name)
			return p
		}
		return ""
	}, Say: func(what string, args ...any) {
		if s, ok := args[len(args)-1].(string); ok && what == "failed" {
			failed(s)
		}
	}}
	go func() {
		defer caught()
		defer stop()
		_ = t.Run(ctx)
	}()
	return e.Serve(ctx, memory{here, there}, FarHello{Name: h.Card, Codec: h.Codec, Card: h.Card, Newer: h.Newer, Here: true})
}
