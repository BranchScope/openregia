package core

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The month on one page: how much the station was listened to, by whom, what kept people and what to try next. Each sponsor
// has a page too, with their ads and nothing else. A month that is over is counted once and kept: who listened is forgotten
// after a while, and the page must still be there when somebody opens its link.

const (
	monthForm  = "2006-01"
	monthFew   = 50 // listens: with fewer, a best day or a best hour is only chance
	monthAlone = 3  // people: a place with fewer is not shown to a sponsor, it could tell who they are

	monthKept = 15 * time.Minute // the month in progress, before it is counted again
)

type Month struct {
	Month  string    `json:"month"` // 2026-12
	Zone   string    `json:"zone"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"` // now, when it is not over
	Over   bool      `json:"over"`
	Level  string    `json:"level"` // what the statistics keep: full, anonymous, none
	Few    bool      `json:"few"`   // too few people to say what they like
	Heard  Heard     `json:"heard"`
	Before *Heard    `json:"before"` // the month before, up to the same point
	Year   *Heard    `json:"year"`   // the same month of the year before

	Days     []MonthDay `json:"days"`
	Hours    []float64  `json:"hours"` // listening at each hour of the day, on average
	BestDay  *MonthDay  `json:"best_day"`
	BestHour *MonthHour `json:"best_hour"`
	Peak     int        `json:"peak"`
	PeakAt   *time.Time `json:"peak_at"`

	Shows     []MonthShow  `json:"shows"`
	Tracks    []MonthTrack `json:"tracks"`
	Keeps     []Tip        `json:"keeps"` // tracks
	Loses     []Tip        `json:"loses"`
	Left      int          `json:"left"` // people who went away: the less they are, the less there is to say
	Needed    int          `json:"needed"`
	Tips      []Tip        `json:"tips"`
	Countries []MonthPlace `json:"countries"`
	Cities    []MonthPlace `json:"cities"`
	Devices   []MonthPlace `json:"devices"`
	Episodes  []MonthNew   `json:"episodes"`
	Lives     []MonthNew   `json:"lives"` // on the other platforms
}

// Heard is how much a station was listened to in a stretch of time.
type Heard struct {
	Month   string  `json:"month"`
	Days    float64 `json:"days"`
	Seconds float64 `json:"seconds"`
	Listens int64   `json:"listens"` // how many times somebody began to listen. 0 with some seconds: nobody knows any more
	People  int64   `json:"people"`  // different ones. With anonymous statistics, in a day on average
	Mean    float64 `json:"mean"`    // seconds of a listen
	Change  float64 `json:"change"`  // of the month that is compared with this one, 0.1 = 10% more. By the day, because months are not all as long
}

type MonthDay struct {
	Day     int     `json:"day"`
	Seconds float64 `json:"seconds"`
	People  int     `json:"people"`
	Plays   int     `json:"plays"` // of a sponsor
}

type MonthHour struct {
	Day  int     `json:"day"` // 0 Sunday
	Hour int     `json:"hour"`
	Avg  float64 `json:"avg"`
}

type MonthShow struct {
	Kind    string  `json:"kind"` // show, dj, playlist
	ID      uint    `json:"id"`
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"` // listened
	Air     float64 `json:"air"`
}

type MonthTrack struct {
	MediaID *uint   `json:"media_id"`
	Title   string  `json:"title"`
	Artist  string  `json:"artist"`
	Plays   int     `json:"plays"`
	Seconds float64 `json:"seconds"`
	Art     string  `json:"art"`
}

type MonthPlace struct {
	Name    string  `json:"name"`
	People  int64   `json:"people"`
	Seconds float64 `json:"seconds"`
}

type MonthNew struct {
	Name    string  `json:"name"`
	Of      string  `json:"of"` // the podcast, the platform
	Seconds float64 `json:"seconds"`
	Peak    int     `json:"peak"`
}

// SponsorMonth is what a sponsor is told: their ads, when they went on air and who heard them.
type SponsorMonth struct {
	Month     string       `json:"month"`
	Zone      string       `json:"zone"`
	From      time.Time    `json:"from"`
	To        time.Time    `json:"to"`
	Over      bool         `json:"over"`
	Level     string       `json:"level"`
	Name      string       `json:"name"`
	Plays     int          `json:"plays"`
	Before    *int         `json:"before"` // plays in the month before
	Seconds   float64      `json:"seconds"`
	Contacts  int64        `json:"contacts"` // times that somebody heard an ad from the beginning to the end
	People    int64        `json:"people"`   // different ones. 0 with some contacts: nobody knows
	Days      []MonthDay   `json:"days"`
	Hours     []int        `json:"hours"` // plays at each hour of the day
	Spots     []MonthSpot  `json:"spots"`
	Countries []MonthPlace `json:"countries"`
	Cities    []MonthPlace `json:"cities"`
	Times     []MonthPlay  `json:"times"`
}

