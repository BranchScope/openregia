package core

import (
	"cmp"
	"context"
	"math/rand"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// A week in ten minutes: a few answers, a look at the music that is there, and a whole week is ready to be corrected. It stays in
// the browser until somebody puts it on air: here nothing is written before AirWeek.

// WeekAsked are the answers.
type WeekAsked struct {
	Kind  string     `json:"kind"` // company, energy, relax, past, words
	For   string     `json:"for"`  // all, work, travel, night
	Talk  string     `json:"talk"` // little, some, lot
	New   string     `json:"new"`  // few, some, many
	Skip  []string   `json:"skip"` // genres that do not play
	Own   OwnSongs   `json:"own"`
	Turns []WeekTurn `json:"turns"`
	Keep  []uint     `json:"keep"` // playlists of today that stay on
}

// OwnSongs are those in the language of the station. No track says its language: people know which folder or genre they are in.
type OwnSongs struct {
	Field string `json:"field"` // folder, genre, or nothing
	Value string `json:"value"`
	Every int    `json:"every"` // one track out of these many
}

// WeekTurn is when somebody is live.
type WeekTurn struct {
	DJ   uint  `json:"dj"`
	Days []int `json:"days"`
	From int   `json:"from"` // HHMM
	To   int   `json:"to"`
}

// WeekList is a playlist that does not exist yet.
type WeekList struct {
	Name   string           `json:"name"`
	Color  string           `json:"color"`
	Smart  model.SmartRules `json:"smart"`
	Role   string           `json:"role"` // base, part, new, own, spoken, jingles
	Every  int              `json:"every"`
	Tracks int              `json:"tracks"`
	Hours  float64          `json:"hours"`
}

// WeekMoment is something at a minute of every hour: see the clock of the radio.
type WeekMoment struct {
	At   int `json:"at"`
	List int `json:"list"`
}

// WeekClock is an hour of the week, always the same.
type WeekClock struct {
	Name    string       `json:"name"`
	Color   string       `json:"color"`
	Moments []WeekMoment `json:"moments"`
	Hours   []int        `json:"hours"`
}

// Week is the draft. Each hour says which list plays: the first one is all the music, and plays wherever nothing else does.
type Week struct {
	Lists    []WeekList  `json:"lists"`
	Hours    []int       `json:"hours"` // 168, from Monday at midnight
	Clocks   []WeekClock `json:"clocks"`
	Energy   [][]int     `json:"energy"`
	Rotation string      `json:"rotation"` // one of the ready ones, or nothing: see RotationStyles
	Settled  bool        `json:"settled"`  // what is there today is not new music: almost all of it has just arrived
	Turns    []WeekTurn  `json:"turns"`
	Keep     []uint      `json:"keep"`
	Notes    []string    `json:"notes"`
}

const (
	weekHours  = 7 * 24
	weekLists  = 24
	weekTurns  = 60
	weekFresh  = 60 // days: younger than this is new music
	weekEnough = 25 // tracks: with fewer a list is not worth it
)

// ---------------------------------------------------------------- the music that is there

// WeekShare is a part of the library.
type WeekShare struct {
	Name   string  `json:"name"`
	Tracks int     `json:"tracks"`
	Hours  float64 `json:"hours"`
	Mood   int     `json:"mood"` // 0 calm, 1 in between, 2 lively
	energy float64
	heard  int
	from   int
}

type WeekMusic struct {
	Tracks   int         `json:"tracks"`
	Hours    float64     `json:"hours"`
	Tagged   int         `json:"tagged"` // that say their genre
	Dated    int         `json:"dated"`  // and their year
	Fresh    int         `json:"fresh"`
	Measured int         `json:"measured"`
	Spoken   int         `json:"spoken"`
	Jingles  int         `json:"jingles"`
	Genres   []WeekShare `json:"genres"`
	Decades  []WeekShare `json:"decades"`
	Folders  []WeekShare `json:"folders"`
	words    []string    // the genres of what is spoken
}

type weekTrack struct {
	Genre, Year, Path string
	Length, Energy    float64
	UploadedAt        time.Time
}

var (
	spokenWords = []string{"podcast", "speech", "spoken", "talk", "interview", "audiobook", "parlato", "intervista"}
	calmWords   = []string{"classic", "jazz", "ambient", "chill", "lounge", "soul", "acoustic", "folk", "blues", "new age", "bossa", "piano", "instrumental", "ballad", "easy listening", "downtempo", "lo-fi", "lofi", "lo fi", "soundtrack", "opera", "swing", "gospel", "meditation"}
	livelyWords = []string{"dance", "house", "techno", "trance", "electro", "edm", "rock", "metal", "punk", "hip hop", "hip-hop", "rap", "disco", "funk", "latin", "reggaeton", "ska", "drum", "dubstep", "party", "salsa", "samba", "trap", "hard", "grunge", "jungle"}
	genreSplit  = regexp.MustCompile(`\s*[,;/]\s*`)
)

func moodOf(genre string) int {
	g := strings.ToLower(genre)
	has := func(l []string) bool {
		return slices.ContainsFunc(l, func(w string) bool { return strings.Contains(g, w) })
	}
	switch {
	case has(livelyWords):
		return 2
	case has(calmWords):
		return 0
	}
	return 1
}

// WeekMusic looks at the library.
func (e *Engine) WeekMusic(a *App) (*WeekMusic, error) {
	var l []weekTrack
	st := e.Current()
	if err := a.smartQuery(e.id, st.MediaStorageID, &model.SmartRules{}).Joins("LEFT JOIN media_energies me ON me.media_id = m.id").
		Select("m.genre, m.year, m.path, m.length, m.uploaded_at, coalesce(me.energy, -1) AS energy").Scan(&l).Error; err != nil {
		return nil, err
	}
	m := lookAtMusic(l, time.Now())
	m.Jingles = len(e.weekJingles(a))
	return m, nil
}

func lookAtMusic(l []weekTrack, now time.Time) *WeekMusic {
	m := &WeekMusic{}
	genres, decades, folders := map[string]*WeekShare{}, map[string]*WeekShare{}, map[string]*WeekShare{}
	add := func(to map[string]*WeekShare, name string, t weekTrack) *WeekShare {
		k := strings.ToLower(name)
		x := to[k]
		if x == nil {
			x = &WeekShare{Name: name}
			to[k] = x
		}
		x.Tracks, x.Hours = x.Tracks+1, x.Hours+t.Length/3600
		if t.Energy >= 0 {
			x.energy, x.heard = x.energy+t.Energy, x.heard+1
		}
		return x
	}
	var heard []float64
	for _, t := range l {
		g := strings.ToLower(t.Genre)
		if i := slices.IndexFunc(spokenWords, func(w string) bool { return strings.Contains(g, w) }); i >= 0 {
			if m.Spoken++; !slices.Contains(m.words, spokenWords[i]) {
				m.words = append(m.words, spokenWords[i])
			}
			continue
		}
		m.Tracks, m.Hours = m.Tracks+1, m.Hours+t.Length/3600
		if t.Energy >= 0 {
			m.Measured++
			heard = append(heard, t.Energy)
		}
		if t.UploadedAt.After(now.AddDate(0, 0, -weekFresh)) {
			m.Fresh++
		}
		if strings.TrimSpace(t.Genre) != "" {
			m.Tagged++
			for _, one := range genreSplit.Split(strings.TrimSpace(t.Genre), -1) {
				if one != "" {
					add(genres, one, t)
				}
			}
		}
		if y, _ := strconv.Atoi(firstYear.FindString(t.Year)); y >= 1900 && y <= now.Year()+1 {
			m.Dated++
			add(decades, strconv.Itoa(y/10*10), t).from = y / 10 * 10
		}
		if dir, _, ok := strings.Cut(t.Path, "/"); ok {
			add(folders, dir, t)
		}
	}
	slices.Sort(heard)
	sorted := func(from map[string]*WeekShare) []WeekShare {
		out := make([]WeekShare, 0, len(from))
		for _, x := range from {
			x.Mood = moodOf(x.Name)
			if x.heard >= 5 && len(heard) >= 30 { // what was heard is worth more than a name
				at, _ := slices.BinarySearch(heard, x.energy/float64(x.heard))
				x.Mood = min(at*3/len(heard), 2)
			}
			out = append(out, *x)
		}
		slices.SortFunc(out, func(a, b WeekShare) int { return cmp.Or(b.Tracks-a.Tracks, cmp.Compare(a.Name, b.Name)) })
		return out[:min(len(out), 60)]
	}
	m.Genres, m.Decades, m.Folders = sorted(genres), sorted(decades), sorted(folders)
	slices.SortFunc(m.Decades, func(a, b WeekShare) int { return a.from - b.from })
	return m
}

var firstYear = regexp.MustCompile(`(19|20)[0-9][0-9]`)

// ---------------------------------------------------------------- the week

type weekPart struct {
	id    string
	moods [3]bool // which music it wants: calm, in between, lively
	level int     // of energy
}

const (
	calm   = 0
	middle = 1
	lively = 2
)

func moods(moods ...int) (out [3]bool) {
	for _, m := range moods {
		out[m] = true
	}
	return
}

// The parts of the day: when each one begins, for who is listening.
var weekDays = map[string][5]int{ // morning, daytime, afternoon, evening, night
	"all":    {6, 10, 14, 19, 23},
	"work":   {6, 9, 13, 18, 23},
	"travel": {6, 10, 16, 20, 0},
	"night":  {7, 11, 17, 21, 2},
}

var weekKinds = map[string][6]weekPart{ // the last one is the night of Friday and Saturday
	"company": {{i18n.Key("week_morning"), moods(middle, lively), 60}, {i18n.Key("week_daytime"), moods(middle), 50}, {i18n.Key("week_afternoon"), moods(middle, lively), 65}, {i18n.Key("week_evening"), moods(calm, middle), 45}, {i18n.Key("week_night"), moods(calm), 20}, {i18n.Key("week_weekend_night"), moods(lively), 90}},
	"energy":  {{i18n.Key("week_morning"), moods(middle, lively), 75}, {i18n.Key("week_daytime"), moods(middle, lively), 70}, {i18n.Key("week_afternoon"), moods(lively), 85}, {i18n.Key("week_evening"), moods(lively), 85}, {i18n.Key("week_night"), moods(middle), 45}, {i18n.Key("week_weekend_night"), moods(lively), 98}},
	"relax":   {{i18n.Key("week_morning"), moods(calm, middle), 40}, {i18n.Key("week_daytime"), moods(calm), 30}, {i18n.Key("week_afternoon"), moods(calm, middle), 40}, {i18n.Key("week_evening"), moods(calm), 25}, {i18n.Key("week_night"), moods(calm), 10}, {i18n.Key("week_evening"), moods(calm), 25}},
	"past":    {{i18n.Key("week_morning"), moods(middle, lively), 55}, {i18n.Key("week_daytime"), moods(middle), 50}, {i18n.Key("week_afternoon"), moods(middle, lively), 65}, {i18n.Key("week_evening"), moods(calm, middle), 45}, {i18n.Key("week_night"), moods(calm), 20}, {i18n.Key("week_weekend_night"), moods(lively), 85}},
	"words":   {{i18n.Key("week_morning"), moods(middle), 50}, {i18n.Key("week_daytime"), moods(calm, middle), 40}, {i18n.Key("week_afternoon"), moods(middle), 50}, {i18n.Key("week_evening"), moods(calm, middle), 35}, {i18n.Key("week_night"), moods(calm), 15}, {i18n.Key("week_evening"), moods(calm, middle), 40}},
}

var weekColors = map[string]string{"base": "#8a8a84", "week_morning": "#c9a227", "week_daytime": "#2b7fc9", "week_afternoon": "#c9732b", "week_evening": "#7a4fd0", "week_night": "#4b5b8c", "week_weekend_night": "#b8336a", "new": "#2f6f73", "own": "#5b8c2a", "spoken": "#8a6d3b", "jingles": "#a0522d"}

var decadeColors = []string{"#c9732b", "#7a4fd0", "#2b7fc9", "#b8336a", "#5b8c2a", "#c9a227", "#2f6f73"}

func (q *WeekAsked) check() error {
	if _, ok := weekKinds[q.Kind]; !ok {
		return i18n.Err("invalid_data")
	}
	if _, ok := weekDays[q.For]; !ok || !slices.Contains([]string{"little", "some", "lot"}, q.Talk) || !slices.Contains([]string{"few", "some", "many"}, q.New) {
		return i18n.Err("invalid_data")
	}
	q.Own.Value = strings.TrimSpace(q.Own.Value)
	if q.Own.Value == "" || q.Own.Field != "folder" && q.Own.Field != "genre" {
		q.Own = OwnSongs{}
	}
	q.Own.Every = min(max(q.Own.Every, 2), 20)
	return nil
}

// partAt is the part of the day an hour of the week belongs to. On Saturday and Sunday the morning begins two hours later.
func partAt(from [5]int, n int) int {
	day, h := n/24, n%24
	late := h >= 21 && (day == 4 || day == 5) || h < 2 && (day == 5 || day == 6)
	if late {
		return 5
	}
	if day >= 5 {
		from[0], from[1] = from[0]+2, from[1]+1
	}
	// the last one that began before this hour, going back past midnight
	best, far := 0, 24
	for i, f := range from {
		if d := (h - f + 24) % 24; d < far {
			best, far = i, d
		}
	}
	return best
}

// planWeek is the draft for some answers and some music. say gives a name in the language of who asks.
func planWeek(q WeekAsked, m *WeekMusic, now time.Time, say func(id string, args ...any) string) *Week {
	w := &Week{Hours: make([]int, weekHours), Turns: q.Turns, Keep: q.Keep}
	rule := func(field, op, value string) model.SmartRule {
		return model.SmartRule{Field: field, Op: op, Value: value}
	}
	add := func(x WeekList) int {
		x.Smart.Enabled, x.Color = true, cmp.Or(x.Color, weekColors[x.Role])
		w.Lists = append(w.Lists, x)
		return len(w.Lists) - 1
	}
	// what never plays in the music
	var without []model.SmartRule
	for _, g := range m.words {
		without = append(without, rule("genre", "not_contains", g))
	}
	skip := map[string]bool{}
	for _, g := range q.Skip {
		if skip[strings.ToLower(g)] = true; len(without) < MaxRules-3 {
			without = append(without, rule("genre", "is_not", g))
		}
	}
	base := slices.Clone(without)
	past := strconv.Itoa(now.Year() - 15)
	old := 0
	for _, d := range m.Decades {
		if d.from+9 <= now.Year()-15 {
			old += d.Tracks
		}
	}
	if q.Kind == "past" && old >= 2*weekEnough {
		base = append(base, rule("year", "at_most", past))
	}
	if len(base) == 0 {
		base = append(base, rule("minutes", "at_least", "0.5")) // all of them
	}
	add(WeekList{Name: say(i18n.Key("all_the_music")), Role: "base", Smart: model.SmartRules{Rules: base}})

	kind, from := weekKinds[q.Kind], weekDays[q.For]
	parts, daily := make([]int, weekHours), map[int]float64{}
	for n := range parts {
		parts[n] = partAt(from, n)
		daily[parts[n]]++
	}
	w.Energy = make([][]int, 7)
	level := func(n int) int { return kind[parts[(n+weekHours)%weekHours]].level }
	for d := range w.Energy {
		for h := range 24 { // from one part to the next it does not jump
			n := d*24 + h
			w.Energy[d] = append(w.Energy[d], (level(n-1)+2*level(n)+level(n+1))/4)
		}
	}

	if q.Kind == "past" && old >= 2*weekEnough {
		w.decades(m, parts, now, say, add, without)
	} else if m.Tracks > 0 && m.Tagged*10 >= m.Tracks*4 {
		w.genres(m, kind, parts, daily, skip, say, add)
	}
	if fresh := m.Fresh - m.Fresh/10; q.New != "few" && m.Fresh >= weekEnough && m.Fresh*3 < m.Tracks && fresh > 0 {
		n := add(WeekList{Name: say(i18n.Key("new_music")), Role: "new", Smart: model.SmartRules{Rules: append(slices.Clone(without), rule("added", "at_most", strconv.Itoa(weekFresh)))}})
		for d := range 5 { // the hour before the evening
			w.Hours[d*24+(from[3]+23)%24] = n
		}
		if q.New == "many" {
			for d := range 7 {
				w.Hours[d*24+(from[1]+1)%24] = n
			}
		}
	}
	w.Settled = m.Fresh*3 >= m.Tracks
	w.Rotation = map[string]string{"few": "", "some": "calm", "many": "big"}[q.New]
	if q.Own.Field != "" {
		add(WeekList{Name: say(i18n.Key("songs_in_our_language")), Role: "own", Every: q.Own.Every - 1, Smart: model.SmartRules{Rules: []model.SmartRule{rule(q.Own.Field, "is", q.Own.Value)}}})
	}
	w.moments(q, m, parts, say, add)
	return w
}

// genres gives each part of the day the music that suits it. Two parts that want the same music share a list.
func (w *Week) genres(m *WeekMusic, kind [6]weekPart, parts []int, daily map[int]float64, skip map[string]bool, say func(string, ...any) string, add func(WeekList) int) {
	type want struct {
		rules []model.SmartRule
		parts []int
	}
	var all []*want
	of := map[int]*want{}
	for i, p := range kind {
		if daily[i] == 0 {
			continue
		}
		need := daily[i] / 7 // in a day it should not have to begin again
		moods := p.moods
		var l []model.SmartRule
		for range 2 {
			tracks, hours := 0, 0.
			l = nil
			for _, g := range m.Genres {
				if moods[g.Mood] && !skip[strings.ToLower(g.Name)] && len(l) < MaxRules {
					l, tracks, hours = append(l, model.SmartRule{Field: "genre", Op: "is", Value: g.Name}), tracks+g.Tracks, hours+g.Hours
				}
			}
			if tracks < weekEnough || hours < need {
				l = nil
			} else if tracks*10 >= m.Tracks*9 { // the same as all of it
				l = nil
			} else {
				break
			}
			moods[middle] = true // a little less strict
		}
		if l == nil {
			continue
		}
		at := slices.IndexFunc(all, func(x *want) bool { return slices.Equal(x.rules, l) })
		if at < 0 {
			at, all = len(all), append(all, &want{rules: l})
		}
		all[at].parts = append(all[at].parts, i)
		of[i] = all[at]
	}
	lists := map[*want]int{}
	for _, x := range all {
		name, seen := "", map[string]bool{}
		for _, i := range x.parts {
			if id := kind[i].id; !seen[id] {
				if seen[id] = true; name == "" {
					name = say(id)
				} else {
					name = say(i18n.Key("name_and_other"), "name", name, "other", lowerFirst(say(id)))
				}
			}
		}
		lists[x] = add(WeekList{Name: name, Role: "part", Color: weekColors[kind[x.parts[0]].id], Smart: model.SmartRules{Any: true, Rules: x.rules}})
	}
	for n, p := range parts {
		if x := of[p]; x != nil {
			w.Hours[n] = lists[x]
		}
	}
}

func lowerFirst(s string) string {
	r := []rune(s)
	return strings.ToLower(string(r[:min(len(r), 1)])) + string(r[min(len(r), 1):])
}

// decades gives the morning, the afternoon and the evening of each day a decade of their own, and the next day they move on.
func (w *Week) decades(m *WeekMusic, parts []int, now time.Time, say func(string, ...any) string, add func(WeekList) int, without []model.SmartRule) {
	var l []int
	for _, d := range m.Decades {
		if d.Tracks >= weekEnough && d.Hours >= 1.5 && d.from+9 <= now.Year()-15 && len(l) < len(decadeColors) {
			name := say(i18n.Key("the_n_s"), "n", d.from%100)
			if d.from >= 2000 || d.from%100 == 0 {
				name = say(i18n.Key("the_n_s"), "n", strconv.Itoa(d.from))
			}
			l = append(l, add(WeekList{Name: name, Role: "part", Color: decadeColors[len(l)], Smart: model.SmartRules{Rules: append(slices.Clone(without),
				model.SmartRule{Field: "year", Op: "at_least", Value: strconv.Itoa(d.from)}, model.SmartRule{Field: "year", Op: "at_most", Value: strconv.Itoa(d.from + 9)})}}))
		}
	}
	if len(l) == 0 {
		return
	}
	turn := map[int]int{0: 0, 2: 1, 3: 2}
	for n, p := range parts {
		if k, ok := turn[p]; ok {
			w.Hours[n] = l[(n/24+k)%len(l)]
		}
	}
}

// moments are the jingles and what is spoken, at the same minutes of every hour.
func (w *Week) moments(q WeekAsked, m *WeekMusic, parts []int, say func(string, ...any) string, add func(WeekList) int) {
	var day, night []WeekMoment
	if m.Jingles > 0 {
		n := add(WeekList{Name: say(i18n.Key("jingles_of_the_week")), Role: "jingles"})
		for _, at := range map[string][]int{"little": {0, 30}, "some": {0, 20, 40}, "lot": {0, 15, 30, 45}}[q.Talk] {
			day = append(day, WeekMoment{at, n})
		}
		night = append(night, WeekMoment{30, n})
	}
	if m.Spoken > 0 && q.Talk != "little" {
		var any []model.SmartRule
		for _, g := range m.words {
			any = append(any, model.SmartRule{Field: "genre", Op: "contains", Value: g})
		}
		n := add(WeekList{Name: say(i18n.Key("the_spoken_part")), Role: "spoken", Smart: model.SmartRules{Any: true, Rules: any}})
		for _, at := range map[string][]int{"some": {30}, "lot": {10, 40}}[q.Talk] {
			day = append(day, WeekMoment{at, n})
		}
	}
	slices.SortStableFunc(day, func(a, b WeekMoment) int { return a.At - b.At })
	clock := func(id, color string, l []WeekMoment, on func(part int) bool) {
		c := WeekClock{Name: say(id), Color: color, Moments: l}
		for n, p := range parts {
			if on(p) {
				c.Hours = append(c.Hours, n)
			}
		}
		if len(l) > 0 && len(c.Hours) > 0 {
			w.Clocks = append(w.Clocks, c)
		}
	}
	clock(i18n.Key("the_hour_of_the_day"), "#2f6f73", day, func(p int) bool { return p != 4 })
	clock(i18n.Key("the_hour_of_the_night"), "#4b5b8c", night, func(p int) bool { return p == 4 })
}

// PlanWeek prepares the draft, counts what is really there, and says honestly where it is too little.
func (e *Engine) PlanWeek(a *App, q WeekAsked, lang string) (*Week, error) {
	if err := q.check(); err != nil {
		return nil, err
	}
	m, err := e.WeekMusic(a)
	if err != nil {
		return nil, err
	}
	if m.Tracks == 0 {
		return nil, i18n.Err("there_is_no_music_for_a_week_yet")
	}
	w := planWeek(q, m, time.Now(), func(id string, args ...any) string { return i18n.T(lang, id, args...) })
	if err := e.countWeek(a, w); err != nil {
		return nil, err
	}
	if w.Lists[0].Tracks == 0 {
		return nil, i18n.Err("nothing_is_left_to_play")
	}
	w.Notes = weekNotes(q, m, w)
	return w, nil
}

func (e *Engine) countWeek(a *App, w *Week) error {
	st := e.Current()
	for i := range w.Lists {
		x := &w.Lists[i]
		var n struct {
			N int
			S float64
		}
		if x.Role == "jingles" {
			x.Tracks = len(e.weekJingles(a))
			continue
		}
		if err := a.DB.Table("(?) AS x", a.smartQuery(e.id, st.MediaStorageID, &x.Smart).Select("m.length")).Select("count(*) AS n, coalesce(sum(length), 0) AS s").Scan(&n).Error; err != nil {
			return err
		}
		x.Tracks, x.Hours = n.N, n.S/3600
	}
	return nil
}

// weekNotes are the honest words.
func weekNotes(q WeekAsked, m *WeekMusic, w *Week) []string {
	out := []string{}
	note := func(id string, args ...any) { out = append(out, i18n.Note(id, args...)) }
	round := func(h float64) any { return strconv.FormatFloat(float64(int(h*10+.5))/10, 'f', -1, 64) }
	if h := w.Lists[0].Hours; h < 24 {
		note("week_too_little_music", "hours", round(h), "times", max(int(24/max(h, .1)+.5), 2))
	} else if h < 48 {
		note("week_little_music", "hours", round(h))
	}
	if q.Kind == "past" && !slices.ContainsFunc(w.Lists, func(x WeekList) bool {
		return x.Smart.Rules != nil && slices.ContainsFunc(x.Smart.Rules, func(r model.SmartRule) bool { return r.Field == "year" })
	}) {
		note("week_no_years", "n", m.Dated, "total", m.Tracks)
	} else if q.Kind != "past" && m.Tagged*10 < m.Tracks*4 {
		note("week_no_genres", "n", m.Tagged, "total", m.Tracks)
	}
	hours := make([]int, len(w.Lists))
	for _, l := range w.Hours {
		hours[l]++
	}
	for i, x := range w.Lists[1:] {
		if on := float64(hours[i+1]) / 7; x.Role == "part" && x.Hours < on*1.2 {
			note("week_list_is_short", "name", x.Name, "hours", round(x.Hours), "on", round(on))
		}
		if x.Role == "own" && x.Tracks < weekEnough {
			note("week_few_of_our_songs", "n", x.Tracks)
		}
	}
	if m.Jingles == 0 {
		note("week_no_jingles")
	}
	if q.Talk != "little" && m.Spoken == 0 {
		note("week_nothing_spoken")
	}
	if q.New != "few" && m.Fresh == 0 {
		note("week_nothing_new", "days", weekFresh)
	} else if q.New != "few" && w.Settled {
		note("week_all_is_new")
	}
	if m.Measured*2 < m.Tracks {
		note("week_energy_later", "n", m.Measured, "total", m.Tracks)
	}
	return out
}

// weekJingles are those the station plays by itself today, and those it made here. The playlists with hours of their own keep theirs.
func (e *Engine) weekJingles(a *App) (ids []uint) {
	a.DB.Raw(`SELECT DISTINCT m.id FROM media m WHERE m.length > 0 AND (m.id IN (SELECT media_id FROM jingles WHERE station_id = @id)
		OR m.id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = @id AND p.is_jingle AND p.is_enabled AND p.source = 'songs'
			AND NOT EXISTS (SELECT 1 FROM schedule_items s WHERE s.playlist_id = p.id))) ORDER BY m.id`, map[string]any{"id": e.id}).Scan(&ids)
	return ids
}

// ---------------------------------------------------------------- what is there today

// WeekNow is a playlist or a clock of today.
type WeekNow struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	Show string `json:"show"` // whose it is
	Keep bool   `json:"keep"` // better if it stays
}

