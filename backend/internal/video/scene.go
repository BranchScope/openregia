// Package video turns a station into a live video: it draws a picture with the track on air, moves it with the
// music, and hands it to one encoder per quality. Nearly everything stays still from one frame to the next, which
// is what keeps it light: 1080p takes about a seventh of one processor core.
package video

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/image/draw"

	"openregia/internal/model"
)

// Size is the resolution of a video.
type Size struct{ W, H int }

func (s Size) Vertical() bool { return s.H > s.W }

// Look is what stays the same from one track to the next.
type Look struct {
	Station, Tagline, Address string
	Accent                    color.RGBA
	Photo                     image.Image // background picture, optional
	Bars                      bool        // bars that move with the music
	Logo                      image.Image
	Layouts                   map[string][]model.Piece // where the pieces go, when the station does not want the usual places
}

// Card is what changes with every track.
type Card struct {
	Label, Title, Artist, Next string
	Cover                      image.Image // nil draws one with the initials of the station
	Started                    time.Time
	Length                     float64 // seconds, 0 when nobody knows
	Lyrics                     []Line  // empty without
	Comment                    *Comment
	Poll                       *Poll // under the comment
}

// Poll is a vote among a few tracks.
type Poll struct {
	Label  string    `json:"label"`
	Rows   []PollRow `json:"rows"`
	Winner int       `json:"winner"` // -1 without
}

type PollRow struct {
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Share  float64 `json:"share"`
	Votes  int     `json:"votes"`
}

// newPoll draws the vote where a comment would go: side by side in a horizontal video, one under the other in a vertical one.
func newPoll(size Size, k float64, p *Poll, back color.RGBA, sing, clip bool) (*frame, image.Rectangle) {
	px := func(v float64) int { return int(math.Round(v * k)) }
	n := max(len(p.Rows), 1)
	w, cols, bottom := size.W-2*px(64), n, size.H-px(26)
	if size.Vertical() {
		w, cols, bottom = size.W-2*px(40), 1, px(790)
		if sing {
			bottom = px(1080)
		} else if clip {
			bottom = px(650)
		}
	}
	ink := lightInk
	if back == lightInk {
		ink = darkInk
	}
	row, gap, side := px(84), px(14), px(24)
	h := px(56) + (row+gap)*((n+cols-1)/cols) + px(8)
	w, h = w&^1, h&^1
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	fillRect(m, m.Rect, back)
	head, title, artist := newFace(bold, 24*k), newFace(bold, 26*k), newFace(medium, 22*k)
	head.draw(m, head.cut(p.Label, w-2*side), side, px(37), blend(back, ink, 0.8))
	cell := (w - 2*side - gap*(cols-1)) / cols
	for i, r := range p.Rows {
		x, y := side+(i%cols)*(cell+gap), px(56)+(i/cols)*(row+gap)
		box := image.Rect(x, y, x+cell, y+row)
		fillRect(m, box, blend(back, ink, 0.12))
		part := 0.3
		if p.Winner == i {
			part = 0.45
		} else if p.Winner >= 0 {
			part = 0.16
		}
		fillRect(m, image.Rect(x, y, x+int(float64(cell)*min(max(r.Share, 0), 1)), y+row), blend(back, ink, part))
		num, votes := fmt.Sprint(i+1), fmt.Sprint(r.Votes)
		head.draw(m, num, x+px(16), y+px(51), ink)
		in, out := x+px(48), box.Max.X-px(16)-head.width(votes)
		head.draw(m, votes, out, y+px(51), ink)
		title.draw(m, title.cut(r.Title, out-in-px(12)), in, y+px(37), ink)
		artist.draw(m, artist.cut(r.Artist, out-in-px(12)), in, y+px(66), blend(back, ink, 0.75))
	}
	f := newFrame(w, h)
	f.set(m, m.Rect)
	x, top := (size.W-w)/2&^1, (bottom-h)&^1
	return f, image.Rect(x, top, x+w, top+h)
}

// Comment is what somebody wrote, chosen to be shown to everybody.
type Comment struct {
	Author string `json:"author"`
	Text   string `json:"text"`
}