type MonthSpot struct {
	Title string `json:"title"`
	Plays int    `json:"plays"`
}

type MonthPlay struct {
	At     time.Time `json:"at"`
	Title  string    `json:"title"`
	People int64     `json:"people"`
}

// monthSpan gives the beginning and the end of a month, and whether it is over.
func monthSpan(month string, now time.Time) (from, to time.Time, over bool, err error) {
	from, err = time.ParseInLocation(monthForm, month, now.Location())
	if err != nil || from.After(now) {
		return from, to, false, i18n.Err("choose_another_month")
	}
	if to = from.AddDate(0, 1, 0); to.After(now) {
		return from, now, false, nil
	}
	return from, to, true, nil
}

// storedMonth counts a month, or takes it from what was kept. Only one is counted at a time.
func storedMonth[T any](e *Engine, campaign uint, month string, count func(from, to time.Time, over bool) (m *T, empty bool, err error)) (*T, error) {
	a := e.app
	from, to, over, err := monthSpan(month, time.Now().In(e.Loc()))
	if err != nil {
		return nil, err
	}
	a.counting.Lock()
	defer a.counting.Unlock()
	if over {
		if m, err := readMonth[T](a, e.id, campaign, month); m != nil || err != nil {
			return m, err
		}
	}
	a.FillListened()
	m, empty, err := count(from, to, over)
	if err != nil || !over || empty || a.Passive() {
		return m, err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return m, a.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.MonthPage{StationID: e.id, CampaignID: campaign, Month: month, Data: b, MadeAt: time.Now()}).Error
}

func readMonth[T any](a *App, station, campaign uint, month string) (*T, error) {
	var p model.MonthPage
	if r := a.DB.Where("station_id = ? AND campaign_id = ? AND month = ?", station, campaign, month).Limit(1).Find(&p); r.Error != nil || r.RowsAffected == 0 {
		return nil, r.Error
	}
	m := new(T)
	return m, json.Unmarshal(p.Data, m)
}

// Month is a month of this station. The one in progress is counted again after a while, when somebody looks at it.
func (e *Engine) Month(month string) (*Month, error) {
	var m *Month
	var err error
	count := func() (*Month, error) {
		var x *Month
		x, err = storedMonth(e, 0, month, e.countMonth(month))
		return x, err
	}
	if month != time.Now().In(e.Loc()).Format(monthForm) {
		m, _ = count()
	} else if m = e.month.get(monthKept, count); err == nil && m != nil && m.Month != month { // it was the one before
		e.month.forget()
		m = e.month.get(monthKept, count)
	}
	if err != nil || m == nil {
		return nil, err
	}
	out := *m
	out.Tracks = e.withCovers(m.Tracks)
	return &out, nil
}

// withCovers gives each track the cover it has today.
func (e *Engine) withCovers(tracks []MonthTrack) []MonthTrack {
	hs := make([]model.SongHistory, len(tracks))
	for i := range hs {
		hs[i].MediaID = tracks[i].MediaID
	}
	out, art := slices.Clone(tracks), e.app.covers(hs)
	for i := range out {
		out[i].Art = "/api/public/" + e.st.Load().ShortName + "/art/default"
		if x := art[deref(out[i].MediaID)]; x != nil {
			out[i].Art = strings.TrimPrefix(e.app.artURL(e.st.Load(), x), strings.TrimRight(e.app.Settings().BaseURL, "/"))
		}
	}
	return out
}

// Months are those that can be opened, from the last one back.
func (e *Engine) Months() []string {
	now, out := time.Now().In(e.Loc()), []string{}
	since := e.began()
	if since.IsZero() {
		since = now
	}
	for m := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()); m.AddDate(0, 1, 0).After(since) && len(out) < 120; m = m.AddDate(0, -1, 0) {
		out = append(out, m.Format(monthForm))
	}
	return out
}

