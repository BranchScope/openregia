package core

import (
	"testing"

	"openregia/internal/video"
)

func TestQualitiesOfThePlatforms(t *testing.T) {
	for _, p := range VideoPlatforms {
		if p.takes(p.Quality) == nil {
			t.Errorf("%s starts with a quality it does not take", p.Type)
		}
		for i, q := range p.Qualities {
			if findQuality(q.ID) == nil {
				t.Errorf("%s: %s is not a quality", p.Type, q.ID)
			}
			if q.Quick > 0 && q.Quick < q.Video {
				t.Errorf("%s: %s would weigh less with more pictures", p.Type, q.ID)
			}
			if i > 0 && q.Video > p.Qualities[i-1].Video {
				t.Errorf("%s: %s weighs more than the one above", p.Type, q.ID)
			}
		}
	}
	for id, want := range map[string]video.Quality{
		"1080": {Size: video.Size{W: 1080, H: 1920}, Video: 6000, Audio: 256, Rate: 44100, Steady: true},
		"2160": {Size: video.Size{W: 720, H: 1280}, Video: 6000, Audio: 256, Rate: 44100, Steady: true}, // more than Instagram takes: the usual one
	} {
		if got := videoPlatform("instagram").quality(id, "vertical", 0); got != want {
			t.Errorf("%s: %+v", id, got)
		}
	}
}
