package core

import (
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// How many people will listen, hour by hour, for the next seven days. It looks at the same hours of the weeks before, at whether the
// station is growing, and at how wrong it would have been in the last weeks: that is the band. Counts are compared by proportion (on
// their logarithm), since the same show can gain ten people on a small station and a thousand on a big one.

const (
	forecastWeeks = 16
	forecastLeast = 4  // weeks with something in them: with fewer it says nothing
	forecastTries = 5  // weeks it guesses again, to know how wrong it is
	forecastFew   = 2  // people on average: below that there is nothing to guess
	lowMinutes    = 20 // in a row, far under the band, before it writes
)

type Forecast struct {
	Weeks  int            `json:"weeks"` // with enough in them, among those it looked at
	Needed int            `json:"needed"`
	Few    bool           `json:"few"` // so few people that there is nothing to guess
	Hours  []ForecastHour `json:"hours"`
	Wrong  float64        `json:"wrong"` // how far from the truth it was in the last weeks: half of the times less than this, 0-1
	MadeAt time.Time      `json:"made_at"`
}

// ForecastHour is between low and high eight times out of ten.
type ForecastHour struct {
	T       time.Time `json:"t"`
	People  float64   `json:"people"`
	Low     float64   `json:"low"`
	High    float64   `json:"high"`
	Holiday bool      `json:"holiday"`
}

// pastWeeks is how many people there were on average in each hour, counted backwards from one: its hours are 168 a week, in the time of
// the station. Below zero: nobody counted.
type pastWeeks struct {
	from  time.Time // the first hour of the days to guess
	weeks [][]float64
	rest  [][]bool // holidays
}

func medianOf(l []float64) float64 {
	if len(l) == 0 {
		return 0
	}
	l = slices.Clone(l)
	slices.Sort(l)
	return (l[(len(l)-1)/2] + l[len(l)/2]) / 2
}

// guess looks only at the weeks from back on, and tells how many people there are in each hour of the week before those. rest are the
// holidays of that week. Nil: it has too little to look at.
func (h *pastWeeks) guess(back int, rest []bool) []float64 {
	weeks := h.weeks[back:]
	known := func(w, i int) bool { return weeks[w][i] >= 0 && !h.rest[back+w][i] }
	shape, level := make([]float64, 168), make([]float64, len(weeks))
	full := make([]bool, len(weeks))
	have := 0
	for w := range weeks {
		n := 0
		for i := range 168 {
			if weeks[w][i] >= 0 {
				n++
			}
		}
		if full[w] = n >= 100; full[w] {
			have++
		}
	}
	if have < forecastLeast-1 {
		return nil
	}
	// What an hour has more than the others, and what a week has: each one explains what is left of the other.
	for range 3 {
		for w := range weeks {
			var l []float64
			for i := range 168 {
				if known(w, i) {
					l = append(l, math.Log1p(weeks[w][i])-shape[i])
				}
			}
			level[w] = medianOf(l)
		}
		for i := range 168 {
			var l []float64
			for w := 0; w < len(weeks) && len(l) < 8; w++ { // the last eight: programmes change
				if full[w] && known(w, i) {
					l = append(l, math.Log1p(weeks[w][i])-level[w])
				}
			}
			if len(l) > 0 {
				shape[i] = medianOf(l)
			}
		}
	}
	// The trend is the median of all the slopes between two weeks: one odd week does not change it. Half of it goes on.
	var slopes []float64
	sum, weight := 0., 0.
	for w, k := 0, 1.; w < min(len(weeks), 8); w++ {
		if !full[w] {
			continue
		}
		for x := w + 1; x < min(len(weeks), 8); x++ {
			if full[x] {
				slopes = append(slopes, (level[w]-level[x])/float64(x-w))
			}
		}
		sum, weight, k = sum+k*level[w], weight+k, k*.55
	}
	now := sum/weight + max(-.1, min(medianOf(slopes), .1))*.5
	out := make([]float64, 168)
	for i := range out {
		at := i
		if rest != nil && rest[i] { // like the nearest Sunday at the same hour
			at = h.sunday(i)
		}
		out[i] = now + shape[at]
	}
	return out
}

func (h *pastWeeks) sunday(i int) int {
	day := (int(h.from.Weekday())*24 + h.from.Hour() + i) / 24 % 7
	return (i + 168 - 24*day) % 168
}

// predict guesses the next seven days, and how far it can be wrong: as much as it was in the last weeks.
func (h *pastWeeks) predict(rest []bool) (hours []ForecastHour, wrong float64) {
	next := h.guess(0, rest)
	if next == nil {
		return nil, 0
	}
	var off [24][]float64
	var all []float64
	for w := range min(forecastTries, len(h.weeks)) {
		was := h.guess(w+1, h.rest[w])
		for i := range 168 {
			if was == nil || h.weeks[w][i] < 0 {
				continue
			}
			e := math.Log1p(h.weeks[w][i]) - was[i]
			for d := -1; d <= 1; d++ { // the hours next to it are wrong in the same way
				x := (h.from.Hour() + i + d + 24) % 24
				off[x] = append(off[x], e)
			}
			all = append(all, math.Abs(math.Expm1(e)))
		}
	}
	if len(all) < 100 {
		return nil, 0
	}
	for x := range off {
		slices.Sort(off[x])
	}
	hours = make([]ForecastHour, 168)
	for i, v := range next {
		l := off[(h.from.Hour()+i)%24]
		part := func(p float64) float64 { return l[int(p*float64(len(l)-1)+.5)] }
		low, high := 0., 0.
		if len(l) > 0 {
			low, high = min(part(.1), 0), max(part(.9), 0)
		}
		people := max(math.Expm1(v), 0)
		hours[i] = ForecastHour{T: h.from.Add(time.Duration(i) * time.Hour), People: people, Low: max(math.Expm1(v+low), 0), High: math.Expm1(v + high), Holiday: rest != nil && rest[i]}
	}
	return hours, medianOf(all)
}

func (e *Engine) ForecastCountry() string {
	st := e.st.Load()
	if st.Forecast.Country != "" {
		return st.Forecast.Country
	}
	return zoneCountry[st.Timezone]
}

// HolidayCountries are those whose holidays are known.
func HolidayCountries() []string { return slices.Sorted(maps.Keys(holidays)) }

func CheckForecast(x *model.ForecastConfig) error {
	if _, ok := holidays[x.Country]; !ok && x.Country != "" && x.Country != "-" {
		return i18n.Err("invalid_data")
	}
	return nil
}

// ForecastChanged makes the next one from the beginning.
func (e *Engine) ForecastChanged() { e.forecast.forget() }

// Forecast is made again once an hour.
func (e *Engine) Forecast() *Forecast {
	now := time.Now()
	return e.forecast.get(now.Sub(now.Truncate(time.Hour)), func() (*Forecast, error) { return e.foresee(now) })
}

func (e *Engine) foresee(now time.Time) (*Forecast, error) {
	loc := e.Loc()
	f := &Forecast{Needed: forecastLeast, MadeAt: now, Hours: []ForecastHour{}}
	local := now.In(loc)
	from := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, loc)
	var rows []struct {
		Moment  time.Time
		Avg     float64
		Samples int
	}
	// The weeks go by the time of the station: the day when it changes, an hour is missing or comes twice.
	if err := e.app.DB.Model(&model.Analytics{}).Select("moment", "avg", "samples").Where("station_id = ? AND period = 'hour' AND moment >= ? AND moment < ?", e.id, from.AddDate(0, 0, -7*forecastWeeks), from).Scan(&rows).Error; err != nil {
		return f, err
	}
	days, country := map[string]bool{}, e.ForecastCountry()
	for y := from.Year() - 1; y <= from.Year()+1; y++ {
		for d := range holidaysOf(country, y) {
			days[d] = true
		}
	}
	count := map[string]float64{}
	sum := 0.
	for _, r := range rows {
		if r.Samples >= 20 { // most of the hour
			count[r.Moment.In(loc).Format("2006-01-02 15")] = r.Avg
			sum += r.Avg
		}
	}
	h := &pastWeeks{from: from}
	rest := make([]bool, 168)
	for w := -1; w < forecastWeeks; w++ {
		l, r := make([]float64, 168), make([]bool, 168)
		n := 0
		for i := range l {
			at := time.Date(from.Year(), from.Month(), from.Day()-7*(w+1), from.Hour()+i, 0, 0, 0, loc)
			r[i] = days[at.Format("2006-01-02")] && at.Weekday() != time.Sunday
			if v, ok := count[at.Format("2006-01-02 15")]; ok {
				l[i] = v
				n++
			} else {
				l[i] = -1
			}
		}
		if w < 0 {
			rest = r
			continue
		}
		if h.weeks, h.rest = append(h.weeks, l), append(h.rest, r); n >= 100 {
			f.Weeks++
		}
	}
	if f.Few = sum < forecastFew*float64(max(len(count), 1)); f.Weeks < forecastLeast || f.Few {
		return f, nil
	}
	if hours, wrong := h.predict(rest); hours != nil {
		f.Hours, f.Wrong = hours, wrong
		for i := range f.Hours {
			f.Hours[i].T = time.Date(from.Year(), from.Month(), from.Day(), from.Hour()+i, 0, 0, 0, loc)
		}
	}
	return f, nil
}

