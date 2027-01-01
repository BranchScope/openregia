package rtc

import (
	"testing"
	"time"
)

// A program that stays on air for a day: the number in its packets starts again from zero every thirteen hours.
func TestClockGoesOnForDays(t *testing.T) {
	c := clock{rate: 90000, begun: true, first: 4_000_000_000, last: 4_000_000_000}
	ts := c.first
	for i := range 30 * 3600 {
		if i%10 == 0 { // one that comes late
			c.at(ts - 3000)
		}
		if at := c.at(ts); at != time.Duration(i)*time.Second {
			t.Fatalf("after %v it says %v", time.Duration(i)*time.Second, at)
		}
		ts += 90000
	}
}
