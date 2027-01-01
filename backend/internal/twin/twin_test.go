package twin

import (
	"math/rand/v2"
	"runtime"
	"slices"
	"testing"
	"time"
)

// tune makes up the fingerprint of a song: neighbors differ by a few bits, as in the real ones.
func tune(seed uint64, n int) []uint32 {
	r := rand.New(rand.NewPCG(seed, 7))
	p, v := make([]uint32, n), r.Uint32()
	for i := range p {
		for range r.IntN(7) {
			v ^= 1 << r.IntN(32)
		}
		p[i] = v
	}
	return p
}

// again is the same recording through another encoder: a few bits out of a hundred are wrong.
func again(p []uint32, wrong float64, seed uint64) []uint32 {
	r := rand.New(rand.NewPCG(seed, 9))
	q := slices.Clone(p)
	for i := range q {
		for b := range 32 {
			if r.Float64() < wrong {
				q[i] ^= 1 << b
			}
		}
	}
	return q
}

func sound(p []uint32) Sound { l := float64(len(p))*Step + span; return Sound{p, 0, l, l} }

func TestCompare(t *testing.T) {
	a := tune(1, 1600)
	noise := func(n int) []uint32 { return again(tune(99, n), 0.5, 3) }
	cut := func(n int) float64 { return float64(n) * Step }
	for _, x := range []struct {
		name               string
		b                  []uint32
		same, alike        bool
		shift, lacks, more float64
	}{
		{"another encoder", again(a, 0.05, 1), true, false, 0, 0, 0},
		{"without the first 3 seconds", again(a[24:], 0.03, 1), true, false, -cut(24), 0, cut(24)},
		{"without the last 6", again(a[:1550], 0.03, 1), true, false, 0, 0, cut(50)},
		{"without a whole minute", again(a[500:], 0.01, 1), false, true, -cut(500), 0, cut(500)},
		{"a piece cut out in the middle", slices.Concat(a[:700], a[950:]), false, true, 0, 0, 0},
		{"another ending", slices.Concat(a[:1200], noise(400)), false, true, 0, 0, 0},
		{"a word covered", slices.Concat(a[:600], noise(14), a[614:]), false, true, 0, 0, 0},
		{"another song", tune(2, 1600), false, false, 0, 0, 0},
		{"a few seconds of it", a[100:110], false, false, 0, 0, 0},
	} {
		m := Compare(sound(a), sound(x.b))
		if m.Same != x.same || m.Alike != x.alike {
			t.Errorf("%s: %+v", x.name, m)
		}
		if near := func(a, b float64) bool { return a-b < 0.2 && b-a < 0.2 }; x.same && !(near(m.Shift, x.shift) && near(m.Lacks, x.lacks) && near(m.More, x.more)) {
			t.Errorf("%s: %+v instead of %v %v %v", x.name, m, x.shift, x.lacks, x.more)
		}
		if back := Compare(sound(x.b), sound(a)); back.Same != m.Same || back.Alike != m.Alike || back.Same && (back.Lacks != m.More || back.More != m.Lacks) {
			t.Errorf("%s, the other way round: %+v, %+v", x.name, m, back)
		}
	}
	if m := Compare(sound(a), sound(slices.Concat(a[:500], a[900:]))); m.Odd < cut(480) || m.Odd > cut(530) { // the longer part is the second one
		t.Errorf("they part at %.1f s", m.Odd)
	}
	// Five seconds of silence first, and the end that fades out earlier because it is quieter.
	b := Sound{slices.Concat(make([]uint32, 40), again(a, 0.02, 2)), cut(40), 0, 0}
	b.Long = float64(len(b.Print))*Step + span
	b.To = b.Long - 4
	if m := Compare(sound(a), b); !m.Same || m.Lacks != 0 || m.More != 0 || m.Shift < cut(39) || m.Shift > cut(41) {
		t.Errorf("silence first: %+v", m)
	}
	// A song that goes round and round fits in more than one place.
	loop := slices.Concat(a[:400], a[:400], a[:400], a[:300])
	if m := Compare(sound(loop), sound(again(loop, 0.06, 4))); !m.Same || m.Shift != 0 {
		t.Errorf("a loop: %+v", m)
	}
}

func TestMarks(t *testing.T) {
	a := tune(3, 1500)
	x, y := sound(a).Marks(), sound(again(a[200:], 0.02, 1)).Marks()
	in := 0
	for _, v := range x {
		in += min(1, len(slices.DeleteFunc(slices.Clone(y), func(w uint32) bool { return v != w })))
	}
	if len(x) != marks || in < 5 {
		t.Errorf("%d marks, %d in common", len(x), in)
	}
	for name, p := range map[string][]uint32{"silence": make([]uint32, 900), "a tone": slices.Repeat([]uint32{1, 2, 3, 4}, 300), "a click": a[:5]} {
		if sound(p).Marks() != nil {
			t.Errorf("%s looks like something", name)
		}
	}
	if p := Unpack(Pack(a)); !slices.Equal(p, a) {
		t.Error("packing changes it")
	}
}

func TestPairs(t *testing.T) {
	var list [][]uint32
	for i := range 40 {
		list = append(list, sound(tune(uint64(i), 800)).Marks())
	}
	list[30] = list[3]
	for i := range list {
		list[i] = append([]uint32{77, 78}, list[i]...)
	}
	for range crowd { // two numbers that everybody has say nothing
		list = append(list, []uint32{77, 78})
	}
	find := func(fresh func(int) bool) (out [][2]int) {
		Pairs(list, fresh, func(a, b int) { out = append(out, [2]int{a, b}) })
		return
	}
	if got := find(func(int) bool { return true }); len(got) != 1 || got[0] != [2]int{3, 30} {
		t.Errorf("all of them: %v", got)
	}
	if got := find(func(i int) bool { return i == 30 }); len(got) != 1 || got[0] != [2]int{30, 3} {
		t.Errorf("a new one: %v", got)
	}
	if got := find(func(i int) bool { return i == 5 }); len(got) != 0 {
		t.Errorf("a new one that is alone: %v", got)
	}
}

// A large library: 50,000 tracks, one in ten there twice.
func TestLargeLibrary(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	const n = 50_000
	make1 := func(i int) Sound {
		if i%10 == 9 {
			return sound(again(tune(uint64(i-1), 1600), 0.03, uint64(i)))
		}
		return sound(tune(uint64(i), 1600))
	}
	list := make([][]uint32, n)
	for i := range list {
		list[i] = slices.Clone(make1(i).Marks())
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start, pairs := time.Now(), [][2]int{}
	Pairs(list, func(int) bool { return true }, func(a, b int) { pairs = append(pairs, [2]int{a, b}) })
	search := time.Since(start)
	runtime.ReadMemStats(&after)
	found, compare := 0, time.Duration(0)
	for _, p := range pairs {
		a, b := make1(p[0]), make1(p[1])
		start = time.Now()
		if Compare(a, b).Same {
			found++
			if p[0]/10 != p[1]/10 || p[0]%10 != 8 {
				t.Errorf("%v are not the same", p)
			}
		}
		compare += time.Since(start)
	}
	t.Logf("%d tracks: %d pairs to compare found in %v with %d MB, compared in %v", n, len(pairs), search, (after.TotalAlloc-before.TotalAlloc)>>20, compare)
	if found < n/10*999/1000 {
		t.Errorf("%d doubles out of %d", found, n/10)
	}
}
