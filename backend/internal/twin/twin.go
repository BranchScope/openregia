// Package twin recognizes the same recording in two files from what they sound like, whatever their names, formats and volumes.
//
// The fingerprint of a file is the one of Chromaprint: a number of 32 bits for each moment, where each bit says something about
// the notes that are heard. Two copies of a recording differ in a few bits out of a hundred, two songs in about half of them.
package twin

import (
	"cmp"
	"encoding/binary"
	"math/bits"
	"slices"
	"sort"
)

const (
	Step = 1365.0 / 11025             // seconds between two numbers
	span = (4096 + 15*1365.0) / 11025 // seconds of sound that each one looks at

	shortest = 20  // numbers, less than five seconds: with fewer nobody can tell
	marks    = 64  // see Marks
	crowd    = 50  // a mark that this many tracks have says nothing
	farOff   = 727 // numbers, a minute and a half: how much later the same music may begin in the other file

	window   = 12    // numbers, a second and a half: how closely two recordings are compared
	sameBits = 0.105 // wrong bits, on average, up to which it is the same recording
	oddBits  = 0.19  // in a window: here they play something else

	lackMost = 12.0 // seconds of music that a copy may miss at its ends
)

// Sound is a file to compare. What is before From and after To is silence.
type Sound struct {
	Print          []uint32
	From, To, Long float64 // seconds
}

// Match says how two sounds are related.
type Match struct {
	Same  bool    // the same recording, from the beginning to the end
	Alike bool    // they share a good part: another version, a piece cut out, a word covered
	Shift float64 // what one plays at a moment, the other plays this many seconds later
	Far   float64 // the share of wrong bits where they play together
	Lacks float64 // seconds of music that the first one does not have, at its ends
	More  float64 // and the second one
	Odd   float64 // when they are alike: the second of the first one where they begin to differ. 0: nowhere
}

