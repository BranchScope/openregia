package core

import (
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestWhyHoles(t *testing.T) {
	calm := model.Vital{CPU: 40, Stolen: 3}
	with := func(f func(*model.Vital)) model.Vital { v := calm; f(&v); return v }
	hole := with(func(v *model.Vital) { v.Holes = 1 })
	slow := with(func(v *model.Vital) { v.Holes, v.Stuck = 1, 7.3 })
	full := with(func(v *model.Vital) { v.Holes, v.CPU = 1, 92 })
	taken := with(func(v *model.Vital) { v.Holes, v.Stolen = 1, 22 })
	before := with(func(v *model.Vital) { v.Stuck = 4 }) // the disk stopped at the end of a look, the sound came back in the next one
	for _, c := range []struct {
		name string
		l    []model.Vital
		n    int64
		says string
	}{
		{"nothing", []model.Vital{calm, calm}, 0, ""},
		{"the disk", []model.Vital{calm, slow, calm, slow, calm, hole}, 3, "the_disk_of"},
		{"the disk, a moment before", []model.Vital{before, hole, calm, before, hole}, 2, "the_disk_of"},
		{"the processor", []model.Vital{full, calm, taken, calm, hole}, 3, "the_processor_had"},
		{"something else", []model.Vital{hole, calm, hole, slow, hole}, 4, "look_at_the_logs"},
		{"a disk that works hard hurts nobody", []model.Vital{with(func(v *model.Vital) { v.Stuck = 9 }), calm, hole, hole, hole}, 3, "look_at_the_logs"},
	} {
		n, why := whyHoles(c.l)
		if n != c.n || !strings.Contains(why, c.says) {
			t.Errorf("%s: %d, %s", c.name, n, why)
		}
	}
}

func TestStuck(t *testing.T) {
	now := time.Now()
	var l leaving
	if l.stuck(now) != 0 {
		t.Error("nothing is waiting")
	}
	l.failed = map[leftover]time.Time{{1, 1, "video", "a"}: now.Add(-time.Minute), {1, 2, "video", "b"}: now.Add(-time.Hour)}
	if n := l.stuck(now); n != 1 {
		t.Error(n)
	}
}
