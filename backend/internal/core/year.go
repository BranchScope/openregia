package core

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The story of the year: what went on air and how long people listened, from what is already there. Nothing is asked about the
// single people who listened: their listens are kept for less than a year, and a story can do without.

const (
	yearKept  = time.Hour // the year in progress, before it is counted again
	yearNight = 5         // the night is from midnight to this hour
	yearLoved = 3         // hearts: with fewer a track says something about one person
)

// YearParts are what a station can keep for itself.
var YearParts = []string{"hours", "months", "day", "clock", "nights", "peak", "air", "shows", "tracks", "hearts", "first"}

type Year struct {
	Year int       `json:"year"`
	Zone string    `json:"zone"`
	From time.Time `json:"from"`
	To   time.Time `json:"to"` // now, when it is not over
	Over bool      `json:"over"`

	Seconds float64    `json:"seconds"`          // listened
	Months  []float64  `json:"months,omitempty"` // the same, month by month
	Hours   []float64  `json:"hours,omitempty"`  // and by hour of the day
	Day     *YearDay   `json:"day,omitempty"`    // the one with the most
	Nights  float64    `json:"nights"`           // listened between midnight and five
	Night   *YearDay   `json:"night,omitempty"`
	Peak    int        `json:"peak"`
	PeakAt  *time.Time `json:"peak_at,omitempty"`

	Plays   int     `json:"plays"`
	Songs   int     `json:"songs"` // different ones
	Artists int     `json:"artists"`
	Lives   int     `json:"lives"`
	OnMic   float64 `json:"on_mic"` // seconds

	Shows  []MonthShow  `json:"shows,omitempty"`
	Tracks []MonthTrack `json:"tracks,omitempty"`
	Hearts int          `json:"hearts"`
	Loved  []YearSong   `json:"loved,omitempty"`
	First  *YearSong    `json:"first,omitempty"`
}

type YearDay struct {
	Date    string  `json:"date"`
	Seconds float64 `json:"seconds"`
}

type YearSong struct {
	Title  string     `json:"title"`
	Artist string     `json:"artist"`
	Hearts int        `json:"hearts,omitempty"`
	At     *time.Time `json:"at,omitempty"`
}

// yearSpan gives the beginning and the end of a year at the station.
func yearSpan(year int, now time.Time) (from, to time.Time, over bool, err error) {
	from = time.Date(year, 1, 1, 0, 0, 0, 0, now.Location())
	if year < 2000 || from.After(now) {
		return from, to, false, i18n.Err("choose_another_year")
	}
	if to = from.AddDate(1, 0, 0); to.After(now) {
		return from, now, false, nil
	}
	return from, to, true, nil
}

// Year is a year of this station. One that is over is counted once and kept, like the months.
func (e *Engine) Year(year int) (*Year, error) {
	now := time.Now().In(e.Loc())
	var y *Year
	var err error
	count := func() (*Year, error) { y, err = e.storedYear(year, now); return y, err }
	if year != now.Year() {
		y, _ = count()
	} else if y = e.year.get(yearKept, count); err == nil && y != nil && y.Year != year { // it was the one before
		e.year.forget()
		y = e.year.get(yearKept, count)
	}
	if err != nil || y == nil {
		return nil, err
	}
	out := *y
	out.Tracks = e.withCovers(y.Tracks)
	return &out, nil
}

func (e *Engine) storedYear(year int, now time.Time) (*Year, error) {
	a, name := e.app, strconv.Itoa(year)
	from, to, over, err := yearSpan(year, now)
	if err != nil {
		return nil, err
	}
	a.counting.Lock()
	defer a.counting.Unlock()
	if over {
		if y, err := readMonth[Year](a, e.id, 0, name); y != nil || err != nil {
			return y, err
		}
	}
	a.FillListened()
	y := &Year{Year: year, Zone: e.st.Load().Timezone, From: from, To: to, Over: over}
	if err := e.countYear(y); err != nil {
		return nil, err
	}
	if !over || a.Passive() || y.Plays == 0 && y.Seconds == 0 {
		return y, nil
	}
	b, err := json.Marshal(y)
	if err != nil {
		return nil, err
	}
	return y, a.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.MonthPage{StationID: e.id, Month: name, Data: b, MadeAt: time.Now()}).Error
}

type yearHour struct {
	Day     string
	Hour    int
	Seconds float64
}

