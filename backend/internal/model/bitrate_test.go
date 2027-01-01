package model

import "testing"

func TestBitrate(t *testing.T) {
	for _, x := range []struct {
		format    string
		in, wants int
	}{{"mp3", 128, 128}, {"mp3", 100, 96}, {"mp3", 111, 112}, {"mp3", 0, 32}, {"mp3", 144, 160}, {"mp3", 999, 320}, {"ogg", 32, 48}, {"ogg", 96, 96}, {"aacplus", 192, 128}, {"aacplus", 24, 24}, {"aac", 111, 111}, {"opus", 8, 16}, {"flac", 320, 320}} {
		if n := Bitrate(x.format, x.in); n != x.wants {
			t.Errorf("%s at %d becomes %d, not %d", x.format, x.in, n, x.wants)
		}
	}
}
