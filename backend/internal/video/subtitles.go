package video

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"openregia/internal/audio"
)

// Short videos for social media: a piece of a show, with the words in large letters while they are said.

// Word is one word of what was said, with its times in seconds from the beginning of the video.
type Word struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	Text string  `json:"text"`
}

// Short is what a short video shows.
type Short struct {
	Look
	Show  string      // name of the show
	Cover image.Image // its picture, or nil
	Words []Word
	Size  Size
	Audio string  // the file of the recording
	From  float64 // seconds into it
	Long  float64
}

// screens divides the words into groups that are read at a glance: at most a few words, never across two sentences.
func screens(words []Word) [][]Word {
	var out [][]Word
	var now []Word
	letters := 0
	for i, w := range words {
		if len(now) > 0 && (letters+utf8.RuneCountInString(w.Text) > 26 || len(now) >= 6 || w.From-now[len(now)-1].To > 0.9) {
			out, now, letters = append(out, now), nil, 0
		}
		now, letters = append(now, w), letters+utf8.RuneCountInString(w.Text)+1
		end := strings.ContainsAny(w.Text[len(w.Text)-1:], ".?!") || strings.HasSuffix(w.Text, "。") || strings.HasSuffix(w.Text, "？")
		if end || i == len(words)-1 || len(now) > 2 && strings.HasSuffix(w.Text, ",") {
			out, now, letters = append(out, now), nil, 0
		}
	}
	return out
}

type shortScene struct {
	*scene
	groups [][]Word
	text   image.Rectangle
	ink    color.RGBA
	k      float64
	shown  [2]int
	behind *image.RGBA // the words
}

func newShort(s *Short) *shortScene {
	l := s.Look
	k := float64(min(s.Size.W, s.Size.H)) / 720
	px := func(v float64) int { return int(math.Round(v * k)) }
	full := image.Rect(0, 0, s.Size.W, s.Size.H)
	m := image.NewRGBA(full)
	x := &shortScene{groups: screens(s.Words), k: k, shown: [2]int{-1, -1}}
	x.scene = &scene{size: s.Size, base: newFrame(s.Size.W, s.Size.H), stage: newFrame(s.Size.W, s.Size.H), count: 36}
	if l.Photo != nil {
		cover(m, full, l.Photo)
		shade(m, full)
		x.ink = lightInk
	} else {
		fillRect(m, full, l.Accent)
		x.ink = inkOn(l.Accent)
	}
	name, station := newFace(bold, 34*k), newFace(medium, 24*k)
	var art image.Rectangle
	if s.Size.Vertical() { // the apps cover the top and the bottom with their own buttons
		art = image.Rect(px(64), px(150), px(64+150), px(150+150))
		x.text, x.bars = image.Rect(px(56), px(380), s.Size.W-px(56), px(900)), image.Rect(px(64), px(930), s.Size.W-px(64), px(1010))
	} else {
		art = image.Rect(px(64), px(48), px(64+110), px(48+110))
		x.text, x.bars, x.count = image.Rect(px(64), px(180), s.Size.W-px(64), px(590)), image.Rect(px(64), px(610), s.Size.W-px(64), px(690)), Bands
	}
	if s.Cover != nil {
		cover(m, art, s.Cover)
	} else {
		drawnCover(m, art, l.Station, l.Accent)
	}
	left, middle := art.Max.X+px(26), (art.Min.Y+art.Max.Y)/2
	name.draw(m, name.cut(first(s.Show, l.Station), s.Size.W-left-px(64)), left, middle-px(4), x.ink)
	if s.Show != "" {
		station.draw(m, station.cut(l.Station, s.Size.W-left-px(64)), left, middle+px(32), x.ink)
	}
	x.text, x.bars = x.stage.even(x.text), x.stage.even(x.bars)
	x.behind = piece(m, x.text)
	x.base.set(m, full)
	x.stage.copyFrom(x.base, full)
	x.scene.ink = x.ink
	return x
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// at draws the picture of a moment.
func (x *shortScene) at(t float64, levels *[Bands]float32) *frame {
	g, w := -1, -1
	for i, words := range x.groups {
		if t >= words[0].From-0.08 {
			g = i
		}
	}
	if g >= 0 {
		words := x.groups[g]
		if t > words[len(words)-1].To+1.2 {
			g = -1 // nobody is speaking
		} else {
			w = 0
			for i := range words {
				if t >= words[i].From-0.04 {
					w = i
				}
			}
		}
	}
	if now := [2]int{g, w}; now != x.shown {
		x.shown = now
		x.write(g, w)
	}
	return x.render(0, 0, levels, nil, nil)
}

// write puts a group of words in the middle, with the one being said brighter than the others.
func (x *shortScene) write(g, now int) {
	x.stage.copyFrom(x.base, x.text)
	if g < 0 {
		return
	}
	var all []string
	for _, w := range x.groups[g] {
		all = append(all, w.Text)
	}
	f, rows := fit(bold, strings.Join(all, " "), x.text.Dx(), 4, 84*x.k, 40*x.k)
	m := image.NewRGBA(x.text)
	copy(m.Pix, x.behind.Pix)
	step := int(f.size * 1.14)
	y := (x.text.Min.Y+x.text.Max.Y-step*len(rows))/2 - int(f.size*0.2)
	i := 0
	quiet := blend(x.behind.RGBAAt(x.text.Min.X, x.text.Min.Y), x.ink, 0.55)
	for _, r := range rows {
		y += step
		at := (x.text.Min.X + x.text.Max.X - f.width(r)) / 2
		for _, word := range strings.Fields(r) {
			c := quiet
			if i == now {
				c = x.ink
			}
			f.draw(m, word, at, y, c)
			at += f.width(word + " ")
			i++
		}
	}
	x.stage.set(m, x.text)
}

// piece copies a part of a picture: the rest of it can go.
func piece(src *image.RGBA, r image.Rectangle) *image.RGBA {
	dst := image.NewRGBA(r.Intersect(src.Rect))
	r = dst.Rect
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(dst.Pix[dst.PixOffset(r.Min.X, y):dst.PixOffset(r.Min.X, y)+4*r.Dx()], src.Pix[src.PixOffset(r.Min.X, y):src.PixOffset(r.Min.X, y)+4*r.Dx()])
	}
	return dst
}