// WeekToday are the playlists that would be switched off, unless somebody keeps them. Those that only play when something else asks
// for them stay out of it.
func (e *Engine) WeekToday(a *App) (out []WeekNow) {
	out = []WeekNow{}
	shows := map[uint]string{}
	var l []model.Show
	a.DB.Where("station_id = ? AND is_enabled", e.id).Find(&l)
	for _, s := range l {
		for _, id := range append(slices.Clone(s.Playlists), s.BreakPlaylist) {
			shows[id] = s.Name
		}
	}
	for _, p := range e.weekPlaylists(a) {
		if p.IsJingle && len(p.Schedule) > 0 {
			continue
		}
		out = append(out, WeekNow{p.ID, p.Name, shows[p.ID], !p.IsJingle && (shows[p.ID] != "" || p.Type != model.PlaylistDefault || p.Source == model.SourceRemote && len(p.Schedule) > 0)})
	}
	return out
}

func (e *Engine) weekPlaylists(a *App) (l []*model.Playlist) {
	a.DB.Preload("Schedule").Where("station_id = ? AND is_enabled AND type <> ?", e.id, model.PlaylistAdvanced).Order("id").Find(&l)
	return l
}

// weekOff are the ones that go off with a week. Without jingles of its own it leaves those that are there.
func (e *Engine) weekOff(a *App, w *Week) (off []uint) {
	jingles := slices.ContainsFunc(w.Lists, func(x WeekList) bool { return x.Role == "jingles" })
	for _, p := range e.weekPlaylists(a) {
		if !slices.Contains(w.Keep, p.ID) && !(p.IsJingle && (!jingles || len(p.Schedule) > 0)) {
			off = append(off, p.ID)
		}
	}
	return off
}

