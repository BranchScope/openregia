package core

import (
	"math"
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The numbers for who may become a sponsor: the last thirty days that are over, always up to date. Every number says how many
// listens it comes from, and says nothing when they are too few.

const (
	numbersDays = 30
	numbersKept = time.Hour
)

// NumbersShown is what can be on the page, in its order.
var NumbersShown = []string{"hours", "people", "times", "places", "devices", "podcasts"}

// Figures is the page as it was counted. What the station does not show is left out: see OpenNumbers.
type Figures struct {
	From      time.Time    `json:"from"`
	To        time.Time    `json:"to"`
	Zone      string       `json:"zone"`
	Days      int          `json:"days"`
	Level     string       `json:"level"`
	Listens   int64        `json:"listens"` // what all the rest comes from. 0 with some hours: only how many were there is known
	Few       bool         `json:"few"`
	Least     int          `json:"least"`
	Seconds   float64      `json:"seconds,omitempty"`
	Mean      float64      `json:"mean,omitempty"`
	People    int64        `json:"people,omitempty"`
	Times     []float64    `json:"times,omitempty"`
	Countries []MonthPlace `json:"countries,omitempty"`
	Cities    []MonthPlace `json:"cities,omitempty"`
	Devices   []MonthPlace `json:"devices,omitempty"`
	Podcasts  []OpenCast   `json:"podcasts,omitempty"`
}

// OpenCast is a podcast of the station.
type OpenCast struct {
	Name     string  `json:"name"`
	Episodes int     `json:"episodes"` // all of them
	New      int     `json:"new"`      // in these days
	Seconds  float64 `json:"seconds"`  // of an episode, on average
	Listens  int64   `json:"listens"`  // in these days, counted as advertisers ask for
}

// OpenNumbers is how the page is set up. Without a key it is closed.
func (a *App) OpenNumbers(station uint) *model.OpenNumbers {
	n := model.OpenNumbers{StationID: station, Show: []string{"hours", "people", "times"}, Least: 10}
	a.DB.Where("station_id = ?", station).Limit(1).Find(&n)
	return &n
}

// SaveNumbers checks what was chosen and keeps it.
func (e *Engine) SaveNumbers(n *model.OpenNumbers) error {
	n.Show = slices.DeleteFunc(slices.Clone(NumbersShown), func(x string) bool { return !slices.Contains(n.Show, x) })
	n.Words, n.Contact = Clip(strings.TrimSpace(n.Words), 1500), Clip(strings.TrimSpace(Clean(n.Contact)), 200)
	if n.Least < monthAlone || n.Least > 10000 {
		return i18n.Err("write_at_least_n_people", "n", monthAlone)
	}
	defer e.numbers.forget()
	return e.app.DB.Save(n).Error
}

// NumbersLink opens the page with a new address, and the one before stops working. on false: it closes.
func (e *Engine) NumbersLink(on bool) error {
	n := e.app.OpenNumbers(e.id)
	if n.Key, n.Hash = "", ""; on {
		n.Key = Token(18)
		n.Hash = HashToken(n.Key)
	}
	return e.app.DB.Save(n).Error
}

func (e *Engine) NumbersURL(n *model.OpenNumbers) string {
	if n.Key == "" {
		return ""
	}
	return e.app.URL("/" + e.st.Load().ShortName + "/numbers/" + n.Key)
}

// NumbersOf finds the page behind an address, or nil.
func (a *App) NumbersOf(station uint, key string) *model.OpenNumbers {
	var n model.OpenNumbers
	if key == "" || a.DB.Where("station_id = ? AND hash = ?", station, HashToken(key)).Limit(1).Find(&n).RowsAffected == 0 {
		return nil
	}
	return &n
}

// numbersSpan are the days that are over: thirty, or those since the station began, or those that the statistics remember.
func numbersSpan(now, began time.Time, kept int) (from, to time.Time, days int) {
	day := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
	}
	days = numbersDays
	if kept > 0 {
		days = min(days, max(kept-1, 1))
	}
	if to = day(now); began.IsZero() {
		return to, to, 0
	}
	for from = to.AddDate(0, 0, -days); days > 0 && from.Before(began); from = to.AddDate(0, 0, -days) {
		days-- // the day it began was not a whole one
	}
	return from, to, days
}

