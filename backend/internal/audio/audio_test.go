package audio

import "testing"

func TestParseAnalysis(t *testing.T) {
	log := `[silencedetect @ 0x1] silence_start: 0
[silencedetect @ 0x1] silence_end: 1.5 | silence_duration: 1.5
[silencedetect @ 0x1] silence_start: 60.2
[silencedetect @ 0x1] silence_end: 61 | silence_duration: 0.8
[silencedetect @ 0x1] silence_start: 175
  Integrated loudness:
    I:         -9.4 LUFS
  True peak:
    Peak:        0.6 dBFS`
	a := parseAnalysis(log, 180)
	if a.Loudness != -9.4 || a.TruePeak != 0.6 {
		t.Fatalf("volume: %+v", a)
	}
	if a.CueIn < 1.4 || a.CueIn > 1.5 || a.CueOut < 175 || a.CueOut > 175.3 {
		t.Fatalf("cue points: %+v", a)
	}
	// silence in the middle of a track must not shorten it
	b := parseAnalysis("silence_start: 60\nsilence_end: 62 | silence_duration: 2\n", 180)
	if b.CueIn != 0 || b.CueOut != 180 {
		t.Fatalf("silence inside the track: %+v", b)
	}
}
