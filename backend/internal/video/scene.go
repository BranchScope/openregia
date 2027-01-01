// Package video turns a station into a live video: it draws a picture with the track on air, moves it with the
// music, and hands it to one encoder per quality. Nearly everything stays still from one frame to the next, which
// is what keeps it light: 1080p takes about an eighth of one processor core.
package video

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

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
	Goal                       *Goal // under both
	Match                      *Match
}

const Bands = 64 // bars measured in the sound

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
	line    color.RGBA // of the progress
	light   []*frame   // the words that say who is on air, with their dot: from bright to dim
	lightAt image.Rectangle
	bare    bool // nothing is written over the camera

	board     *frame    // how a match stands
	moment    time.Time // of the broadcast, of what is being drawn
	boardSays string
	boardAt   image.Rectangle
	boardK    float64
	boardBack color.RGBA
	boardFull bool
}

func newScene(size Size, l *Look, c Card, clip bool) *scene {
	s := &scene{size: size, card: c, base: newFrame(size.W, size.H), stage: newFrame(size.W, size.H)}
	k := float64(min(size.W, size.H)) / 720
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
	name := arrangement(size, len(c.Lyrics) > 0 && !clip)
	list := l.Layouts[name]
	if len(list) == 0 {
		list = Usual(name)
	}
	s.arrange(m, l, c, k, list, soft, back, clip)
	s.finish(m, l, c, k, bars, clip)
	return s
}

// finish prepares the parts that move, on top of what has been drawn.
func (s *scene) finish(m *image.RGBA, l *Look, c Card, k float64, bars color.RGBA, clip bool) {
	size, full := s.size, image.Rect(0, 0, s.size.W, s.size.H)
	if clip && !size.Vertical() {
		s.clip = size.clip(0)
	} else if clip && s.clip.Empty() { // the cover, which it takes the place of, is not there
		s.clip = size.clip((size.H - size.W*9/16) / 2)
	}
	up := s.place(k, s.ink, clip && !size.Vertical())
	if c.Comment != nil || c.Poll != nil {
		if c.Comment != nil {
			s.comment, s.where = newComment(size, k, c.Comment, s.ink, !s.words.Empty(), clip)
		} else {
			s.comment, s.where = newPoll(size, k, c.Poll, s.ink, !s.words.Empty(), clip)
		}
		if !size.Vertical() {
			s.where = s.where.Sub(image.Pt(0, up))
		}
		if over := s.where.Intersect(s.bars); 2*over.Dx()*over.Dy() > s.bars.Dx()*s.bars.Dy() { // what is left of them would only distract
			s.bars = image.Rectangle{}
		}
	}
	if c.Goal != nil && s.comment == nil {
		s.comment, s.where = newGoal(size, k, c.Goal, s.ink)
		if size.Vertical() {
			up = -up
		}
		s.where = s.where.Sub(image.Pt(0, up))
		s.clear(s.where, int(24*k))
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

// render updates the moving parts. elapsed is in seconds, and so is position, which counts from the beginning of the
// file; clip, if there is one, is the picture of the track's own video. over draws something else, under the comments.
func (s *scene) render(elapsed, position float64, levels *[Bands]float32, clip *frame, over func(*frame)) *frame {
	f := s.stage
	if clip != nil && (clip.w != s.clip.Dx() || clip.h != s.clip.Dy()) { // just after the camera changed its place
		clip = s.fit(clip)
	}
	if clip != nil && s.strip != nil { // full screen
		f.copyFrom(clip, image.Rect(0, 0, f.w, f.h))
		if !s.bare && (elapsed < 9 || s.card.Length > 30 && s.card.Length-elapsed < 7) {
			x, y := f.w/20&^1, (f.h-s.strip.h-f.h/12)&^1
			f.paste(s.strip, image.Rect(x, y, x+s.strip.w, y+s.strip.h), image.Point{})
		}
		if over != nil {
			over(f)
		}
		if s.comment != nil {
			f.paste(s.comment, s.where, image.Point{})
		}
		s.tell(f)
		return f
	}
	if clip != nil {
		f.paste(clip, s.clip, image.Point{})
	}
	if s.card.Length > 0 && s.small != nil && !s.patch.Empty() {
		e := min(max(elapsed, 0), s.card.Length)
		done := s.track
		done.Max.X = done.Min.X + int(float64(done.Dx())*e/s.card.Length)
		f.fill(done, s.line)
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
	s.tell(f)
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

// Preview draws the video as it is now, with the bars at a standstill.
func Preview(size Size, l Look, c Card) image.Image { return preview(size, l, c).image() }

func preview(size Size, l Look, c Card) *frame {
	s := newScene(size, &l, c, false)
	var v [Bands]float32
	for i := range v {
		x := float64(i)
		v[i] = float32(0.5 + 0.22*math.Sin(x*0.9) + 0.2*math.Sin(x*0.37+1) - x/Bands*0.25)
	}
	at := math.Trunc(time.Since(c.Started).Seconds()/blink) * blink // while the light is bright
	if !l.Bars {
		return s.render(at, at, nil, nil, nil)
	}
	return s.render(at, at, &v, nil, nil)
}