// began is when this station started to count who listens.
func (e *Engine) began() time.Time {
	var t *time.Time
	_ = e.app.DB.Model(&model.Analytics{}).Select("min(moment)").Where("station_id = ? AND period = 'hour'", e.id).Row().Scan(&t)
	return deref(t)
}

// recalls tells whether the single listens of a moment are still there.
func (a *App) recalls(t time.Time) bool {
	s := a.Settings()
	return s.AnalyticsLevel != "none" && (s.ListenerDays <= 0 || t.After(time.Now().AddDate(0, 0, -s.ListenerDays)))
}

func (e *Engine) heard(from, to time.Time) (h Heard, err error) {
	db, a := e.app.DB, e.app
	if a.recalls(from) {
		err = db.Raw(`SELECT count(*) AS listens, count(DISTINCT hash) AS people, coalesce(sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), @to) - GREATEST(started_at, @from))), 0) AS seconds
			FROM listeners l WHERE station_id = @id AND device <> 'bot' AND `+ListenSpan("l")+` && tstzrange(@from, @to)`, map[string]any{"id": e.id, "from": from, "to": to}).Scan(&h).Error
		if err != nil {
			return h, err
		}
	}
	if h.Listens == 0 { // only how many people there were, minute by minute
		h.People = 0
		err = db.Raw(`SELECT coalesce(sum(avg * samples), 0) * 60 FROM analytics WHERE station_id = ? AND period = 'hour' AND moment >= ? AND moment < ?`, e.id, from, to).Scan(&h.Seconds).Error
	} else {
		h.Mean = h.Seconds / float64(h.Listens)
		if a.Settings().AnalyticsLevel != "full" { // the same person is a new one every day
			h.People = int64(math.Round(float64(h.People) / max(to.Sub(from).Hours()/24, 1)))
		}
	}
	if err != nil {
		return h, err
	}
	var away float64
	err = db.Raw(`SELECT coalesce(sum(avg * samples), 0) * 60 FROM viewer_samples WHERE station_id = ? AND kind <> 'all' AND moment >= ? AND moment < ?`, e.id, from, to).Scan(&away).Error
	h.Seconds += away
	h.Month, h.Days = from.Format(monthForm), to.Sub(from).Hours()/24
	return h, err
}

// compared gives what a month is compared with, or nil when the station was not there yet.
func (e *Engine) compared(now *Heard, from, to, began time.Time, over bool) (*Heard, error) {
	if began.IsZero() || began.After(from.Add(24*time.Hour)) {
		return nil, nil
	}
	var h Heard
	kept := (*Month)(nil)
	var err error
	if over {
		if kept, err = readMonth[Month](e.app, e.id, 0, from.Format(monthForm)); err != nil {
			return nil, err
		}
	}
	if kept != nil {
		h = kept.Heard
	} else if h, err = e.heard(from, to); err != nil {
		return nil, err
	}
	if h.Seconds <= 0 || h.Days <= 0 || now.Days <= 0 {
		return nil, nil
	}
	h.Change = (now.Seconds/now.Days)/(h.Seconds/h.Days) - 1
	return &h, nil
}

