package api

import (
	"sync"
	"sync/atomic"
	"testing"
)

// Many small deletions at once are many tracks too: together they stay under the number that takes a second person.
func TestTallyOfManyAtOnce(t *testing.T) {
	for range 2000 {
		var l tally
		var gone atomic.Int64
		var all sync.WaitGroup
		start := make(chan struct{})
		for range 16 {
			all.Go(func() {
				<-start
				if l.take("1-1", 10, 50) {
					gone.Add(10)
				}
			})
		}
		close(start)
		all.Wait()
		if n := gone.Load(); n != 40 {
			t.Fatalf("%d tracks went away with one yes, where 50 take two", n)
		}
		if l.take("1-1", 10, 50) || !l.take("2-1", 10, 50) {
			t.Fatal("each person has a count of their own")
		}
	}
}
