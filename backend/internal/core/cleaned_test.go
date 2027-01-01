package core

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"openregia/internal/model"
)

func TestElseBusy(t *testing.T) {
	for _, x := range []struct {
		cpu, jobs float64
		cores     int
		wait      bool
	}{{10, 0, 4, false}, {95, 380, 4, false}, {95, 90, 4, true}, {80, 20, 1, false}, {71, 0, 2, true}} {
		if got := elseBusy(x.cpu, x.jobs, x.cores) >= cleanBusy; got != x.wait {
			t.Errorf("%+v: %v", x, got)
		}
	}
}

func TestSoundOfShow(t *testing.T) {
	l := model.LiveSession{RecordingPath: "a.mp3", CleanPath: "b.mp3"}
	if l.Sound() != "a.mp3" {
		t.Error("nobody chose the cleaned one")
	}
	if l.CleanUsed = true; l.Sound() != "b.mp3" {
		t.Error("it was chosen")
	}
	if l.CleanPath = ""; l.Sound() != "a.mp3" {
		t.Error("it is not there anymore")
	}
}

func TestCleanApart(t *testing.T) {
	var out bytes.Buffer
	for _, in := range []string{"", "{", `{"length":1}`, `{"mix":"/nowhere.mp3","length":60,"dir":"/nowhere"}`} {
		if CleanApart(context.Background(), strings.NewReader(in), &out) == nil {
			t.Error("no error for", in)
		}
	}
}
