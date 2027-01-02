package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestMostTogether(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2027, 1, 4, 21, m, 0, 0, time.UTC) }
	who := func(from, to int) model.Listener {
		l := model.Listener{StartedAt: at(from)}
		if to > 0 {
			l.EndedAt = new(at(to))
		}
		return l
	}
	if n, when := mostTogether(nil, at(0), at(60)); n != 0 || when != nil {
		t.Error("nobody", n, when)
	}
	// one goes away just when another arrives: they were never together
	if n, when := mostTogether([]model.Listener{who(-30, 20), who(20, 40), who(30, 0)}, at(0), at(60)); n != 2 || !when.Equal(at(30)) {
		t.Error(n, when)
	}
	if n, when := mostTogether([]model.Listener{who(-30, 0), who(-10, 5)}, at(0), at(60)); n != 2 || !when.Equal(at(0)) {
		t.Error("they were there before it began", n, when)
	}
}

func TestShiftSongs(t *testing.T) {
	h := func(title, artist string) model.SongHistory { return model.SongHistory{Title: title, Artist: artist} }
	l, n := shiftSongs([]model.SongHistory{h("Live", "Ada"), h("One", "X"), h("One", "X"), h("Live", "Ada"), h("One", "X"), h("", "Y"), h("Two", "Z")}, "Live", "Ada")
	if n != 2 || len(l) != 2 || l[0].Title != "One" || l[1].Title != "Two" {
		t.Error("the name of the host is not a track, and a title sent twice is one", n, l)
	}
	many := make([]model.SongHistory, shiftTracks+50)
	for i := range many {
		many[i] = h(utoa(uint(i+1)), "X")
	}
	if l, n = shiftSongs(many, "Live", "Ada"); n != shiftTracks+50 || len(l) != shiftTracks {
		t.Error("the list is cut, the number is not", n, len(l))
	}
}