// newComment is the comment over the picture, where it covers the least and large enough for a phone.
func newComment(size Size, k float64, c *Comment, back color.RGBA, sing, clip bool) (*frame, image.Rectangle) {
	px := func(v float64) int { return int(math.Round(v * k)) }
	w, lines, bottom := size.W-2*px(64), 2, size.H-px(26) // in place of the bars
	if size.Vertical() {
		w, lines, bottom = size.W-2*px(40), 4, px(790) // over the cover
		if sing {
			bottom = px(1080)
		} else if clip {
			bottom = px(650)
		}
	}
	ink := lightInk
	if back == lightInk {
		ink = darkInk
	}
	f, rows := fit(bold, c.Text, w-px(56), lines, 36*k, 24*k)
	h := px(42) + int(float64(len(rows))*f.size*1.16) + px(24)
	w, h = w&^1, h&^1
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	fillRect(m, m.Rect, back)
	name := newFace(medium, 24*k)
	name.draw(m, name.cut(c.Author, w-px(56)), px(28), px(36), blend(back, ink, 0.75))
	y := px(40)
	for _, r := range rows {
		y += int(f.size * 1.16)
		f.draw(m, r, px(28), y, ink)
	}
	out := newFrame(w, h)
	out.set(m, m.Rect)
	x, top := (size.W-w)/2&^1, (bottom-h)&^1
	return out, image.Rect(x, top, x+w, top+h)
}

const Bands = 64 // bars measured in the sound

var (
	darkInk  = color.RGBA{0x12, 0x18, 0x1b, 255}
	lightInk = color.RGBA{255, 255, 255, 255}
)

// scene is a card laid out for one size: the parts that stay still are already drawn.
type scene struct {
	comment *frame // over everything else
	where   image.Rectangle
	size    Size
	still   *image.RGBA // what is behind the moving parts
	base    *frame
	ink     color.RGBA
	card    Card
	bars    image.Rectangle // empty without bars
	count   int
	track   image.Rectangle // progress line
	times   [2]image.Point  // where the elapsed time ends and the length starts
	small   *face
	clip    image.Rectangle // where the video of the track goes
	art     image.Rectangle // where the cover is
	strip   *frame          // title shown for a while over a full screen video
	stamp   string          // elapsed time already drawn
	stage   *frame
	patch   image.Rectangle
	sheet   *sheet // the lyrics
	words   image.Rectangle
	letters float64
	line    color.RGBA // of the progress, when it is not the one of the bars
	light   []*frame   // the words that say who is on air, with their dot: from bright to dim
	lightAt image.Rectangle
}

// reds for the light: the first one that can be told from what is behind it. The devices that draw the video by
// themselves use the same: frontend/src/public/color.ts.
var reds = []color.RGBA{{0xe3, 0x17, 0x0a, 255}, {0xff, 0x3b, 0x2f, 255}, {0xc0, 0x10, 0x06, 255}, {0xff, 0x6a, 0x5e, 255}, {0x9c, 0x0a, 0x03, 255}, {0xff, 0x8f, 0x86, 255}, {0x7d, 0x08, 0x03, 255}}

func redOn(back color.RGBA) color.RGBA {
	best, most := reds[0], 0.0
	for _, c := range reds {
		a, b := luminance(c), luminance(back)
		k := (max(a, b) + 0.05) / (min(a, b) + 0.05)
		if k >= 2.3 {
			return c
		}
		if k > most {
			best, most = c, k
		}
	}
	return best
}

const blink = 1.6 // seconds from bright to bright

