package core

import (
	"slices"
	"testing"

	"openregia/internal/model"
	"openregia/internal/video"
)

func TestSharedVideo(t *testing.T) {
	live := func(id uint, platform, quality, shape, together string) model.LiveVideo {
		return model.LiveVideo{ID: id, Platform: platform, Quality: quality, Shape: shape, Together: together}
	}
	all := []model.LiveVideo{live(1, "youtube", "2160", "horizontal", ""), live(2, "twitch", "1080", "horizontal", ""), live(3, "facebook", "1080", "horizontal", ""), live(4, "kick", "1080", "horizontal", ""), live(5, "telegram", "720", "horizontal", ""), live(6, "tiktok", "720", "vertical", "")}
	x := SharedVideos(all)
	if len(x) != 1 || len(x[0].Lives) != 4 {
		t.Fatalf("four get the same, Telegram and the vertical one stay apart: %+v", x)
	}
	if want := (video.Quality{Size: video.Size{W: 1920, H: 1080}, Video: 6000, Audio: 256, Steady: true, Rate: 44100}); x[0].encoded != want {
		t.Errorf("%+v, not %+v", x[0].encoded, want)
	}
	all[4].Together = "yes"
	if x = SharedVideos(all); len(x[0].Lives) != 5 || x[0].Quality != "720" || x[0].Video != 3700 || !x[0].encoded.Seconds {
		t.Errorf("with Telegram: %+v", x[0])
	}
	all[4].Together = ""
	all[3].Quality = "480"
	if x = SharedVideos(all); x[0].Quality != "480" || x[0].Video != 2000 {
		t.Errorf("nobody gets more than what was chosen: %+v", x[0])
	}
	all[3].Quality = "1080"
	all[0].Frames, all[1].Frames, all[2].Frames, all[3].Frames = "60", "auto", "auto", "60"
	if x = SharedVideos(all); x[0].Frames != "60" || x[0].Video != 6000 || x[0].quick.Frames != 60 {
		t.Errorf("all of them take 60 pictures a second: %+v", x[0])
	}
	if all[2].Frames = ""; SharedVideos(all)[0].Frames != "" {
		t.Error("one of them wants the usual pictures, and so it is for all")
	}
	all[1].Together, all[2].Together, all[3].Together = "no", "no", "no"
	if x = SharedVideos(all); len(x) != 0 {
		t.Errorf("one alone does not share: %+v", x[0])
	}
}

func TestSharedVideoInAnotherCodec(t *testing.T) {
	live := func(id uint, platform, codec string) model.LiveVideo {
		return model.LiveVideo{ID: id, Platform: platform, Key: "x", Quality: "1080", Shape: "horizontal", Codec: codec}
	}
	all := []model.LiveVideo{live(1, "youtube", "hevc"), live(2, "twitch", "hevc"), live(3, "facebook", ""), live(4, "youtube", "hevc"), live(5, "youtube", "av1")}
	x := SharedVideos(all)
	if len(x) != 2 || !slices.Equal(x[0].Lives, []uint{2, 3}) || !slices.Equal(x[1].Lives, []uint{1, 4}) {
		t.Fatalf("Twitch takes only H.264, and who has another codec cannot get the same video: %+v", x)
	}
	if x[0].Codec != "" || x[0].encoded.Codec != "" || x[0].Video != 6000 || x[1].Codec != "hevc" || x[1].encoded.Codec != "hevc" || x[1].Video != 7000 || x[1].encoded.Video != 7000 {
		t.Errorf("%+v %+v", x[0], x[1])
	}
	for _, l := range all[:2] {
		if err := CheckLiveVideo(&l); l.Codec != map[string]string{"youtube": "hevc"}[l.Platform] {
			t.Errorf("%s: %q %v", l.Platform, l.Codec, err)
		}
	}
}
