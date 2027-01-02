package video

import (
	"context"
	"testing"
)

// Who makes the sound may still have a moment in hand when the video ends: it must not reach a trail that is closed.
func TestTrailAfterTheEnd(t *testing.T) {
	l := newTrail()
	l.add(tick{})
	l.end()
	l.add(tick{})
	l.end()
	if n := l.next(); n != 1 {
		t.Errorf("%d moments, and one was given", n)
	}
	l.follow(context.Background(), 0, func(int64, tick) bool { t.Error("a trail that is over hands out nothing"); return false })
}