// sign writes who is on air on the line y, in red, and gets ready to make it blink. The dot grows with the light.
func (s *scene) sign(m *image.RGBA, f *face, text string, x, y int) {
	r, gap := f.size*0.3125, signGap(f)
	s.lightAt, s.light = s.stage.even(image.Rect(x-int(f.size*0.2), y-int(f.size*1.05), x+gap+f.width(text)+2, y+int(f.size*0.4))), nil
	if s.lightAt.Empty() {
		return
	}
	at := s.lightAt.Min
	back := image.NewRGBA(image.Rect(0, 0, s.lightAt.Dx(), s.lightAt.Dy()))
	draw.Draw(back, back.Rect, m, at, draw.Src)
	red := redOn(back.RGBAAt(back.Rect.Dx()/2, 0))
	const steps = 12
	for i := range steps {
		k := float64(i) / (steps - 1)
		p := image.NewRGBA(back.Rect)
		copy(p.Pix, back.Pix)
		dot(p, x-at.X+int(r), y-at.Y-int(f.size*0.33), r*(1.35-0.6*k), red)
		f.draw(p, text, x-at.X+gap, y-at.Y, red)
		for j := range p.Pix {
			p.Pix[j] = uint8(float64(p.Pix[j])*(1-0.7*k) + float64(back.Pix[j])*0.7*k)
		}
		o := newFrame(p.Rect.Dx(), p.Rect.Dy())
		o.set(p, p.Rect)
		s.light = append(s.light, o)
	}
}

// signGap is the room of the dot before the words.
func signGap(f *face) int { return int(f.size * 1.08) }

func luminance(c color.RGBA) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

func inkOn(c color.RGBA) color.RGBA {
	l := luminance(c)
	if (l+0.05)/(luminance(darkInk)+0.05) >= 1.05/(l+0.05) {
		return darkInk
	}
	return lightInk
}

func blend(a, b color.RGBA, k float64) color.RGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x)*(1-k) + float64(y)*k) }
	return color.RGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 255}
}

func fillRect(m *image.RGBA, r image.Rectangle, c color.Color) {
	draw.Draw(m, r, image.NewUniform(c), image.Point{}, draw.Src)
}

// cover scales a picture until it fills the area, and trims what is left over.
func cover(dst *image.RGBA, r image.Rectangle, src image.Image) {
	b := src.Bounds()
	if b.Empty() || r.Empty() {
		return
	}
	k := min(float64(b.Dx())/float64(r.Dx()), float64(b.Dy())/float64(r.Dy()))
	w, h := int(float64(r.Dx())*k), int(float64(r.Dy())*k)
	x, y := b.Min.X+(b.Dx()-w)/2, b.Min.Y+(b.Dy()-h)/2
	draw.CatmullRom.Scale(dst, r, src, image.Rect(x, y, x+w, y+h), draw.Over, nil)
}

// initials are the letters on the cover of the tracks that do not have one.
func initials(name string) string {
	out := ""
	for _, w := range strings.Fields(name) {
		r, _ := utf8.DecodeRuneInString(w)
		out += strings.ToUpper(string(r))
		if utf8.RuneCountInString(out) == 2 {
			break
		}
	}
	return out
}

func drawnCover(dst *image.RGBA, r image.Rectangle, name string, accent color.RGBA) {
	back := blend(accent, darkInk, 0.82)
	n := float64(r.Dx())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			d := math.Hypot(float64(x-r.Min.X), float64(r.Max.Y-y)) / n // waves from the bottom left corner
			c := back
			for _, ring := range [...]float64{0.25, 0.45, 0.65, 0.85} {
				if e := math.Abs(d-ring) * n; e < 0.028*n {
					c = blend(back, accent, min(1, 0.028*n-e))
				}
			}
			dst.SetRGBA(x, y, c)
		}
	}
	f := newFace(bold, n*0.3)
	s := initials(name)
	f.draw(dst, s, r.Max.X-int(n*0.07)-f.width(s), r.Min.Y+int(n*0.32), lightInk)
}

