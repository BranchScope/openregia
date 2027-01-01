package core

import (
	"math"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestSlope(t *testing.T) {
	cpu := func(s CrowdStep) float64 { return s.CPU }
	// Two cores already at work with the first of them: its encoder started. Then a thousandth of a core each.
	idle, each := slope([]CrowdStep{{People: 100, CPU: 2.1}, {People: 500, CPU: 2.5}, {People: 1000, CPU: 3}}, CrowdStep{CPU: 0.5}, cpu)
	if math.Abs(idle-2) > 1e-9 || math.Abs(each-0.001) > 1e-9 {
		t.Errorf("idle %v, each %v", idle, each)
	}
	if idle, each = slope([]CrowdStep{{People: 100, CPU: 0.7}}, CrowdStep{CPU: 0.5}, cpu); math.Abs(idle-0.5) > 1e-9 || math.Abs(each-0.002) > 1e-9 {
		t.Errorf("with one step: idle %v, each %v", idle, each)
	}
	if _, each = slope(nil, CrowdStep{}, cpu); each != 0 {
		t.Errorf("with none: %v", each)
	}
}

func TestReachable(t *testing.T) {
	c := &climber{run: &CrowdRun{Cores: 4}} // three cores at most
	for name, x := range map[string]struct {
		steps []CrowdStep
		want  int
	}{
		"one core more every four hundred people": {[]CrowdStep{{People: 100, CPU: 1, Ours: 0.1}, {People: 500, CPU: 1.9, Own: 0.1, Ours: 0.5}}, 900},
		"nothing to see yet":                      {[]CrowdStep{{People: 100, CPU: 0.2, Ours: 0.1}, {People: 200, CPU: 0.1, Ours: 0.2}}, 890},
		"a passing job":                           {[]CrowdStep{{People: 100, CPU: 0.1, Ours: 0.1}, {People: 200, CPU: 1.5, Ours: 0.2}}, 557},
		"too much to do already":                  {[]CrowdStep{{People: 100, CPU: 3.3, Ours: 0.1}}, 29},
	} {
		if n := c.reachable(x.steps); max(n, 0) < x.want-1 || n > x.want+1 {
			t.Errorf("%s: %d", name, n)
		}
	}
}

// What the machine says counts only when it stands out from the rest.
func TestSum(t *testing.T) {
	steps := func(each, more float64) []CrowdStep {
		l := []CrowdStep{}
		for i, n := range []int{100, 250, 500, 1000} {
			l = append(l, CrowdStep{People: n, CPU: 1 + each*float64(n) + more*float64(i%2), Ours: 0.0002 * float64(n)})
		}
		return l
	}
	c := &climber{run: &CrowdRun{Cores: 4, Through: "carrier"}, idle: CrowdStep{CPU: 1}, rest: glance{free: 4 << 30, taken: 100 << 20}}
	last, rest := glance{free: 4<<30 - 100<<20, taken: 120 << 20}, glance{free: 4<<30 - 20<<20, taken: 120 << 20}
	w := &CrowdWay{Top: 1000, Steps: steps(0.0006, 0)}
	c.sum(w, last, rest, CrowdStep{CPU: 1})
	if w.Doubt || math.Abs(w.CPU-0.0006) > 1e-9 || math.Abs(w.Idle-1) > 1e-9 || w.Bytes != 100<<20/1000.0 {
		t.Errorf("quiet: %+v", w)
	}
	for name, x := range map[string]struct{ each, more, after float64 }{"moving": {0.0006, 1, 1}, "busier and busier": {0.0008, 0, 1.7}, "too much to be true": {0.003, 0, 1}} {
		w = &CrowdWay{Top: 1000, Steps: steps(x.each, x.more)}
		c.sum(w, last, rest, CrowdStep{CPU: x.after})
		if !w.Doubt || math.Abs(w.CPU-0.00028) > 1e-9 {
			t.Errorf("%s: %+v", name, w)
		}
	}
	c.run.Through = "nginx"
	w = &CrowdWay{Top: 1000, Steps: steps(0, 0)}
	c.sum(w, rest, rest, CrowdStep{CPU: 1})
	if math.Abs(w.CPU-0.00056) > 1e-9 || w.Bytes != 72<<10 {
		t.Errorf("nothing seen behind nginx: %+v", w)
	}
}

func TestVerdicts(t *testing.T) {
	run := &CrowdRun{Cores: 4, Memory: 8 << 30, Free: 6 << 30, Places: 58000, Used: 1000,
		Direct: &CrowdWay{Top: 1000, Idle: 0.2, CPU: 0.001, Bytes: 50 << 10}, Auto: &CrowdWay{Top: 500, Idle: 0.2, CPU: 0.002, Bytes: 50 << 10},
		Qualities: []CrowdQuality{{Name: "radio.mp3", Kbps: 128}, {Name: "radio.flac", Kbps: 900}, {Kbps: 192, Auto: true}}}
	s := CrowdState{Run: run}
	if l := s.Verdicts(); len(l) != 3 || l[0].People != 3000 || l[0].Limit != "cpu" || l[0].Network != 0 || l[2].People != 1500 {
		t.Errorf("without the line: %+v", l)
	}
	s.Line = 200 // 200000 × 0.9 − 1000 = 179000 kbit/s
	l := s.Verdicts()
	if l[0].People != 1319 || l[0].Limit != "network" || l[1].People != 187 || l[2].People != 879 {
		t.Errorf("with the line: %+v", l)
	}
	run.Direct.Stop = "sound"
	if l = s.Verdicts(); l[0].People != 1000 || l[0].Limit != "sound" || l[1].Limit != "network" {
		t.Errorf("the sound was late: %+v", l)
	}
	run.Free = 850 << 20
	if l = s.Verdicts(); l[0].Limit != "memory" || l[0].People != 630 {
		t.Errorf("without memory: %+v", l)
	}
	run.Direct.Top, run.Direct.Stop, run.Free, s.Line = 100, "", 6<<30, 0
	if l = s.Verdicts(); l[0].Limit != "tried" || l[0].People != 1000 {
		t.Errorf("only a few were there: %+v", l)
	}
	if l = (&CrowdState{}).Verdicts(); len(l) != 0 {
		t.Errorf("never tried: %+v", l)
	}
}

func TestReadList(t *testing.T) {
	if q := bestQuality("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=64000,CODECS=\"mp4a.40.2\"\nlow.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=192000,CODECS=\"mp4a.40.2\"\nhigh.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=128000\nmid.m3u8\n"); q != "high.m3u8" {
		t.Error(q)
	}
	l := readList("#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:5.94,\nhigh_10.aac\n#EXTINF:5.94,\nhigh_11.aac\n")
	if !slices.Equal(l.pieces, []string{"high_10.aac", "high_11.aac"}) || l.long != 5940*time.Millisecond || l.next != "" {
		t.Errorf("%+v", l)
	}
	l = readList("#EXTM3U\n#EXT-X-SERVER-CONTROL:CAN-BLOCK-RELOAD=YES,PART-HOLD-BACK=2.2\n#EXT-X-PART:DURATION=0.74304,INDEPENDENT=YES,URI=\"my_radio_10.0.m4s\"\n#EXTINF:2.9,\nmy_radio_10.m4s\n#EXT-X-PRELOAD-HINT:TYPE=PART,URI=\"my_radio_11.2.m4s\"\n")
	if !slices.Equal(l.pieces, []string{"my_radio_10.0.m4s"}) || l.next != "?_HLS_msn=11&_HLS_part=2" || l.long.Round(time.Millisecond) != 743*time.Millisecond {
		t.Errorf("%+v", l)
	}
}

func TestPretends(t *testing.T) {
	a := Bare(Config{})
	r := httptest.NewRequest("GET", "/listen/radio/radio.mp3", nil)
	r.Header.Set(crowdHeader, "")
	if a.pretends(r) {
		t.Error("nobody is pretending")
	}
	key := "secret"
	a.crowd.key.Store(&key)
	if a.pretends(r) {
		t.Error("without the word")
	}
	r.Header.Set(crowdHeader, key)
	if !a.pretends(r) {
		t.Error("with the word")
	}
}