// ---------------------------------------------------------------- from the draft to the real things

const weekMinutes = weekHours * 60

// weekTaken says which minutes of the week belong to a playlist that stays.
func weekTaken(l []*model.Playlist, keep []uint, today string) []bool {
	out := make([]bool, weekMinutes)
	for _, p := range l {
		if !slices.Contains(keep, p.ID) || p.Type != model.PlaylistDefault || p.IsJingle {
			continue
		}
		for _, s := range p.Schedule {
			if s.StartTime == s.EndTime || s.EndDate != "" && s.EndDate < today {
				continue
			}
			long := (dayMinute(s.EndTime) - dayMinute(s.StartTime) + 1440) % 1440
			for d := 1; d <= 7; d++ {
				if len(s.Days) == 0 || slices.Contains(s.Days, d) {
					for k := range long {
						out[((d-1)*1440+dayMinute(s.StartTime)+k)%weekMinutes] = true
					}
				}
			}
		}
	}
	return out
}

func dayMinute(hhmm int) int { return hhmm/100*60 + hhmm%100 }

// weekSlots are the times of a list: one for the days that are alike.
func weekSlots(hours []int, taken []bool, list int) (out []model.ScheduleItem) {
	on := func(k int) bool { k = (k + weekMinutes) % weekMinutes; return hours[k/60] == list && !taken[k] }
	const most = 12 * 60 // longer ones are cut in two: an item cannot last a day
	put := func(from, long int) {
		for long > 0 {
			n := min(long, most)
			day, at, end := from/1440%7+1, from%1440, (from+n)%1440
			a, b := at/60*100+at%60, end/60*100+end%60
			if i := slices.IndexFunc(out, func(x model.ScheduleItem) bool { return x.StartTime == a && x.EndTime == b }); i >= 0 {
				out[i].Days = append(out[i].Days, day)
			} else {
				out = append(out, model.ScheduleItem{StartTime: a, EndTime: b, Days: []int{day}})
			}
			from, long = from+n, long-n
		}
	}
	first := 0
	for first < weekMinutes && !(on(first) && !on(first-1)) {
		first++
	}
	if first == weekMinutes { // always, or never
		if on(0) {
			put(0, weekMinutes)
		}
	} else {
		for k := first; k < first+weekMinutes; k++ {
			if on(k) {
				n := 1
				for on(k+n) && n < weekMinutes {
					n++
				}
				put(k, n)
				k += n
			}
		}
	}
	for i := range out {
		slices.Sort(out[i].Days)
	}
	slices.SortFunc(out, func(a, b model.ScheduleItem) int { return cmp.Or(a.Days[0]-b.Days[0], a.StartTime-b.StartTime) })
	return out
}