// ---------------------------------------------------------------- when too few people listen

// farUnder tells whether n people are far fewer than the least there usually are: even chance hardly ever brings so few.
func farUnder(n int, low float64) bool {
	if low < 5 || float64(n) > low*.6 {
		return false
	}
	p, term := 0., math.Exp(-low) // Poisson: how likely it is to have n or fewer
	for k := 0; k <= n; k++ {
		if k > 0 {
			term *= low / float64(k)
		}
		p += term
	}
	return p < .01
}

// leastAt is the low side of the band at a moment. Around the change of hour it takes the lower one: shows do not start on the dot.
func (f *Forecast) leastAt(now time.Time) (low, usual float64, ok bool) {
	for i, h := range f.Hours {
		in := now.Sub(h.T)
		if in < 0 || in >= time.Hour {
			continue
		}
		low = h.Low
		if in < 20*time.Minute && i > 0 {
			low = min(low, f.Hours[i-1].Low)
		}
		if in > 40*time.Minute && i+1 < len(f.Hours) {
			low = min(low, f.Hours[i+1].Low)
		}
		return low, h.People, true
	}
	return 0, 0, false
}

// lowWatch follows how long too few people have been listening.
type lowWatch struct {
	since time.Time // zero: everything is as usual
	fine  time.Time // since when it is as usual again
	told  bool
	wants bool // somebody wants to know. Looked at every ten minutes
}

