package core

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

// While the station sleeps its schedule goes on, one track after the other, each at its time.
func TestNap(t *testing.T) {
	a, e := trial(t)
	music := &model.Playlist{StationID: e.id, Name: "Music", IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderSequential, Weight: 3}
	a.DB.Create(music)
	d, err := a.Driver(e.Station().MediaStorageID)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "x")
	os.WriteFile(file, []byte("x"), 0o600)
	for i, m := range e.music(t, 30, 200) {
		if err := d.Put(m.Path, file); err != nil {
			t.Fatal(err)
		}
		a.DB.Create(&model.PlaylistMedia{PlaylistID: music.ID, MediaID: m.ID, Position: i + 1, Pending: true})
	}
	n := &nap{e: e}
	ready := func(what string) {
		t.Helper()
		for range 200 {
			if x, _ := n.command("openregia.prepared"); x == "1" {
				return
			}
			n.goOn()
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no track is ready:", what)
	}
	ready("at first")
	n.goOn()
	first := n.on
	if first == nil || e.now == nil || e.now.QID != first.q.ID {
		t.Fatalf("the first track is not on: %+v, %+v", first, e.now)
	}
	ready("after the first")
	if n.goOn(); n.on != first {
		t.Fatal("the track has changed before its end")
	}
	first.at = first.at.Add(-first.ends(e).Sub(first.at) - time.Second)
	end := first.ends(e)
	if n.goOn(); n.on == first || !n.on.at.Equal(end) || n.was != first {
		t.Fatalf("the second begins at %v, not where the first ends, %v", n.on.at, end)
	}
	ready("after the second")
	was := n.on
	if _, err := n.command("openregia.skip"); err != nil || n.on == was {
		t.Fatal("skipping does nothing")
	}
	ready("after a skip")
	n.command("openregia.remote_3_on")
	n.on.at = n.on.at.Add(-time.Hour)
	if was = n.on; func() bool { n.goOn(); return n.on != was }() {
		t.Fatal("a track has begun under a stream from outside")
	}
	if _, err := n.command("openregia.live"); err == nil {
		t.Fatal("it answers what it cannot do")
	}
	if e.now == nil || e.now.QID != n.on.q.ID {
		t.Fatalf("people read %+v, and it is %+v", e.now, n.on)
	}
}

func TestKeepsAwake(t *testing.T) {
	a, e := trial(t)
	is := func(want ...string) {
		t.Helper()
		if why, err := e.readDuties(); err != nil || !slices.Equal(why, want) {
			t.Fatalf("%v, %v: not %v", why, err, want)
		}
	}
	is()
	relay := &model.Relay{StationID: e.id, SourceHost: "radio.example.com", EnableAutodj: true}
	a.DB.Create(relay)
	is("relays")
	a.DB.Delete(relay)
	spot := e.music(t, 1, 30)[0]
	ad := &model.Campaign{StationID: e.id, Name: "Bakery", IsEnabled: true, Spots: []uint{spot.ID}, PerDay: 2}
	if err := a.DB.Create(ad).Error; err != nil {
		t.Fatal(err)
	}
	is("sponsors")
	for range 2 {
		a.DB.Create(&model.SongHistory{StationID: e.id, CampaignID: &ad.ID, StartedAt: time.Now()})
	}
	is()
}