// Check refuses a draft that means nothing: it comes from a browser.
func (w *Week) Check() error {
	wrong := i18n.Err("invalid_data")
	if len(w.Lists) == 0 || len(w.Lists) > weekLists || len(w.Hours) != weekHours || len(w.Clocks) > 8 || len(w.Turns) > weekTurns || w.Lists[0].Role != "base" {
		return wrong
	}
	for i := range w.Lists {
		x := &w.Lists[i]
		if x.Name = Clip(OneLine(x.Name), 80); x.Name == "" {
			return i18n.Err("give_each_part_a_name")
		}
		if !weekColor.MatchString(x.Color) {
			x.Color = weekColors["base"]
		}
		if x.Role == "jingles" {
			x.Smart = model.SmartRules{}
			continue
		}
		if x.Role == "base" && i > 0 || !slices.Contains([]string{"base", "part", "new", "own", "spoken"}, x.Role) {
			return wrong
		}
		x.Every, x.Smart.Enabled = min(max(x.Every, 1), 100), true
		if err := CheckSmart(&x.Smart); err != nil {
			return err
		}
	}
	for _, l := range w.Hours {
		if l < 0 || l >= len(w.Lists) || !slices.Contains([]string{"base", "part", "new"}, w.Lists[l].Role) {
			return wrong
		}
	}
	for i := range w.Clocks {
		c := &w.Clocks[i]
		if c.Name = Clip(OneLine(c.Name), 80); c.Name == "" || len(c.Moments) > 60 || !weekColor.MatchString(c.Color) || slices.ContainsFunc(c.Hours, func(h int) bool { return h < 0 || h >= weekHours }) ||
			slices.ContainsFunc(c.Moments, func(x WeekMoment) bool { return x.At < 0 || x.At > 59 || x.List < 0 || x.List >= len(w.Lists) }) {
			return wrong
		}
		slices.Sort(c.Hours)
		c.Hours = slices.Compact(c.Hours)
	}
	if w.Rotation != "" && !slices.ContainsFunc(RotationStyles, func(r model.Rotation) bool { return r.Style == w.Rotation }) {
		return wrong
	}
	for _, x := range w.Turns {
		if dayMinute(x.From) >= 1440 || dayMinute(x.To) >= 1440 || x.From < 0 || x.To < 0 || x.From%100 > 59 || x.To%100 > 59 || x.From == x.To || len(x.Days) == 0 || slices.ContainsFunc(x.Days, func(d int) bool { return d < 1 || d > 7 }) {
			return i18n.Err("a_live_show_needs_days_and_hours")
		}
	}
	if w.Energy == nil {
		return nil
	}
	return CheckEnergy(&model.EnergyCurve{Days: w.Energy})
}

var weekColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// real makes the playlists and the clocks of a draft, with the numbers of the playlists from first on: the clocks point at those.
func (e *Engine) real(a *App, w *Week, id func(list int) uint) (pls []*model.Playlist, clocks []*model.Clock) {
	now := time.Now()
	taken := weekTaken(e.weekPlaylists(a), w.Keep, now.In(e.Loc()).Format("2006-01-02"))
	for i, x := range w.Lists {
		p := &model.Playlist{ID: id(i), StationID: e.id, Name: x.Name, Color: x.Color, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3, PerSongs: 3, PerMinutes: 30,
			AvoidDuplicates: true, InRequests: true, InOnDemand: true, Smart: x.Smart, CreatedAt: now, Members: []model.GroupMember{}, Schedule: []model.ScheduleItem{}}
		switch x.Role {
		case "part", "new":
			if p.Schedule = weekSlots(w.Hours, taken, i); len(p.Schedule) == 0 { // nobody gave it an hour: it waits
				p.Type = model.PlaylistAdvanced
			}
		case "own":
			p.Type, p.PerSongs = model.PlaylistPerSongs, x.Every
		case "spoken":
			p.Type, p.InRequests, p.InOnDemand = model.PlaylistAdvanced, false, false
		case "jingles":
			p.Type, p.InRequests, p.InOnDemand, p.IsJingle, p.AvoidDuplicates = model.PlaylistAdvanced, false, false, true, false
		}
		pls = append(pls, p)
	}
	for _, c := range w.Clocks {
		x := &model.Clock{StationID: e.id, Name: c.Name, Color: c.Color, Slots: []model.ClockSlot{}, Hours: c.Hours, IsEnabled: true, CreatedAt: now}
		for _, m := range c.Moments {
			x.Slots = append(x.Slots, model.ClockSlot{At: m.At, Do: model.ClockPlaylist, PlaylistID: id(m.List), Count: 1})
		}
		clocks = append(clocks, x)
	}
	return pls, clocks
}

