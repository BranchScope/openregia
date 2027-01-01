package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestBoardDue(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse("2006-01-02 15:04", s); return v }
	done := at("2027-01-02 10:00")
	for _, x := range []struct {
		item model.BoardItem
		now  string
		want bool
	}{
		{model.BoardItem{}, "2027-01-05 10:00", false},
		{model.BoardItem{Day: "2027-01-05"}, "2027-01-04 23:59", false},
		{model.BoardItem{Day: "2027-01-05"}, "2027-01-05 08:59", false},
		{model.BoardItem{Day: "2027-01-05"}, "2027-01-05 09:00", true},
		{model.BoardItem{Day: "2027-01-05"}, "2027-01-06 03:00", true}, // the server was off
		{model.BoardItem{Day: "2027-01-05", Reminded: "2027-01-05"}, "2027-01-06 10:00", false},
		{model.BoardItem{Day: "2027-01-09", Reminded: "2027-01-05"}, "2027-01-09 10:00", true}, // put off
		{model.BoardItem{Day: "2027-01-05", DoneAt: &done}, "2027-01-05 10:00", false},
	} {
		if got := boardDue(&x.item, at(x.now)); got != x.want {
			t.Errorf("%+v at %s: %v", x.item, x.now, got)
		}
	}
}

func TestNextTurn(t *testing.T) {
	now := time.Date(2027, 1, 5, 18, 30, 0, 0, time.UTC)
	l := []Turn{{Start: now.Add(-30 * time.Minute), DJ: 1}, {Start: now.Add(30 * time.Minute), DJ: 2}, {Start: now.Add(time.Hour), DJ: 3}}
	if x := nextTurn(l, now, nil); x == nil || x.DJ != 2 {
		t.Error("who is on air hands over to the one after", x)
	}
	if x := nextTurn(l, now, []uint{2}); x == nil || x.DJ != 3 {
		t.Error("nobody hands over to themselves", x)
	}
	if nextTurn(l[:1], now, nil) != nil || nextTurn(l[:2], now, []uint{2}) != nil {
		t.Error("nobody comes next")
	}
}

func TestOfAccount(t *testing.T) {
	for name, want := range map[string]uint{"studio-12": 12, "studio-anna": 0, "anna": 0, "12": 0} {
		if got := ofAccount(&model.Streamer{Username: name}); got != want {
			t.Errorf("%s: %d", name, got)
		}
	}
}
