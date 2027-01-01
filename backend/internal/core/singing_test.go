package core

import (
	"strings"
	"testing"

	"openregia/internal/model"
)

func TestFirstLine(t *testing.T) {
	for _, x := range []struct {
		lyrics string
		at     float64
		ok     bool
	}{
		{"[00:14.20]The first words\n[00:18.00]And more", 14.2, true},
		{"[00:00.00]Lyrics by: Somebody\n[00:01.00]Composer: Somebody else\n[00:09.50]Here we go", 9.5, true},
		{"[00:00.00]Coffee at Seven\n[00:12.00]Coffee at seven, again", 12, true},
		{"[00:00.00]The Generators - Coffee at Seven\n[00:03.00]Morning", 3, true},
		{"[00:00.00]♪\n[00:07.25]After the intro", 7.25, true},
		{"[00:00.00](Intro)\n[00:07.25]After the intro", 7.25, true},
		{"[00:00.30]From the start\n[00:04.00]And on", 0.3, true},
		{"[00:04.00]Music is playing for you\n[00:08.00]And for me", 4, true}, // it begins like a credit, and it is not
		{"Words without their times", 0, false},
		{"", 0, false},
	} {
		at, ok := firstLine(&model.Media{Title: "Coffee at Seven", Artist: "The Generators", Lyrics: x.lyrics}, "")
		if at != x.at || ok != x.ok {
			t.Errorf("%q: %v %v", x.lyrics, at, ok)
		}
	}
	if at, ok := firstLine(&model.Media{}, "[00:05.00]From the archive\n[00:08.00]And more"); at != 5 || !ok {
		t.Error("the lyrics that were found do not count", at, ok)
	}
	if at, _ := firstLine(&model.Media{Lyrics: "[00:03.00]Those in the file\n[00:08.00]And more"}, "[00:05.00]From the archive\n[00:08.00]And more"); at != 3 {
		t.Error("the lyrics of the file come first", at)
	}
}

func TestRunUp(t *testing.T) {
	for _, x := range []struct{ at, in, want float64 }{
		{12, 0, 11.6}, {12, 2, 9.6}, {0.2, 0, 0}, {3, 8, 0}, {90, 0, longTalk},
	} {
		if got := runUp(x.at, x.in); got < x.want-0.001 || got > x.want+0.001 {
			t.Errorf("singing at %v, from %v: %v instead of %v", x.at, x.in, got, x.want)
		}
	}
}

// The join lasts as long as the shorter of its two sides: the track after a voice has to know how long the voice stays over it.
func TestTalkUp(t *testing.T) {
	a, e := trial(t)
	m := e.music(t, 1, 200)[0]
	a.DB.Model(&m).Update("vocals", 9.)
	voice, song := model.QueueItem{StationID: e.id, Position: 1, IsJingle: true, Host: true, Sent: true}, model.QueueItem{StationID: e.id, Position: 2, MediaID: &m.ID}
	a.DB.Create(&voice)
	a.DB.Create(&song)
	for _, x := range []struct {
		said         float64
		over, before string
	}{
		{12, "8.600", "3.000"}, // it starts alone, and ends when somebody is about to sing
		{5, "4.200", "0.800"},  // a short one: a word alone, then all over the music
	} {
		v := &model.Media{Length: x.said + 0.2}
		if !e.talkUp(v, x.said, m.ID) {
			t.Fatal("it does not know where the singing starts")
		}
		e.locked(func() {
			if got := e.annotate(&voice, v, "voice.wav"); !strings.Contains(got, `liq_cross_duration="`+x.over+`"`) || !strings.Contains(got, `liq_cross_start_duration="`+x.before+`"`) {
				t.Errorf("a voice of %v s: %s", x.said, got)
			}
			if got := e.annotate(&song, &m, "song.mp3"); !strings.Contains(got, `liq_cross_start_duration="`+x.over+`"`) {
				t.Errorf("the track after a voice of %v s: %s", x.said, got)
			}
		})
	}
	a.DB.Model(&m).Update("vocals", -1.)
	if e.talkUp(&model.Media{Length: 5}, 5, m.ID) {
		t.Error("nobody sings: there is nothing to stop for")
	}
}
