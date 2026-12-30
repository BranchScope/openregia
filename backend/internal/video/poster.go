package video

import (
	"image"
	"image/color"
	"math"
)

// Poster is what a picture that announces a show says.
type Poster struct {
	When, Name, Hosts, Station, Address string
	Accent                              color.RGBA
	Picture                             image.Image // nil draws one with the initials of the show
}

// PosterSizes are those the social networks show whole.
var PosterSizes = map[string]Size{"square": {1080, 1080}, "story": {1080, 1920}, "wide": {1200, 630}}

// Draw lays out a poster: the picture of the show, and next to it a plain area with large letters.
func (p *Poster) Draw(size Size) image.Image {
	m := image.NewRGBA(image.Rect(0, 0, size.W, size.H))
	k := float64(min(size.W, size.H)) / 1080
	pic, text := image.Rect(0, 0, size.W, size.H*52/100), image.Rect(0, size.H*52/100, size.W, size.H)
	letters, bottom := 112.0, 64
	switch {
	case size.W > size.H:
		k *= 1.35
		pic, text = image.Rect(0, 0, size.H*9/10, size.H), image.Rect(size.H*9/10, 0, size.W, size.H)
		letters = 96
	case size.H > size.W*5/4: // the apps cover the bottom of a story with their own buttons
		pic, text = image.Rect(0, 0, size.W, size.W), image.Rect(0, size.W, size.W, size.H)
		letters, bottom = 150, 230
	}
	px := func(v float64) int { return int(math.Round(v * k)) }
	fillRect(m, text, p.Accent)
	if p.Picture != nil {
		cover(m, pic, p.Picture)
	} else {
		drawnCover(m, pic, p.Name, p.Accent)
	}
	ink := inkOn(p.Accent)
	soft := blend(p.Accent, ink, 0.82)
	x, w := text.Min.X+px(64), text.Dx()-2*px(64)

	when := newFace(bold, 46*k)
	y := text.Min.Y + px(64) + px(38)
	when.draw(m, when.cut(p.When, w), x, y, ink)
	y += px(20)
	end := text.Max.Y - px(float64(bottom))
	room := end - px(70) - y // above the name of the station
	if p.Hosts != "" {
		room -= px(66)
	}
	f, rows := fit(bold, p.Name, w, 4, letters*k, 44*k)
	for size := letters - 6; size > 44 && float64(len(rows))*f.size*1.06 > float64(room); size -= 6 {
		f, rows = fit(bold, p.Name, w, 4, size*k, 44*k)
	}
	for len(rows) > 1 && float64(len(rows))*f.size*1.06 > float64(room) {
		rows = append(rows[:len(rows)-2], f.cut(rows[len(rows)-2]+" "+rows[len(rows)-1], w))
	}
	for _, r := range rows {
		y += int(f.size * 1.06)
		f.draw(m, r, x, y, ink)
	}
	if p.Hosts != "" {
		h := newFace(medium, 42*k)
		y += px(66)
		h.draw(m, h.cut(p.Hosts, w), x, y, ink)
	}
	station, address := newFace(bold, 36*k), newFace(medium, 34*k)
	left := x + station.draw(m, station.cut(p.Station, w), x, end, ink)
	if a := address.width(p.Address); p.Address != "" {
		if at := text.Max.X - px(64) - a; at > left+px(28) {
			address.draw(m, p.Address, at, end, soft)
		} else if end-px(48) > y+px(20) { // on a line of its own
			address.draw(m, address.cut(p.Address, w), x, end+px(46), soft)
		}
	}
	return m
}
