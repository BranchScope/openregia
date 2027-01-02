package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestMissing(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2027, 1, 4, 21, m, 0, 0, time.UTC) }
	live := func(id, dj uint, from, to int, how string) model.LiveSession {
		l := model.LiveSession{ID: id, StreamerID: dj, StartedAt: at(from), Ending: how}
		if to < 999 {
			l.EndedAt = new(at(to))
		}
		return l
	}
	turn := Turn{Start: at(0), End: at(60), DJ: 1}
	five := model.PlanB{On: true, Minutes: 5}
	drops := model.PlanB{On: true, Minutes: 5, Drops: true}
	for _, x := range []struct {
		name  string
		p     model.PlanB
		lives []model.LiveSession
		up    int
		now   int
		cut   uint
		want  bool
	}{
		{"there is still time", five, nil, -600, 4, 0, false},
		{"nobody came", five, nil, -600, 5, 0, true},
		{"it is almost over", five, nil, -600, 59, 0, false},
		{"the station has just started", five, nil, 20, 24, 0, false},
		{"and some time ago", five, nil, 20, 25, 0, true},
		{"they are live", five, []model.LiveSession{live(9, 1, 2, 999, "")}, -600, 30, 0, false},
		{"somebody else is live in their place", five, []model.LiveSession{live(9, 2, 1, 999, "")}, -600, 30, 0, false},
		{"the show before is still on", five, []model.LiveSession{live(9, 2, -60, 999, "")}, -600, 30, 0, false},
		{"the show before ended late", five, []model.LiveSession{live(9, 2, -60, 10, EndAsked)}, -600, 14, 0, false},
		{"and then nobody came", five, []model.LiveSession{live(9, 2, -60, 10, EndAsked)}, -600, 15, 0, true},
		{"it ended before the time", five, []model.LiveSession{live(9, 1, -40, -1, EndClosed)}, -600, 15, 0, true},
		{"they said goodbye", drops, []model.LiveSession{live(9, 1, 0, 20, EndAsked)}, -600, 40, 0, false},
		{"cut off, and they may come back", drops, []model.LiveSession{live(9, 1, 0, 20, EndSilent)}, -600, 24, 9, false},
		{"cut off for good", drops, []model.LiveSession{live(9, 1, 0, 20, EndSilent)}, -600, 25, 9, true},
		{"cut off, and it does not matter", five, []model.LiveSession{live(9, 1, 0, 20, EndSilent)}, -600, 25, 0, false},
		{"cut off twice: the last one counts", drops, []model.LiveSession{live(8, 1, 0, 20, EndSilent), live(9, 1, 22, 30, EndClosed)}, -600, 36, 9, true},
		{"cut off close to the end", drops, []model.LiveSession{live(9, 1, 0, 48, EndClosed)}, -600, 53, 9, false},
		{"sent away by the station", drops, []model.LiveSession{live(9, 1, 0, 20, EndKicked)}, -600, 40, 0, false},
	} {
		if _, cut, ok := missing(&turn, &x.p, x.lives, at(x.up), at(x.now)); ok != x.want || ok && cut != x.cut {
			t.Errorf("%s: %v %d", x.name, ok, cut)
		}
	}
	late := five
	late.Since = at(30)
	if _, _, ok := missing(&turn, &late, nil, at(-600), at(31)); ok {
		t.Error("it was turned on a minute ago, and nobody was late before")
	}
}
