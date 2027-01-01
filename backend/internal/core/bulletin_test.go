package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestBulletinDue(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	p := &model.BulletinPlan{Day: 5, Hour: 10} // Fridays
	at := func(day, hour int) time.Time { return time.Date(2027, 3, day, hour, 0, 0, 0, rome) }
	for _, x := range []struct{ now, due time.Time }{
		{at(1, 9), at(5, 10)},
		{at(5, 9), at(5, 10)},
		{at(5, 11), at(5, 10)}, // the server was off at ten: it still leaves
		{at(7, 9), at(5, 10)},
		{at(7, 10), at(12, 10)}, // later than two days it does not
		{at(27, 12), at(26, 10)},
		{at(29, 0), at(33, 10)}, // the clocks changed on the 28th
	} {
		if d := bulletinDue(x.now, p); !d.Equal(x.due) || d.Hour() != 10 {
			t.Errorf("at %s: %s instead of %s", x.now, d, x.due)
		}
	}
}
