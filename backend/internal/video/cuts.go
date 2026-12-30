package video

import (
	"image"
	"math"
	"slices"
)

// Everybody who is filmed arrives in one picture, one next to the other. It can take the place of the whole video, or
// each face can be cut out of it and put where the host wants, with the rest of the video around it.

// Rect is an area as x, y, width and height, each from 0 to 1.
type Rect [4]float64

// Cut takes a face from the picture of the camera and puts it in the video.
type Cut struct {
	Src  Rect `json:"src"`
	Wide Rect `json:"wide"` // in the horizontal video
	Tall Rect `json:"tall"` // and in the vertical one
}

// Where the faces go. In the first case there is nothing to cut.
const (
	Large   = ""      // the camera takes the whole video, or goes across a vertical one
	OnCover = "cover" // in place of the cover: the places are parts of it
	Placed  = "free"  // where the host put them: the places are parts of the video
)

const mostCuts = 8

func (r Rect) ok() bool {
	for _, v := range r {
		if !(v >= 0 && v <= 1) { // not a number neither
			return false
		}
	}
	return r[2] >= 0.02 && r[3] >= 0.02 && r[0]+r[2] < 1.001 && r[1]+r[3] < 1.001
}

func (r Rect) in(a image.Rectangle) image.Rectangle {
	x := func(v float64) int { return a.Min.X + int(math.Round(v*float64(a.Dx()))) }
	y := func(v float64) int { return a.Min.Y + int(math.Round(v*float64(a.Dy()))) }
	return image.Rect(x(r[0]), y(r[1]), x(r[0]+r[2]), y(r[1]+r[3]))
}

// Clean takes away what makes no sense: this comes from the browser of the host.
func (t Turn) Clean() Turn {
	if t.Spot != OnCover && t.Spot != Placed {
		t.Spot, t.Cuts = Large, nil
		return t
	}
	t.Cuts = slices.DeleteFunc(slices.Clone(t.Cuts[:min(len(t.Cuts), mostCuts)]), func(c Cut) bool { return !c.Src.ok() || !c.Wide.ok() || !c.Tall.ok() })
	if len(t.Cuts) == 0 {
		t.Spot = Large
	}
	return t
}

// placed is a face in the picture of one scene.
type placed struct{ src, dst image.Rectangle }

// places works out where the faces go. The size is that of the picture they come from.
func (s *scene) places(t Turn, w, h int) (out []placed) {
	if t.Spot == Large {
		return nil
	}
	all := image.Rect(0, 0, s.size.W, s.size.H)
	if t.Spot == OnCover {
		if all = s.art; all.Empty() {
			all = s.size.corner()
		}
	}
	for _, c := range t.Cuts {
		r := c.Wide
		if s.size.Vertical() {
			r = c.Tall
		}
		dst := s.stage.even(r.in(all))
		if dst.Empty() {
			continue
		}
		src := c.Src.in(image.Rect(0, 0, w, h))
		// The same proportions: what is left over is cut away.
		if a := src.Dy() * dst.Dx() / dst.Dy(); a < src.Dx()-2 {
			src.Min.X += (src.Dx() - a) / 2
			src.Max.X = src.Min.X + a
		} else if a := src.Dx() * dst.Dy() / dst.Dx(); a < src.Dy()-2 {
			src.Min.Y += (src.Dy() - a) / 2
			src.Max.Y = src.Min.Y + a
		}
		src = image.Rect(src.Min.X&^1, src.Min.Y&^1, src.Max.X&^1, src.Max.Y&^1)
		if src.Dx() >= 4 && src.Dy() >= 4 {
			out = append(out, placed{src, dst})
		}
	}
	return out
}

// corner is where who should be on the cover goes when there is no cover. The same as in frontend/src/lib/places.ts.
func (s Size) corner() image.Rectangle {
	w, x, y := s.H*2/5, s.W/25, s.H/14
	if s.Vertical() {
		w, x, y = s.W*2/5, s.W/18, s.H/6
	}
	return image.Rect(s.W-x-w, s.H-y-w, s.W-x, s.H-y)
}

// scaler resizes a part of a picture into a part of another one. What it has to know is worked out once.
type scaler struct {
	placed
	luma, color [2][]taps // across and down
	row         []uint32
}

// taps are the points that make one, and how much each of them counts, out of 16384.
type taps struct {
	from int
	w    []uint32
}

func newScaler(p placed) *scaler {
	s := &scaler{placed: p, row: make([]uint32, p.src.Dx())}
	s.luma = [2][]taps{tapsFor(p.src.Dx(), p.dst.Dx()), tapsFor(p.src.Dy(), p.dst.Dy())}
	s.color = [2][]taps{tapsFor(p.src.Dx()/2, p.dst.Dx()/2), tapsFor(p.src.Dy()/2, p.dst.Dy()/2)}
	return s
}

// tapsFor makes n points out of m: each one looks at all those it covers, so nothing flickers when a face gets smaller.
func tapsFor(m, n int) []taps {
	out := make([]taps, n)
	k := float64(m) / float64(n)
	wide := max(k, 1)
	for i := range out {
		mid := (float64(i)+0.5)*k - 0.5
		from, to := max(0, int(math.Ceil(mid-wide))), min(m-1, int(math.Floor(mid+wide)))
		var w []float64
		sum := 0.
		for x := from; x <= to; x++ {
			v := max(0, 1-math.Abs(float64(x)-mid)/wide)
			w, sum = append(w, v), sum+v
		}
		t := taps{from: from, w: make([]uint32, len(w))}
		left, best := uint32(1<<14), 0
		for j, v := range w {
			t.w[j] = uint32(v / sum * (1 << 14))
			if left -= t.w[j]; t.w[j] > t.w[best] {
				best = j
			}
		}
		t.w[best] += left
		out[i] = t
	}
	return out
}

func (s *scaler) draw(to, from *frame) {
	half := func(r image.Rectangle) image.Rectangle { return image.Rect(r.Min.X/2, r.Min.Y/2, r.Max.X/2, r.Max.Y/2) }
	s.plane(to.y, to.w, s.dst, from.y, from.w, s.src, &s.luma)
	s.plane(to.u, to.w/2, half(s.dst), from.u, from.w/2, half(s.src), &s.color)
	s.plane(to.v, to.w/2, half(s.dst), from.v, from.w/2, half(s.src), &s.color)
}

func (s *scaler) plane(to []byte, tw int, dst image.Rectangle, from []byte, fw int, src image.Rectangle, t *[2][]taps) {
	n := src.Dx()
	row := s.row[:n]
	for y, down := range t[1] {
		clear(row)
		for j, w := range down.w {
			line := from[(src.Min.Y+down.from+j)*fw+src.Min.X:][:n]
			for x, v := range line {
				row[x] += uint32(v) * w
			}
		}
		out := to[(dst.Min.Y+y)*tw+dst.Min.X:][:len(t[0])]
		for x := range out {
			a := &t[0][x]
			v := uint32(1 << 19)
			for j, p := range row[a.from:][:len(a.w)] {
				v += p >> 8 * a.w[j]
			}
			out[x] = byte(v >> 20)
		}
	}
}