func (w *Week) rotation(now time.Time) (r model.Rotation) {
	r.Groups = []model.RotationGroup{}
	for _, s := range RotationStyles {
		if s.Style == w.Rotation {
			r = s
			r.Enabled = true
		}
	}
	if w.Settled {
		r.From = &now
	}
	return r
}

// weekTry is a draft in the dress rehearsal: playlists that are nowhere, with their tracks.
type weekTry struct {
	pls      []*model.Playlist
	clocks   []*model.Clock
	rows     []*draftRow
	off      []uint
	energy   model.EnergyCurve
	rotation model.Rotation
	turns    []block
}

const trialID = 1 << 40 // further than any real one

// RehearseWeek tries a draft. Nothing is written.
func (e *Engine) RehearseWeek(ctx context.Context, a *App, w *Week, from, to time.Time) (*Rehearsal, error) {
	if err := w.Check(); err != nil {
		return nil, err
	}
	now := time.Now()
	x := &weekTry{off: e.weekOff(a, w), energy: model.EnergyCurve{Enabled: w.Energy != nil, Days: w.Energy}, rotation: w.rotation(now)}
	x.pls, x.clocks = e.real(a, w, func(i int) uint { return trialID + uint(i) })
	t := &tuned{station: e.id}
	if x.rotation.From != nil {
		t.from = *x.rotation.From
	}
	st, rnd := e.Current(), rand.New(rand.NewSource(now.Truncate(time.Hour).Unix()))
	const cols = "m.id AS media_id, m.song_id, m.title, m.artist, m.artists, m.bpm, m.music_key, m.length"
	for _, p := range x.pls {
		p.IsEnabled = true
		q := a.DB.Table("media AS m").Where("m.id IN ?", append(e.weekJingles(a), 0))
		if !p.IsJingle {
			q = a.smartQuery(e.id, st.MediaStorageID, &p.Smart)
		}
		var rows []*draftRow
		if err := q.Joins(strings.TrimSpace(t.joins()), e.id).Select(cols+t.cols(), t.from).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, r := range rows {
			r.Item.RowID, r.PlaylistID, r.Pending, r.ShufflePos = trialID+uint(len(x.rows)), p.ID, true, rnd.Int()
			x.rows = append(x.rows, r)
		}
	}
	names := map[uint]string{}
	var djs []model.Streamer
	a.DB.Where("station_id = ?", e.id).Find(&djs)
	for i := range djs {
		names[djs[i].ID] = djs[i].Name()
	}
	for _, k := range w.Turns {
		for _, o := range schedule.Between([]model.ScheduleItem{k.item()}, from.In(e.Loc()).Add(-24*time.Hour), to) {
			if names[k.DJ] != "" {
				x.turns = append(x.turns, block{o.Start, o.End, "live", names[k.DJ]})
			}
		}
	}
	return e.rehearse(ctx, from, to, nil, x)
}

