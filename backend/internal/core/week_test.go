package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

// tracksOf makes n tracks of four minutes for each genre, older than any new music.
func tracksOf(now time.Time, n int, genres ...string) (l []weekTrack) {
	for _, g := range genres {
		for i := range n {
			l = append(l, weekTrack{Genre: g, Year: fmt.Sprint(1972 + i%50), Path: g + "/x.mp3", Length: 240, Energy: -1, UploadedAt: now.AddDate(-1, 0, 0)})
		}
	}
	return l
}

func asID(id string, args ...any) string { return strings.TrimSpace(id + " " + fmt.Sprint(args...)) }

func TestWeekMusic(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	l := append(tracksOf(now, 10, "Jazz", "jazz; Pop", "Podcast"), weekTrack{Length: 600, Energy: -1, UploadedAt: now.AddDate(0, 0, -3)})
	m := lookAtMusic(l, now)
	if m.Tracks != 21 || m.Spoken != 10 || m.Tagged != 20 || m.Fresh != 1 || m.Dated != 20 {
		t.Errorf("%+v", m)
	}
	if m.Genres[0].Name != "Jazz" || m.Genres[0].Tracks != 20 || m.Genres[0].Mood != calm || m.Genres[1].Name != "Pop" || m.Genres[1].Tracks != 10 {
		t.Errorf("a track with two genres counts in both, and capital letters do not matter: %+v", m.Genres)
	}
	for g, want := range map[string]int{"Classic rock": lively, "Smooth Jazz": calm, "Pop": middle, "Hip-Hop": lively, "Classical": calm, "Country": middle} {
		if moodOf(g) != want {
			t.Error(g, moodOf(g))
		}
	}
	// what was heard is worth more than the name
	for i := range l {
		l[i].Energy = map[bool]float64{true: 90, false: 20}[l[i].Genre == "Jazz"]
	}
	l = append(l, tracksOf(now, 20, "Folk", "Blues")...)
	for i := len(l) - 40; i < len(l); i++ {
		l[i].Energy = 10
	}
	if m = lookAtMusic(l, now); m.Genres[slices.IndexFunc(m.Genres, func(x WeekShare) bool { return x.Name == "Folk" })].Mood != calm {
		t.Errorf("%+v", m.Genres)
	}
}

func TestPlanWeek(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	rich := lookAtMusic(tracksOf(now, 300, "Jazz", "Pop", "Rock", "Dance"), now)
	rich.Jingles = 5
	for kind := range weekKinds {
		for who := range weekDays {
			for _, talk := range []string{"little", "some", "lot"} {
				q := WeekAsked{Kind: kind, For: who, Talk: talk, New: "some"}
				if err := q.check(); err != nil {
					t.Fatal(err)
				}
				w := planWeek(q, rich, now, asID)
				if err := w.Check(); err != nil {
					t.Fatal(kind, who, talk, err)
				}
				if len(w.Lists) < 3 || len(w.Clocks) != 2 {
					t.Error(kind, who, "a rich library makes a varied week", len(w.Lists), len(w.Clocks))
				}
				all := 0
				for _, c := range w.Clocks {
					all += len(c.Hours)
				}
				if all != weekHours {
					t.Error("every hour has one clock", kind, who, all)
				}
			}
		}
	}
	q := WeekAsked{Kind: "company", For: "all", Talk: "some", New: "few"}
	w := planWeek(q, rich, now, asID)
	at := func(day, h int) string { return w.Lists[w.Hours[day*24+h]].Name }
	if at(0, 3) != "week_night" || at(4, 22) != "week_weekend_night" || at(5, 1) != "week_weekend_night" || at(0, 8) == at(0, 3) || at(5, 7) != "week_night" {
		t.Error(at(0, 3), at(4, 22), at(5, 1), at(0, 8), at(5, 7))
	}
	if w.Energy[0][3] >= w.Energy[0][8] || w.Energy[4][22] <= w.Energy[1][22] {
		t.Error("the night is calm, and Friday night is not", w.Energy[0], w.Energy[4])
	}
	// genres left out are nowhere
	q.Skip = []string{"Dance", "Rock"}
	for _, x := range planWeek(q, rich, now, asID).Lists[1:] {
		if slices.ContainsFunc(x.Smart.Rules, func(r model.SmartRule) bool { return r.Op == "is" && slices.Contains(q.Skip, r.Value) }) {
			t.Error("a genre that was left out plays", x)
		}
	}
	// by the years
	w = planWeek(WeekAsked{Kind: "past", For: "all", Talk: "some", New: "few"}, rich, now, asID)
	if w.Lists[1].Name != "the_n_s n70" || w.Hours[8] == w.Hours[24+8] || w.Hours[8] == w.Hours[15] {
		t.Error("the decades take turns", w.Lists[1].Name, w.Hours[:48])
	}
	// without genres there is one list, and the week says so
	for _, x := range []*WeekMusic{lookAtMusic(tracksOf(now, 300, ""), now), lookAtMusic(tracksOf(now, 5, "Jazz", "Rock"), now)} {
		if w = planWeek(q, x, now, asID); len(w.Lists) != 1 || slices.Max(w.Hours) != 0 {
			t.Error("there is too little to choose from", w.Lists)
		}
		w.Lists[0].Tracks, w.Lists[0].Hours = x.Tracks, x.Hours
		if n := strings.Join(weekNotes(q, x, w), " "); !strings.Contains(n, "music") || !strings.Contains(n, "week_no_jingles") {
			t.Error(n)
		}
	}
}

