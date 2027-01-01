package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

// What the test channel plays, and what it does not take.
func TestChannel(t *testing.T) {
	a, e := trial(t)
	list := func(name string, ms []model.Media) *model.Playlist {
		p := &model.Playlist{StationID: e.id, Name: name, IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential}
		a.DB.Create(p)
		for i, m := range ms {
			a.DB.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID, Position: i + 1})
		}
		return p
	}
	ms := e.music(t, 5, 200)
	x, y := list("X", ms[:3]), list("Y", ms[3:])
	both := &model.Playlist{StationID: e.id, Name: "Both", Source: model.SourceGroup, Members: []model.GroupMember{{PlaylistID: x.ID, Count: 2}, {PlaylistID: y.ID, Count: 1}}}
	away := &model.Playlist{StationID: e.id, Name: "Away", Source: model.SourceRemote}
	a.DB.Create(both)
	a.DB.Create(away)
	open := func(w ChannelWish) (*Channel, error) { return e.OpenChannel(context.Background(), w) }
	c, err := open(ChannelWish{Kind: "playlist", Playlist: both.ID, Hours: 1})
	if err != nil {
		t.Fatal(err)
	}
	for i, k := range []int{0, 1, 3, 2, 0, 4, 1, 2, 3} { // two of the first, one of the second
		if c.tracks[i].m.ID != ms[k].ID {
			t.Fatalf("track %d is %d, not %d", i, c.tracks[i].m.ID, ms[k].ID)
		}
	}
	if e.Channel() != c {
		t.Fatal("it is not the one that is open")
	}
	for what, w := range map[string]ChannelWish{
		"a stream from outside": {Kind: "playlist", Playlist: away.ID, Hours: 1},
		"another station":       {Kind: "playlist", Playlist: 999999, Hours: 1},
		"for ever":              {Kind: "playlist", Playlist: x.ID, Hours: 1000},
		"a sound that is not":   {Kind: "playlist", Playlist: x.ID, Hours: 1, Sound: "stereotool"},
	} {
		if _, err := open(w); err == nil {
			t.Error("accepted:", what)
		}
	}
	if e.Channel() != c {
		t.Fatal("what was refused closed the one that was open")
	}
	d, err := open(ChannelWish{Kind: "playlist", Playlist: x.ID, Hours: 1, Sound: "soft"})
	if err != nil || d.Code == c.Code || e.Channel() != d || d.set.Processing != "soft" {
		t.Fatal("the new one does not take the place of the old one", err)
	}
	if _, _, err := c.enter(); err == nil {
		t.Error("somebody came into the old one")
	}
	d.Until = time.Now()
	if e.Channel() != nil {
		t.Error("open after its time")
	}
	d.Close()
	d.Close()
	if s := d.State(); s.Listeners != 0 || !strings.HasSuffix(s.Path, d.Code) {
		t.Errorf("state %+v", s)
	}
}
