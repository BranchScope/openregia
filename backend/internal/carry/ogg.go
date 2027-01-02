package carry

import "encoding/binary"

var oggTable = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&(1<<31) != 0 {
				r = r<<1 ^ 0x04C11DB7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return
}()

// Seal writes the checksum of an Ogg page that was changed.
func Seal(p []byte) {
	clear(p[22:26])
	sum := uint32(0)
	for _, b := range p {
		sum = sum<<8 ^ oggTable[byte(sum>>24)^b]
	}
	binary.LittleEndian.PutUint32(p[22:], sum)
}

// oggPage puts a packet in a page of its own.
func oggPage(flags byte, granule int64, serial, number uint32, packet []byte) []byte {
	parts := len(packet)/255 + 1
	p := make([]byte, 27, 27+parts+len(packet))
	copy(p, "OggS")
	p[5], p[26] = flags, byte(parts)
	binary.LittleEndian.PutUint64(p[6:], uint64(granule))
	binary.LittleEndian.PutUint32(p[14:], serial)
	binary.LittleEndian.PutUint32(p[18:], number)
	for range parts - 1 {
		p = append(p, 255)
	}
	p = append(append(p, byte(len(packet)%255)), packet...)
	Seal(p)
	return p
}

// another gives other numbers to the streams in some whole Ogg pages: for who listens, the same sound played again is another stream.
func another(b []byte, by uint32) []byte {
	out := append([]byte(nil), b...)
	for i := 0; i+27 <= len(out) && string(out[i:i+4]) == "OggS"; {
		body := i + 27 + int(out[i+26])
		if body > len(out) {
			break
		}
		end := body
		for _, n := range out[i+27 : body] {
			end += int(n)
		}
		if end > len(out) {
			break
		}
		binary.LittleEndian.PutUint32(out[i+14:], binary.LittleEndian.Uint32(out[i+14:])+by)
		Seal(out[i:end])
		i = end
	}
	return out
}