func (k WeekTurn) item() model.ScheduleItem {
	return model.ScheduleItem{StartTime: k.From, EndTime: k.To, Days: k.Days}
}

func (d *drafted) add(x *weekTry) {
	for _, r := range x.rows {
		d.rows[r.PlaylistID], d.byID[r.Item.RowID] = append(d.rows[r.PlaylistID], r), r
	}
	for _, p := range x.pls {
		d.sort(p)
	}
}

// tuneTrial is tune for a draft.
func (e *Engine) tuneTrial(p *planner, x *weekTry, now time.Time) {
	p.clocks, p.swap, p.mood, p.aging = x.clocks, nil, nil, nil
	p.tuned = &tuned{station: e.id}
	if x.rotation.From != nil {
		p.tuned.from = *x.rotation.From
	}
	if ranks := e.ranksNow(); x.energy.Enabled && len(ranks) > 0 {
		p.mood = &mood{x.energy.Days, ranks, p.loc}
	}
	if !x.rotation.Enabled {
		return
	}
	p.aging = &aging{groups: x.rotation.Groups, since: map[string]time.Time{}, classic: map[uint]bool{}, played: map[string]time.Time{}}
	quiet := map[uint]bool{} // jingles do not get old
	for _, pl := range x.pls {
		quiet[pl.ID] = pl.IsJingle
	}
	old := p.aging.old(now)
	for _, r := range x.rows {
		if quiet[r.PlaylistID] {
			continue
		}
		if r.Item.Since.After(old) && len(p.aging.rows) < 5000 {
			p.aging.rows = append(p.aging.rows, agingRow{r.Item, r.PlaylistID})
			p.aging.since[r.Item.SongID] = r.Item.Since
		} else {
			p.aging.classic[r.PlaylistID] = true
		}
	}
	slices.SortStableFunc(p.aging.rows, func(a, b agingRow) int { return b.Item.Since.Compare(a.Item.Since) })
}

