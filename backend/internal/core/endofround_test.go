package core

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"openregia/internal/model"
)

// At the end of a round only tracks of one artist may be left: who listens must not hear them one after the other.
func TestTheSameArtistAtTheEndOfARound(t *testing.T) {
	now := at("2026-03-02 00:00")
	for name, groups := range map[string][]model.RotationGroup{"a rotation by age": bigStation, "no rotation": nil} {
		for seed := range 8 {
			var rows []*draftRow
			for i := range uint(30) { // eight artists: six new tracks, and twenty-four of many years ago
				weeks := 400
				if i < 6 {
					weeks = 0
				}
				rows = append(rows, &draftRow{Pending: true, ShufflePos: int(i*7919+uint(seed)*104729) % 10007, Item: plItem{RowID: i + 1, MediaID: i + 1, SongID: fmt.Sprint("s", i), Title: fmt.Sprint("T", i), Artist: fmt.Sprint("A", i%8), Length: 45, Since: now.AddDate(0, 0, -7*weeks-1), Energy: -1}})
			}
			p, d := station(now, groups, map[uint][]*draftRow{1: rows}, shuffledList(1))
			p.rnd, d.rnd = rand.New(rand.NewSource(int64(seed))), rand.New(rand.NewSource(int64(seed)+1000))
			p.dup = 10 * time.Minute
			l := playDays(t, p, d, now, 1)
			plays, twice := map[uint]int{}, 0
			for i, x := range l {
				if plays[x.media]++; i > 0 && l[i-1].Artists[0] == x.Artists[0] {
					twice++
				}
			}
			if twice > 0 {
				t.Errorf("%s, seed %d: the same artist twice in a row %d times out of %d", name, seed, twice, len(l))
			}
			if groups == nil { // and the round stays fair
				low, high := len(l), 0
				for _, n := range plays {
					low, high = min(low, n), max(high, n)
				}
				if len(plays) != 30 || high-low > high/10+1 {
					t.Errorf("%s, seed %d: from %d to %d plays", name, seed, low, high)
				}
			}
		}
	}
}