func TestWeekSlots(t *testing.T) {
	hours, free := make([]int, weekHours), make([]bool, weekMinutes)
	for d := range 7 {
		for _, h := range []int{22, 23, 0, 1} {
			hours[d*24+h] = 1
		}
	}
	l := weekSlots(hours, free, 1)
	if len(l) != 1 || l[0].StartTime != 2200 || l[0].EndTime != 200 || len(l[0].Days) != 7 {
		t.Error("the night goes past midnight, every day the same", l)
	}
	// a show that stays takes its minutes
	taken := weekTaken([]*model.Playlist{{ID: 7, Type: model.PlaylistDefault, Schedule: []model.ScheduleItem{{StartTime: 2330, EndTime: 30, Days: []int{7}}}}}, []uint{7}, "2027-01-02")
	l = weekSlots(hours, taken, 1)
	if len(l) != 3 || !slices.ContainsFunc(l, func(x model.ScheduleItem) bool {
		return x.StartTime == 2200 && x.EndTime == 2330 && slices.Equal(x.Days, []int{7})
	}) || !slices.ContainsFunc(l, func(x model.ScheduleItem) bool { return x.StartTime == 30 && x.EndTime == 200 }) {
		t.Error(l)
	}
	for i := range hours {
		hours[i] = 1
	}
	total := 0
	for _, x := range weekSlots(hours, free, 1) {
		if x.StartTime == x.EndTime {
			t.Error("the same minute is a start with no end", x)
		}
		total += ((dayMinute(x.EndTime) - dayMinute(x.StartTime) + 1440) % 1440) * len(x.Days)
	}
	if total != weekMinutes || len(weekSlots(hours, free, 2)) != 0 {
		t.Error("the whole week", total)
	}
}

func TestWeekCheck(t *testing.T) {
	good := func() *Week {
		return &Week{Lists: []WeekList{{Name: "All", Role: "base", Color: "#112233", Smart: model.SmartRules{Rules: []model.SmartRule{{Field: "minutes", Op: "at_least", Value: "1"}}}}}, Hours: make([]int, weekHours)}
	}
	if err := good().Check(); err != nil {
		t.Fatal(err)
	}
	for what, spoil := range map[string]func(*Week){
		"hours":    func(w *Week) { w.Hours = w.Hours[1:] },
		"no list":  func(w *Week) { w.Hours[3] = 1 },
		"rule":     func(w *Week) { w.Lists[0].Smart.Rules[0].Field = "nothing" },
		"rotation": func(w *Week) { w.Rotation = "mine" },
		"energy":   func(w *Week) { w.Energy = [][]int{{1}} },
		"moment": func(w *Week) {
			w.Clocks = []WeekClock{{Name: "x", Color: "#112233", Moments: []WeekMoment{{At: 3, List: 9}}}}
		},
		"turn":      func(w *Week) { w.Turns = []WeekTurn{{DJ: 1, Days: []int{8}, From: 900, To: 1000}} },
		"same time": func(w *Week) { w.Turns = []WeekTurn{{DJ: 1, Days: []int{1}, From: 900, To: 900}} },
	} {
		w := good()
		spoil(w)
		if w.Check() == nil {
			t.Error("a draft that means nothing goes through:", what)
		}
	}
}
