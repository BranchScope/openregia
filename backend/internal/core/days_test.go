package core

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func TestListenedDay(t *testing.T) {
	from := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	at := from.UnixMilli()
	d := &Listened{From: from, To: from.AddDate(0, 0, 1), Seconds: 1234.5,
		People: []uint64{7, math.MaxUint64, 0},
		Parts: []ListenedPart{{Country: "IT", City: "Forlì, IT", Client: "Chrome", OS: "Android", Device: "mobile", Mount: "radio.mp3", Lat: 442, Lon: -1205, Began: 3, Carried: 1, Seconds: 1000.25, Who: []int32{0, 2}},
			{Device: "speaker", Began: 300, Seconds: 234.25, Who: []int32{1}}},
		Spans: []ListenedSpan{{Who: 0, At: at - 5000, End: at + 1}, {Who: 2, Began: true, At: at, End: at}, {Who: 1, Began: true, At: at + 90000, End: math.MaxInt64}, {Who: 0, Began: true, At: at + 7, End: at + 1e9}},
		open:  []uint{42}}
	m := d.pack(3)
	if got := unpacked(m); !reflect.DeepEqual(got, d) {
		t.Errorf("a day is not the same when it comes back:\n%+v\n%+v", d, got)
	}
	m.Spans = nil
	if got := unpacked(m); got == nil || len(got.Spans) != 0 || len(got.Parts) != 2 {
		t.Error("a day without what was not asked for")
	}
	for _, spoil := range []func(){func() { m.People = m.People[:5] }, func() { m.People = nil }, func() { m.People = append([]byte{dayFormat + 1}, m.People...) }} {
		m = d.pack(3)
		if spoil(); unpacked(m) != nil {
			t.Error("a damaged day was taken for a good one")
		}
	}
	m = d.pack(3)
	m.Parts = m.Parts[:20]
	if unpacked(m) != nil {
		t.Error("half a day was taken for a whole one")
	}
}

func TestWholeDay(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip(err)
	}
	day := time.Date(2026, 10, 25, 0, 0, 0, 0, rome) // it has 25 hours
	if x := (dayPart{day, midnight(day, 1)}); !x.whole(rome) || x.to.Sub(x.from) != 25*time.Hour {
		t.Error("the day when the clocks go back")
	}
	if (dayPart{day, day.Add(24 * time.Hour)}).whole(rome) || (dayPart{day.Add(time.Hour), midnight(day, 1)}).whole(rome) || (dayPart{day, midnight(day, 1)}).whole(time.UTC) {
		t.Error("a part of a day was taken for a whole one")
	}
	now := time.Now().In(rome)
	if (dayPart{midnight(now, 0), midnight(now, 1)}).whole(rome) {
		t.Error("today is not over")
	}
}
