package stream

import (
	"bytes"
	"encoding/binary"
)

// The little of MP4 that is needed to send sound in short pieces: what to know before the first one, and each of them.

func box(name string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := append(binary.BigEndian.AppendUint32(make([]byte, 0, n), uint32(n)), name...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// words writes numbers one after the other, each as long as its type.
func words(v ...any) []byte {
	var b bytes.Buffer
	for _, x := range v {
		if s, ok := x.(string); ok {
			b.WriteString(s)
			continue
		}
		_ = binary.Write(&b, binary.BigEndian, x)
	}
	return b.Bytes()
}

const adtsHead = 7

// mp4Head describes the sound of an AAC frame: rate and channels.
func mp4Head(adts []byte) []byte {
	profile, rate, channels := adts[2]>>6+1, adts[2]>>2&15, adts[2]&1<<2|adts[3]>>6
	conf := []byte{profile<<3 | rate>>1, rate<<7 | channels<<3}
	es := append([]byte{3, 25, 0, 1, 0, 4, 17, 0x40, 0x15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 5, 2}, conf...)
	es = append(es, 6, 1, 2)
	matrix := words(uint32(0x10000), uint32(0), uint32(0), uint32(0), uint32(0x10000), uint32(0), uint32(0), uint32(0), uint32(0x40000000))
	table := box("stbl",
		box("stsd", words(uint32(0), uint32(1)), box("mp4a", words(uint32(0), uint16(0), uint16(1), uint64(0), uint16(channels), uint16(16), uint32(0), uint32(masterRate<<16)), box("esds", words(uint32(0)), es))),
		box("stts", make([]byte, 8)), box("stsc", make([]byte, 8)), box("stsz", make([]byte, 12)), box("stco", make([]byte, 8)))
	track := box("trak",
		box("tkhd", words(uint32(7), uint32(0), uint32(0), uint32(1), uint32(0), uint32(0), uint64(0), uint16(0), uint16(1), uint16(0x100), uint16(0)), matrix, make([]byte, 8)),
		box("mdia", box("mdhd", words(uint32(0), uint32(0), uint32(0), uint32(masterRate), uint32(0), uint16(0x55c4), uint16(0))),
			box("hdlr", words(uint32(0), uint32(0), "soun", make([]byte, 12), "sound\x00")),
			box("minf", box("smhd", make([]byte, 8)), box("dinf", box("dref", words(uint32(0), uint32(1)), box("url ", words(uint32(1))))), table)))
	return append(box("ftyp", words("iso6", uint32(0), "iso6cmfcmp41")),
		box("moov", box("mvhd", words(uint32(0), uint32(0), uint32(0), uint32(masterRate), uint32(0), uint32(0x10000), uint16(0x100), uint16(0), uint64(0)), matrix, make([]byte, 24), words(uint32(2))),
			track, box("mvex", box("trex", words(uint32(0), uint32(1), uint32(1), uint32(1024), uint32(0), uint32(0)))))...)
}

// mp4Piece wraps some AAC frames. at is the place of the first one, in samples. title, if there is one, goes before them.
func mp4Piece(seq uint32, at int64, frames [][]byte, title string) []byte {
	sizes := make([]byte, 0, len(frames)*4)
	size := 8
	for _, f := range frames {
		sizes = binary.BigEndian.AppendUint32(sizes, uint32(len(f)-adtsHead))
		size += len(f) - adtsHead
	}
	moof := func(offset uint32) []byte {
		return box("moof", box("mfhd", words(uint32(0), seq)), box("traf",
			box("tfhd", words(uint32(0x020000), uint32(1))),
			box("tfdt", words(uint32(1<<24), uint64(at))),
			box("trun", words(uint32(0x000201), uint32(len(frames)), offset), sizes)))
	}
	var b []byte
	if title != "" {
		b = box("emsg", words(uint32(1<<24), uint32(masterRate), uint64(at), uint32(0), uint32(seq), "https://aomedia.org/emsg/ID3\x00\x00"), id3All(id3Tag("TIT2", append([]byte{3}, title...))))
	}
	b = append(b, moof(uint32(len(moof(0))+8))...)
	b = append(binary.BigEndian.AppendUint32(b, uint32(size)), "mdat"...)
	for _, f := range frames {
		b = append(b, f[adtsHead:]...)
	}
	return b
}
