package core

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The weekly chart: votes, requests and plays of the last seven days, from the most loved track down. When its time comes it is
// closed, goes on the page and, if the station wants, on air.

const chartKept = 60 // weeks

// CheckChart puts the settings in order. was is what they were.
func CheckChart(c *model.ChartConfig, was model.ChartConfig) {
	c.Size, c.Day = max(3, min(first0(c.Size, 20), 40)), max(1, min(first0(c.Day, 7), 7))
	if c.Time < 0 || c.Time > 2359 || c.Time%100 > 59 {
		c.Time = 1800
	}
	for _, n := range []*int{&c.Votes, &c.Requests, &c.Plays} {
		*n = max(0, min(*n, 10))
	}
	if c.Votes+c.Requests+c.Plays == 0 {
		c.Votes, c.Requests, c.Plays = 3, 3, 1
	}
	if c.Speed < 0.5 || c.Speed > 2 {
		c.Speed = 1
	}
	if _, ok := FindVoice(c.Voice); !ok {
		c.Voice = ""
	}
	c.Since = was.Since
	if c.Enabled && (!was.Enabled || c.Day != was.Day || c.Time != was.Time || c.Since.IsZero()) {
		c.Since = time.Now()
	}
}

// ChartNow is what the chart would be if it closed now.
func (e *Engine) ChartNow() ([]model.ChartRow, error) {
	st := e.st.Load()
	c := st.Chart
	CheckChart(&c, c)
	week := time.Now().AddDate(0, 0, -7)
	var rows []model.ChartRow
	err := e.app.DB.Raw(`WITH v AS (SELECT song_id, sum(value) AS n FROM song_votes WHERE station_id = @station AND created_at >= @week GROUP BY 1),
		r AS (SELECT m.song_id, count(*) AS n FROM song_requests q JOIN media m ON m.id = q.media_id WHERE q.station_id = @station AND q.created_at >= @week GROUP BY 1),
		p AS (SELECT song_id, count(*) AS n FROM song_histories WHERE station_id = @station AND started_at >= @week AND visible AND song_id <> '' GROUP BY 1),
		x AS (SELECT s.song_id, coalesce(v.n, 0) AS votes, coalesce(r.n, 0) AS requests, coalesce(p.n, 0) AS plays
			FROM (SELECT song_id FROM v UNION SELECT song_id FROM r UNION SELECT song_id FROM p) s
			LEFT JOIN v ON v.song_id = s.song_id LEFT JOIN r ON r.song_id = s.song_id LEFT JOIN p ON p.song_id = s.song_id)
		SELECT m.id AS media_id, x.song_id, m.title, m.artist, x.votes, x.requests, x.plays, x.votes * @votes + x.requests * @requests + x.plays * @plays AS score
		FROM x JOIN LATERAL (SELECT id, title, artist FROM media WHERE storage_id = @storage AND song_id = x.song_id AND title <> '' AND length > 30 ORDER BY id LIMIT 1) m ON true
		WHERE x.votes * @votes + x.requests * @requests + x.plays * @plays > 0
		ORDER BY score DESC, votes DESC, requests DESC, m.title LIMIT @size`,
		map[string]any{"station": e.id, "week": week, "votes": c.Votes, "requests": c.Requests, "plays": c.Plays, "storage": st.MediaStorageID, "size": c.Size}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	was := map[string]model.ChartRow{}
	if last := e.LastChart(); last != nil {
		for _, r := range last.Rows {
			was[r.SongID] = r
		}
	}
	for i := range rows {
		r := &rows[i]
		r.Place, r.Was, r.Weeks = i+1, was[r.SongID].Place, was[r.SongID].Weeks+1
	}
	return rows, nil
}

// LastChart is the last one that was closed, or nil.
func (e *Engine) LastChart() *model.ChartWeek {
	var w model.ChartWeek
	if r := e.app.DB.Where("station_id = ?", e.id).Order("made_at DESC").Limit(1).Find(&w); r.Error != nil || r.RowsAffected == 0 {
		return nil
	}
	return &w
}

// ChartArt adds the covers to the rows.
func (e *Engine) ChartArt(rows []model.ChartRow) {
	hs := make([]model.SongHistory, len(rows))
	for i := range rows {
		hs[i].MediaID = &rows[i].MediaID
	}
	st, media := e.st.Load(), e.app.covers(hs)
	for i := range rows {
		rows[i].Art = e.app.artURL(st, media[rows[i].MediaID])
	}
}

// chartTimes gives the last time the chart had to be closed, and the next one.
func chartTimes(c *model.ChartConfig, now time.Time) (last, next time.Time) {
	day := now.AddDate(0, 0, c.Day-(int(now.Weekday())+6)%7-1)
	last = time.Date(day.Year(), day.Month(), day.Day(), c.Time/100, c.Time%100, 0, 0, now.Location())
	if last.After(now) {
		last = last.AddDate(0, 0, -7)
	}
	return last, last.AddDate(0, 0, 7)
}

// NextChart is when the chart closes.
func (e *Engine) NextChart() time.Time {
	_, next := chartTimes(&e.st.Load().Chart, time.Now().In(e.Loc()))
	return next
}

// charts closes them when their time comes, and puts them on air.
func (a *App) charts() {
	for _, e := range a.Engines() {
		st := e.st.Load()
		if !st.IsEnabled || !st.Chart.Enabled {
			continue
		}
		due, _ := chartTimes(&st.Chart, time.Now().In(e.Loc()))
		if due.Before(st.Chart.Since) || time.Since(due) > 24*time.Hour {
			continue
		}
		w := e.LastChart()
		if w == nil || w.MadeAt.Before(due) {
			var err error
			if w, err = e.CloseChart(); err != nil {
				slog.Error("weekly chart", "station", e.id, "err", err)
				continue
			}
		}
		// While somebody is live it waits for them, up to two hours.
		if w != nil && w.AiredAt == nil && st.Chart.Air && time.Since(due) < 2*time.Hour && e.Running() && !e.isLive() {
			if err := e.AirChart(w); err != nil {
				slog.Warn("the weekly chart is not on air", "station", e.id, "err", err)
			}
		}
	}
}

// CloseChart writes the chart down as it is now. nil: nobody voted, asked for anything or listened to anything.
func (e *Engine) CloseChart() (*model.ChartWeek, error) {
	rows, err := e.ChartNow()
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	w := &model.ChartWeek{StationID: e.id, MadeAt: time.Now(), Rows: rows}
	if err := e.app.DB.Create(w).Error; err != nil {
		return nil, err
	}
	e.app.DB.Exec("DELETE FROM chart_weeks WHERE station_id = ? AND id NOT IN (SELECT id FROM chart_weeks WHERE station_id = ? ORDER BY made_at DESC LIMIT ?)", e.id, e.id, chartKept)
	return w, nil
}

// ChartWords is what the voice says before each track, in its own language. One more at the beginning, for the opening.
func (e *Engine) ChartWords(c *model.ChartConfig, rows []model.ChartRow) []string {
	lang := "en"
	if v, ok := FindVoice(c.Voice); ok {
		lang = i18n.Match(v.Lang)
	}
	out := []string{i18n.T(lang, "chart_voice_opening", "station", e.st.Load().Name, "n", len(rows))}
	for _, r := range rows {
		id := i18n.Key("chart_voice_same")
		switch {
		case r.Place == 1:
			id = i18n.Key("chart_voice_first")
		case r.Was == 0:
			id = i18n.Key("chart_voice_new")
		case r.Was > r.Place:
			id = i18n.Key("chart_voice_up")
		case r.Was < r.Place:
			id = i18n.Key("chart_voice_down")
		}
		out = append(out, i18n.T(lang, id, "n", r.Place, "was", r.Was, "title", named(c.Voice, r.Title, r.Place == 1), "artist", named(c.Voice, cmp.Or(r.Artist, r.Title), false)))
	}
	return out
}

// AirChart puts a chart in the queue, from the last place to the first, each with its introduction.
func (e *Engine) AirChart(w *model.ChartWeek) error {
	st := e.st.Load()
	c := st.Chart
	rows := []model.ChartRow{}
	for _, r := range w.Rows {
		if e.app.DB.Select("id").Where("storage_id = ?", st.MediaStorageID).Limit(1).Find(&model.Media{}, r.MediaID).RowsAffected == 1 { // a track may have been deleted
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return i18n.Err("nobody_has_voted_this_week")
	}
	says := map[int]string{}
	if c.Voice != "" && e.app.BotsOn() {
		// The voice gets everything ready before the show begins. Without it, the tracks go on air by themselves.
		ctx, cancel := context.WithTimeout(e.app.ctx, 10*time.Minute)
		defer cancel()
		for i, text := range e.ChartWords(&c, rows) {
			if _, err := e.speak(ctx, c.Voice, text, c.Speed); err != nil {
				slog.Warn("the voice of the chart", "station", e.id, "err", err)
				clear(says)
				break
			}
			says[i] = text
		}
	}
	items, block := []*model.QueueItem{}, "chart-"+Token(6)
	say := func(i int, title string) {
		if says[i] != "" {
			items = append(items, &model.QueueItem{Says: &model.Spoken{Voice: c.Voice, Speed: c.Speed, Text: says[i]}, Title: title, Duration: 6, IsJingle: true, Block: block, Log: []string{i18n.Note("from_the_weekly_chart")}})
		}
	}
	name := e.app.T("weekly_chart")
	say(0, name)
	for i := len(rows) - 1; i >= 0; i-- {
		var m model.Media
		if e.app.DB.First(&m, rows[i].MediaID).Error != nil {
			continue
		}
		say(i+1, name+", "+utoa(uint(rows[i].Place)))
		q := e.itemFor(&m, nil)
		q.Block, q.Log = block, []string{i18n.Note("from_the_weekly_chart_at_number_n", "n", rows[i].Place)}
		items = append(items, q)
	}
	if err := e.PlayFirst(items, false); err != nil {
		return err
	}
	now := time.Now()
	w.AiredAt = &now
	return e.app.DB.Model(w).Update("aired_at", now).Error
}

// AirChartLater is AirChart for whoever cannot wait for the voice.
func (e *Engine) AirChartLater(w *model.ChartWeek) {
	defer caught("chart")
	e.safely(func() {
		if err := e.AirChart(w); err != nil {
			slog.Warn("the weekly chart is not on air", "station", e.id, "err", err)
		}
	})
}

// says prepares a text waiting in the queue.
func (e *Engine) says(q *model.QueueItem) (*model.Media, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), speakIn)
	defer cancel()
	file, err := e.speak(ctx, q.Says.Voice, q.Says.Text, q.Says.Speed)
	if err != nil {
		return nil, "", err
	}
	m, _ := e.voiceFile(file)
	if over := math.Min(e.st.Load().Host.Over, 4); over > 0 && m.Length > over+1.5 { // as the automatic host does
		at := m.Length - over
		m.StartNext, m.Path = &at, VoiceDir+"/"
	}
	return m, file, nil
}