func newScene(size Size, l *Look, c Card, clip bool) *scene {
	s := &scene{size: size, card: c, base: newFrame(size.W, size.H), stage: newFrame(size.W, size.H)}
	k := float64(min(size.W, size.H)) / 720
	px := func(v float64) int { return int(math.Round(v * k)) }
	rect := func(x, y, w, h float64) image.Rectangle { return image.Rect(px(x), px(y), px(x+w), px(y+h)) }
	full := image.Rect(0, 0, size.W, size.H)
	m := image.NewRGBA(full)
	bars := l.Accent
	if l.Photo != nil {
		cover(m, full, l.Photo)
		for i := 0; i < len(m.Pix); i += 4 { // the text must stay readable on any photo
			m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = m.Pix[i]/3, m.Pix[i+1]/3, m.Pix[i+2]/3, 255
		}
		s.ink = lightInk
		if luminance(bars) < 0.12 {
			bars = lightInk
		}
	} else {
		fillRect(m, full, l.Accent)
		s.ink = inkOn(l.Accent)
		bars = s.ink
	}
	back := l.Accent
	if l.Photo != nil {
		back = color.RGBA{40, 40, 40, 255}
	}
	soft := blend(back, s.ink, 0.78)
	if list := l.Layouts[arrangement(size, len(c.Lyrics) > 0 && !clip)]; len(list) > 0 {
		s.arrange(m, l, c, k, list, soft, back, clip)
		return s.finish(m, l, c, k, bars, clip, false)
	}

	var art, text image.Rectangle
	var top, large, artist float64
	sing := len(c.Lyrics) > 0 && !clip
	lines := 3
	if size.Vertical() { // the apps cover the top and the bottom with their own buttons
		art, text, top, large, artist, lines = rect(64, 184, 592, 592), rect(64, 802, 592, 260), 128, 54, 30, 2
		if clip {
			s.clip = size.clip(px(230))
			art, text = image.Rectangle{}, rect(64, 690, 592, 372)
			lines = 3
		}
		if sing {
			art, text, large, artist = rect(64, 184, 236, 236), rect(324, 184, 332, 236), 36, 24
			s.words, s.letters = rect(64, 460, 592, 612), 48*k
		}
		s.bars, s.count = rect(0, 1116, 720, 164), 36
	} else {
		art, text, top, large, artist = rect(64, 128, 392, 392), rect(504, 128, 712, 392), 70, 72, 32
		s.bars, s.count = rect(0, 590, float64(size.W)/k, 130), 64
		if sing {
			art, text, large, artist = rect(64, 112, 200, 200), rect(64, 336, 380, 236), 36, 24
			s.words, s.letters = rect(500, 112, 716, 452), 44*k
		}
	}
	if !l.Bars {
		s.bars = image.Rectangle{}
	}

	x := px(64)
	name := newFace(bold, 32*k)
	left := x + name.draw(m, name.cut(l.Station, size.W*3/5), x, px(top), s.ink)
	small := newFace(medium, 22*k)
	s.small = small
	if l.Address != "" && !size.Vertical() {
		w := small.width(l.Address)
		if at := size.W - x - w; at > left+px(30) {
			small.draw(m, l.Address, at, px(top), soft)
		}
	} else if l.Tagline != "" && size.Vertical() {
		small.draw(m, small.cut(l.Tagline, size.W-2*x), x, px(top)+px(32), soft)
	}

	if s.art = art; !art.Empty() {
		if c.Cover != nil {
			cover(m, art, c.Cover)
		} else {
			drawnCover(m, art, l.Station, l.Accent)
		}
	}

	// Text: label, title, artist, then the progress line at the bottom of the column.
	labels := newFace(medium, 24*k)
	y := text.Min.Y + px(24)
	if c.Label != "" {
		s.sign(m, labels, labels.cut(c.Label, text.Dx()-px(26)), text.Min.X, y)
		y += px(16)
	}
	f, rows := fit(bold, c.Title, text.Dx(), lines, large*k, 30*k)
	for _, r := range rows {
		y += int(f.size * 1.08)
		f.draw(m, r, text.Min.X, y, s.ink)
	}
	if c.Artist != "" {
		af := newFace(medium, artist*k)
		y += px(artist * 1.45)
		af.draw(m, af.cut(c.Artist, text.Dx()), text.Min.X, y, s.ink)
	}
	line := text.Max.Y - px(44)
	if size.Vertical() && !sing {
		line = max(y+px(46), text.Max.Y-px(44))
	}
	if c.Length > 0 {
		w := max(small.width("00:00"), small.width(clock(c.Length)))
		s.track = image.Rect(text.Min.X+w+px(14), line-px(3), text.Max.X-w-px(14), line+px(3))
		s.times = [2]image.Point{{text.Min.X, line + px(8)}, {text.Max.X - small.width(clock(c.Length)), line + px(8)}}
		fillRect(m, s.track, blend(back, s.ink, 0.28))
		small.draw(m, clock(c.Length), s.times[1].X, s.times[1].Y, soft)
		s.patch = s.stage.even(image.Rect(text.Min.X-2, line-px(18), s.track.Min.X-px(4), line+px(18)))
	}
	if c.Next != "" {
		small.draw(m, small.cut(c.Next, text.Dx()), text.Min.X, line+px(44), soft)
	}
	return s.finish(m, l, c, k, bars, clip, true)
}

