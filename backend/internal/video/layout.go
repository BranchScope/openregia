package video

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	"golang.org/x/image/draw"

	"openregia/internal/model"
)

// Where every piece of the video goes. A picture is laid out on 1280 x 720 points, or 720 x 1280 when it stands up,
// and there is one arrangement for the tracks without lyrics and one for those that have them.

// Arrangements are the names of the four layouts.
var Arrangements = []string{"wide", "tall", "wide_lyrics", "tall_lyrics"}

// Pieces are the things that can be in the picture, in the order in which they are drawn.
var Pieces = []string{"cover", "logo", "station", "tagline", "address", "song", "progress", "next", "lyrics", "bars", "note"}

func arrangement(size Size, sing bool) string {
	n := "wide"
	if size.Vertical() {
		n = "tall"
	}
	if sing {
		n += "_lyrics"
	}
	return n
}

// Usual is the arrangement of a station that did not choose its own: the editor begins from here.
func Usual(name string) []model.Piece {
	p := func(id string, x, y, w, h, size float64, align string) model.Piece {
		return model.Piece{ID: id, X: x, Y: y, W: w, H: h, Size: size, Align: align}
	}
	switch name {
	case "wide":
		return []model.Piece{p("cover", 64, 128, 392, 392, 0, ""), p("station", 64, 36, 740, 46, 32, ""), p("address", 826, 44, 390, 34, 22, "right"), p("song", 504, 122, 712, 310, 72, ""),
			p("progress", 504, 458, 712, 36, 22, ""), p("next", 504, 500, 712, 34, 22, ""), p("bars", 0, 590, 1280, 130, 0, "")}
	case "tall":
		return []model.Piece{p("cover", 64, 184, 592, 592, 0, ""), p("station", 64, 94, 592, 46, 32, ""), p("tagline", 64, 138, 592, 34, 22, ""), p("song", 64, 798, 592, 200, 54, ""),
			p("progress", 64, 1004, 592, 36, 22, ""), p("next", 64, 1046, 592, 34, 22, ""), p("bars", 0, 1116, 720, 164, 0, "")}
	case "wide_lyrics":
		return []model.Piece{p("cover", 64, 112, 200, 200, 0, ""), p("station", 64, 36, 740, 46, 32, ""), p("address", 826, 44, 390, 34, 22, "right"), p("song", 64, 330, 380, 170, 36, ""),
			p("progress", 64, 510, 380, 36, 22, ""), p("next", 64, 550, 380, 34, 22, ""), p("lyrics", 500, 112, 716, 452, 44, ""), p("bars", 0, 590, 1280, 130, 0, "")}
	case "tall_lyrics":
		return []model.Piece{p("cover", 64, 184, 236, 236, 0, ""), p("station", 64, 94, 592, 46, 32, ""), p("tagline", 64, 138, 592, 34, 22, ""), p("song", 324, 178, 332, 170, 36, ""),
			p("progress", 324, 354, 332, 36, 22, ""), p("next", 324, 394, 332, 34, 22, ""), p("lyrics", 64, 460, 592, 612, 48, ""), p("bars", 0, 1116, 720, 164, 0, "")}
	}
	return nil
}

// CleanLayouts keeps what makes sense of the arrangements that arrive from outside.
func CleanLayouts(in map[string][]model.Piece) map[string][]model.Piece {
	out := map[string][]model.Piece{}
	for _, name := range Arrangements {
		w, h := 1280., 720.
		if strings.HasPrefix(name, "tall") {
			w, h = h, w
		}
		var list []model.Piece
		seen := map[string]bool{}
		for _, p := range in[name] {
			if !slices.Contains(Pieces, p.ID) || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			near := func(v, lo, hi float64) float64 {
				if math.IsNaN(v) {
					return lo
				}
				return math.Round(min(max(v, lo), hi))
			}
			least := 40.
			if p.ID == "progress" {
				least = 260 // two times and a line between them
			}
			p.W, p.H = near(p.W, least, w), near(p.H, 20, h)
			p.X, p.Y = near(p.X, 0, w-p.W), near(p.Y, 0, h-p.H)
			if p.Size != 0 {
				p.Size = near(p.Size, 14, 200)
			}
			if p.Align != "center" && p.Align != "right" {
				p.Align = ""
			}
			if p.ID != "note" {
				p.Text = ""
			} else if r := []rune(p.Text); len(r) > 200 {
				p.Text = string(r[:200])
			}
			list = append(list, p)
		}
		if len(list) > 0 && !slices.Equal(list, Usual(name)) {
			out[name] = list
		}
	}
	return out
}

