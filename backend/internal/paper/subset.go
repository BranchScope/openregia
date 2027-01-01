package paper

import (
	"encoding/binary"
	"slices"

	"golang.org/x/image/font/sfnt"
)

// readTables finds the parts of a TrueType file. What does not fit in it is left out.
func readTables(b []byte) map[string][]byte {
	out := map[string][]byte{}
	if len(b) < 12 {
		return out
	}
	for i := range int(binary.BigEndian.Uint16(b[4:])) {
		at := 12 + 16*i
		if at+16 > len(b) {
			break
		}
		from, size := uint64(binary.BigEndian.Uint32(b[at+8:])), uint64(binary.BigEndian.Uint32(b[at+12:]))
		if from+size <= uint64(len(b)) {
			out[string(b[at:at+4])] = b[from : from+size]
		}
	}
	return out
}

// subset keeps only the drawings of some letters. Their numbers stay the same, so nothing else has to change. A font that cannot be
// read this way comes back whole.
func subset(file []byte, used []sfnt.GlyphIndex) []byte {
	t := readTables(file)
	head, loca, glyf := t["head"], t["loca"], t["glyf"]
	if len(head) < 54 || len(loca) < 4 {
		return file
	}
	long := binary.BigEndian.Uint16(head[50:]) != 0
	n := len(loca)/2 - 1
	if long {
		n = len(loca)/4 - 1
	}
	at := func(g int) int {
		if long {
			return int(binary.BigEndian.Uint32(loca[4*g:]))
		}
		return 2 * int(binary.BigEndian.Uint16(loca[2*g:]))
	}
	drawing := func(g int) []byte {
		if g < 0 || g >= n {
			return nil
		}
		if a, b := at(g), at(g+1); a < b && b <= len(glyf) {
			return glyf[a:b]
		}
		return nil
	}
	keep, next := map[int]bool{0: true}, []int{0}
	for _, g := range used {
		keep[int(g)] = true
		next = append(next, int(g))
	}
	for len(next) > 0 { // an accented letter is made of others
		g := next[0]
		next = next[1:]
		for _, p := range pieces(drawing(g)) {
			if !keep[p] {
				keep[p] = true
				next = append(next, p)
			}
		}
	}
	var small []byte
	where := make([]byte, 0, 4*(n+1))
	for g := range n {
		where = binary.BigEndian.AppendUint32(where, uint32(len(small)))
		if keep[g] {
			small = append(small, drawing(g)...)
			for len(small)%4 != 0 {
				small = append(small, 0)
			}
		}
	}
	where = binary.BigEndian.AppendUint32(where, uint32(len(small)))
	first := slices.Clone(head)
	binary.BigEndian.PutUint16(first[50:], 1)
	return join(map[string][]byte{"head": first, "loca": where, "glyf": small, "hhea": t["hhea"], "hmtx": t["hmtx"], "maxp": t["maxp"], "cvt ": t["cvt "], "fpgm": t["fpgm"], "prep": t["prep"]})
}

// pieces are the letters that a drawing is made of, when it is made of others.
func pieces(b []byte) (out []int) {
	if len(b) < 10 || int16(binary.BigEndian.Uint16(b)) >= 0 {
		return nil
	}
	for at := 10; at+4 <= len(b); {
		flags := binary.BigEndian.Uint16(b[at:])
		out = append(out, int(binary.BigEndian.Uint16(b[at+2:])))
		at += 6
		if flags&1 != 0 { // where it goes takes two words
			at += 2
		}
		switch {
		case flags&8 != 0:
			at += 2
		case flags&0x40 != 0:
			at += 4
		case flags&0x80 != 0:
			at += 8
		}
		if flags&0x20 == 0 {
			break
		}
	}
	return out
}

// join writes a TrueType file from its parts.
func join(t map[string][]byte) []byte {
	names := []string{}
	for k, v := range t {
		if len(v) > 0 {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	n, power := len(names), 1
	for power*2 <= n {
		power *= 2
	}
	shift := 0
	for 1<<shift < power {
		shift++
	}
	out := binary.BigEndian.AppendUint32(nil, 0x00010000)
	for _, v := range []int{n, power * 16, shift, n*16 - power*16} {
		out = binary.BigEndian.AppendUint16(out, uint16(v))
	}
	at := 12 + 16*n
	var body []byte
	for _, k := range names {
		v := slices.Clone(t[k])
		size := len(v)
		for len(v)%4 != 0 {
			v = append(v, 0)
		}
		var sum uint32
		for i := 0; i < len(v); i += 4 {
			sum += binary.BigEndian.Uint32(v[i:])
		}
		out = append(out, k...)
		for _, x := range []uint32{sum, uint32(at + len(body)), uint32(size)} {
			out = binary.BigEndian.AppendUint32(out, x)
		}
		body = append(body, v...)
	}
	return append(out, body...)
}
