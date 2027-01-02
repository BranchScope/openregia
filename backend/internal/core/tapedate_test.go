package core

import (
	"slices"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
	"openregia/internal/video"
)

var tapeNow = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

func TestDaysInName(t *testing.T) {
	for _, x := range []struct{ name, want, rest string }{
		{"1987-05-03 Morning show", "1987-05-03", "Morning show"},
		{"19870503_side_a", "1987-05-03", "side_a"},
		{"Festa 03.05.1987", "1987-05-03 1987-03-05", "Festa"},
		{"show 25-12-91", "1991-12-25", "show"},
		{"show 5-25-91", "1991-05-25", "show"},
		{"Intervista al sindaco 3 maggio 1987", "1987-05-03", "intervista al sindaco"},
		{"May 3rd, 1987 - the mayor", "1987-05-03", "the mayor"},
		{"3 mag 87 lato B", "1987-05-03", "lato b"},
		{"12 août 1979", "1979-08-12", ""},
		{"maggio 87", "1987-05", ""},
		{"1979-11 concerts", "1979-11", "concerts"},
		{"Capodanno 1984", "1984", "Capodanno"},
		{"31-02-1987", "1987", "31-02"},
		{"tape 44100 16", "", "tape 44100 16"},
		{"cassetta 12", "", "cassetta 12"},
		{"2041-01-01", "", "2041-01-01"},
	} {
		l, rest := daysInName(x.name, tapeNow)
		var got []string
		for _, d := range l {
			got = append(got, d.String())
		}
		if s := strings.Join(got, " "); s != x.want || strings.Trim(rest, " -_,") != x.rest {
			t.Errorf("%q: %q and %q, not %q and %q", x.name, s, rest, x.want, x.rest)
		}
	}
}

func TestDaysSaid(t *testing.T) {
	for _, x := range []struct {
		lang, said, want string
		today            bool
		week             int
	}{
		{"en", "Good morning, it is the third of May.", "05-03", true, 0},
		{"en", "It's Sunday, May 3rd, 1987, and this is the morning show", "1987-05-03", true, 1},
		{"en", "Today is the twenty-first of June nineteen eighty-seven", "1987-06-21", true, 0},
		{"en", "the concert will be on June 14", "06-14", false, 0},
		{"en", "you may go home at 3", "", false, 0},
		{"it", "Buongiorno, oggi è domenica 3 maggio 1987", "1987-05-03", true, 1},
		{"it", "È il tre maggio millenovecentottantasette", "1987-05-03", true, 0},
		{"it", "il primo gennaio del millenovecentottantuno", "1981-01-01", false, 0},
		{"it", "la festa del 12 agosto", "08-12", false, 0},
		{"es", "Hoy es sábado, veintitrés de abril de 1983", "1983-04-23", true, 7},
		{"fr", "Nous sommes le vingt et un mars 1986", "1986-03-21", true, 0},
		{"de", "Heute ist Dienstag, der dritte Mai 1988", "1988-05-03", true, 3},
		{"pt", "Hoje é terça-feira, 3 de maio de 1988", "1988-05-03", true, 3},
		{"en", "April 31st", "", false, 0},
	} {
		l := daysSaid(strings.Fields(string(bare(nil, x.said))), calendars[x.lang], false, tapeNow)
		got, today, week := "", false, 0
		if len(l) > 0 {
			got, today, week = l[0].String(), l[0].today, l[0].week
		}
		if got != x.want || today != x.today || week != x.week {
			t.Errorf("%q: %q today %v week %d", x.said, got, today, week)
		}
	}
}

