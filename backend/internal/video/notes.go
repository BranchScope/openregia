package video

import (
	"image"
	"image/color"
	"math"
	"strconv"
)

// What goes over the picture for a while: a comment, a vote.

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
		num, votes := strconv.Itoa(i+1), strconv.Itoa(r.Votes)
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

// Goal is what the station needs money for, and how far it is.
type Goal struct {
	Title string  `json:"title"`
	Left  string  `json:"left"` // "40 € to go"
	Sum   string  `json:"sum"`  // "160 € / 200 €"
	Share float64 `json:"share"`
}

// newGoal draws it from one side to the other: under the bars in a horizontal video, over them in a vertical one.
func newGoal(size Size, k float64, g *Goal, back color.RGBA) (*frame, image.Rectangle) {
	px := func(v float64) int { return int(math.Round(v * k)) }
	h, y, side := px(56)&^1, size.H-px(56)&^1, px(64)
	if size.Vertical() {
		h, y = px(60)&^1, px(1092)&^1
	}
	ink := lightInk
	if back == lightInk {
		ink = darkInk
	}
	w := size.W &^ 1
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	fillRect(m, m.Rect, back)
	fillRect(m, image.Rect(0, 0, int(float64(w)*min(max(g.Share, 0), 1)), h), blend(back, ink, 0.24))
	title, small, line := newFace(bold, 26*k), newFace(medium, 22*k), h/2+px(9)
	out := w - side - title.width(g.Left)
	title.draw(m, g.Left, out, line, ink)
	room := out - side - px(28)
	if n := small.width(g.Sum); title.width(g.Title)+n+px(28) <= room { // when there is no room for all, the sum is what goes
		small.draw(m, g.Sum, out-px(28)-n, line, blend(back, ink, 0.75))
		room -= n + px(28)
	}
	title.draw(m, title.cut(g.Title, room), side, line, ink)
	f := newFrame(w, h)
	f.set(m, m.Rect)
	return f, image.Rect(0, y, w, y+h)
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
