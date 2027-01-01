package core

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// pretendYear is a year of a station that does not exist: a shape for each day, a show on Friday night, a slow growth, good and bad weeks,
// holidays as Sundays, hours that go their own way, and hours when nobody was counting.
type pretendYear struct {
	size, grows float64
	gaps        bool
	from        time.Time
	rest        map[string]bool
	r           *rand.Rand
	mean        []float64 // what there really is to guess, without the chance of the single hour
	seen        []float64
}

func newPretendYear(seed int64, size, grows float64, gaps bool) *pretendYear {
	y := &pretendYear{size: size, grows: grows, gaps: gaps, from: time.Date(2025, 1, 6, 0, 0, 0, 0, time.UTC), r: rand.New(rand.NewSource(seed)), rest: holidaysOf("IT", 2025)}
	day := []float64{.2, .12, .08, .06, .07, .15, .4, .8, 1, .95, .9, .85, .9, .85, .75, .75, .8, .95, 1.05, 1, .85, .75, .55, .35}
	week, slow := 0., 0.
	for i := range 52 * 168 {
		at := y.from.Add(time.Duration(i) * time.Hour)
		if i%168 == 0 {
			week = y.r.NormFloat64() * .07
		}
		slow = .8*slow + y.r.NormFloat64()*.1 // an odd hour is followed by another one
		d := at.Weekday()
		if y.rest[at.Format("2006-01-02")] {
			d = time.Sunday
		}
		v := day[at.Hour()]
		switch {
		case d == time.Sunday:
			v = .7*v + .25*math.Exp(-math.Pow(float64(at.Hour())-11, 2)/8)
		case d == time.Saturday:
			v *= .8
		case d == time.Friday && at.Hour() >= 21:
			v *= 2.2
		}
		v *= size * math.Exp(grows*float64(i)/168+week+slow)
		y.mean = append(y.mean, v)
		seen := 0.
		for range 6 { // the people of an hour are not those of a minute: about six different crowds
			seen += y.people(v) / 6
		}
		if gaps && (i/168%9 == 4 && i%168 > 40 && i%168 < 75 || y.r.Float64() < .01) { // the server was off for a day and a half, now and then
			seen = -1
		} else if gaps && i/168%11 == 7 && i%168 > 100 && i%168 < 108 { // a fault: nobody could hear
			seen = 0
		}
		y.seen = append(y.seen, seen)
	}
	return y
}

func (y *pretendYear) people(mean float64) float64 {
	if mean > 50 {
		return max(math.Round(mean+y.r.NormFloat64()*math.Sqrt(mean)), 0)
	}
	n, p := 0., math.Exp(-mean)
	for s, x := p, y.r.Float64(); x > s && n < 500; s += p {
		n++
		p *= mean / n
	}
	return n
}

// until is what the station knows when an hour begins.
func (y *pretendYear) until(hour int) (h *pastWeeks, rest []bool) {
	h = &pastWeeks{from: y.from.Add(time.Duration(hour) * time.Hour)}
	for w := -1; w < forecastWeeks; w++ {
		l, r := make([]float64, 168), make([]bool, 168)
		for i := range l {
			k := hour - 168*(w+1) + i
			at := y.from.Add(time.Duration(k) * time.Hour)
			r[i] = y.rest[at.Format("2006-01-02")] && at.Weekday() != time.Sunday
			if l[i] = -1; k >= 0 && k < len(y.seen) {
				l[i] = y.seen[k]
			}
		}
		if w < 0 {
			rest = r
		} else {
			h.weeks, h.rest = append(h.weeks, l), append(h.rest, r)
		}
	}
	return h, rest
}