func (e *Engine) countMonth(month string) func(from, to time.Time, over bool) (*Month, bool, error) {
	return func(from, to time.Time, over bool) (*Month, bool, error) {
		a, db := e.app, e.app.DB
		m := &Month{Month: month, Zone: e.st.Load().Timezone, From: from, To: to, Over: over, Level: a.Settings().AnalyticsLevel, Needed: adviceLeast, Days: []MonthDay{}, Hours: make([]float64, 24),
			Shows: []MonthShow{}, Tracks: []MonthTrack{}, Keeps: []Tip{}, Loses: []Tip{}, Tips: []Tip{}, Countries: []MonthPlace{}, Cities: []MonthPlace{}, Devices: []MonthPlace{}, Episodes: []MonthNew{}, Lives: []MonthNew{}}
		var err error
		if m.Heard, err = e.heard(from, to); err != nil {
			return nil, false, err
		}
		began := e.began()
		for _, x := range []struct {
			to           **Heard
			years, month int
		}{{&m.Before, 0, -1}, {&m.Year, -1, 0}} {
			f := from.AddDate(x.years, x.month, 0)
			t := f.AddDate(0, 1, 0)
			if !over {
				t = earliest(t, f.Add(to.Sub(from)))
			}
			if *x.to, err = e.compared(&m.Heard, f, t, began, over); err != nil {
				return nil, false, err
			}
		}
		m.Few = m.Heard.Listens < monthFew && (m.Heard.Listens > 0 || m.Heard.Seconds < monthFew*1800)
		for _, f := range []func(*Month) error{e.monthDays, e.monthHours, e.monthShows, e.monthTracks, e.monthAdvice, e.monthPlaces, e.monthNews} {
			if err := f(m); err != nil {
				return nil, false, err
			}
		}
		var aired int64
		err = db.Model(&model.SongHistory{}).Where("station_id = ? AND started_at >= ? AND started_at < ?", e.id, from, to).Limit(1).Count(&aired).Error
		return m, m.Heard.Seconds == 0 && aired == 0, err
	}
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (e *Engine) at(m *Month) map[string]any {
	return map[string]any{"id": e.id, "from": m.From, "to": m.To, "zone": e.st.Load().Timezone, "first": m.From.Format("2006-01-02"), "last": m.To.Add(-time.Second).Format("2006-01-02")}
}

func (e *Engine) monthDays(m *Month) error {
	listens := `SELECT count(DISTINCT hash) AS people, coalesce(sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), d.b) - GREATEST(l.started_at, d.a))), 0) AS seconds
		FROM listeners l WHERE l.station_id = @id AND l.device <> 'bot' AND ` + ListenSpan("l") + ` && tstzrange(d.a, d.b)`
	if m.Heard.Listens == 0 {
		listens = `SELECT 0 AS people, coalesce(sum(avg * samples), 0) * 60 AS seconds FROM analytics WHERE station_id = @id AND period = 'hour' AND moment >= d.a AND moment < d.b`
	}
	err := e.app.DB.Raw(`WITH d AS (SELECT extract(day FROM g)::int AS day, g AT TIME ZONE @zone AS a, (g + interval '1 day') AT TIME ZONE @zone AS b FROM generate_series(CAST(@first AS timestamp), CAST(@last AS timestamp), interval '1 day') g)
		SELECT d.day, x.people, x.seconds + v.seconds AS seconds FROM d, LATERAL (`+listens+`) x,
			LATERAL (SELECT coalesce(sum(avg * samples), 0) * 60 AS seconds FROM viewer_samples WHERE station_id = @id AND kind <> 'all' AND moment >= d.a AND moment < d.b) v ORDER BY d.a`, e.at(m)).Scan(&m.Days).Error
	if err != nil || m.Few {
		return err
	}
	for i := range m.Days {
		if d := &m.Days[i]; d.Seconds > 0 && (m.BestDay == nil || d.Seconds > m.BestDay.Seconds) {
			m.BestDay = d
		}
	}
	return nil
}

func (e *Engine) monthHours(m *Month) error {
	var rows []struct {
		Day, Hour    int
		Sum, Samples float64
	}
	err := e.app.DB.Raw(`SELECT extract(dow FROM moment AT TIME ZONE @zone)::int AS day, extract(hour FROM moment AT TIME ZONE @zone)::int AS hour, sum(avg * samples) AS sum, sum(samples) AS samples
		FROM analytics WHERE station_id = @id AND period = 'hour' AND moment >= @from AND moment < @to GROUP BY 1, 2 ORDER BY 1, 2`, e.at(m)).Scan(&rows).Error
	if err != nil {
		return err
	}
	var sum, samples [24]float64
	for _, r := range rows {
		if r.Samples <= 0 {
			continue
		}
		sum[r.Hour] += r.Sum
		samples[r.Hour] += r.Samples
		if avg := r.Sum / r.Samples; !m.Few && avg > 0 && (m.BestHour == nil || avg > m.BestHour.Avg) {
			m.BestHour = &MonthHour{Day: r.Day, Hour: r.Hour, Avg: avg}
		}
	}
	for h := range sum {
		m.Hours[h] = sum[h] / math.Max(samples[h], 1)
	}
	var peak struct {
		Max    int
		Moment time.Time
	}
	// The peak counts who follows on the other platforms too, like the one of the statistics.
	err = e.app.DB.Raw(`SELECT max, moment FROM (SELECT max, moment FROM analytics WHERE station_id = @id AND period = 'hour' AND moment >= @from AND moment < @to
		UNION ALL SELECT max, moment FROM viewer_samples WHERE station_id = @id AND kind = 'all' AND moment >= @from AND moment < @to) x WHERE max > 0 ORDER BY max DESC, moment LIMIT 1`, e.at(m)).Scan(&peak).Error
	if m.Peak = peak.Max; peak.Max > 0 {
		m.PeakAt = &peak.Moment
	}
	return err
}

// monthShows adds up what was listened to by show. What belongs to none counts for its DJ, or for its playlist.
func (e *Engine) monthShows(m *Month) error {
	var rows []struct {
		Playlist, Streamer uint
		PName, DName, User string
		Seconds, Air       float64
	}
	err := e.app.DB.Raw(`SELECT coalesce(h.playlist_id, 0) AS playlist, coalesce(h.streamer_id, 0) AS streamer, coalesce(max(p.name), '') AS p_name, coalesce(max(s.display_name), '') AS d_name, coalesce(max(s.username), '') AS user,
			coalesce(sum(h.listen_seconds), 0) AS seconds, coalesce(sum(extract(epoch FROM LEAST(coalesce(h.ended_at, now()), @to) - h.started_at)), 0) AS air
		FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id LEFT JOIN streamers s ON s.id = h.streamer_id
		WHERE h.station_id = @id AND h.visible AND h.started_at >= @from AND h.started_at < @to GROUP BY 1, 2`, e.at(m)).Scan(&rows).Error
	if err != nil {
		return err
	}
	var shows []model.Show
	if err := e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&shows).Error; err != nil {
		return err
	}
	type key struct {
		kind string
		id   uint
	}
	sums := map[key]*MonthShow{}
	for _, r := range rows {
		k, name := key{"playlist", r.Playlist}, r.PName
		if r.Streamer != 0 {
			k, name = key{"dj", r.Streamer}, cmp.Or(r.DName, r.User)
		}
		for i := range shows {
			if r.Streamer != 0 && slices.Contains(shows[i].Streamers, r.Streamer) || r.Streamer == 0 && r.Playlist != 0 && slices.Contains(shows[i].Playlists, r.Playlist) {
				k, name = key{"show", shows[i].ID}, shows[i].Name
				break
			}
		}
		if name == "" { // requests, tracks put on by hand, something deleted
			continue
		}
		if sums[k] == nil {
			sums[k] = &MonthShow{Kind: k.kind, ID: k.id, Name: name}
		}
		sums[k].Seconds += r.Seconds
		sums[k].Air += r.Air
	}
	for _, s := range sums {
		if s.Seconds > 0 {
			m.Shows = append(m.Shows, *s)
		}
	}
	slices.SortFunc(m.Shows, func(a, b MonthShow) int {
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), strings.Compare(a.Name, b.Name))
	})
	m.Shows = m.Shows[:min(len(m.Shows), 5)]
	return nil
}