func Pack(p []uint32) []byte {
	b := make([]byte, 0, len(p)*4)
	for _, v := range p {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return b
}

func Unpack(b []byte) []uint32 {
	p := make([]uint32, len(b)/4)
	for i := range p {
		p[i] = binary.LittleEndian.Uint32(b[i*4:])
	}
	return p
}

// inside is the part with sound, and where it begins.
func (s Sound) inside() ([]uint32, int) {
	a, b := 0, len(s.Print)
	if s.To > s.From {
		a = min(int(s.From/Step+0.99), b)
		b = max(a, min(b, int((s.To-span)/Step)+1))
	}
	return s.Print[a:b], a
}

// Marks are the numbers to look a sound up by: always the same ones out of those it has, wherever it begins. Silence, or a single
// note, has none: everything would look like it.
func (s Sound) Marks() []uint32 {
	p, _ := s.inside()
	all := slices.Clone(p)
	mix := func(v uint32) uint32 { v ^= v >> 15; v *= 0x9E3779B1; return v ^ v>>13 }
	slices.SortFunc(all, func(x, y uint32) int { return cmp.Or(cmp.Compare(mix(x), mix(y)), cmp.Compare(x, y)) })
	all = slices.Compact(all)
	if len(p) < shortest || len(all) < 12 || len(all) < len(p)/20 {
		return nil
	}
	return all[:min(len(all), marks)]
}

// Pairs finds the sounds that are worth comparing, without comparing each with each: those that have some marks in common. list has
// the marks of every one, and only the pairs with a fresh one are given.
func Pairs(list [][]uint32, fresh func(int) bool, give func(a, b int)) {
	n := 0
	for _, m := range list {
		n += len(m)
	}
	book := make([]uint64, 0, n) // mark, then whose it is
	for i, m := range list {
		for _, v := range m {
			book = append(book, uint64(v)<<32|uint64(i))
		}
	}
	slices.Sort(book)
	count := map[int]int{}
	for i, m := range list {
		if !fresh(i) {
			continue
		}
		clear(count)
		for _, v := range m {
			at := sort.Search(len(book), func(k int) bool { return book[k] >= uint64(v)<<32 })
			end := at
			for end < len(book) && uint32(book[end]>>32) == v && end-at <= crowd {
				end++
			}
			if end-at > crowd {
				continue
			}
			for ; at < end; at++ {
				if j := int(uint32(book[at])); j != i && (j > i || !fresh(j)) {
					count[j]++
				}
			}
		}
		for j, k := range count {
			if k > 1 {
				give(i, j)
			}
		}
	}
}

// fit puts one fingerprint over the other where they agree best. wrong is the share of bits that differ there, in thousandths:
// above 1000 when they never overlap enough.
func fit(x, y []uint32) (shift, wrong int) {
	short, long := min(len(x), len(y)), max(len(x), len(y))
	least := max(shortest, short*2/5)
	type place struct{ shift, wrong, cost int }
	none := place{0, 1001, 9999}
	try := func(shift, every int) place {
		i, j := max(0, -shift), min(len(x), len(y)-shift)
		if j-i < least {
			return none
		}
		n, wrong := 0, 0
		for k := i; k < j; k += every {
			wrong += bits.OnesCount32(x[k] ^ y[k+shift])
			n++
		}
		wrong = wrong * 1000 / (n * 32)
		return place{shift, wrong, wrong + 250*(long-j+i)/long} // music goes round and round: of two places that fit, the one that leaves less out
	}
	best := [3]place{none, none, none}
	for s := -farOff; s <= farOff; s++ {
		p := try(s, 1+short/60)
		for i := range best {
			if p.cost < best[i].cost {
				copy(best[i+1:], best[i:])
				best[i] = p
				break
			}
		}
	}
	top := none
	for _, p := range best {
		if p.cost == none.cost {
			break
		}
		if p = try(p.shift, 1); p.cost < top.cost {
			top = p
		}
	}
	return top.shift, top.wrong
}

// walk goes through the two together, a window at a time. good is how many of them play the same, odd the first that does not, or -1.
func walk(x, y []uint32, shift int) (good, odd int) {
	i, j := max(0, -shift), min(len(x), len(y)-shift)
	sum := 0
	odd = -1
	for k := i; k < j; k++ {
		sum += bits.OnesCount32(x[k] ^ y[k+shift])
		if k-i >= window {
			sum -= bits.OnesCount32(x[k-window] ^ y[k-window+shift])
		}
		if k-i < window-1 {
			continue
		}
		if float64(sum)/(window*32) <= oddBits {
			good++
		} else if odd < 0 {
			odd = k - window/2
		}
	}
	return good, odd
}

// Compare puts one sound over the other where they fit best, and looks at what they have in common.
func Compare(a, b Sound) (m Match) {
	x, xAt := a.inside()
	y, yAt := b.inside()
	short, long := min(len(x), len(y)), max(len(x), len(y))
	if short < shortest {
		return m
	}
	shift, wrong := fit(x, y)
	if wrong > 1000 {
		return m
	}
	good, odd := walk(x, y, shift)
	apart := len(x) + len(y) - 2*(min(len(x), len(y)-shift)-max(0, -shift))
	m.Shift = float64(shift+yAt-xAt) * Step
	m.Far = float64(wrong) / 1000
	m.Lacks, m.More = lacks(a, b, m.Shift), lacks(b, a, -m.Shift)
	m.Same = odd < 0 && m.Far <= sameBits && float64(apart)*Step <= min(lackMost, max(float64(long)*Step/10, 1))
	m.Alike = !m.Same && good*5 >= short*2
	if !m.Alike {
		return m
	}
	if start := 160; len(x) > start { // twenty seconds. What they share may be the end: where do they part, from the beginning on?
		head, _ := fit(x[:start], y)
		_, o := walk(x, y, head)
		odd = max(odd, o)
	}
	if odd >= 0 {
		m.Odd = float64(odd+xAt)*Step + span/2
	}
	return m
}

// lacks says how much of the music of b is not in a. A file that is long enough and quieter at its ends is only quieter.
func lacks(a, b Sound, shift float64) (sec float64) {
	const fade = 6
	if before := a.From - (b.From - shift); before > fade || b.From-shift < -1 {
		sec += max(0, before)
	}
	if after := b.To - shift - a.To; after > fade || b.To-shift > a.Long+1 {
		sec += max(0, after)
	}
	return sec
}
