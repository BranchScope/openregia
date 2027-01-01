package flv

import "testing"

func tag(content ...byte) Tag {
	t := Tag{Picture, 0, 0, byte(len(content)), 0, 0, 5, 0, 0, 0, 0}
	return append(append(t, content...), 0, 0, 0, byte(11+len(content)))
}

func TestPictures(t *testing.T) {
	name := func(first byte, code string) []byte { return append(append([]byte{first}, code...), 1, 2, 3, 4) }
	for _, x := range []struct {
		what                string
		tag                 Tag
		codec               string
		setup, shown, whole bool
	}{
		{"H.264, how to read it", tag(0x17, 0, 0, 0, 0, 1), H264, true, false, false},
		{"H.264, complete", tag(0x17, 1, 0, 0, 0, 1), H264, false, true, true},
		{"H.264, one of the others", tag(0x27, 1, 0, 0, 0, 1), H264, false, true, false},
		{"H.264, the end", tag(0x17, 2, 0, 0, 0, 0), H264, false, false, false},
		{"HEVC, how to read it", tag(name(0x90, "hvc1")...), HEVC, true, false, false},
		{"HEVC, complete, shown later", tag(name(0x91, "hvc1")...), HEVC, false, true, true},
		{"HEVC, complete", tag(name(0x93, "hvc1")...), HEVC, false, true, true},
		{"HEVC, one of the others", tag(name(0xa3, "hvc1")...), HEVC, false, true, false},
		{"HEVC, the end", tag(name(0x92, "hvc1")...), HEVC, false, false, false},
		{"HEVC, its colors", tag(name(0xd4, "hvc1")...), HEVC, false, false, false},
		{"AV1, complete", tag(name(0x91, "av01")...), AV1, false, true, true},
		{"another one", tag(name(0x93, "vp09")...), "", false, true, true},
	} {
		if g := x.tag; g.Codec() != x.codec || g.Setup() != x.setup || g.Shown() != x.shown || g.Whole() != x.whole || g.At() != 5 {
			t.Errorf("%s: %q, how to read it %v, a picture %v, complete %v", x.what, g.Codec(), g.Setup(), g.Shown(), g.Whole())
		}
	}
}
