package stream

import (
	"bytes"
	"encoding/binary"
)

// Each track of an Ogg stream is a new one chained to the last, with its own encoder. Opus writes a piece of sound as the
// difference from the one before, and some players, browsers among them, go on with the same decoder: the first piece of the new
// track comes out as a loud click. A piece in the other way of coding that Opus has makes every decoder forget what was before.
// It is silence, and it is counted in what players have to skip at the beginning: nobody hears it.

// hush is that piece: 10 milliseconds of silence.
var hush = []byte{0x00, 0x0B, 0xF1, 0x76, 0x1D, 0x48}

const hushSamples = 480

// opusChain puts it at the beginning of each track of a stream.
type opusChain struct {
	on, began bool
	lead      int64 // samples to be skipped too
}

// page returns what takes the place of a page: with the first sound of a track there is one more.
func (o *opusChain) page(p []byte) []byte {
	body := 27 + int(p[26])
	at := int64(binary.LittleEndian.Uint64(p[6:]))
	if p[5]&2 != 0 {
		if o.on = bytes.HasPrefix(p[body:], []byte("OpusHead")) && len(p) >= body+12; o.on {
			o.began = false
			skip := p[body+10:]
			binary.LittleEndian.PutUint16(skip, binary.LittleEndian.Uint16(skip)+hushSamples+uint16(o.lead))
			seal(p)
		}
		return p
	}
	if !o.on || !o.began && at == 0 { // its headers
		return p
	}
	if at >= 0 {
		binary.LittleEndian.PutUint64(p[6:], uint64(at+hushSamples))
	}
	n := binary.LittleEndian.Uint32(p[18:])
	binary.LittleEndian.PutUint32(p[18:], n+1)
	seal(p)
	if o.began {
		return p
	}
	o.began = true
	first := append(make([]byte, 0, 28+len(hush)+len(p)), p[:27]...)
	first[5], first[26] = 0, 1
	binary.LittleEndian.PutUint64(first[6:], hushSamples)
	binary.LittleEndian.PutUint32(first[18:], n)
	first = append(append(first, byte(len(hush))), hush...)
	seal(first)
	return append(first, p...)
}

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

// seal writes the checksum of a page that was changed.
func seal(p []byte) {
	clear(p[22:26])
	sum := uint32(0)
	for _, b := range p {
		sum = sum<<8 ^ oggTable[byte(sum>>24)^b]
	}
	binary.LittleEndian.PutUint32(p[22:], sum)
}