func (e *Engine) monthTracks(m *Month) error {
	return e.app.DB.Raw(`SELECT max(media_id) AS media_id, max(title) AS title, max(artist) AS artist, count(*) AS plays, sum(listen_seconds) AS seconds FROM song_histories
		WHERE station_id = @id AND visible AND streamer_id IS NULL AND song_id <> '' AND started_at >= @from AND started_at < @to GROUP BY song_id HAVING sum(listen_seconds) > 0 ORDER BY seconds DESC, plays DESC, title LIMIT 5`, e.at(m)).Scan(&m.Tracks).Error
}

// monthAdvice asks the same engine as the advice of the statistics: the tracks of this month, and what to change looking at
// the last two.
func (e *Engine) monthAdvice(m *Month) error {
	if m.Level == "none" || m.Heard.Listens == 0 {
		return nil
	}
	rows, err := e.whatAired(m.To.AddDate(0, 0, -adviceDays), m.To)
	if err != nil {
		return err
	}
	first, _ := slices.BinarySearchFunc(rows, m.From, func(x aired, t time.Time) int { return x.StartedAt.Compare(t) })
	var tips []Tip
	m.Left, tips = advise(rows[first:], e.Loc())
	for _, t := range tips {
		switch t.Kind {
		case "song_keeps":
			m.Keeps = append(m.Keeps, t)
		case "song_loses":
			m.Loses = append(m.Loses, t)
		}
	}
	left, tips := advise(rows, e.Loc())
	if left < adviceLeast {
		return nil
	}
	for _, t := range append(tips, e.emptyPeak(m.To)...) {
		if !strings.HasPrefix(t.Kind, "song_") && len(m.Tips) < 3 && !slices.ContainsFunc(m.Tips, func(x Tip) bool { return x.Kind == t.Kind }) {
			m.Tips = append(m.Tips, t)
		}
	}
	return nil
}

