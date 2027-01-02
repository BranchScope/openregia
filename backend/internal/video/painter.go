package video

import (
	"context"
	"image"
	"io"
	"slices"
	"time"
)

// painter draws the frames of one encoder.
type painter struct {
	size Size
	fps  int
	show *shown
	now  *scene
	wait chan *scene // the next scene, while it is being laid out
	was  *frame      // the picture before the change, as long as some of it is still seen
	fade int
	rest int     // how much of it, out of 256
	part []byte  // where the two are mixed, a piece at a time
	at   float64 // where the track is
	film *film
	lens *lens
	seen time.Time // since when the camera is there
	with bool      // the scene has room for a moving picture
	cuts []*scaler // the faces that are in it
	held *frame    // the last one, while the scene changes
}

const fadeFrames = 14 // steps

// calm tells whether nothing in the picture moves faster than the bars, which change every second frame.
func (p *painter) calm(t *tick) bool {
	if p.now == nil || p.fade > 0 || p.film != nil || p.held != nil || len(p.cuts) > 0 || p.show != t.show || t.camera.soon(t.n).On {
		return false
	}
	return p.now.sheet == nil || !p.now.sheet.moving(t.position())
}

func (p *painter) paint(ctx context.Context, t *tick) *frame {
	changed := false
	if p.show != t.show {
		old := p.show
		p.show = t.show
		if c := t.show.clip; c == nil || old == nil || old.clip != c {
			p.film.close()
			p.film = nil
			if c != nil && !c.mute {
				p.film = newFilm(ctx, c, p.box(), t, p.fps, old == nil)
			}
		}
		changed = old == nil || old.version != t.show.version
	}
	var pic *frame
	if p.film != nil {
		var end bool
		if pic, end = p.film.at(t.picture(p.fps)); end {
			p.film.close()
			p.film, pic = nil, nil
		}
	}
	x, turn := p.filmed(ctx, t)
	var faces *frame
	switch {
	case x != nil && turn.Spot != Large:
		faces = x
		fallthrough
	case x == nil:
		p.seen = time.Time{}
	default:
		if pic = x; p.seen.IsZero() {
			p.seen = t.at
		}
	}
	soon := t.camera.soon(t.n)
	p.at = t.position()
	if with := pic != nil || soon.On && soon.Spot == Large; changed || with != p.with {
		p.with = with
		p.layOut(t.show, with)
	}
	early := p.wait
	if p.with && pic == nil && p.now != nil { // the room for the camera is made when its first picture is there
		early = nil
	}
	select {
	case s := <-early:
		if s == nil { // it could not be drawn
			p.wait = nil
			break
		}
		if p.now != nil {
			p.change(p.now.stage) // nobody else needs it
		}
		p.now, p.wait, p.cuts = s, nil, nil
	default:
	}
	if p.now == nil {
		if p.wait != nil { // only for the very first frame
			p.now, p.wait = <-p.wait, nil
		}
		if p.now == nil {
			return newFrame(p.size.W, p.size.H)
		}
	}
	if p.now.clip.Empty() {
		pic = nil
	} else if pic == nil {
		pic = p.held
	}
	keep(&p.held, pic)
	elapsed := t.at.Sub(p.now.card.Started).Seconds()
	if !p.seen.IsZero() && p.now.card.Length == 0 { // who is speaking is written again when the camera is turned on
		elapsed = min(elapsed, t.at.Sub(p.seen).Seconds())
	}
	p.cut(faces, turn)
	p.now.bare, p.now.moment = turn.Bare, t.at
	f := p.now.render(elapsed, t.position(), t.bars(p.fps), pic, func(f *frame) {
		for _, x := range p.cuts {
			x.draw(f, faces)
		}
	})
	if p.fade > 0 {
		p.fade--
	}
	if p.rest = 256 * p.fade / (fadeFrames * p.fps / FPS); p.rest == 0 && p.was != nil {
		p.was, p.part = nil, nil
		Spare()
	}
	return f
}

// Spare is called when a lot of memory has just become free. The program that runs on somebody's computer gives it back at once.
var Spare = func() {}

// Cleaning is how much the memory of that program may grow, in percent, before what nobody uses any more is looked for. There is little of
// it: the pictures are used again.
const Cleaning = 40

// change puts aside a picture, which leaves its place little by little to the next one.
func (p *painter) change(was *frame) {
	p.was, p.fade = was, fadeFrames*p.fps/FPS
}

// send hands over what paint made. While the scene changes it is mixed with what was there before.
func (p *painter) send(to io.Writer, f *frame) error {
	if p.rest == 0 {
		_, err := to.Write(f.pix)
		return err
	}
	if p.part == nil {
		p.part = make([]byte, 1<<18)
	}
	for i := 0; i < len(f.pix); i += len(p.part) {
		n := min(len(p.part), len(f.pix)-i)
		melt(p.part[:n], f.pix[i:], p.was.pix[i:], p.rest)
		if _, err := to.Write(p.part[:n]); err != nil {
			return err
		}
	}
	return nil
}

// cut gets ready to put each face in its place, when they are not where they were.
func (p *painter) cut(faces *frame, t Turn) {
	var list []placed
	if faces != nil {
		list = p.now.places(t, faces.w, faces.h)
	}
	if slices.EqualFunc(list, p.cuts, func(a placed, b *scaler) bool { return a == b.placed }) {
		return
	}
	if len(p.cuts) == 0 && p.wait != nil { // the scene they go in is not here yet
		return
	}
	if !slices.EqualFunc(list, p.cuts, func(a placed, b *scaler) bool { return a.dst == b.dst }) {
		if p.fade == 0 {
			p.change(p.now.stage.copied())
		}
		if len(p.cuts) > 0 {
			p.now.wipe()
		}
	}
	p.cuts = nil
	for _, x := range list {
		p.cuts = append(p.cuts, newScaler(x))
	}
}

// box is the room for a moving picture.
func (p *painter) box() image.Rectangle { return p.size.clip(0) }

// clip is the place of a moving picture: everywhere, or across a vertical video at that height.
func (s Size) clip(y int) image.Rectangle {
	if !s.Vertical() {
		return image.Rect(0, 0, s.W, s.H)
	}
	h := s.W * 9 / 16 &^ 1
	y = min(max(y, 0), s.H-h) &^ 1
	return image.Rect(0, y, s.W, y+h)
}

// filmed is the picture of the camera, when it must be seen, and where it goes.
func (p *painter) filmed(ctx context.Context, t *tick) (*frame, Turn) {
	if p.lens != nil && p.lens.cam != t.camera {
		p.lens.close()
		p.lens = nil
	}
	if t.camera == nil {
		return nil, Turn{}
	}
	if p.lens == nil {
		p.lens = newLens(t.camera, p.box(), p.fps)
	}
	at, turn := t.camera.moment(t.n, t.after)
	pic := p.lens.picture(ctx, at) // also when nobody sees it: opening a recording takes a while
	if !turn.On {
		return nil, turn
	}
	return pic, turn
}

// layOut prepares the scene aside, so the video never waits for it.
func (p *painter) layOut(s *shown, clip bool) {
	ch, size, at := make(chan *scene, 1), p.size, p.at
	p.wait = ch
	go func() {
		defer close(ch)
		defer caught()
		x := newScene(size, &s.look, s.card, clip)
		if x.sheet != nil {
			x.sheet.ready(at)
		}
		ch <- x
		Spare() // it was drawn on a picture four times as large
	}()
}

func (p *painter) close() { p.film.close(); p.lens.close(); Spare() }