func TestForecastOnAYear(t *testing.T) {
	for _, x := range []struct {
		name        string
		size, grows float64
		gaps        bool
		wrong       float64 // at most, in the middle
	}{
		{"small", 12, .004, false, .25},
		{"medium", 120, .01, false, .15},
		{"large", 3000, -.005, false, .15},
		{"medium with holes", 120, .01, true, .16},
		{"growing fast", 80, .04, false, .17},
	} {
		y := newPretendYear(7, x.size, x.grows, x.gaps)
		var off, naive, holiday, plain []float64
		in, all := 0, 0
		for w := 10; w < 51; w++ {
			h, rest := y.until(w*168 + 30)
			hours, _ := h.predict(rest)
			if hours == nil {
				t.Fatalf("%s: nothing at week %d", x.name, w)
			}
			for i, f := range hours {
				k := w*168 + 30 + i
				if k >= len(y.seen) || y.seen[k] < 1 || x.gaps && y.seen[k] < 1 {
					continue
				}
				e := math.Abs(f.People/y.seen[k] - 1)
				off = append(off, e)
				if was := y.seen[k-168]; was >= 0 {
					naive = append(naive, math.Abs(was/y.seen[k]-1))
				}
				if f.Holiday {
					holiday = append(holiday, e)
					plain = append(plain, math.Abs(y.seen[k-168]/y.seen[k]-1))
				}
				if all++; y.seen[k] >= f.Low-.5 && y.seen[k] <= f.High+.5 {
					in++
				}
			}
		}
		got, band := medianOf(off), float64(in)/float64(all)
		t.Logf("%-18s off by %4.1f%% in the middle (as the week before: %4.1f%%), holidays %4.1f%% (%4.1f%%), %4.1f%% inside the band", x.name, got*100, medianOf(naive)*100, medianOf(holiday)*100, medianOf(plain)*100, band*100)
		if got > x.wrong || got > medianOf(naive) {
			t.Errorf("%s: too far from the truth", x.name)
		}
		if band < .74 || band > .93 {
			t.Errorf("%s: %.0f%% inside a band made for 80%%", x.name, band*100)
		}
	}
}

func TestTooFewPeople(t *testing.T) {
	for _, size := range []float64{12, 120, 3000} {
		y := newPretendYear(3, size, .005, false)
		notices, found, faults := 0, 0, 0
		late := 0.
		var w lowWatch
		var f *Forecast
		slow := 0.
		for hour := 10 * 168; hour < 51*168; hour++ {
			if (hour-10*168)%24 == 0 || f == nil { // once an hour in the program: here once a day, which is harder
				h, rest := y.until(hour)
				hours, _ := h.predict(rest)
				f = &Forecast{Hours: hours}
			}
			broken := hour%(168*2) == 250 // every two weeks most people are cut off, for an hour, on a Wednesday morning
			told := false
			for m := range 60 {
				at := y.from.Add(time.Duration(hour)*time.Hour + time.Duration(m)*time.Minute)
				slow = .95*slow + y.r.NormFloat64()*.03
				mean := y.mean[hour] * math.Exp(slow)
				if broken {
					mean *= .15
				}
				low, _, ok := f.leastAt(at)
				if ok && w.step(at, int(y.people(mean)), low) {
					if broken {
						told = true
						late += float64(m)
					} else {
						notices++
					}
				}
			}
			if broken {
				if faults++; told {
					found++
				}
				w = lowWatch{}
			}
		}
		t.Logf("about %4.0f people: %d of %d faults told, after %.0f minutes, and %d notices for nothing in 41 weeks", size, found, faults, late/float64(max(found, 1)), notices)
		if notices > 3 || size > 50 && found < faults*9/10 {
			t.Errorf("about %.0f people: %d faults told out of %d, %d notices for nothing", size, found, faults, notices)
		}
	}
}

func TestForecastSaysNothing(t *testing.T) {
	y := newPretendYear(1, 100, 0, false)
	h, rest := y.until(3 * 168)
	if hours, _ := h.predict(rest); hours != nil {
		t.Error("it guesses after three weeks")
	}
	h, rest = y.until(5 * 168)
	if hours, _ := h.predict(rest); hours == nil {
		t.Error("it says nothing after five weeks")
	}
}

func TestHolidays(t *testing.T) {
	for _, x := range []struct{ country, day string }{{"IT", "2026-04-06"}, {"IT", "2026-10-04"}, {"US", "2026-11-26"}, {"US", "2026-05-25"}, {"GB", "2026-05-04"}, {"GB", "2026-05-25"}, {"GR", "2026-04-13"}, {"RO", "2027-05-03"}, {"DE", "2026-05-14"}, {"JP", "2027-01-11"}, {"IE", "2026-10-26"}} {
		if !holidaysOf(x.country, 2026)[x.day] && !holidaysOf(x.country, 2027)[x.day] {
			t.Errorf("%s: %s is a holiday", x.country, x.day)
		}
	}
	if n := len(holidaysOf("IT", 2027)); n != 12 {
		t.Errorf("Italy has %d holidays", n)
	}
	for zone, c := range zoneCountry {
		if _, ok := holidays[c]; !ok {
			t.Errorf("%s: no holidays for %s", zone, c)
		}
		if _, err := time.LoadLocation(zone); err != nil {
			t.Error(err)
		}
	}
}
