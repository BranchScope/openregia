package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestAdHours(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	from := time.Date(2027, 3, 22, 0, 0, 0, 0, rome) // a Monday. The clocks change on Sunday 28
	live := func(at time.Time) bool { return at.Hour() == 9 || at.Hour() == 10 && at.Minute() < 30 }
	all := adHours(from, 28, 4, []model.Campaign{
		{StartTime: 800, EndTime: 1200, PerDay: 4, Days: []int{1, 2}},
		{StartTime: 2200, EndTime: 200, PerDay: 4, StartDate: "2027-03-21", EndDate: "2027-03-22"}, // the nights of Sunday and Monday
	}, []model.Campaign{{PerDay: 24, StartDate: "2027-03-23", EndDate: "2027-03-23"}}, live)
	if x := all[0][8]; x != (adHour{room: 4, taken: 1}) {
		t.Errorf("at 8: %+v", x)
	}
	if x := all[0][9]; x != (adHour{other: 4}) {
		t.Errorf("a live show: %+v", x)
	}
	if x := all[0][10]; x.room != 2 || x.other != 2 || x.taken != 2 { // the one of 9 waits
		t.Errorf("half an hour of live show: %+v", x)
	}
	count := func(d int, of func(adHour) int) (n int) {
		for _, h := range all[d] {
			n += of(h)
		}
		return n
	}
	taken := func(h adHour) int { return h.taken }
	for d, want := range map[int]int{0: 4 + 2 + 2, 1: 4 + 2, 2: 0, 7: 4, 27: 0} { // two after midnight, two before
		if n := count(d, taken); n != want {
			t.Errorf("day %d: %d taken, not %d", d, n, want)
		}
	}
	if n := count(1, func(h adHour) int { return h.asked }); n != 24 {
		t.Errorf("%d asked", n)
	}
	if n := count(6, func(h adHour) int { return h.room }); n != 24*4-6 {
		t.Errorf("the day the clocks change: %d", n)
	}
}

func TestQuote(t *testing.T) {
	crowd := func(b model.AdBand) (float64, int) { return 42.4, 20 }
	q := &model.Quote{Customer: " Joe's Pizza ", Start: "2027-03-01", End: "2027-03-31", Until: "2027-02-28", Currency: "EUR", Discount: 10, Tax: 2200, Lines: []model.QuoteLine{
		{AdBand: model.AdBand{From: 7, To: 10, Days: []int{5, 1, 1}, Price: 333}, PerDay: 3},
		{Text: "The recording", Count: 1, AdBand: model.AdBand{Price: 5000}},
	}}
	if err := checkQuote(q, crowd); err != nil {
		t.Fatal(err)
	}
	if q.Customer != "Joe's Pizza" || q.Lines[0].Count != 9*3 || q.Lines[0].People != 42.4 { // five Mondays and four Fridays
		t.Errorf("%+v", q)
	}
	if s := SumQuote(q); s != (model.QuoteSums{Lines: 13991, Discount: 1399, Tax: 2770, Total: 15362}) {
		t.Errorf("%+v", s)
	}
	for name, change := range map[string]func(q *model.Quote){
		"no customer":      func(q *model.Quote) { q.Customer = " " },
		"backwards":        func(q *model.Quote) { q.End = "2027-02-01" },
		"years":            func(q *model.Quote) { q.End = "2029-02-01" },
		"no lines":         func(q *model.Quote) { q.Lines = nil },
		"none of the days": func(q *model.Quote) { q.Start, q.End = "2027-03-02", "2027-03-03" },
		"a bad address":    func(q *model.Quote) { q.Email = "joe" },
		"hours":            func(q *model.Quote) { q.Lines = []model.QuoteLine{{AdBand: model.AdBand{From: 10, To: 7}, PerDay: 1}} },
	} {
		x := *q
		if change(&x); checkQuote(&x, crowd) == nil {
			t.Errorf("%s: it went through", name)
		}
	}
	for _, c := range [][2]string{{"", "2027-001"}, {"2027-009", "2027-010"}, {"2026-044", "2027-001"}, {"2027-999", "2027-1000"}} {
		if n := nextNumber(c[0], 2027); n != c[1] {
			t.Errorf("after %q comes %q", c[0], n)
		}
	}
}
