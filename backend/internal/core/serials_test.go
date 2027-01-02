package core

import (
	"math"
	"testing"
	"time"

	"openregia/internal/audio"
	"openregia/internal/model"
)

// talkWith makes the measures of somebody who reads for so many minutes, with pauses of 2 seconds at these seconds.
func talkWith(minutes int, pauses ...float64) []float32 {
	l := make([]float32, minutes*60*audio.Loudness)
	for i := range l {
		l[i] = 2500 + 1500*float32(math.Sin(float64(i)/7))
		if i%430 < 25 { // a breath
			l[i] = 200
		}
	}
	for _, p := range pauses {
		for i := int(p * audio.Loudness); i < int((p+2)*audio.Loudness); i++ {
			l[i] = 12
		}
	}
	return l
}

func TestSerialCuts(t *testing.T) {
	// An hour and a half that should become three parts: there is a real pause near each third, and others where nobody needs them.
	pauses := []float64{400, 1710, 2600, 3655, 4700}
	loud := talkWith(90, pauses...)
	s := &model.Serial{Length: 5400, Minutes: 30, Quiet: keptQuiet(quietPoints(loud), 5400)}
	p := SerialDivide(s)
	if len(p) != 3 {
		t.Fatalf("%d parts, not 3: %v", len(p), p)
	}
	for i, want := range []float64{1711, 3656} {
		if math.Abs(p[i].To-want) > 1 || p[i].To != p[i+1].From {
			t.Errorf("part %d ends at %.1f, not in the pause at %.0f", i+1, p[i].To, want)
		}
	}
	if p[0].From != 0 || p[2].To != 5400 {
		t.Error("something is missing at the ends")
	}
	// A part lasts more or less what was asked, whatever that is.
	for _, m := range []int{5, 10, 20, 45} {
		s.Minutes = m
		for i, x := range SerialDivide(s) {
			if long := (x.To - x.From) / 60; long < float64(m)*0.5 || long > float64(m)*1.7 {
				t.Errorf("of %d minutes: part %d lasts %.1f", m, i+1, long)
			}
		}
	}
	// Music without a pause can be divided too.
	s = &model.Serial{Length: 3600, Minutes: 20, Quiet: keptQuiet(quietPoints(talkWith(60)), 3600)}
	if n := len(SerialDivide(s)); n != 3 {
		t.Errorf("an hour without pauses: %d parts", n)
	}
	// Something short stays whole.
	s = &model.Serial{Length: 1000, Minutes: 30, Quiet: keptQuiet(quietPoints(talkWith(16)), 1000)}
	if n := len(SerialDivide(s)); n != 1 {
		t.Errorf("a quarter of an hour: %d parts", n)
	}
}

func TestSerialChapters(t *testing.T) {
	marks := []model.SerialMark{{At: 0, Title: "One"}, {At: 600, Title: "Two"}, {At: 1750, Title: "Three"}, {At: 2300, Title: "Four"}, {At: 3500, Title: "Five"}}
	s := &model.Serial{Length: 5400, Minutes: 30, Marks: marks, Quiet: [][2]float64{{1700, 0.1}, {3600, 0.1}, {4400, 0.1}}}
	p := SerialDivide(s)
	if len(p) != 3 || p[1].From != 1750 || p[1].Title != "Three" || p[2].From != 3500 || p[0].Title != "One" {
		t.Errorf("it cuts at the chapters: %v", p)
	}
	s.Chapters = true
	if p = SerialDivide(s); len(p) != 5 || p[4].Title != "Five" || p[4].To != 5400 {
		t.Errorf("a chapter a day: %v", p)
	}
}

func TestReached(t *testing.T) {
	s := &model.Serial{Next: 1, Lead: 10, FileLength: 1810, Parts: []model.SerialPart{{To: 1700}, {From: 1700, To: 3500}, {From: 3500, To: 5000}}, Quiet: [][2]float64{{2280, 0}, {2000, 0}, {2990, 0}}}
	s.Quiet[0], s.Quiet[1] = s.Quiet[1], s.Quiet[0]
	for _, x := range []struct {
		heard float64
		next  int
		at    float64
	}{{1810, 2, 0}, {1795, 2, 0}, {605, 1, 580}, {900, 1, 884}, {12, 1, 0}, {3, 1, 0}} {
		if n, at := reached(s, x.heard); n != x.next || math.Abs(at-x.at) > 0.01 {
			t.Errorf("%.0f seconds heard: part %d from %.1f, not %d from %.1f", x.heard, n, at, x.next, x.at)
		}
	}
	s.At = 600 // it had stopped already: now only the rest is in the file
	if n, at := reached(s, 14); n != 1 || at != 600 {
		t.Errorf("it never goes back: %d %.1f", n, at)
	}
	s.Next, s.At, s.FileLength = 2, 0, 1510
	if n, _ := reached(s, 1510); n != 3 {
		t.Error("the last one")
	}
}

func TestSerialTimes(t *testing.T) {
	now := time.Date(2027, 1, 6, 21, 30, 0, 0, time.UTC) // a Wednesday
	s := &model.Serial{Time: 2100, Days: []int{1, 3}}
	l := serialTimes(s, now, 3)
	if len(l) != 3 || l[0].Day() != 11 || l[1].Day() != 13 || l[2].Day() != 18 {
		t.Errorf("Mondays and Wednesdays: %v", l)
	}
	s.Days, s.Begins = nil, "2027-02-01"
	if l = serialTimes(s, now, 2); len(l) != 2 || l[0].Month() != 2 || l[0].Day() != 1 || l[0].Hour() != 21 || l[1].Day() != 2 {
		t.Errorf("from the first of February: %v", l)
	}
	if serialTimes(s, now, 0) != nil {
		t.Error("nothing is left")
	}
}