func (e *Engine) countYear(y *Year) error {
	db, m := e.app.DB, &Month{From: y.From, To: y.To, Shows: []MonthShow{}, Tracks: []MonthTrack{}, Hours: make([]float64, 24)}
	var rows []yearHour
	err := db.Raw(`SELECT to_char(moment AT TIME ZONE @zone, 'YYYY-MM-DD') AS day, extract(hour FROM moment AT TIME ZONE @zone)::int AS hour, sum(avg * samples) * 60 AS seconds
		FROM (SELECT moment, avg, samples FROM analytics WHERE station_id = @id AND period = 'hour' AND moment >= @from AND moment < @to
			UNION ALL SELECT moment, avg, samples FROM viewer_samples WHERE station_id = @id AND kind <> 'all' AND moment >= @from AND moment < @to) x GROUP BY 1, 2 ORDER BY 1, 2`, e.at(m)).Scan(&rows).Error
	if err != nil {
		return err
	}
	y.add(rows)
	for _, f := range []func(*Month) error{e.monthHours, e.monthShows, e.monthTracks} {
		if err := f(m); err != nil {
			return err
		}
	}
	y.Peak, y.PeakAt, y.Shows, y.Tracks = m.Peak, m.PeakAt, m.Shows, m.Tracks
	var air struct{ Plays, Songs, Artists int }
	err = db.Raw(`SELECT count(*) AS plays, count(DISTINCT song_id) AS songs, count(DISTINCT nullif(lower(artist), '')) AS artists FROM song_histories
		WHERE station_id = @id AND visible AND streamer_id IS NULL AND song_id <> '' AND started_at >= @from AND started_at < @to`, e.at(m)).Scan(&air).Error
	if err != nil {
		return err
	}
	y.Plays, y.Songs, y.Artists = air.Plays, air.Songs, air.Artists
	var mic struct {
		Lives   int
		Seconds float64
	}
	err = db.Raw(`SELECT count(*) AS lives, coalesce(sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), @to) - started_at)), 0) AS seconds FROM live_sessions WHERE station_id = @id AND started_at >= @from AND started_at < @to`, e.at(m)).Scan(&mic).Error
	if err != nil {
		return err
	}
	y.Lives, y.OnMic = mic.Lives, mic.Seconds
	var first []model.SongHistory
	if err := db.Where("station_id = ? AND visible AND song_id <> '' AND started_at >= ? AND started_at < ?", e.id, y.From, y.To).Order("started_at").Limit(1).Find(&first).Error; err != nil {
		return err
	}
	for _, h := range first {
		y.First = &YearSong{Title: h.Title, Artist: h.Artist, At: &h.StartedAt}
	}
	var hearts int64
	if err := db.Model(&model.Heart{}).Where("station_id = ? AND created_at >= ? AND created_at < ?", e.id, y.From, y.To).Count(&hearts).Error; err != nil {
		return err
	}
	y.Hearts = int(hearts)
	return db.Raw(`SELECT max(title) AS title, max(artist) AS artist, count(*) AS hearts FROM hearts WHERE station_id = @id AND created_at >= @from AND created_at < @to
		GROUP BY song_id HAVING count(*) >= @least ORDER BY hearts DESC, title LIMIT 5`, map[string]any{"id": e.id, "from": y.From, "to": y.To, "least": yearLoved}).Scan(&y.Loved).Error
}

// add puts together the hours of a year: its months, its days, its nights.
func (y *Year) add(rows []yearHour) {
	y.Months, y.Hours = make([]float64, 12), make([]float64, 24)
	days, nights := map[string]float64{}, map[string]float64{}
	best := func(was *YearDay, all map[string]float64, day string) *YearDay {
		if all[day] > 0 && (was == nil || all[day] > was.Seconds) {
			return &YearDay{day, all[day]}
		}
		return was
	}
	for _, r := range rows {
		month, err := strconv.Atoi(r.Day[5:7])
		if err != nil || month < 1 || month > 12 || r.Hour < 0 || r.Hour > 23 {
			continue
		}
		y.Seconds += r.Seconds
		y.Months[month-1] += r.Seconds
		y.Hours[r.Hour] += r.Seconds
		days[r.Day] += r.Seconds
		y.Day = best(y.Day, days, r.Day)
		if r.Hour < yearNight {
			y.Nights += r.Seconds
			nights[r.Day] += r.Seconds
			y.Night = best(y.Night, nights, r.Day)
		}
	}
}