// finish prepares the parts that move, on top of what has been drawn.
func (s *scene) finish(m *image.RGBA, l *Look, c Card, k float64, bars color.RGBA, clip, usual bool) *scene {
	size, full := s.size, image.Rect(0, 0, s.size.W, s.size.H)
	if clip && !size.Vertical() {
		s.clip = size.clip(0)
	} else if clip && s.clip.Empty() { // the cover, which it takes the place of, is not there
		s.clip = size.clip((size.H - size.W*9/16) / 2)
	}
	if c.Comment != nil || c.Poll != nil {
		if c.Comment != nil {
			s.comment, s.where = newComment(size, k, c.Comment, s.ink, !s.words.Empty(), clip)
		} else {
			s.comment, s.where = newPoll(size, k, c.Poll, s.ink, !s.words.Empty(), clip)
		}
		if usual && !size.Vertical() {
			s.bars = image.Rectangle{}
		}
	}
	if clip && !size.Vertical() {
		s.strip = newStrip(size, k, l, c)
	}
	if !s.words.Empty() {
		s.sheet = newSheet(c.Lyrics, s.stage.even(s.words), s.letters)
	}
	s.still = m
	s.base.set(m, full)
	if !s.clip.Empty() && s.strip == nil {
		s.base.fill(s.clip, color.RGBA{0, 0, 0, 255})
	}
	s.stage.copyFrom(s.base, full)
	s.ink = bars
	return s
}

// newStrip is the title that shows up over a full screen video.
func newStrip(size Size, k float64, l *Look, c Card) *frame {
	f, a := newFace(bold, 30*k), newFace(medium, 24*k)
	w := min(max(f.width(c.Title), a.width(c.Artist))+int(48*k), size.W*3/4) &^ 1
	h := int(104*k) &^ 1
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	ink := inkOn(l.Accent)
	fillRect(m, m.Rect, l.Accent)
	f.draw(m, f.cut(c.Title, w-int(44*k)), int(24*k), int(46*k), ink)
	a.draw(m, a.cut(c.Artist, w-int(44*k)), int(24*k), int(80*k), ink)
	s := newFrame(w, h)
	s.set(m, m.Rect)
	return s
}

