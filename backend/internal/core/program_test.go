package core

import (
	"math/rand"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestReadFeed(t *testing.T) {
	rss := `<?xml version="1.0" encoding="ISO-8859-1"?><rss version="2.0"><channel><title>Site</title>
	<item><title>Perch` + "\xe9" + ` &lt;b&gt;no&lt;/b&gt;</title><description><![CDATA[<p>First line. Second line <a href="https://x.test/a">here</a></p><script>alert(1)</script>]]></description><pubDate>Wed, 30 Dec 2026 10:00:00 +0100</pubDate></item>
	<item><title></title></item><item><title>Another one, https://x.test/abc</title><pubDate>nonsense</pubDate></item></channel></rss>`
	l, err := readFeed(strings.NewReader(rss))
	if err != nil || len(l) != 2 {
		t.Fatal(err, l)
	}
	if l[0].Title != "Perché no." || l[0].More != "First line. Second line here." || l[0].At.UTC().Hour() != 9 {
		t.Errorf("%+v", l[0])
	}
	if l[1].Title != "Another one." || !l[1].At.IsZero() {
		t.Errorf("%+v", l[1])
	}
	atom := `<feed xmlns="http://www.w3.org/2005/Atom"><title>S</title><entry><title type="html">One &amp;amp; two</title><summary>Text</summary><updated>2026-12-30T08:00:00Z</updated></entry></feed>`
	if l, err = readFeed(strings.NewReader(atom)); err != nil || len(l) != 1 || l[0].Title != "One & two." || l[0].At.IsZero() {
		t.Fatal(err, l)
	}
	for _, bad := range []string{"", "<html><body>hello", `<!DOCTYPE a [<!ENTITY x SYSTEM "file:///etc/passwd">]><rss><channel><item><title>&x;</title></item></channel></rss>`} {
		if l, _ := readFeed(strings.NewReader(bad)); len(l) > 0 && strings.Contains(l[0].Title, "root") {
			t.Errorf("%q: %v", bad, l)
		}
	}
	if s := readable(strings.Repeat("One sentence here. ", 40), 100); len(s) > 100 || !strings.HasSuffix(s, ".") {
		t.Error(s)
	}
}

func TestPlanMix(t *testing.T) {
	song := func(id uint, bpm float64) *model.Media {
		p := 60 / bpm
		return &model.Media{ID: id, Length: 200, BPM: bpm, Beats: model.MediaBeats{In: 0.4, InPeriod: p, Out: 170.2, OutPeriod: p, OutEnd: 198, Steady: true}}
	}
	p, ok := planMix(song(1, 124), song(2, 124.5), 0, 199, 0, 200)
	if !ok || p.next != 2 || p.start != 0.4 || p.out > 198 || p.out < 196 || p.long < 7 {
		t.Fatalf("%+v %v", p, ok)
	}
	beat := (p.out - p.long - 170.2) / (60.0 / 124)
	if d := beat - float64(int(beat+0.5)); d > 0.001 || d < -0.001 {
		t.Errorf("the overlap does not start on a beat: %v", beat)
	}
	if _, ok := planMix(song(1, 124), song(2, 140), 0, 199, 0, 200); ok {
		t.Error("124 and 140 do not go together")
	}
	if _, ok := planMix(song(1, 87), song(2, 174), 0, 199, 0, 200); !ok {
		t.Error("87 and 174 are the same beat")
	}
	a := song(1, 124)
	a.Beats.Steady = false
	if _, ok := planMix(a, song(2, 124), 0, 199, 0, 200); ok {
		t.Error("without beats there is nothing to put together")
	}
	long, _ := planMix(song(1, 124), song(2, 124), 0, 199, 0, 200)
	short, _ := planMix(song(1, 124), song(2, 126.5), 0, 199, 0, 200)
	if short.long >= long.long {
		t.Errorf("a larger gap needs a shorter overlap: %v and %v", short.long, long.long)
	}
}

func TestGoesWith(t *testing.T) {
	p := &planner{recent: []played{{Jingle: true}, {BPM: 124, Key: "Am"}}, rnd: rand.New(rand.NewSource(1))}
	l := []plItem{{MediaID: 1, BPM: 90, Key: "Am"}, {MediaID: 2, BPM: 125, Key: "F#"}, {MediaID: 3, BPM: 124.5, Key: "C"}, {MediaID: 4}}
	all := func(plItem) bool { return true }
	if it, ok := p.goesWith(l, all); !ok || it.MediaID != 3 {
		t.Error(it, ok)
	}
	if it, ok := p.goesWith(l, func(i plItem) bool { return i.MediaID != 3 }); !ok || it.MediaID != 2 {
		t.Error(it, ok)
	}
	if _, ok := p.goesWith(l[3:], all); ok {
		t.Error("nothing to choose from")
	}
}

func TestHostTalks(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	song := played{SongID: "x"}
	jingle, host, news := played{Jingle: true}, played{Jingle: true, Host: true}, played{Jingle: true, Announce: 3}
	for i, x := range []struct {
		recent []played
		want   bool
	}{
		{[]played{song, song, song}, true}, {[]played{song, song}, false}, {[]played{host, song, song, song}, false}, {[]played{song, song, host, song}, false},
		{[]played{song, jingle, song, song, host}, true}, {[]played{news, song, song, song}, false}, {[]played{song, news, song, song, song}, true},
	} {
		p := &planner{recent: x.recent, host: &model.HostConfig{Every: 3}}
		if got := p.hostTalks(at); got != x.want {
			t.Errorf("%d: %v", i, got)
		}
	}
	p := &planner{recent: []played{song, song, song}, host: &model.HostConfig{Every: 3, StartTime: 1300, EndTime: 1500}}
	if p.hostTalks(at) {
		t.Error("not at this time")
	}
}

func TestSayable(t *testing.T) {
	for in, out := range map[string]string{"Song (feat. Somebody)": "Song", "Song [Official Video]": "Song", "Song - 2011 Remaster": "Song", "Alive": "Alive", "(I Can't Get No) Satisfaction": "(I Can't Get No) Satisfaction", "Live Forever": "Live Forever", "Mix_tape": "Mix tape"} {
		if got := sayable(in); got != out {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestNextRing(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	at := time.Date(2026, 12, 30, 7, 0, 0, 0, rome) // a Wednesday
	for i, x := range []struct {
		a    model.Alarm
		want time.Time
	}{
		{model.Alarm{Clock: 730, Timezone: "Europe/Rome"}, at.Add(30 * time.Minute)},
		{model.Alarm{Clock: 700, Timezone: "Europe/Rome"}, at.AddDate(0, 0, 1)},
		{model.Alarm{Clock: 630, Days: []int{1}, Timezone: "Europe/Rome"}, time.Date(2027, 1, 4, 6, 30, 0, 0, rome)},
		{model.Alarm{Clock: 800, Days: []int{3}, Timezone: "America/New_York"}, time.Date(2026, 12, 30, 14, 0, 0, 0, rome)},
	} {
		if got := NextRing(&x.a, at); !got.Equal(x.want) {
			t.Errorf("%d: %v", i, got)
		}
	}
}

func TestChatVote(t *testing.T) {
	for s, want := range map[string]string{"1": "1", " 2 ": "2", "#3": "3", "!1": "1", "4!": "4", "1️⃣": "1", "5": "", "12": "", "1 love": "", "i vote 2": "", "": ""} {
		got := ""
		if m := chatVote.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
}

func TestCheckSmart(t *testing.T) {
	good := model.SmartRules{Enabled: true, Sort: "x", Rules: []model.SmartRule{{Field: "genre", Op: "is", Value: " Rock "}, {Field: "year", Op: "at_least", Value: "1990"}, {Field: "minutes", Op: "at_most", Value: "4,5"}, {Field: "has_video", Op: "yes"}}}
	if err := CheckSmart(&good); err != nil || good.Rules[0].Value != "Rock" || good.Rules[2].Value != "4.5" || good.Sort != "newest" {
		t.Error(err, good)
	}
	for _, r := range []model.SmartRule{{Field: "password", Op: "is", Value: "x"}, {Field: "genre", Op: "at_least", Value: "x"}, {Field: "year", Op: "at_least", Value: "x"}, {Field: "title", Op: "is"}, {Field: "has_video", Op: "is"}, {Field: "year", Op: "at_most", Value: "NaN"}} {
		if CheckSmart(&model.SmartRules{Enabled: true, Rules: []model.SmartRule{r}}) == nil {
			t.Errorf("accepted: %+v", r)
		}
	}
	if CheckSmart(&model.SmartRules{Enabled: true}) == nil || CheckSmart(&model.SmartRules{}) != nil {
		t.Error("no rules")
	}
}