// Render writes the video in an MP4 file that every app accepts.
func (s *Short) Render(ctx context.Context, out string, progress func(float64)) error {
	from, long := strconv.FormatFloat(s.From, 'f', 3, 64), strconv.FormatFloat(s.Long, 'f', 3, 64)
	raw, err := exec.CommandContext(ctx, "nice", slices.Concat([]string{"-n", "19", "ffmpeg", "-v", "error", "-ss", from, "-t", long}, audio.In(s.Audio), []string{"-vn", "-ac", "2", "-ar", strconv.Itoa(Rate), "-f", "s16le", "pipe:1"})...).Output()
	if err != nil {
		return err
	}
	pcm := make([]int16, len(raw)/2)
	for i := range pcm {
		pcm[i] = int16(uint16(raw[2*i]) | uint16(raw[2*i+1])<<8)
	}
	n := int(min(s.Long, float64(len(pcm)/2)/Rate) * FPS)
	if n < FPS {
		return errors.New("there is no sound there")
	}
	fade := strconv.FormatFloat(max(float64(n)/FPS-0.25, 0), 'f', 3, 64)
	args := append([]string{"-n", "19", "ffmpeg", "-y", "-v", "error",
		"-f", "rawvideo", "-pix_fmt", "yuv420p", "-video_size", strconv.Itoa(s.Size.W) + "x" + strconv.Itoa(s.Size.H), "-framerate", strconv.Itoa(FPS), "-i", "pipe:0",
		"-ss", from, "-t", long}, append(audio.In(s.Audio), "-map", "0:v", "-map", "1:a",
		"-vf", "setparams=range=tv:colorspace=bt709:color_primaries=bt709:color_trc=bt709",
		"-af", "loudnorm=I=-14:TP=-1:LRA=11,afade=t=in:d=0.12,afade=t=out:st="+fade+":d=0.25,aresample=48000", // as loud as the others there
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "20", "-profile:v", "high", "-pix_fmt", "yuv420p", "-color_range", "tv", "-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-threads", "4", "-c:a", "aac", "-b:a", "192k", "-t", strconv.FormatFloat(float64(n)/FPS, 'f', 3, 64), "-movflags", "+faststart", "-f", "mp4", out)...)
	cmd := exec.CommandContext(ctx, "nice", args...)
	var said tail
	cmd.Stderr = &said
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	x := newShort(s)
	var m meter
	step := Rate / FPS * 2
	for i := range n {
		if (i+1)*step <= len(pcm) {
			m.add(pcm[i*step : (i+1)*step])
		}
		levels := m.measure()
		if _, err := in.Write(x.at(float64(i)/FPS, &levels).pix); err != nil {
			break
		}
		if i%FPS == 0 && progress != nil {
			progress(float64(i) / float64(n))
		}
	}
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		_ = os.Remove(out)
		if msg := said.String(); msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}
