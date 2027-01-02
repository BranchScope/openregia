package video

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/draw"
)

// resize does what draw.CatmullRom.Scale does, to the last bit, but keeps only the rows that are being mixed. That one makes a picture
// as wide as the new one and as high as the old one, with 32 bytes for every point: 270 MB for a photo behind a video in 4K, at every track.
func resize(dst *image.RGBA, r image.Rectangle, src image.Image, from image.Rectangle) {
	to := dst.Rect.Intersect(r)
	if to.Empty() || from.Empty() {
		return
	}
	src = opened(src)
	solid := false
	if o, ok := src.(interface{ Opaque() bool }); ok {
		solid = o.Opaque()
	}
	across, down := spreadFor(r.Dx(), from.Dx()), spreadFor(r.Dy(), from.Dy())
	wide, rows := to.Dx(), 1
	for _, p := range down {
		rows = max(rows, len(p.w))
	}
	line := make([][4]float64, from.Dx())
	ring, have := make([][4]float64, rows*wide), make([]int, rows) // a row is always at the same place: its number divided by how many they are
	for i := range have {
		have[i] = -1
	}
	sum := make([][4]float64, wide)
	for y := to.Min.Y; y < to.Max.Y; y++ {
		p := down[y-r.Min.Y]
		clear(sum)
		for i, w := range p.w {
			n := p.from + i
			row := ring[n%rows*wide:][:wide]
			if have[n%rows] != n {
				have[n%rows] = n
				points(line, src, from.Min.X, from.Min.Y+n)
				for x := range row {
					q := across[to.Min.X-r.Min.X+x]
					var a, b, c, d float64
					for j, v := range line[q.from:][:len(q.w)] {
						k := q.w[j]
						a, b, c, d = a+float64(v[0]*k), b+float64(v[1]*k), c+float64(v[2]*k), d+float64(v[3]*k)
					}
					k := q.all / 0xffff
					row[x] = [4]float64{float64(a * k), float64(b * k), float64(c * k), float64(d * k)}
				}
			}
			for x, v := range row {
				s := &sum[x]
				s[0], s[1], s[2], s[3] = s[0]+float64(v[0]*w), s[1]+float64(v[1]*w), s[2]+float64(v[2]*w), s[3]+float64(v[3]*w)
			}
		}
		out := dst.Pix[dst.PixOffset(to.Min.X, y):][:4*wide]
		for x, s := range sum {
			o := out[4*x:][:4]
			if solid {
				o[0], o[1], o[2], o[3] = uint8(whole(min(s[0], s[3])*p.all)>>8), uint8(whole(min(s[1], s[3])*p.all)>>8), uint8(whole(min(s[2], s[3])*p.all)>>8), uint8(whole(s[3]*p.all)>>8)
				continue
			}
			a := whole(s[3] * p.all)
			left := (0xffff - a) * 0x101
			for i := range 3 {
				o[i] = uint8((uint32(o[i])*left/0xffff + whole(min(s[i], s[3])*p.all)) >> 8)
			}
			o[3] = uint8((uint32(o[3])*left/0xffff + a) >> 8)
		}
	}
}

// whole turns 0 to 1 into 0 to 65535.
func whole(v float64) uint32 { return uint32(min(max(int32(float64(0xffff*v)+0.5), 0), 0xffff)) }

// spread are the points of the old row that make one of the new one: how much each counts, and one divided by all of it.
type spread struct {
	from int
	w    []float64
	all  float64
}

// spreadFor makes n points out of m.
func spreadFor(n, m int) []spread {
	k := float64(m) / float64(n)
	wide, shrink := draw.CatmullRom.Support, 1.0
	if k > 1 { // every old point counts
		wide, shrink = wide*k, 1/k
	}
	out := make([]spread, n)
	for i := range out {
		mid := float64((float64(i)+0.5)*k) - 0.5
		p := spread{from: -1}
		for x := max(0, int(math.Floor(mid-wide))); x < min(m, int(math.Ceil(mid+wide))); x++ {
			t := math.Abs(float64((mid - float64(x)) * shrink))
			if t >= draw.CatmullRom.Support {
				continue
			}
			v := draw.CatmullRom.At(t)
			if p.from < 0 {
				if v == 0 {
					continue
				}
				p.from = x
			}
			p.w, p.all = append(p.w, v), p.all+v
		}
		p.from, p.all = max(p.from, 0), 1/p.all
		out[i] = p
	}
	return out
}

// points reads a part of a row, as it is when what shines through is already taken away.
func points(out [][4]float64, src image.Image, x, y int) {
	set := func(i int, r, g, b, a uint32) { out[i] = [4]float64{float64(r), float64(g), float64(b), float64(a)} }
	switch m := src.(type) {
	case *image.YCbCr:
		at := m.YOffset(x, y)
		for i := range out {
			c := m.COffset(x+i, y)
			r, g, b, a := color.YCbCr{Y: m.Y[at+i], Cb: m.Cb[c], Cr: m.Cr[c]}.RGBA()
			set(i, r, g, b, a)
		}
	case *image.RGBA:
		p := m.Pix[m.PixOffset(x, y):]
		for i := range out {
			q := p[4*i:][:4]
			set(i, uint32(q[0])*0x101, uint32(q[1])*0x101, uint32(q[2])*0x101, uint32(q[3])*0x101)
		}
	case *image.NRGBA:
		p := m.Pix[m.PixOffset(x, y):]
		for i := range out {
			q := p[4*i:][:4]
			a := uint32(q[3]) * 0x101
			set(i, uint32(q[0])*a/0xff, uint32(q[1])*a/0xff, uint32(q[2])*a/0xff, a)
		}
	default:
		for i := range out {
			r, g, b, a := src.At(x+i, y).RGBA()
			set(i, r, g, b, a)
		}
	}
}
