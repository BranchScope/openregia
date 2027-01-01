package core

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// beginning keeps what opens the sound of a live show, where the rest cannot be read without: if the audio engine starts again in
// the middle, it hears it once more. MP3 and AAC can be read from any point, and for them it is nil.
type beginning struct {
	webm, open bool
	head, rest []byte
}

const longestHead = 1 << 20 // with the cover of a track inside

func beginningOf(ctype string) *beginning {
	switch {
	case strings.Contains(ctype, "matroska"):
		return &beginning{webm: true, open: true}
	case strings.Contains(ctype, "ogg"), strings.Contains(ctype, "opus"):
		return &beginning{}
	}
	return nil
}

// see reads what goes by.
func (x *beginning) see(b []byte) {
	if x == nil || x.webm && !x.open {
		return
	}
	x.rest = append(x.rest, b...)
	if x.webm { // everything before the first group of packets
		if i := bytes.Index(x.rest, []byte{0x1f, 0x43, 0xb6, 0x75}); i >= 0 || len(x.rest) > longestHead {
			x.head, x.rest, x.open = bytes.Clone(x.rest[:max(i, 0)]), nil, false
		}
		return
	}
	for len(x.rest) >= 27 {
		if i := bytes.Index(x.rest, []byte("OggS")); i != 0 {
			if i < 0 {
				i = len(x.rest) - 3
			}
			x.rest = x.rest[i:]
			continue
		}
		n := 27 + int(x.rest[26])
		if len(x.rest) < n {
			break
		}
		for _, s := range x.rest[27:n] {
			n += int(s)
		}
		if len(x.rest) < n {
			break
		}
		page := x.rest[:n]
		switch first, at := page[5]&2 != 0, int64(binary.LittleEndian.Uint64(page[6:])); {
		case first && !x.open: // another stream: each track may be one
			x.head, x.open = bytes.Clone(page), true
		case x.open && (first || at <= 0) && len(x.head) < longestHead:
			x.head = append(x.head, page...)
		default:
			x.open = false
		}
		x.rest = x.rest[n:]
	}
	if len(x.rest) == 0 {
		x.rest = nil
	} else if cap(x.rest) > 4*len(x.rest)+1<<16 {
		x.rest = bytes.Clone(x.rest)
	}
}

func (x *beginning) again() []byte {
	if x == nil {
		return nil
	}
	return x.head
}