// arrange lays the picture out as the station wants it.
func (s *scene) arrange(m *image.RGBA, l *Look, c Card, k float64, list []model.Piece, soft, back color.RGBA, clip bool) {
	px := func(v float64) int { return int(math.Round(v * k)) }
	plain := s.ink
	for _, p := range list {
		r := image.Rect(px(p.X), px(p.Y), px(p.X+p.W), px(p.Y+p.H))
		soft, back := soft, back
		if s.ink = plain; onCover(p, list) && !(clip && s.size.Vertical()) { // it stays readable over any cover
			shade(m, r.Inset(-px(12)))
			s.ink, soft, back = lightInk, blend(darkInk, lightInk, 0.8), darkInk
		}
		size := p.Size * k
		if size == 0 {
			size = 22 * k
		}
		at := func(w int) int { // where a line of this width begins
			switch p.Align {
			case "center":
				return r.Min.X + (r.Dx()-w)/2
			case "right":
				return r.Max.X - w
			}
			return r.Min.X
		}
		write := func(kind weight, text string, ink color.RGBA) { // a text that takes as many lines as there is room for
			f, rows := fitBox(kind, text, r.Dx(), r.Dy(), size, 14*k)
			for i, x := range rows {
				f.draw(m, x, at(f.width(x)), r.Min.Y+int(f.size*(0.92+1.12*float64(i))), ink)
			}
		}
		switch p.ID {
		case "cover":
			if clip && s.size.Vertical() { // the video of the track goes where the cover is
				w := s.size.W
				h := w * 9 / 16
				y := min(max((r.Min.Y+r.Max.Y-h)/2, 0), s.size.H-h)
				s.clip = image.Rect(0, y, w, y+h)
			} else if c.Cover != nil {
				cover(m, r, c.Cover)
			} else {
				drawnCover(m, r, l.Station, l.Accent)
			}
		case "logo":
			if l.Logo != nil {
				contain(m, r, l.Logo, p.Align)
			}
		case "station":
			write(bold, l.Station, s.ink)
		case "tagline":
			write(medium, l.Tagline, soft)
		case "address":
			write(medium, l.Address, soft)
		case "next":
			write(medium, c.Next, soft)
		case "note":
			write(medium, p.Text, s.ink)
		case "song":
			s.song(m, r, c, size, k, at)
		case "progress":
			if c.Length <= 0 {
				continue
			}
			f := newFace(medium, size)
			s.small = f
			w := max(f.width("00:00"), f.width(clock(c.Length)))
			line, base := (r.Min.Y+r.Max.Y)/2, int(size*0.36)
			s.track = image.Rect(r.Min.X+w+px(14), line-px(3), r.Max.X-w-px(14), line+px(3))
			if s.track.Dx() < 4 {
				s.track = image.Rectangle{}
			}
			s.times = [2]image.Point{{r.Min.X, line + base}, {r.Max.X - f.width(clock(c.Length)), line + base}}
			fillRect(m, s.track, blend(back, s.ink, 0.28))
			s.line = s.ink
			f.draw(m, clock(c.Length), s.times[1].X, s.times[1].Y, soft)
			s.patch = s.stage.even(image.Rect(r.Min.X-2, line-int(size*0.8), r.Min.X+w+px(8), line+int(size*0.8)))
		case "bars":
			if l.Bars {
				s.bars, s.count = s.stage.even(r), min(max(int(p.W/20), 8), Bands)
			}
		case "lyrics":
			if len(c.Lyrics) > 0 && !clip {
				s.words, s.letters = r, size
			}
		}
	}
	s.ink = plain
}

// onCover tells whether a text is written over the cover, or most of it is.
func onCover(p model.Piece, list []model.Piece) bool {
	if slices.Contains([]string{"cover", "logo", "bars", "lyrics"}, p.ID) {
		return false
	}
	for _, c := range list {
		if c.ID == "cover" {
			w, h := min(p.X+p.W, c.X+c.W)-max(p.X, c.X), min(p.Y+p.H, c.Y+c.H)-max(p.Y, c.Y)
			return w > 0 && h > 0 && w*h > p.W*p.H*0.3
		}
	}
	return false
}

// shade darkens an area.
func shade(m *image.RGBA, r image.Rectangle) {
	draw.Draw(m, r, image.NewUniform(color.RGBA{0, 0, 0, 0x99}), image.Point{}, draw.Over)
}

// song writes what is on air, the title and the artist, one below the other.
func (s *scene) song(m *image.RGBA, r image.Rectangle, c Card, size, k float64, at func(int) int) {
	label, artist := newFace(medium, max(size/3, 20*k)), newFace(medium, max(size*0.45, 20*k))
	y, room := r.Min.Y, r.Dy()
	if c.Label != "" {
		gap := int(label.size * 1.1)
		text := label.cut(c.Label, r.Dx()-gap)
		x := at(label.width(text) + gap)
		y += int(label.size)
		dot(m, x+int(label.size*0.32), y-int(label.size*0.33), label.size*0.31, s.ink)
		label.draw(m, text, x+gap, y, s.ink)
		y += int(label.size * 0.6)
	}
	if c.Artist != "" {
		room -= int(artist.size * 1.45)
	}
	f, rows := fitBox(bold, c.Title, r.Dx(), room-(y-r.Min.Y), size, 20*k)
	for _, x := range rows {
		y += int(f.size * 1.08)
		f.draw(m, x, at(f.width(x)), y, s.ink)
	}
	if c.Artist != "" {
		text := artist.cut(c.Artist, r.Dx())
		artist.draw(m, text, at(artist.width(text)), y+int(artist.size*1.4), s.ink)
	}
}

// fitBox makes a text smaller until all of it is in the box, on as many lines as fit.
func fitBox(w weight, text string, width, height int, largest, smallest float64) (*face, []string) {
	if strings.TrimSpace(text) == "" {
		return newFace(w, smallest), nil
	}
	return fitRows(w, text, width, func(size float64) int { return max(1, int(float64(height)/(size*1.1))) }, largest, min(smallest, largest))
}

// contain draws a whole picture inside the area, which may have more room than it needs.
func contain(dst *image.RGBA, r image.Rectangle, src image.Image, align string) {
	b := src.Bounds()
	if b.Empty() || r.Empty() {
		return
	}
	k := min(float64(r.Dx())/float64(b.Dx()), float64(r.Dy())/float64(b.Dy()))
	w, h := int(float64(b.Dx())*k), int(float64(b.Dy())*k)
	x, y := r.Min.X, r.Min.Y+(r.Dy()-h)/2
	switch align {
	case "center":
		x += (r.Dx() - w) / 2
	case "right":
		x += r.Dx() - w
	}
	draw.CatmullRom.Scale(dst, image.Rect(x, y, x+w, y+h), src, b, draw.Over, nil)
}
