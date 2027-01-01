package video

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"
)

// Match is how a game stands, over the picture.
type Match struct {
	Home   string     `json:"home"`
	Away   string     `json:"away"`
	Score  [2]string  `json:"score"`
	Small  [2]string  `json:"small"` // the points of this set, or the penalties
	Period string     `json:"period"`
	Line   string     `json:"line"` // who scored
	Timed  bool       `json:"timed"`
	Clock  MatchClock `json:"clock"`
}

// MatchClock counts from the beginning of a period. It said Ms at the moment At, in milliseconds.
type MatchClock struct {
	Ms      int64 `json:"ms"`
	At      int64 `json:"at"`
	Running bool  `json:"running"`
	Down    bool  `json:"down"`   // from Length to zero
	Base    int64 `json:"base"`   // of the periods before
	Length  int64 `json:"length"` // 0: nobody knows
}

// Says is the clock at a moment: "67:12", "45:00 +2:10" past the end, "3:41" when it goes down.
func (c MatchClock) Says(now time.Time) string {
	ms := c.Ms
	if c.Running {
		ms += max(0, now.UnixMilli()-c.At)
	}
	say := func(ms int64) string { return fmt.Sprintf("%02d:%02d", ms/60_000, ms/1000%60) }
	switch {
	case c.Down:
		return say((max(0, c.Length-ms) + 999) / 1000 * 1000) // the last second is a second
	case c.Length > 0 && ms >= c.Length:
		return say(c.Base+c.Length) + " +" + say(ms - c.Length)[1:]
	}
	return say(c.Base + ms)
}

const boardH = 56

// board draws the result: the teams, the score, the clock, the period, and under it who scored. Full: from one side to the other.
func board(size Size, k float64, m *Match, back color.RGBA, now time.Time, full bool) *frame {
	px := func(v float64) int { return int(math.Round(v * k)) }
	ink := lightInk
	if back == lightInk {
		ink = darkInk
	}
	team, small, num := newFace(bold, 26*k), newFace(medium, 22*k), newFace(bold, 30*k)
	h, pad, side := px(boardH)&^1, px(18), px(20)
	soft := blend(back, ink, 0.75)
	room := size.W - 2*px(40)
	if !full {
		room = size.W * 9 / 10
	}
	clock := ""
	if m.Timed {
		clock = m.Clock.Says(now)
	}
	middle := m.Score[0] + " – " + m.Score[1]
	if m.Small != [2]string{} {
		middle = m.Score[0] + " (" + m.Small[0] + ") – (" + m.Small[1] + ") " + m.Score[1]
	}
	wide := max(num.width(middle), num.width("0 – 0")) + 2*pad
	tail := 0
	if clock != "" {
		tail += num.width("00:00") + max(0, num.width(clock)-num.width("00:00")) + side
	}
	period := small.cut(m.Period, room/4)
	if period != "" {
		tail += small.width(period) + side
	}
	names := room - wide - tail - 4*side // what one of the two does not use is for the other
	home := team.cut(m.Home, max(names/2, names-team.width(m.Away)))
	away := team.cut(m.Away, names-team.width(home))
	w := team.width(home) + team.width(away) + wide + tail + 4*side
	left, out := 0, w
	line := ""
	if m.Line != "" {
		line = small.cut(m.Line, max(room-2*side, w-2*side))
	}
	rows := h
	if full {
		out = size.W
		left = (size.W - w) / 2
		if line != "" {
			rows += px(38)
		}
	} else if line != "" {
		rows += px(38)
		out = max(w, small.width(line)+2*side)
	}
	img := image.NewRGBA(image.Rect(0, 0, (out+1)&^1, rows&^1))
	fillRect(img, img.Rect, back)
	x, y := left+side, h/2+px(9)
	team.draw(img, home, x, y, ink)
	x += team.width(home) + side
	fillRect(img, image.Rect(x, 0, x+wide, h), ink)
	num.draw(img, middle, x+(wide-num.width(middle))/2, h/2+px(11), back)
	x += wide + side
	team.draw(img, away, x, y, ink)
	x += team.width(away) + side
	if clock != "" {
		num.draw(img, clock, x, h/2+px(11), ink)
		x += max(num.width(clock), num.width("00:00")) + side
	}
	small.draw(img, period, x, y, soft)
	if line != "" {
		x = left + side
		if full {
			x = (size.W - small.width(line)) / 2
		}
		small.draw(img, line, x, h+px(24), ink)
	}
	f := newFrame(img.Rect.Dx(), img.Rect.Dy())
	f.set(img, img.Rect)
	return f
}

// place puts the result in the scene: at the top left over a camera, where the game is seen, else from side to side at the bottom, or
// over the bars in a vertical video. It gives the height that it takes at the bottom.
func (s *scene) place(k float64, back color.RGBA, over bool) int {
	m := s.card.Match
	if m == nil {
		return 0
	}
	s.boardK, s.boardBack, s.boardFull = k, back, !over
	f := board(s.size, k, m, back, time.Now(), !over)
	if over {
		x, y := s.size.W/20&^1, s.size.H/14&^1
		s.boardAt = image.Rect(x, y, x+f.w, y+f.h)
		return 0
	}
	y := s.size.H - f.h
	if s.size.Vertical() {
		y = int(1092*k) &^ 1
	}
	s.boardAt = image.Rect(0, y&^1, f.w, y&^1+f.h)
	s.clear(s.boardAt, int(24*k))
	return f.h
}

// clear makes the bars stand on something, or under it.
func (s *scene) clear(r image.Rectangle, least int) {
	over := r.Intersect(s.bars)
	if over.Empty() {
		return
	}
	if r.Max.Y >= s.bars.Max.Y {
		s.bars.Max.Y = over.Min.Y
	} else {
		s.bars.Min.Y = over.Max.Y
	}
	if s.bars.Dy() < least {
		s.bars = image.Rectangle{}
	}
}

// tell draws the result, again only when the clock says something else.
func (s *scene) tell(f *frame) {
	m, now := s.card.Match, s.moment
	if m == nil {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	says := "-"
	if m.Timed {
		says = m.Clock.Says(now)
	}
	if s.board == nil || says != s.boardSays {
		s.board, s.boardSays = board(s.size, s.boardK, m, s.boardBack, now, s.boardFull), says
	}
	at := s.boardAt
	at.Max.X = min(at.Min.X+s.board.w, f.w)
	f.paste(s.board, at, image.Point{})
}