func clock(sec float64) string {
	n := int(sec)
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// render updates the moving parts. elapsed is in seconds, and so is position, which counts from the beginning of the file; clip, if there is one, is the picture of the track's own video.
// over draws something else, under the comments.
func (s *scene) render(elapsed, position float64, levels *[Bands]float32, clip *frame, over func(*frame)) *frame {
	f := s.stage
	if clip != nil && (clip.w != s.clip.Dx() || clip.h != s.clip.Dy()) { // just after the camera changed its place
		clip = s.fit(clip)
	}
	if clip != nil && s.strip != nil { // full screen
		f.copyFrom(clip, image.Rect(0, 0, f.w, f.h))
		if elapsed < 9 || s.card.Length > 30 && s.card.Length-elapsed < 7 {
			x, y := f.w/20&^1, (f.h-s.strip.h-f.h/12)&^1
			f.paste(s.strip, image.Rect(x, y, x+s.strip.w, y+s.strip.h), image.Point{})
		}
		if over != nil {
			over(f)
		}
		if s.comment != nil {
			f.paste(s.comment, s.where, image.Point{})
		}
		return f
	}
	if clip != nil {
		f.paste(clip, s.clip, image.Point{})
	}
	if s.card.Length > 0 && s.small != nil && !s.patch.Empty() {
		e := min(max(elapsed, 0), s.card.Length)
		done := s.track
		done.Max.X = done.Min.X + int(float64(done.Dx())*e/s.card.Length)
		if s.line.A > 0 {
			f.fill(done, s.line)
		} else {
			f.fill(done, s.ink)
		}
		if t := clock(e); t != s.stamp {
			s.stamp = t
			m := image.NewRGBA(s.patch)
			draw.Draw(m, s.patch, s.still, s.patch.Min, draw.Src)
			s.small.draw(m, t, s.times[0].X, s.times[0].Y, inkFor(s.still, s.patch.Min))
			f.set(m, s.patch)
		}
	}
	if s.sheet != nil {
		s.sheet.draw(f, s.still, inkFor(s.still, s.sheet.box.Min), position)
	}
	if !s.bars.Empty() && levels != nil {
		f.copyFrom(s.base, s.bars)
		step := float64(s.bars.Dx()) / float64(s.count)
		for i := range s.count {
			lo, hi := i*Bands/s.count, max((i+1)*Bands/s.count, i*Bands/s.count+1)
			v := float32(0)
			for _, x := range levels[lo:hi] {
				v = max(v, x)
			}
			h := int(float64(v) * float64(s.bars.Dy()))
			x := s.bars.Min.X + int(float64(i)*step+step*0.14)
			f.fill(image.Rect(x, s.bars.Max.Y-max(h, 4), x+int(step*0.72), s.bars.Max.Y), s.ink)
		}
	}
	if len(s.light) > 0 {
		dim := (1 - math.Cos(2*math.Pi*elapsed/blink)) / 2
		f.paste(s.light[int(dim*float64(len(s.light)-1)+0.5)], s.lightAt, image.Point{})
	}
	if over != nil {
		over(f)
	}
	if s.comment != nil {
		f.paste(s.comment, s.where, image.Point{})
	}
	return f
}

// wipe goes back to the picture without anything that moves: the next one draws all of it again.
func (s *scene) wipe() {
	s.stage.copyFrom(s.base, image.Rect(0, 0, s.size.W, s.size.H))
	s.stamp = ""
	if s.sheet != nil {
		s.sheet.last = -1
	}
}

// fit resizes a moving picture to the room there is for it.
func (s *scene) fit(m *frame) *frame {
	out := newFrame(s.clip.Dx(), s.clip.Dy())
	if out.w > 0 {
		newScaler(placed{image.Rect(0, 0, m.w&^1, m.h&^1), image.Rect(0, 0, out.w, out.h)}).draw(out, m)
	}
	return out
}

// inkFor picks light or dark letters for what is behind them.
func inkFor(m *image.RGBA, p image.Point) color.RGBA { return inkOn(m.RGBAAt(p.X, p.Y)) }

// Preview draws the video as it is now, with the bars at a standstill.
func Preview(size Size, l Look, c Card) image.Image {
	s := newScene(size, &l, c, false)
	var v [Bands]float32
	for i := range v {
		x := float64(i)
		v[i] = float32(0.5 + 0.22*math.Sin(x*0.9) + 0.2*math.Sin(x*0.37+1) - x/Bands*0.25)
	}
	at := math.Trunc(time.Since(c.Started).Seconds()/blink) * blink // while the light is bright
	if !l.Bars {
		return s.render(at, at, nil, nil, nil).image()
	}
	return s.render(at, at, &v, nil, nil).image()
}

// dot draws a small full circle with smooth edges.
func dot(m *image.RGBA, cx, cy int, r float64, c color.RGBA) {
	n := int(r) + 1
	for dy := -n; dy <= n; dy++ {
		for dx := -n; dx <= n; dx++ {
			a := min(1, max(0, r+0.5-math.Hypot(float64(dx), float64(dy))))
			m.SetRGBA(cx+dx, cy+dy, blend(m.RGBAAt(cx+dx, cy+dy), c, a))
		}
	}
}
