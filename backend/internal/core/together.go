package core

import (
	"math"
	"regexp"
	"strconv"
	"sync"
	"time"

	"openregia/internal/model"
)

// Together is what the devices that opened the same link need to play the same instant. Times are in milliseconds.
type Together struct {
	Line    float64                    `json:"line"` // when the first sample of the broadcast is heard: the others follow from it
	Next    float64                    `json:"next"` // the line from then on
	From    float64                    `json:"from"`
	Behind  float64                    `json:"behind"` // the studio
	Devices int                        `json:"devices"`
	Rate    int                        `json:"rate"`   // samples a second
	Long    int64                      `json:"long"`   // samples in a piece
	Places  map[string]map[int64]int64 `json:"places"` // of the pieces that are not where their number says
}

type circle struct {
	line, next, from float64
	seen             map[string]float64
}

type lounges struct {
	mu  sync.Mutex
	all map[string]*circle
}

const (
	roomsMost   = 2000
	devicesMost = 100
	awayAfter   = 20_000.0
	behindMost  = 20_000.0
	notice      = 12_000.0 // everybody asks more often than this, so they all move at the same time
)

var TogetherCode = regexp.MustCompile(`^[a-z0-9]{4,12}$`)

// Together takes note of a device. ready: the earliest line with which it would have had every piece in time. Zero: it does not
// know yet.
func (a *App) Together(st *model.Station, code, device string, ready float64) *Together {
	h := a.Engine(st.ID).hls.Load()
	if h == nil {
		return nil
	}
	began, ok := h.Began()
	if !ok {
		return nil
	}
	hz := a.Engine(st.ID).hz()
	long := h.Long()
	r := a.lounges.meet(strconv.Itoa(int(st.ID))+"|"+code, device, began, began+hz.Sec(long)*1000+2000, ready, float64(time.Now().UnixMicro())/1000)
	if r != nil {
		r.Rate, r.Long, r.Places = hz.Num(), long, h.Places()
	}
	return r
}

func (x *lounges) meet(key, device string, began, least, ready, now float64) *Together {
	x.mu.Lock()
	defer x.mu.Unlock()
	r := x.all[key]
	if r == nil || r.count(now) == 0 { // everybody left: whoever comes now does not wait for who was slow before
		for k, o := range x.all {
			if o.count(now) == 0 {
				delete(x.all, k)
			}
		}
		if len(x.all) >= roomsMost {
			return nil
		}
		if x.all == nil {
			x.all = map[string]*circle{}
		}
		r = &circle{line: least, next: least, seen: map[string]float64{}}
		x.all[key] = r
	}
	if n := r.count(now); n >= devicesMost && r.seen[device] == 0 {
		return nil
	}
	r.seen[device] = now
	if now >= r.from {
		r.line = r.next
		want := r.next
		if ready > r.next {
			want = math.Min(ready+300, math.Max(began+behindMost, r.next))
		}
		if least > want+150 || want > began+behindMost+5000 { // the sound stopped for a while, or the broadcast began again
			want = least
		}
		if want != r.next {
			r.next, r.from = want, now+notice
			if math.Abs(r.next-r.line) > 30_000 {
				r.line, r.from = want, now
			}
		}
	}
	return &Together{Line: r.line, Next: r.next, From: r.from, Behind: r.next - began, Devices: len(r.seen)}
}

// count forgets the devices that went away.
func (r *circle) count(now float64) int {
	for k, at := range r.seen {
		if now-at > awayAfter {
			delete(r.seen, k)
		}
	}
	return len(r.seen)
}