// AirWeek puts a draft on air, in one change that can be undone. What was there is switched off, and stays. The new playlists fill
// while they are still off, outside of the change: with a large library it would be too long to be put back.
func (e *Engine) AirWeek(a *App, w *Week) (made []uint, err error) {
	if err = w.Check(); err != nil {
		return nil, err
	}
	now := time.Now()
	off := e.weekOff(a, w)
	for _, k := range w.Turns {
		var n int64
		if a.DB.Model(&model.Streamer{}).Where("station_id = ? AND id = ?", e.id, k.DJ).Count(&n); n == 0 {
			return nil, i18n.Err("choose_who_goes_live")
		}
	}
	var clocksOff []uint
	a.DB.Model(&model.Clock{}).Where("station_id = ? AND is_enabled", e.id).Pluck("id", &clocksOff)
	pls, _ := e.real(a, w, func(int) uint { return 0 })
	for _, p := range pls {
		if err = a.DB.Create(p).Error; err != nil {
			break
		}
		made = append(made, p.ID)
	}
	defer func() {
		if err != nil && len(made) > 0 {
			a.DB.Where("station_id = ? AND id IN ?", e.id, made).Delete(&model.Playlist{})
		}
	}()
	if err != nil {
		return nil, err
	}
	store := e.Current().MediaStorageID
	for i, p := range pls {
		if p.IsJingle {
			e.app.AddToPlaylist(p.ID, e.weekJingles(a), false)
			continue
		}
		// As SyncSmart would, all at once: one by one fifty thousand tracks take twenty seconds.
		r := e.app.DB.Exec(`INSERT INTO playlist_media (playlist_id, media_id, position, shuffle_pos, pending, from_folder, from_rules)
			SELECT ?, x.id, row_number() OVER (), floor(random() * 2000000000), true, false, true FROM (?) AS x`, p.ID, e.app.smartQuery(e.id, store, &p.Smart).Select("m.id"))
		if err = r.Error; err == nil && i == 0 && r.RowsAffected == 0 {
			err = i18n.Err("nothing_is_left_to_play")
		}
		if err != nil {
			return nil, err
		}
	}
	_, clocks := e.real(a, w, func(i int) uint { return pls[i].ID })
	err = a.DB.Transaction(func(tx *gorm.DB) error {
		do := []error{
			tx.Model(&model.Playlist{}).Where("station_id = ? AND id IN ?", e.id, append(off, 0)).Update("is_enabled", false).Error,
			tx.Model(&model.Clock{}).Where("station_id = ? AND id IN ?", e.id, append(clocksOff, 0)).Update("is_enabled", false).Error,
			tx.Model(&model.Playlist{}).Where("id IN ?", made).Update("is_enabled", true).Error,
		}
		for _, c := range clocks {
			do = append(do, tx.Create(c).Error)
		}
		for _, k := range w.Turns {
			it := k.item()
			it.StreamerID = new(k.DJ)
			do = append(do, tx.Create(&it).Error)
		}
		st := &model.Station{Rotation: w.rotation(now), Energy: model.EnergyCurve{Enabled: w.Energy != nil, Days: w.Energy}}
		cols := []any{"Rotation"}
		if w.Energy != nil {
			cols = append(cols, "Energy")
		}
		do = append(do, tx.Model(&model.Station{ID: e.id}).Select(cols[0], cols[1:]...).Updates(st).Error)
		for _, err := range do {
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	e.DJsChanged()
	e.Reload()
	e.MarkDirty()
	go e.app.MeasureMissing()
	for _, k := range []string{"playlists", "clocks", "shifts"} {
		a.Bus.Publish(e.id, k, nil, false)
	}
	return made, nil
}