func (e *Engine) monthPlaces(m *Month) error {
	if m.Heard.Listens == 0 {
		return nil
	}
	var rows []struct {
		Part int
		MonthPlace
	}
	err := e.app.DB.Raw(`WITH l AS MATERIALIZED (SELECT hash, country, CASE WHEN city = '' THEN '' ELSE city || ', ' || country END AS city, device, sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), @to) - GREATEST(started_at, @from))) AS seconds
			FROM listeners l WHERE station_id = @id AND device <> 'bot' AND `+ListenSpan("l")+` && tstzrange(@from, @to) GROUP BY 1, 2, 3, 4),
		g AS (SELECT grouping(country, city, device) AS part, coalesce(country, city, device, '') AS name, count(DISTINCT hash) AS people, sum(seconds) AS seconds FROM l GROUP BY GROUPING SETS ((country), (city), (device)))
		SELECT * FROM (SELECT *, row_number() OVER (PARTITION BY part ORDER BY seconds DESC, name) AS pos FROM g WHERE name <> '') x WHERE pos <= 6 ORDER BY part, pos`, e.at(m)).Scan(&rows).Error
	for _, r := range rows {
		switch r.Part { // one bit for each column that is missing
		case 3:
			m.Countries = append(m.Countries, r.MonthPlace)
		case 5:
			m.Cities = append(m.Cities, r.MonthPlace)
		case 6:
			m.Devices = append(m.Devices, r.MonthPlace)
		}
	}
	return err
}

// monthNews are the episodes that came out and the lives that somebody watched elsewhere.
func (e *Engine) monthNews(m *Month) error {
	err := e.app.DB.Raw(`SELECT e.title AS name, p.title AS of, e.length AS seconds FROM episodes e JOIN podcasts p ON p.id = e.podcast_id
		WHERE p.station_id = @id AND p.is_enabled AND coalesce(e.publish_at, e.created_at) >= @from AND coalesce(e.publish_at, e.created_at) < @to ORDER BY coalesce(e.publish_at, e.created_at) LIMIT 8`, e.at(m)).Scan(&m.Episodes).Error
	if err != nil {
		return err
	}
	return e.app.DB.Raw(`SELECT name, platform AS of, sum(avg * samples) * 60 AS seconds, max(max) AS peak FROM viewer_samples
		WHERE station_id = @id AND kind IN ('live', 'call') AND moment >= @from AND moment < @to GROUP BY 1, 2 HAVING max(max) > 0 ORDER BY seconds DESC LIMIT 5`, e.at(m)).Scan(&m.Lives).Error
}

// SponsorMonth is a month of a sponsor. It tells nothing about the others, nor about how the station is doing.
func (e *Engine) SponsorMonth(c *model.Campaign, month string) (*SponsorMonth, error) {
	return storedMonth(e, c.ID, month, func(from, to time.Time, over bool) (*SponsorMonth, bool, error) {
		m := &SponsorMonth{Month: month, Zone: e.st.Load().Timezone, From: from, To: to, Over: over, Level: e.app.Settings().AnalyticsLevel, Name: c.Name, Days: []MonthDay{}, Hours: make([]int, 24),
			Spots: []MonthSpot{}, Countries: []MonthPlace{}, Cities: []MonthPlace{}, Times: []MonthPlay{}}
		err := e.countSponsor(c, m)
		return m, m.Plays == 0, err
	})
}

