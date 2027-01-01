package core

import (
	"testing"

	"openregia/internal/video"
)

func TestRefrains(t *testing.T) {
	l := video.ParseLRC(`[00:02.00]Words: Somebody Else
[00:10.00]Walking home along the river
[00:14.00]Nobody is waiting there for me
[00:18.00]Every window has a light on
[00:30.00]Turn the radio up, turn it up
[00:33.00]Let the whole street hear it tonight
[00:36.00]Turn the radio up
[00:50.00]Yesterday I found your letter
[00:54.00]Underneath a pile of summer shirts
[00:58.00]Some of it was hard to read
[01:10.00]Turn the radio up! Turn it up
[01:13.00]Let the whole street hear it, tonight
[01:16.00]Turn the radio up...`)
	best, at := 0.0, 0.0
	for _, x := range refrains(l, "Radio Up (feat. Nobody)", 10) {
		if x.Worth > best {
			best, at = x.Worth, x.At
		}
	}
	if at != 30 && at != 70 {
		t.Errorf("the refrain is at 30 and 70, not at %v", at)
	}
	if refrains(nil, "", 10) != nil {
		t.Error("no words, no refrain")
	}
	if v := inCommon([]string{"a", "b", "c"}, []string{"a", "c"}); v != 0.8 {
		t.Error(v)
	}
	if v := saidWords("Don’t stop, サビ!"); len(v) != 4 || v[0] != "dont" {
		t.Error(v)
	}
}
