package core

import (
	"cmp"
	"math/rand"
	"reflect"
	"slices"
	"testing"
	"time"

	"openregia/internal/model"
)

// slowPending says the same in the plain way: it puts all the tracks in order, and takes the first ones.
func slowPending(d *drafted, pl *model.Playlist, limit int, w want) (out []plItem) {
	rows := d.rows[pl.ID]
	if pl.Order == model.OrderRandom {
		for _, i := range d.rnd.Perm(len(rows)) {
			if w.fits(rows[i].Item) {
				out = append(out, rows[i].Item)
			}
		}
	} else {
		for _, r := range rows {
			if r.Pending && w.fits(r.Item) {
				out = append(out, r.Item)
			}
		}
	}
	if w.high > 0 {
		slices.SortStableFunc(out, func(a, b plItem) int { return cmp.Compare(min(b.Energy, 0), min(a.Energy, 0)) })
	} else if w.near > 0 {
		slices.SortStableFunc(out, func(a, b plItem) int { return cmp.Compare(w.distance(a), w.distance(b)) })
	}
	return out[:min(limit, len(out))]
}

func bigDraft(n int, seed int64) *drafted {
	rnd := rand.New(rand.NewSource(seed))
	d := &drafted{rows: map[uint][]*draftRow{}, byID: map[uint]*draftRow{}, rnd: rnd}
	for i := range n {
		e := float64(rnd.Intn(1010))/10 - 1
		if e < 3 {
			e = -1
		}
		r := &draftRow{Item: plItem{RowID: uint(i + 1), MediaID: uint(i + 1), Energy: e, Since: time.Unix(int64(rnd.Intn(1000)), 0)}, PlaylistID: 1, ShufflePos: rnd.Int(), Pending: rnd.Intn(4) > 0}
		d.rows[1], d.byID[r.Item.RowID] = append(d.rows[1], r), r
	}
	d.sort(&model.Playlist{ID: 1, Order: model.OrderShuffle})
	return d
}

func TestPendingIsTheSameAsTheSlowWay(t *testing.T) {
	for seed := range int64(40) {
		for _, n := range []int{0, 1, 7, 300} {
			for _, order := range []string{model.OrderRandom, model.OrderShuffle} {
				for _, w := range []want{{}, {until: time.Unix(500, 0)}, {low: 20, high: 60}, {near: 55.5}, {near: 3, until: time.Unix(700, 0)}, {low: 90, high: 100, near: 95}} {
					for _, limit := range []int{1, 5, 200} {
						pl := &model.Playlist{ID: 1, Order: order}
						a, b := bigDraft(n, seed), bigDraft(n, seed)
						got, should := a.Pending(pl, limit, w), slowPending(b, pl, limit, w)
						if len(got)+len(should) > 0 && !reflect.DeepEqual(got, should) {
							t.Fatalf("seed %d, %d tracks, %s, %+v, limit %d: %v, not %v", seed, n, order, w, limit, got, should)
						}
					}
				}
			}
		}
	}
}

func BenchmarkPending(b *testing.B) {
	d, pl := bigDraft(100_000, 1), &model.Playlist{ID: 1, Order: model.OrderShuffle}
	for name, w := range map[string]want{"plain": {}, "near": {near: 50}} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				d.Pending(pl, 200, w)
			}
		})
		b.Run(name+"/slow", func(b *testing.B) {
			for b.Loop() {
				slowPending(d, pl, 200, w)
			}
		})
	}
}
