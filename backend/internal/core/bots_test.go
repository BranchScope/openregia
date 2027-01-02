package core

import (
	"testing"
	"time"

	"openregia/internal/model"
)

func TestSoundOfTheCalls(t *testing.T) {
	for was, want := range map[string]struct {
		keeps string
		kbps  int
	}{
		"":         {"best", 510}, // the calls of before the choice go on as they were
		"best":     {"best", 510},
		"balanced": {"balanced", 256},
		"light":    {"light", 128},
		"loud":     {"best", 510},
	} {
		c := model.BotCall{Place: "-1001", Sound: was}
		if got := callSound(c.Sound); got != want.kbps {
			t.Errorf("%q sends %d kbps, not %d", was, got, want.kbps)
		}
		if err := CheckBotCall(&c); err != nil || c.Sound != want.keeps {
			t.Errorf("%q becomes %q (%v), not %q", was, c.Sound, err, want.keeps)
		}
	}
	e := &Engine{}
	for _, x := range []struct {
		calls []model.BotCall
		want  int
	}{
		{nil, 0},
		{[]model.BotCall{{Video: true}}, 510},
		{[]model.BotCall{{Sound: "best"}, {Video: true, Sound: "light"}}, 128}, // the first one has no video to go with
		{[]model.BotCall{{Video: true, Sound: "light"}, {Video: true, Sound: "balanced"}}, 256},
	} {
		e.calls.value, e.calls.at = x.calls, time.Now()
		if got := e.botsSound(); got != x.want {
			t.Errorf("next to the video go %d kbps, not %d", got, x.want)
		}
	}
}