func (e *Engine) countSponsor(c *model.Campaign, m *SponsorMonth) error {
	db := e.app.DB
	var plays []struct {
		ID        uint
		StartedAt time.Time
		Title     string
		Seconds   float64
		Heads     int64
	}
	err := db.Raw(`SELECT id, started_at, title, coalesce(extract(epoch FROM ended_at - started_at), duration) AS seconds, listeners_start AS heads FROM song_histories
		WHERE station_id = ? AND campaign_id = ? AND started_at >= ? AND started_at < ? ORDER BY started_at`, e.id, c.ID, m.From, m.To).Scan(&plays).Error
	if err != nil {
		return err
	}
	before := m.From.AddDate(0, -1, 0)
	until := m.From
	if !m.Over {
		until = earliest(until, before.Add(m.To.Sub(m.From)))
	}
	var was int64
	if err := db.Model(&model.SongHistory{}).Where("station_id = ? AND campaign_id = ? AND started_at >= ? AND started_at < ?", e.id, c.ID, before, until).Count(&was).Error; err != nil {
		return err
	}
	if was > 0 {
		m.Before = Ptr(int(was))
	}
	heard := map[uint]int64{}
	if e.app.recalls(m.From) {
		if heard, err = e.whoHeard(c, m); err != nil {
			return err
		}
	}
	m.Plays = len(plays)
	m.Days = make([]MonthDay, m.To.Add(-time.Second).Day())
	for i := range m.Days {
		m.Days[i].Day = i + 1
	}
	spots := map[string]int{}
	for _, p := range plays {
		at, n := p.StartedAt.In(e.Loc()), heard[p.ID]
		if len(heard) == 0 { // the single listens are not there: how many people there were when it began
			n = p.Heads
		}
		m.Seconds += p.Seconds
		m.Contacts += n
		m.Hours[at.Hour()]++
		m.Days[at.Day()-1].Plays++
		m.Days[at.Day()-1].People += int(n)
		spots[p.Title]++
		m.Times = append(m.Times, MonthPlay{At: p.StartedAt, Title: p.Title, People: n})
	}
	for t, n := range spots {
		m.Spots = append(m.Spots, MonthSpot{t, n})
	}
	slices.SortFunc(m.Spots, func(a, b MonthSpot) int { return cmp.Or(b.Plays-a.Plays, strings.Compare(a.Title, b.Title)) })
	return nil
}

// whoHeard counts the people who were there for a whole ad, for each time it went on air, and where they were.
func (e *Engine) whoHeard(c *model.Campaign, m *SponsorMonth) (map[uint]int64, error) {
	var rows []struct {
		Part   int
		Play   uint
		Name   string
		Times  int64
		People int64
	}
	err := e.app.DB.Raw(`WITH x AS MATERIALIZED (SELECT h.id, l.hash, l.country, CASE WHEN l.city = '' THEN '' ELSE l.city || ', ' || l.country END AS city
			FROM song_histories h JOIN listeners l ON l.station_id = h.station_id AND l.device <> 'bot' AND NOT l.no_ads AND `+ListenSpan("l")+` && tstzrange(h.started_at, h.ended_at) AND l.started_at <= h.started_at AND (l.ended_at IS NULL OR l.ended_at >= h.ended_at)
			WHERE h.station_id = @id AND h.campaign_id = @campaign AND h.started_at >= @from AND h.started_at < @to AND h.ended_at > h.started_at)
		SELECT grouping(id, country, city) AS part, coalesce(id, 0) AS play, coalesce(country, city, '') AS name, count(*) AS times, count(DISTINCT hash) AS people FROM x GROUP BY GROUPING SETS ((), (id), (country), (city)) ORDER BY 1, people DESC, name`,
		map[string]any{"id": e.id, "campaign": c.ID, "from": m.From, "to": m.To}).Scan(&rows).Error
	heard := map[uint]int64{}
	full := m.Level == "full" // otherwise the same person is a new one every day
	for _, r := range rows {
		switch place := (MonthPlace{Name: r.Name, People: r.People}); {
		case r.Part == 7 && full:
			m.People = r.People
		case r.Part == 3:
			heard[r.Play] = r.People
		case r.Name == "" || !full || r.People < monthAlone:
		case r.Part == 5 && len(m.Countries) < 6:
			m.Countries = append(m.Countries, place)
		case r.Part == 6 && len(m.Cities) < 6:
			m.Cities = append(m.Cities, place)
		}
	}
	return heard, err
}

// SponsorMonths are the months, already over, in which the ads of a sponsor went on air.
func (e *Engine) SponsorMonths(campaign uint) []string {
	out := []string{}
	e.app.DB.Raw(`SELECT month FROM (SELECT to_char(started_at AT TIME ZONE @zone, 'YYYY-MM') AS month FROM song_histories WHERE station_id = @id AND campaign_id = @campaign
		UNION SELECT month FROM month_pages WHERE station_id = @id AND campaign_id = @campaign) x WHERE month < @now ORDER BY 1 DESC`,
		map[string]any{"id": e.id, "campaign": campaign, "zone": e.st.Load().Timezone, "now": time.Now().In(e.Loc()).Format(monthForm)}).Scan(&out)
	return out
}
