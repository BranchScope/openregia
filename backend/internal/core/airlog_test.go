package core

import (
	"bytes"
	"os"
	"testing"
	"time"

	"openregia/internal/model"
)

type sink struct{ bytes.Buffer }

func (*sink) Close() error { return nil }

// The sound in the record is always where the clock says, whatever happened on the way.
func TestTape(t *testing.T) {
	a, e := trial(t)
	zero := time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC)
	fresh := func() (*tape, *sink) {
		p := &model.AirPart{StationID: e.id, Begins: zero, Ends: zero, Open: true, Holes: []model.AirHole{}}
		a.DB.Create(p)
		s := &sink{}
		return &tape{e: e, part: p, in: s, turn: zero.Add(time.Hour)}, s
	}
	const tenth = sampleRate / 10
	said := bytes.Repeat([]byte{1}, tenth*4)
	// play sends some tenths of a second, the first of which begins at from; each one comes later than it should.
	play := func(x *tape, from, n int, late time.Duration) {
		for i := range n {
			x.take(said, zero.Add(time.Duration(from+i+1)*100*time.Millisecond+late))
		}
	}
	quiet := func(s *sink) (n int) {
		for _, b := range s.Bytes() {
			if b == 0 {
				n++
			}
		}
		return n / 4
	}

	x, s := fresh()
	play(x, 0, 50, 0)
	play(x, 50, 50, 300*time.Millisecond)
	if len(x.part.Holes) != 0 || s.Len() != 100*len(said) {
		t.Fatalf("without holes: %v, %d bytes", x.part.Holes, s.Len())
	}

	x, s = fresh()
	play(x, 0, 50, 0)
	play(x, 50, 20, 2500*time.Millisecond) // the server stood still, and then everything comes at once
	play(x, 70, 30, 0)
	if len(x.part.Holes) != 0 || quiet(s) != 0 || s.Len() != 100*len(said) {
		t.Fatalf("late, but all there: %v, %d of silence, %d bytes", x.part.Holes, quiet(s), s.Len())
	}

	x, s = fresh()
	play(x, 0, 50, 0)
	play(x, 90, 50, 0)
	if h := x.part.Holes; len(h) != 1 || h[0].From.Sub(zero) != 5*time.Second || h[0].To.Sub(zero).Round(time.Millisecond) != 9*time.Second {
		t.Fatalf("four seconds are missing: %v", h)
	}
	if got := x.now().Sub(zero).Round(time.Millisecond); got != 14*time.Second || quiet(s) != 4*sampleRate || !bytes.Equal(s.Bytes()[9*sampleRate*4:][:len(said)], said) {
		t.Fatalf("the sound is not where the clock says: %v, %d of silence", got, quiet(s))
	}
	var kept model.AirPart
	if a.DB.First(&kept, x.part.ID); len(kept.Holes) != 1 {
		t.Fatalf("the hole was not written down: %+v", kept)
	}
}

func TestAirHoles(t *testing.T) {
	zero := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	at := func(m float64) time.Time { return zero.Add(time.Duration(m * float64(time.Minute))) }
	parts := []model.AirPart{
		{Begins: at(-10), Ends: at(60), Holes: []model.AirHole{{From: at(-5), To: at(-4)}, {From: at(30), To: at(31)}}},
		{Begins: at(60), Ends: at(90)},
		{Begins: at(90.01), Ends: at(120)},
		{Begins: at(125), Ends: at(180)},
	}
	got := AirHoles(parts, at(0), at(200))
	want := []model.AirHole{{From: at(30), To: at(31)}, {From: at(120), To: at(125)}, {From: at(180), To: at(200)}}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%v, not %v", got[i], want[i])
		}
	}
	if got := AirHoles(nil, at(0), at(5)); len(got) != 1 {
		t.Errorf("with nothing: %v", got)
	}
}

// What is too old goes, and the rest stays.
func TestOldAir(t *testing.T) {
	a, e := trial(t)
	st := e.Station()
	a.DB.Model(&st).Select("AirLog").Updates(&model.Station{AirLog: model.AirLog{Days: 7}})
	e.Reload()
	now := time.Now()
	var files []string
	for _, days := range []int{9, 8, 3} {
		f := t.TempDir() + "/x.ogg"
		os.WriteFile(f, []byte("x"), 0o600)
		files = append(files, f)
		begins := now.AddDate(0, 0, -days)
		a.DB.Create(&model.AirPart{StationID: e.id, Begins: begins, Ends: begins.Add(time.Hour), StorageID: st.RecordingsStorageID, File: f, Size: 1, Holes: []model.AirHole{}})
	}
	a.sendAir()
	var parts []model.AirPart
	a.DB.Order("id").Find(&parts)
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range parts {
		if _, err := d.Stat(p.Path); p.Path == "" || err != nil {
			t.Fatalf("it is not in the storage: %+v, %v", p, err)
		}
		if _, err := os.Stat(files[i]); err == nil {
			t.Fatal("it is still here too")
		}
	}
	a.oldAir(now)
	var left []model.AirPart
	a.DB.Find(&left)
	if len(left) != 1 || left[0].ID != parts[2].ID {
		t.Fatalf("%d are left", len(left))
	}
	if _, err := d.Stat(parts[0].Path); err == nil {
		t.Fatal("the file of an old one is still there")
	}
}
