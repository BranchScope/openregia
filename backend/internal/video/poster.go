package video

import (
	"image"
	"image/color"
	"math"
)

// Poster is what a picture that announces something says: a show, an episode, a guest, a night.
type Poster struct {
	When, Name, Hosts, Station, Address string
	Accent                              color.RGBA
	Picture                             image.Image // nil draws one with the initials of the show
	Logo                                image.Image // nil: only the name of the station
	Style                               string      // one of PosterStyles. Empty: the first
}

// PosterSizes are those the social networks show whole.
var PosterSizes = map[string]Size{"square": {1080, 1080}, "portrait": {1080, 1350}, "story": {1080, 1920}, "screen": {1920, 1080}, "wide": {1200, 630}}

// PosterStyles are the picture next to the words, the picture everywhere, and the words alone.
var PosterStyles = []string{"split", "full", "words"}

// Draw lays out a poster: the picture of the show, and next to it a plain area with large letters.
func (p *Poster) Draw(size Size) image.Image {
	m := image.NewRGBA(image.Rect(0, 0, size.W, size.H))
	k := float64(min(size.W, size.H)) / 1080
	switch p.Style {
	case "full":
		p.full(m, size, k)
		return m
	case "words":
		p.words(m, size, k)
		return m
	}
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
	fillRect(m, text, p.Accent)
	if p.Picture != nil {
		cover(m, pic, p.Picture)
	} else {
		drawnCover(m, pic, p.Name, p.Accent)
	}
	p.write(m, text, k, letters, bottom, inkOn(p.Accent), p.Accent, false)
	return m
}

// write puts the words in an area: when, the name as large as there is room for, who, and the station at the bottom. With low they stay
// together down there, over the picture. It returns where they begin.
func (p *Poster) write(m *image.RGBA, text image.Rectangle, k, letters float64, bottom int, ink, back color.RGBA, low bool) {
	px := func(v float64) int { return int(math.Round(v * k)) }
	soft := blend(back, ink, 0.82)
	x, w := text.Min.X+px(64), text.Dx()-2*px(64)

	when := newFace(bold, 46*k)
	for size := 43.0; size >= 28 && when.width(p.When) > w; size -= 3 { // a date cut in half is of no use
		when = newFace(bold, size*k)
	}
	y := text.Min.Y + px(64) + px(38)
	end := text.Max.Y - px(float64(bottom))
	room := end - px(70) - y - px(20) // above the name of the station
	if p.Hosts != "" {
		room -= px(66)
	}
	if low && p.Logo != nil { // it is taller than the letters next to it
		room -= px(36)
	}
	f, rows := fit(bold, p.Name, w, 4, letters*k, 44*k)
	for size := letters - 6; size > 44 && float64(len(rows))*f.size*1.06 > float64(room); size -= 6 {
		f, rows = fit(bold, p.Name, w, 4, size*k, 44*k)
	}
	for len(rows) > 1 && float64(len(rows))*f.size*1.06 > float64(room) {
		rows = append(rows[:len(rows)-2], f.cut(rows[len(rows)-2]+" "+rows[len(rows)-1], w))
	}
	if low {
		y += max(0, room-len(rows)*int(f.size*1.06))
		under(m, y-px(38)-px(40))
	}
	when.draw(m, when.cut(p.When, w), x, y, ink)
	y += px(20)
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
	if b := logoSize(p.Logo); b.X > 0 {
		r := image.Rect(x, end-px(48), x+min(px(72)*b.X/b.Y, w/3), end+px(24))
		stamp(m, r, p.Logo, back)
		x, w = r.Max.X+px(22), w-r.Dx()-px(22)
	}
	left := x + station.draw(m, station.cut(p.Station, w), x, end, ink)
	if a := address.width(p.Address); p.Address != "" {
		if at := text.Max.X - px(64) - a; at > left+px(28) {
			address.draw(m, p.Address, at, end, soft)
		} else if end-px(48) > y+px(20) { // on a line of its own
			address.draw(m, address.cut(p.Address, w), x, end+px(46), soft)
		}
	}
}
