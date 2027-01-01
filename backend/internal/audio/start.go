package audio

import (
	"encoding/binary"
	"io"
)

// SoundStart tells at which byte the sound of a file begins, after its title and its cover. 0 when it does not say.
func SoundStart(r io.ReadSeeker) int64 {
	b := make([]byte, 16)
	read := func(at int64, n int) bool {
		_, err := r.Seek(at, io.SeekStart)
		if err == nil {
			_, err = io.ReadFull(r, b[:n])
		}
		return err == nil
	}
	if !read(0, 10) {
		return 0
	}
	switch {
	case string(b[:3]) == "ID3":
		n := int64(b[6]&0x7f)<<21 | int64(b[7]&0x7f)<<14 | int64(b[8]&0x7f)<<7 | int64(b[9]&0x7f) + 10
		if b[5]&0x10 != 0 { // it has a footer too
			n += 10
		}
		return n
	case string(b[:4]) == "fLaC":
		for at := int64(4); read(at, 4); {
			at += 4 + int64(binary.BigEndian.Uint32(b)&0xffffff)
			if b[0]&0x80 != 0 {
				return at
			}
		}
	case string(b[4:8]) == "ftyp":
		for at, n := int64(0), 0; n < 64 && read(at, 8); n++ {
			long := int64(binary.BigEndian.Uint32(b))
			if string(b[4:8]) == "mdat" {
				return at + 8
			}
			if long == 1 && read(at+8, 8) {
				long = int64(binary.BigEndian.Uint64(b))
			}
			if long < 8 {
				break
			}
			at += long
		}
	}
	return 0
}