// step looks at one minute. It says yes once, until things have been as usual for a while.
func (w *lowWatch) step(now time.Time, n int, low float64) (tell bool) {
	if !farUnder(n, low) {
		if w.fine.IsZero() {
			w.fine = now
		}
		if w.since = (time.Time{}); now.Sub(w.fine) >= 15*time.Minute {
			w.told = false
		}
		return false
	}
	w.fine = time.Time{}
	if w.since.IsZero() {
		w.since = now
	}
	if w.told || now.Sub(w.since) < lowMinutes*time.Minute {
		return false
	}
	w.told = true
	return true
}

// watchLow writes when far fewer people than usual have been listening for twenty minutes: most times something is broken.
func (a *App) watchLow() {
	now := time.Now()
	for _, e := range a.Engines() {
		w := &e.low
		if now.Minute()%10 == 0 || !a.lowSeen {
			w.wants = e.st.Load().Forecast.Notice || a.awaited(e.id, "few_listeners")
		}
		if !a.lowSeen { // what was said before a restart is not said again
			_, err := os.Stat(a.lowFile(e.id))
			w.told = err == nil
		}
		if !w.wants || !e.Running() {
			w.since = time.Time{}
			continue
		}
		low, usual, ok := e.Forecast().leastAt(now)
		if !ok {
			continue
		}
		c, _ := a.Hub.Count(e.id)
		told, tell := w.told, w.step(now, c.Total, low)
		if told && !w.told {
			_ = os.Remove(a.lowFile(e.id))
		}
		if !tell {
			continue
		}
		_ = os.WriteFile(a.lowFile(e.id), nil, 0o600)
		name := e.st.Load().Name
		if e.st.Load().Forecast.Notice {
			a.Tell(e.id, "reports", func(lang string) string {
				return "📉 " + i18n.T(lang, "few_people_listen_to_station", "station", name, "n", c.Total, "usual", int(usual+.5), "minutes", lowMinutes)
			})
		}
		a.Fire(e.id, "few_listeners", nil)
	}
	a.lowSeen = true
}

func (a *App) lowFile(station uint) string {
	return a.Path("stations", strconv.FormatUint(uint64(station), 10), "few-listeners")
}

// awaited tells whether an integration or an automation waits for something to happen.
func (a *App) awaited(station uint, trigger string) bool {
	var n int64
	a.DB.Raw(`SELECT (SELECT count(*) FROM webhooks WHERE station_id = @id AND is_enabled AND triggers @> jsonb_build_array(CAST(@what AS text))) + (SELECT count(*) FROM automations WHERE station_id = @id AND is_enabled AND trigger = @what)`,
		map[string]any{"id": station, "what": trigger}).Scan(&n)
	return n > 0
}
