package core

import (
	"math"
	"strconv"
	"testing"
	"time"

	"openregia/internal/model"
)

func metaOf(l [][2]string) map[string]string {
	out := map[string]string{}
	for _, x := range l {
		out[x[0]] = x[1]
	}
	return out
}

// A joint as somebody wants it has to say so to both tracks: Liquidsoap takes the shorter of the two.
func TestJointSound(t *testing.T) {
	b := model.BroadcastConfig{CrossfadeType: "normal", CrossfadeSeconds: 3}
	e := &Engine{}
	e.st.Store(&model.Station{Broadcast: b})
	e.joints.value, e.joints.at = map[[2]uint]model.Passage{{1, 2}: {FromID: 1, ToID: 2, Out: 170, In: 4, Long: 8}, {2, 1}: {FromID: 2, ToID: 1, Out: 999, In: 0, Long: 2}}, time.Now()
	one, two := &model.Media{ID: 1, Length: 180}, &model.Media{ID: 2, Length: 200}

	ja, jb, long := e.jointOf(one, two, [2]bool{}, e.planned(one, two, false))
	a, _ := ja.sound(one, b, false)
	z, _ := jb.sound(two, b, false)
	ma, mz := metaOf(a), metaOf(z)
	if long != 8 || ma["liq_cue_out"] != "170.000" || ma["liq_cross_duration"] != "8.000" || ma["openregia_mix"] != "8.000" {
		t.Errorf("end of the first: %v, %v s together", ma, long)
	}
	if mz["liq_cue_in"] != "4.000" || mz["liq_cross_start_duration"] != "8.000" {
		t.Errorf("beginning of the second: %v", mz)
	}
	if mz["openregia_mix_after"] != "" {
		t.Error("they are not on the beat")
	}
	// The file is not the one of that time: the joint goes back to the usual one.
	if p := e.planned(two, one, false); p != nil {
		t.Errorf("a joint past the end of the file: %+v", p)
	}
	ja, jb, long = e.jointOf(two, one, [2]bool{}, nil)
	a, _ = ja.sound(two, b, false)
	z, _ = jb.sound(one, b, false)
	if len(a) != 0 || len(z) != 0 || long != 3 {
		t.Errorf("a usual joint says nothing new: %v %v, %v s", a, z, long)
	}
	// One after the other, without a hole and without a fade.
	ja, jb, long = e.jointOf(one, two, [2]bool{}, &mixPlan{next: 2, out: 180, long: 0, start: 1})
	a, _ = ja.sound(one, b, false)
	z, _ = jb.sound(two, b, false)
	ma, mz = metaOf(a), metaOf(z)
	if long != 0 || ma["liq_cross_duration"] != "0.000" || ma["openregia_mix"] != "" || mz["liq_fade_in"] != "0." || mz["liq_cross_start_duration"] != "" {
		t.Errorf("one after the other: %v %v, %v s", ma, mz, long)
	}
	// A jingle still covers little.
	if _, _, long = e.jointOf(one, &model.Media{ID: 3, Length: 6}, [2]bool{false, true}, nil); long != 0.6 {
		t.Errorf("before a jingle: %v s", long)
	}
	// A point where the next one starts, earlier than the crossfade: the next one has to be told too.
	at := 168.0
	early := *one
	early.StartNext = &at
	_, jb, long = e.jointOf(&early, two, [2]bool{}, nil)
	z, _ = jb.sound(two, b, false)
	if long != 12 || metaOf(z)["liq_cross_start_duration"] != "12.000" {
		t.Errorf("the next one starts 12 s earlier: %v, %v s", z, long)
	}
}

func TestEverMeet(t *testing.T) {
	for _, long := range []float64{0, 5} {
		a, b := &model.Media{Length: 100}, &model.Media{Length: 90}
		everMeet(a, b, model.Passage{Out: 95, In: 2, Long: long})
		in, out := cues(a, model.BroadcastConfig{})
		_, got := joint{in: in, out: out}.sound(a, model.BroadcastConfig{CrossfadeSeconds: 3}, false)
		if in, _ := cues(b, model.BroadcastConfig{}); out != 95 || in != 2 || math.Abs(got-max(long, 0.05)) > 0.001 {
			t.Errorf("%v s: ends at %v, starts at %v, together for %s", long, out, in, strconv.FormatFloat(got, 'f', 3, 64))
		}
	}
}
