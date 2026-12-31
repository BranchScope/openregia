package ingest

import (
	"encoding/binary"
	"math"
)

// The pieces of WebRTC have no recording around them: this writes one, a Matroska file that never ends, with H.264
// pictures and Opus sound.

func ebml(id uint32, parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	b := name(id)
	b = binary.BigEndian.AppendUint64(b, 1<<56|uint64(n))
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func name(id uint32) []byte {
	b := be32(id)
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	return b
}

func num(id uint32, v uint64) []byte { return ebml(id, binary.BigEndian.AppendUint64(nil, v)) }

const endless = "\x01\xff\xff\xff\xff\xff\xff\xff" // the length of what nobody knows when it will end

// mkvHead begins a recording. conf is the AVCDecoderConfigurationRecord, nil without pictures. The size written here
// does not count: the pictures say theirs.
func mkvHead(conf []byte) []byte {
	b := ebml(0x1a45dfa3, num(0x4286, 1), num(0x42f7, 1), num(0x42f2, 4), num(0x42f3, 8), ebml(0x4282, []byte("matroska")), num(0x4287, 4), num(0x4285, 2))
	b = append(append(b, name(0x18538067)...), endless...)
	b = append(b, ebml(0x1549a966, num(0x2ad7b1, 1_000_000), ebml(0x4d80, []byte("OpenRegia")), ebml(0x5741, []byte("OpenRegia")))...)
	opus := append([]byte("OpusHead"), 1, 2, 0, 0, 0x80, 0xbb, 0, 0, 0, 0, 0)
	tracks := [][]byte{ebml(0xae, num(0xd7, 1), num(0x73c5, 1), num(0x83, 2), num(0x9c, 0), ebml(0x86, []byte("A_OPUS")), ebml(0x63a2, opus),
		ebml(0xe1, ebml(0xb5, binary.BigEndian.AppendUint64(nil, math.Float64bits(48000))), num(0x9f, 2)))}
	if conf != nil {
		tracks = append(tracks, ebml(0xae, num(0xd7, 2), num(0x73c5, 2), num(0x83, 1), num(0x9c, 0), ebml(0x86, []byte("V_MPEG4/ISO/AVC")), ebml(0x63a2, conf), ebml(0xe0, num(0xb0, 1920), num(0xba, 1080))))
	}
	return append(b, ebml(0x1654ae6b, tracks...)...)
}

// mkvBlock writes a piece. Each one lives in a group of its own, so a recording can start at any complete picture.
func mkvBlock(video, key bool, at int64, b []byte) []byte {
	track, flags := byte(0x81), byte(0)
	if video {
		track = 0x82
	}
	if key || !video {
		flags = 0x80
	}
	return ebml(0x1f43b675, num(0xe7, uint64(max(0, at))), ebml(0xa3, []byte{track, 0, 0, flags}, b))
}