// Shown is the year without the parts that the station keeps for itself.
func (y Year) Shown(hidden []string) *Year {
	for _, part := range hidden {
		switch part {
		case "hours":
			y.Seconds = 0
		case "months":
			y.Months = nil
		case "day":
			y.Day = nil
		case "clock":
			y.Hours = nil
		case "nights":
			y.Nights, y.Night = 0, nil
		case "peak":
			y.Peak, y.PeakAt = 0, nil
		case "air":
			y.Plays, y.Songs, y.Artists, y.Lives, y.OnMic = 0, 0, 0, 0, 0
		case "shows":
			y.Shows = nil
		case "tracks":
			y.Tracks = nil
		case "hearts":
			y.Hearts, y.Loved = 0, nil
		case "first":
			y.First = nil
		}
	}
	// What is hidden must not be read from the rest: the months added up are the hours of the year.
	if slices.Contains(hidden, "hours") {
		y.Months, y.Hours = shares(y.Months), shares(y.Hours)
		hide := func(d *YearDay) *YearDay {
			if d == nil {
				return nil
			}
			return &YearDay{Date: d.Date}
		}
		y.Day, y.Night, y.Nights = hide(y.Day), hide(y.Night), 0
		y.Shows, y.Tracks = slices.Clone(y.Shows), slices.Clone(y.Tracks)
		for i := range y.Shows {
			y.Shows[i].Seconds = 0
		}
		for i := range y.Tracks {
			y.Tracks[i].Seconds = 0
		}
	}
	y.Tracks = slices.Clone(y.Tracks) // the numbers of the library are of no use to others
	for i := range y.Tracks {
		y.Tracks[i].MediaID = nil
	}
	return &y
}

// shares leaves only how the parts compare: the highest is 1.
func shares(l []float64) []float64 {
	if l == nil {
		return nil
	}
	top, out := slices.Max(l), make([]float64, len(l))
	for i := range l {
		if top > 0 {
			out[i] = float64(int(l[i]/top*100+.5)) / 100
		}
	}
	return out
}

// Years are those that can be told, from the last one back.
func (e *Engine) Years() []int {
	l := e.Months()
	out := []int{}
	for _, m := range l {
		if y, err := strconv.Atoi(m[:4]); err == nil && !slices.Contains(out, y) {
			out = append(out, y)
		}
	}
	return out
}

// YearPage is how a station tells a year. Until somebody decides, nobody else sees it.
func (e *Engine) YearPage(year int) model.YearPage {
	p := model.YearPage{StationID: e.id, Year: year, Hidden: []string{}}
	e.app.DB.Where("station_id = ? AND year = ?", e.id, year).Limit(1).Find(&p)
	return p
}

// SaveYearPage puts the story of a year on the public page, or takes it away.
func (e *Engine) SaveYearPage(db *gorm.DB, p model.YearPage) (model.YearPage, error) {
	if _, _, _, err := yearSpan(p.Year, time.Now().In(e.Loc())); err != nil {
		return p, err
	}
	if p.Words = strings.TrimSpace(p.Words); len([]rune(p.Words)) > 600 {
		return p, i18n.Err("these_words_are_too_long", "n", 600)
	}
	p.Hidden = append([]string{}, slices.Sorted(slices.Values(p.Hidden))...) // never null: the page reads a list
	p.Hidden = slices.DeleteFunc(slices.Compact(p.Hidden), func(s string) bool { return !slices.Contains(YearParts, s) })
	p.StationID = e.id
	err := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "station_id"}, {Name: "year"}}, DoUpdates: clause.AssignmentColumns([]string{"is_public", "hidden", "words"})}).Create(&p).Error
	if err != nil {
		return p, err
	}
	e.markYear()
	e.app.Bus.Publish(e.id, "page", nil, true)
	return p, nil
}

// markYear writes with the station which year its page links to, so that nobody has to look for it at every visit.
func (e *Engine) markYear() {
	var last []int
	e.app.DB.Model(&model.YearPage{}).Where("station_id = ? AND is_public", e.id).Order("year DESC").Limit(1).Pluck("year", &last)
	year := 0
	if len(last) > 0 {
		year = last[0]
	}
	e.app.DB.Model(&model.Station{}).Where("id = ?", e.id).UpdateColumn("year_shown", year)
	e.Reload()
}
