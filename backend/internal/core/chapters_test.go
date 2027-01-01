package core

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openregia/internal/audio"
	"openregia/internal/model"
	"openregia/internal/video"
)

// readTalk makes a transcript of a made-up episode, at the pace people talk. The lines with a # are its real chapters.
func readTalk(t *testing.T, file string, pause float64) (*Transcript, []model.Chapter) {
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	x, at, real := &Transcript{Language: filepath.Base(file)[:2]}, 0., []model.Chapter{}
	for l := range strings.Lines(string(b)) {
		l = strings.TrimSpace(l)
		if h, ok := strings.CutPrefix(l, "# "); ok {
			if len(real) > 0 {
				at += pause
			}
			real = append(real, model.Chapter{At: at, Title: h})
			continue
		}
		p := Phrase{From: at, Text: l}
		for w := range strings.FieldsSeq(l) {
			p.Words = append(p.Words, video.Word{From: at, To: at + .3, Text: w})
			at += .38
		}
		p.To = at
		x.Phrases = append(x.Phrases, p)
		at += .4
	}
	x.Length = at
	return x, real
}

func TestDraft(t *testing.T) {
	files, _ := filepath.Glob("testdata/talks/*.txt")
	for _, pause := range []float64{0, 3} { // also when nobody takes a breath between one subject and the next
		found, all, right, proposed := 0, 0, 0, 0
		for _, f := range files {
			x, real := readTalk(t, f, pause)
			d := x.Draft(0)
			near := func(l []model.Chapter, at float64) bool {
				return slices.ContainsFunc(l[1:], func(c model.Chapter) bool { return math.Abs(c.At-at) < 30 })
			}
			for _, c := range real[1:] {
				if all++; near(d.Chapters, c.At) {
					found++
				}
			}
			for _, c := range d.Chapters[1:] {
				if proposed++; near(real, c.At) {
					right++
				}
			}
			if d.Chapters[0].At != 0 || d.Chapters[0].Title == "" || d.Title == "" || len(d.Description) < 80 {
				t.Errorf("%s: %+v", f, d)
			}
		}
		t.Logf("with %v seconds of pause: %d of %d found, %d of %d right", pause, found, all, right, proposed)
		if found < all*8/10 || right < proposed*8/10 {
			t.Error("worse than it was")
		}
	}
}

func TestDraftNames(t *testing.T) {
	x, _ := readTalk(t, "testdata/talks/it1.txt", 0)
	d, got := x.Draft(0), ""
	for _, c := range d.Chapters {
		got += c.Title + "; "
	}
	for _, w := range []string{"Sciopero", "otografia", "Aglio", "oncerto"} { // without the article that is stuck to it
		if !strings.Contains(got, w) {
			t.Errorf("no %s in %s", w, got)
		}
	}
	if few, many := len(x.Draft(-1).Chapters), len(x.Draft(1).Chapters); few > len(d.Chapters) || many < len(d.Chapters) {
		t.Errorf("fewer are %d, more are %d", few, many)
	}
	one := &Transcript{Language: "it", Phrases: x.Phrases[:5]}
	if d := one.Draft(0); len(d.Chapters) != 0 || d.Title == "" {
		t.Errorf("one subject: %+v", d)
	}
	if d := (&Transcript{}).Draft(0); len(d.Chapters) != 0 || d.Title != "" {
		t.Errorf("no words: %+v", d)
	}
}

func TestChapterList(t *testing.T) {
	e := &model.Episode{Length: 4000}
	for name, l := range map[string][]model.Chapter{"no title": {{At: 1, Title: " "}}, "after the end": {{At: 4000, Title: "x"}}, "together": {{At: 5, Title: "x"}, {At: 5.5, Title: "y"}}, "before": {{At: -1, Title: "x"}}} {
		if SetChapters(e, l) == nil {
			t.Errorf("%s: fine", name)
		}
	}
	if err := SetChapters(e, []model.Chapter{{At: 3725, Title: "End "}, {At: 0, Title: "Start"}, {At: 61.4, Title: "Middle"}}); err != nil {
		t.Fatal(err)
	}
	if got := ChapterList(e.Chapters); got != "00:00 Start\n01:01 Middle\n1:02:05 End" {
		t.Errorf("%q", got)
	}
	if e.Length = 100; len(Marks(e)) != 2 { // a shorter sound took its place
		t.Error("beyond the end")
	}
	now := moveChapters(e.Chapters, []audio.Cut{{10, 20}}, []audio.Cut{{0, 5}, {70, 80}}) // 61.4 was at 71.4 of the recording
	if len(now) != 3 || now[1].At != 65 || now[2].At != 3720 {
		t.Errorf("%+v", now)
	}
}
