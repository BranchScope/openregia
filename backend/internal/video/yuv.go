package video

import (
	"image"
	"image/color"
)

// frame is a picture in the format encoders want: full brightness, color at a quarter of the resolution (BT.709, limited range).
type frame struct {
	w, h    int
	pix     []byte // y, then u, then v
	y, u, v []byte

	holders int         // see keep
	home    chan *frame // where it goes when nobody needs it any more, to be filled again
}

// bare is a picture that is about to be filled.
func bare(w, h int) *frame {
	f := &frame{w: w, h: h, pix: make([]byte, w*h*3/2)}
	f.y, f.u, f.v = f.pix[:w*h], f.pix[w*h:w*h*5/4], f.pix[w*h*5/4:]
	return f
}

// newFrame is a black one.
func newFrame(w, h int) *frame {
	f := bare(w, h)
	for i := range f.y {
		f.y[i] = 16
	}
	for i := range f.u {
		f.u[i], f.v[i] = 128, 128
	}
	return f
}

func (f *frame) copied() *frame {
	o := bare(f.w, f.h)
	copy(o.pix, f.pix)
	return o
}

// keep puts a picture in a place where it stays for a while. The one that was there, if it is nowhere else, goes back to who fills them:
// a film in 4K at 60 would throw away 750 MB a second. Only who draws uses it, so there is nothing to lock.
func keep(at **frame, f *frame) {
	old := *at
	if old == f {
		return
	}
	if *at = f; f != nil {
		f.holders++
	}
	if old == nil {
		return
	}
	if old.holders--; old.holders == 0 && old.home != nil {
		select {
		case old.home <- old:
		default:
		}
	}
}

func toYUV(r, g, b int) (y, u, v byte) {
	return byte((11966*r + 40254*g + 4064*b + (16 << 16) + 32768) >> 16), byte((-6596*r - 22189*g + 28784*b + (128 << 16) + 32768) >> 16), byte((28784*r - 26145*g - 2639*b + (128 << 16) + 32768) >> 16)
}

// even widens a rectangle to even coordinates, and keeps it inside the picture.
func (f *frame) even(r image.Rectangle) image.Rectangle {
	r.Min.X, r.Min.Y = r.Min.X&^1, r.Min.Y&^1
	r.Max.X, r.Max.Y = (r.Max.X+1)&^1, (r.Max.Y+1)&^1
	return r.Intersect(image.Rect(0, 0, f.w, f.h))
}

// set copies an area of a picture that has the same coordinates.
func (f *frame) set(m *image.RGBA, r image.Rectangle) {
	r = f.even(r)
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			var sr, sg, sb int
			for d := range 4 {
				px, py := x+d&1, y+d>>1
				p := m.Pix[m.PixOffset(px, py):]
				cr, cg, cb := int(p[0]), int(p[1]), int(p[2])
				sr, sg, sb = sr+cr, sg+cg, sb+cb
				f.y[py*f.w+px] = byte((11966*cr + 40254*cg + 4064*cb + (16 << 16) + 32768) >> 16)
			}
			_, u, v := toYUV(sr/4, sg/4, sb/4)
			i := y/2*(f.w/2) + x/2
			f.u[i], f.v[i] = u, v
		}
	}
}

// copyFrom takes an area from a frame of the same size.
func (f *frame) copyFrom(o *frame, r image.Rectangle) {
	r = f.even(r)
	if r.Dx() == f.w && r.Dy() == f.h {
		copy(f.pix, o.pix)
		return
	}
	f.paste(o, r, r.Min)
}

// paste copies o, or the part of it that fits, into r. The area starts at from inside o.
func (f *frame) paste(o *frame, r image.Rectangle, from image.Point) {
	r = f.even(r)
	n, rows := min(r.Dx(), o.w-from.X), min(r.Dy(), o.h-from.Y)
	if n <= 0 || rows <= 0 {
		return
	}
	for y := range rows {
		copy(f.y[(r.Min.Y+y)*f.w+r.Min.X:][:n], o.y[(from.Y+y)*o.w+from.X:][:n])
	}
	n /= 2
	for y := range rows / 2 {
		a, b := (r.Min.Y/2+y)*(f.w/2)+r.Min.X/2, (from.Y/2+y)*(o.w/2)+from.X/2
		copy(f.u[a:][:n], o.u[b:][:n])
		copy(f.v[a:][:n], o.v[b:][:n])
	}
}

func (f *frame) fill(r image.Rectangle, c color.RGBA) {
	r = f.even(r)
	if r.Empty() {
		return
	}
	y, u, v := toYUV(int(c.R), int(c.G), int(c.B))
	for py := r.Min.Y; py < r.Max.Y; py++ {
		row := f.y[py*f.w+r.Min.X : py*f.w+r.Max.X]
		for i := range row {
			row[i] = y
		}
	}
	for py := r.Min.Y / 2; py < r.Max.Y/2; py++ {
		a, b := py*(f.w/2)+r.Min.X/2, py*(f.w/2)+r.Max.X/2
		for i := a; i < b; i++ {
			f.u[i], f.v[i] = u, v
		}
	}
}

// melt blends two pictures: k goes from 0 (all a) to 256 (all b).
func melt(to, a, b []byte, k int) {
	a, b = a[:len(to)], b[:len(to)]
	for i := range to {
		to[i] = byte((int(a[i])*(256-k) + int(b[i])*k) >> 8)
	}
}

// image converts back to a normal picture, for previews.
func (f *frame) image() *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, f.w, f.h))
	c := func(v int) byte { return byte(min(max(v>>16, 0), 255)) }
	for y := range f.h {
		for x := range f.w {
			i := y/2*(f.w/2) + x/2
			l, u, v := (int(f.y[y*f.w+x])-16)*76309+32768, int(f.u[i])-128, int(f.v[i])-128
			p := m.Pix[m.PixOffset(x, y):]
			p[0], p[1], p[2], p[3] = c(l+117489*v), c(l-13975*u-34925*v), c(l+138438*u), 255
		}
	}
	return m
}
