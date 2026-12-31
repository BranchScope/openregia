package api

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestWhereItIs(t *testing.T) {
	item := func(s string) model.RundownItem { return model.RundownItem{Kind: "talk", Title: s} }
	list := func(s ...string) (l []model.RundownItem) {
		for _, x := range s {
			l = append(l, item(x))
		}
		return l
	}
	now := time.Now()
	old := &model.Rundown{Items: list("hello", "news", "guest", "bye"), Index: 2, StartedAt: &now}
	for _, c := range []struct {
		items []model.RundownItem
		want  int
	}{
		{list("hello", "news", "guest", "bye"), 2},
		{list("hello", "weather", "news", "guest", "bye"), 3},
		{list("guest", "bye"), 0},
		{list("guest", "hello", "news", "guest", "bye"), 3},
		{list("hello", "news", "the mayor", "bye"), 2},
		{list("hello"), 0},
		{nil, 0},
	} {
		if n := whereItIs(old, c.items); n != c.want {
			t.Errorf("%v: %d instead of %d", c.items, n, c.want)
		}
	}
	old.StartedAt = nil
	if whereItIs(old, list("guest")) != 0 {
		t.Error("the show has not begun")
	}
}
