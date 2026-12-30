package core

import (
	"strings"
	"testing"
)

func TestPlaylistFrom(t *testing.T) {
	list := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:7\n#EXTINF:1.0,\nvideo_7.ts\n#EXTINF:1.0,\nvideo_8.ts\n#EXTINF:1.0,\nvideo_9.ts\n"
	for from, want := range map[int][2]string{0: {":7\n", "video_7.ts"}, 7: {":7\n", "video_7.ts"}, 8: {":8\n", "video_8.ts"}, 9: {":9\n", "video_9.ts"}, 50: {":9\n", "video_9.ts"}} {
		got := playlistFrom(list, from)
		_, after, _ := strings.Cut(got, "#EXTINF:1.0,\n")
		if !strings.Contains(got, "MEDIA-SEQUENCE"+want[0]) || !strings.HasPrefix(after, want[1]) || !strings.HasSuffix(got, "video_9.ts\n") {
			t.Errorf("from %d: %q", from, got)
		}
	}
	if empty := "#EXTM3U\n"; playlistFrom(empty, 3) != empty {
		t.Error("an empty playlist changed")
	}
}