// Numbers counts the page, or gives the one of the last hour. Only what the station chose is in it.
func (e *Engine) Numbers(n *model.OpenNumbers) (*Figures, error) {
	var err error
	all := e.numbers.get(numbersKept, func() (x *Figures, _ error) {
		x, err = e.countNumbers(n.Least)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	x := *all
	for _, k := range NumbersShown {
		if slices.Contains(n.Show, k) {
			continue
		}
		switch k {
		case "hours":
			x.Seconds, x.Mean = 0, 0
		case "people":
			x.People = 0
		case "times":
			x.Times = nil
		case "places":
			x.Countries, x.Cities = nil, nil
		case "devices":
			x.Devices = nil
		case "podcasts":
			x.Podcasts = nil
		}
	}
	return &x, nil
}

func (e *Engine) countNumbers(least int) (*Figures, error) {
	a := e.app
	s := a.Settings()
	kept := s.ListenerDays
	if s.AnalyticsLevel == "none" {
		kept = 0
	}
	from, to, days := numbersSpan(time.Now().In(e.Loc()), e.began(), kept)
	n := &Figures{From: from, To: to, Days: days, Zone: e.st.Load().Timezone, Level: s.AnalyticsLevel, Least: least}
	a.counting.Lock()
	defer a.counting.Unlock()
	a.FillListened()
	if days > 0 {
		m := &Month{From: from, To: to, Hours: make([]float64, 24)}
		var err error
		if m.Heard, err = e.heard(from, to); err != nil {
			return nil, err
		}
		h := m.Heard
		n.Seconds, n.Listens, n.People, n.Mean = h.Seconds, h.Listens, h.People, h.Mean
		n.Few = h.Listens < monthFew && (h.Listens > 0 || h.Seconds < monthFew*1800)
		if err := e.monthHours(m); err != nil {
			return nil, err
		}
		if !n.Few {
			n.Times = m.Hours
			if err := e.numberPlaces(n); err != nil {
				return nil, err
			}
		}
	}
	return n, e.app.DB.Raw(`SELECT p.title AS name, count(*) AS episodes, count(*) FILTER (WHERE coalesce(e.publish_at, e.created_at) >= @from) AS new, avg(nullif(e.length, 0)) AS seconds,
			(SELECT count(*) FROM episode_plays x WHERE x.station_id = @id AND x.podcast_id = p.id AND x.counted AND x.first_at >= @from) AS listens FROM podcasts p JOIN episodes e ON e.podcast_id = p.id
		WHERE p.station_id = @id AND p.is_enabled AND coalesce(e.publish_at, e.created_at) <= now() GROUP BY p.id, p.title ORDER BY listens DESC, new DESC, p.title LIMIT 12`, map[string]any{"id": e.id, "from": from}).Scan(&n.Podcasts).Error
}

// numberPlaces adds where the listeners are and what they use. A place with few people is not named, and with anonymous statistics
// none is: the same person counts again every day, so nobody knows how many they are.
func (e *Engine) numberPlaces(n *Figures) error {
	if n.Listens == 0 {
		return nil
	}
	var rows []struct {
		Part int
		MonthPlace
	}
	err := e.app.DB.Raw(`WITH l AS MATERIALIZED (SELECT hash, country, CASE WHEN city = '' THEN '' ELSE city || ', ' || country END AS city, device, sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), @to) - GREATEST(started_at, @from))) AS seconds
			FROM listeners l WHERE station_id = @id AND device <> 'bot' AND `+ListenSpan("l")+` && tstzrange(@from, @to) GROUP BY 1, 2, 3, 4),
		g AS (SELECT grouping(country, city, device) AS part, coalesce(country, city, device, '') AS name, count(DISTINCT hash) AS people, sum(seconds) AS seconds FROM l GROUP BY GROUPING SETS ((country), (city), (device)))
		SELECT * FROM (SELECT *, row_number() OVER (PARTITION BY part ORDER BY people DESC, name) AS pos FROM g WHERE name <> '' AND people >= CASE WHEN part = 6 THEN 1 ELSE @least END) x WHERE pos <= 12 ORDER BY part, pos`,
		map[string]any{"id": e.id, "from": n.From, "to": n.To, "least": n.Least}).Scan(&rows).Error
	for _, r := range rows {
		switch {
		case r.Part == 6: // one bit for each column that is missing
			n.Devices = append(n.Devices, MonthPlace{Name: r.Name, Seconds: math.Round(r.Seconds)}) // as a share of the listening
		case n.Level != "full":
		case r.Part == 3:
			n.Countries = append(n.Countries, MonthPlace{Name: r.Name, People: r.People})
		case r.Part == 5:
			n.Cities = append(n.Cities, MonthPlace{Name: r.Name, People: r.People})
		}
	}
	return err
}