func TestDaysOf(t *testing.T) {
	said := func(lang string, l ...string) *Transcript {
		out := &Transcript{Language: lang}
		for i, s := range l {
			out.Phrases = append(out.Phrases, Phrase{From: float64(i) * 10, To: float64(i)*10 + 5, Text: s})
		}
		return out
	}
	days := func(name string, tags map[string]string, tr *Transcript) (out []string) {
		for _, d := range daysOf(name, tags, tr, tapeNow) {
			out = append(out, d.From+" "+d.Day)
		}
		return out
	}
	for _, x := range []struct {
		name string
		tags map[string]string
		t    *Transcript
		want string
	}{
		{"Side A", nil, said("en", "The party is on the tenth of May 1987.", "Today is Sunday, May 3rd, 1987."), "words 1987-05-03, words 1987-05-10"},
		{"tape 1987", nil, said("en", "It is the third of May."), "words 1987-05-03, name 1987"},
		{"Side A", map[string]string{"creation_time": "2019-02-03T10:00:00Z"}, nil, "file 2019-02-03"},
		{"1987-05-03", map[string]string{"date": "2019"}, said("en", "See you on June 7"), "name 1987-05-03, words 1987-06-07, file 2019"},
		{"Side B", nil, nil, ""},
	} {
		if got := strings.Join(days(x.name, x.tags, x.t), ", "); got != x.want {
			t.Errorf("%q: %q, not %q", x.name, got, x.want)
		}
	}
	// Nobody said the year: the day of the week leaves some.
	l := daysOf("Side A", nil, said("en", "Hello, it's Sunday the third of May."), tapeNow)
	if len(l) != 1 || l[0].Day != "05-03" || len(l[0].Years) != 12 || l[0].Years[5] != 1987 {
		t.Errorf("%+v", l)
	}
}

func TestTapeTitle(t *testing.T) {
	for _, x := range [][2]string{{"1987-05-03 Morning_show", "Morning show"}, {"Lato A", "Lato A"}, {"tape 12 1987", "tape 12 1987"}, {"intervista al sindaco 3 maggio 1987", "Intervista al sindaco"}, {"1987-05-03", "1987-05-03"}} {
		if got := tapeTitle(x[0], nil); got != x[1] {
			t.Errorf("%q: %q, not %q", x[0], got, x[1])
		}
	}
}

func TestBites(t *testing.T) {
	parts := []model.TapePart{{From: 0, To: 30, Kind: "music"}, {From: 30, To: 2000, Kind: "talk"}, {From: 2000, To: 2200, Kind: "music"}, {From: 2200, To: 2260, Kind: "both"}, {From: 2260, To: 2400, Kind: "quiet"}, {From: 2400, To: 2420, Kind: "music"}}
	l := stretches(parts, 2420)
	if len(l) != 2 || l[0][0] != 0 || l[0][1] != 2000 || l[1][0] != 2200 || l[1][1] != 2260 {
		t.Fatalf("%v", l)
	}
	if n := listened(parts, 2420); n != 2060 {
		t.Error(n)
	}
	var got []float64
	for at := 0.0; ; {
		from, to, cut, ok := bite(l, at)
		if !ok {
			break
		}
		got = append(got, from, to)
		if at = to; cut {
			at -= 3 // the last sentence is listened to again
		}
	}
	if want := []float64{0, 900, 897, 1797, 1794, 2000, 2200, 2260}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestPiecesOf(t *testing.T) {
	tape := &model.Tape{Name: "box 1987.wav", Title: "Box", Day: "1987", CleanLong: 3000, Parts: []model.TapePart{{From: 0, To: 12, Kind: "quiet"}, {From: 12, To: 1000, Kind: "talk"}, {From: 1000, To: 1010, Kind: "quiet"}, {From: 1010, To: 1030, Kind: "music"}, {From: 1030, To: 1900, Kind: "talk"}, {From: 1900, To: 1930, Kind: "music"}, {From: 1930, To: 2980, Kind: "talk"}, {From: 2980, To: 3000, Kind: "quiet"}}}
	say := func(at float64, s string) Phrase {
		return Phrase{From: at, To: at + 4, Text: s, Words: []video.Word{{From: at, To: at + 4, Text: s}}}
	}
	words := &Transcript{Language: "en", Length: 3000, Phrases: []Phrase{say(20, "Today is the third of May."), say(1040, "It is Monday, the fourth of May"), say(1935, "Today is May 5."), say(1950, "On June 7 there is a party")}}
	l := piecesOf(tape, words)
	if len(l) != 3 || l[0].Start != 11.5 || l[0].Until != 1009.5 || l[0].Day != "1987-05-03" || l[1].Day != "1987-05-04" || l[1].Until != 1900 || l[2].Day != "1987-05-05" || l[2].Until != 2980.5 {
		t.Errorf("%+v", l)
	}
	if l = piecesOf(tape, nil); len(l) != 2 || l[0].Day != "1987" || l[0].Title != "Box (1)" {
		t.Errorf("%+v", l)
	}
}
