package core

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// On this day: what was on air a year ago, and the years before. Nothing is kept for this: it looks in the recordings, in the short
// videos, in the hearts and in the history, and offers what is worth playing again. Nothing goes on air without somebody who wants it.

const (
	PastDir    = "On this day" // in the music of the station
	pastNear   = 3             // days: when there is nothing on that day, one close to it
	pastTalk   = 3             // moments of a recording
	pastMost   = 12            // of a day
	pastLonger = 15 * time.Minute
)

// PastMoment is a piece that can be played again.
type PastMoment struct {
	Key     string     `json:"key"`
	Kind    string     `json:"kind"` // clip, talk, episode, loved, first
	At      time.Time  `json:"at"`
	Title   string     `json:"title"`
	Who     string     `json:"who"`
	Guests  []string   `json:"guests"`
	Text    string     `json:"text"`
	From    float64    `json:"from"`
	To      float64    `json:"to"`
	Session uint       `json:"session,omitempty"`
	Podcast uint       `json:"podcast,omitempty"`
	Episode uint       `json:"episode,omitempty"`
	MediaID *uint      `json:"media_id"`
	Hearts  int        `json:"hearts,omitempty"`
	AiredAt *time.Time `json:"aired_at"`

	storage uint
	file    string
	back    PastDay
}

// PastShow is a recording of that day whose words nobody has written down: its best moments are not known.
type PastShow struct {
	ID     uint      `json:"id"`
	Who    string    `json:"who"`
	At     time.Time `json:"at"`
	Length float64   `json:"length"`
	Listening
}

// PastDay is a day of the past. Near: not that very day, but one close to it.
type PastDay struct {
	Date      string       `json:"date"`
	Years     int          `json:"years"`
	Months    int          `json:"months"` // when the station is younger than a year
	Near      bool         `json:"near"`
	Moments   []PastMoment `json:"moments"`
	Shows     []PastShow   `json:"shows"`
	Kept      int          `json:"kept"`      // shows with a guest who does not want to be heard again
	Listeners int          `json:"listeners"` // the most of that day, with what was on air
	PeakAt    *time.Time   `json:"peak_at"`
	Peak      string       `json:"peak"`
}

func (d *PastDay) empty() bool { return len(d.Moments) == 0 && len(d.Shows) == 0 }

// back goes to the same day of another month or year. The 29th of February is the 28th in the other years.
func backTo(day time.Time, years, months int) time.Time {
	first := time.Date(day.Year()-years, day.Month()-time.Month(months), 1, 0, 0, 0, 0, day.Location())
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(day.Day(), last), 0, 0, 0, 0, day.Location())
}

// PastDays are the same day of the years before, the closest first. Without any, those of a few months ago.
func (a *App) PastDays(e *Engine, day time.Time) []PastDay {
	out := []PastDay{}
	var oldest sql.NullTime
	if err := a.DB.Raw(`SELECT min(t) FROM (SELECT min(started_at) t FROM live_sessions WHERE station_id = ? UNION ALL SELECT min(started_at) FROM song_histories WHERE station_id = ? UNION ALL
		SELECT min(created_at) FROM hearts WHERE station_id = ? UNION ALL SELECT min(coalesce(e.publish_at, e.created_at)) FROM episodes e JOIN podcasts p ON p.id = e.podcast_id WHERE p.station_id = ?) x`, e.id, e.id, e.id, e.id).Row().Scan(&oldest); err != nil || !oldest.Valid {
		return out
	}
	look := func(years, months int) {
		at := backTo(day, years, months)
		for n := 0; n <= 2*pastNear; n++ { // that day, then the one before, the one after, two before…
			off := (n + 1) / 2
			if n%2 == 1 {
				off = -off
			}
			d := a.pastDay(e, at.AddDate(0, 0, off))
			if d.Years, d.Months, d.Near = years, months, off != 0; !d.empty() {
				out = append(out, d)
				return
			}
			if years == 0 && months == 1 { // so close, that day or nothing
				return
			}
		}
	}
	for y := 1; backTo(day, y, 0).AddDate(0, 0, pastNear+1).After(oldest.Time); y++ {
		look(y, 0)
	}
	for _, m := range []int{6, 3, 1} {
		if len(out) == 0 {
			look(0, m)
		}
	}
	return out
}

func (a *App) pastDay(e *Engine, day time.Time) PastDay {
	d := PastDay{Date: day.Format(time.DateOnly), Moments: []PastMoment{}, Shows: []PastShow{}}
	from, to := day, day.AddDate(0, 0, 1)
	st := e.Station()
	marks := map[string]model.PastMark{}
	var ms []model.PastMark
	a.DB.Where("station_id = ?", e.id).Find(&ms)
	for _, m := range ms {
		marks[m.Key] = m
	}
	add := func(m PastMoment) bool {
		x := marks[m.Key]
		if x.Hidden || len(d.Moments) >= pastMost {
			return false
		}
		if m.AiredAt = x.AiredAt; m.Guests == nil {
			m.Guests = []string{}
		}
		if m.MediaID == nil && x.MediaID != nil && a.DB.Select("id").Limit(1).Find(&model.Media{}, *x.MediaID).RowsAffected == 1 {
			m.MediaID = x.MediaID
		}
		d.Moments = append(d.Moments, m)
		return true
	}

	// What was said, in the recordings.
	var ls []model.LiveSession
	a.DB.Preload("Streamer").Where("station_id = ? AND started_at >= ? AND started_at < ? AND ended_at IS NOT NULL AND recording_path <> ''", e.id, from, to).Order("started_at").Find(&ls)
	ids := make([]uint, len(ls))
	for i := range ls {
		ids[i] = ls[i].ID
	}
	guests, made := map[uint][]Said{}, map[uint]*model.Episode{}
	if len(ids) > 0 {
		guests = a.GuestsIn(e.id, ids)
		var es []model.Episode
		a.DB.Omit("description").Where("recording_id IN ? AND podcast_id IN (SELECT id FROM podcasts WHERE station_id = ?)", ids, e.id).Find(&es)
		for i := range es {
			made[*es[i].RecordingID] = &es[i]
		}
	}
	for i := range ls {
		l := &ls[i]
		if st.Consent.Since != nil && a.Against(e.id, l.ID, "replay") > 0 {
			d.Kept++
			continue
		}
		base := PastMoment{Who: l.Who(), Session: l.ID, storage: st.RecordingsStorageID, file: l.Sound()}
		for _, g := range guests[l.ID] {
			if g.Name != "" && !slices.Contains(base.Guests, g.Name) {
				base.Guests = append(base.Guests, g.Name)
			}
		}
		// Somebody took those pieces out: they are not offered.
		cuts := slices.Clone(l.Cuts)
		if x := made[l.ID]; x != nil {
			cuts = append(cuts, x.Cuts...)
		}
		taken := func(from, to float64) bool {
			return slices.ContainsFunc(cuts, func(c audio.Cut) bool { return c[0] < to && c[1] > from })
		}
		var had [][2]float64
		put := func(m PastMoment) bool {
			if taken(m.From, m.To) || slices.ContainsFunc(had, func(h [2]float64) bool { return h[0] < m.To && h[1] > m.From }) {
				return false
			}
			m.At = l.StartedAt.Add(time.Duration(m.From * float64(time.Second)))
			had = append(had, [2]float64{m.From, m.To})
			return add(m)
		}
		t, now := a.TranscriptOf(l.ID)
		var cs []model.Clip
		a.DB.Where("station_id = ? AND session_id = ?", e.id, l.ID).Order("id").Find(&cs)
		for _, c := range cs { // somebody had chosen these
			m := base
			m.Key, m.Kind, m.Title, m.From, m.To = "c"+utoa(c.ID), "clip", c.Title, c.From, c.To
			m.Text = t.between(c.From, c.To)
			put(m)
		}
		if t == nil {
			if len(cs) == 0 {
				d.Shows = append(d.Shows, PastShow{ID: l.ID, Who: l.Who(), At: l.StartedAt, Length: l.EndedAt.Sub(l.StartedAt).Seconds(), Listening: now})
			}
			continue
		}
		for n, b := range t.Best {
			if n >= pastTalk {
				break
			}
			m := base
			m.From, m.To = t.Phrases[b.From].From, t.Phrases[b.To].To
			m.Key, m.Kind, m.Text = fmt.Sprintf("r%d-%d", l.ID, int(m.From)), "talk", t.between(m.From, m.To)
			put(m)
		}
	}

	// The episodes that came out, when they are not made from a recording of here.
	var es []model.Episode
	a.DB.Where("podcast_id IN (SELECT id FROM podcasts WHERE station_id = ?) AND coalesce(publish_at, created_at) >= ? AND coalesce(publish_at, created_at) < ? AND recording_id IS NULL", e.id, from, to).Order("id").Limit(5).Find(&es)
	for i := range es {
		var p model.Podcast
		x := &es[i]
		t, _ := a.transcript(episodeKey(x.ID))
		if t == nil || len(t.Best) == 0 || a.DB.First(&p, x.PodcastID).Error != nil {
			continue
		}
		storage, file, _, ok := a.EpisodeFile(&p, x)
		if !ok {
			continue
		}
		b := t.Best[0]
		m := PastMoment{Kind: "episode", At: *cmp.Or(x.PublishAt, &x.CreatedAt), Title: x.Title, Who: p.Title, Podcast: p.ID, Episode: x.ID, From: t.Phrases[b.From].From, To: t.Phrases[b.To].To, storage: storage, file: file}
		m.Key, m.Text = fmt.Sprintf("e%d-%d", x.ID, int(m.From)), t.between(m.From, m.To)
		add(m)
	}
	a.pastSongs(e, &d, st.MediaStorageID, from, to, add)
	return d
}

// pastSongs finds the tracks that people loved on that day, and those played for the first time.
func (a *App) pastSongs(e *Engine, d *PastDay, storage uint, from, to time.Time, add func(PastMoment) bool) {
	type row struct {
		SongID, Title, Artist string
		N                     int
		At                    time.Time
		MediaID               *uint
	}
	had := map[string]bool{}
	put := func(kind string, l []row) {
		for _, r := range l {
			if had[r.SongID] || r.MediaID == nil { // it cannot be played anymore
				continue
			}
			had[r.SongID] = true
			add(PastMoment{Key: "s" + d.Date + "-" + short(r.SongID, 60), Kind: kind, At: r.At, Title: r.Title, Who: r.Artist, Hearts: r.N, MediaID: r.MediaID})
		}
	}
	var l []row
	a.DB.Raw(`SELECT h.song_id, max(h.title) title, max(h.artist) artist, count(*) n, min(h.created_at) "at", (SELECT min(m.id) FROM media m WHERE m.storage_id = ? AND m.song_id = h.song_id) media_id
		FROM hearts h WHERE h.station_id = ? AND h.created_at >= ? AND h.created_at < ? GROUP BY h.song_id ORDER BY count(*) DESC, min(h.created_at) LIMIT 3`, storage, e.id, from, to).Scan(&l)
	put("loved", l)
	// The first time, if the history goes back enough to know it.
	if a.DB.Select("id").Where("station_id = ? AND started_at < ?", e.id, from.AddDate(0, 0, -30)).Limit(1).Find(&model.SongHistory{}).RowsAffected == 1 {
		l = nil
		a.DB.Raw(`SELECT h.song_id, max(h.title) title, max(h.artist) artist, min(h.started_at) "at", (SELECT min(m.id) FROM media m WHERE m.storage_id = ? AND m.song_id = h.song_id) media_id
			FROM song_histories h WHERE h.station_id = ? AND h.started_at >= ? AND h.started_at < ? AND h.visible AND h.media_id IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM song_histories o WHERE o.station_id = h.station_id AND o.song_id = h.song_id AND o.started_at < ?)
			GROUP BY h.song_id ORDER BY max(h.listeners_start) DESC, min(h.started_at) LIMIT 2`, storage, e.id, from, to, from).Scan(&l)
		put("first", l)
	}
	var h model.SongHistory
	if a.DB.Where("station_id = ? AND started_at >= ? AND started_at < ? AND visible AND listeners_start > 1", e.id, from, to).Order("listeners_start DESC, started_at").Limit(1).Find(&h).RowsAffected == 1 {
		d.Listeners, d.PeakAt, d.Peak = h.ListenersStart, &h.StartedAt, h.Title
		if h.Artist != "" {
			d.Peak = h.Artist + " – " + h.Title
		}
	}
}

// between is what was said from a second to another, or the beginning of it.
func (t *Transcript) between(from, to float64) string {
	if t == nil {
		return ""
	}
	var said []string
	for _, p := range t.Phrases {
		if p.To > from+0.05 && p.From < to-0.05 && !p.Music {
			said = append(said, p.Text)
		}
	}
	return readable(strings.Join(said, " "), 320)
}

// PastMoment finds again one that was offered. date is its day.
func (a *App) PastMoment(e *Engine, date, key string) (*PastMoment, error) {
	gone := i18n.Err("this_moment_is_not_there_anymore")
	day, err := time.ParseInLocation(time.DateOnly, date, e.Loc())
	if err != nil {
		return nil, gone
	}
	d := a.pastDay(e, day)
	i := slices.IndexFunc(d.Moments, func(m PastMoment) bool { return m.Key == key })
	if i < 0 {
		return nil, gone
	}
	d.Years, d.Months = ago(day, time.Now().In(e.Loc()))
	m := &d.Moments[i]
	m.back = d
	return m, nil
}

// ago says how long ago a day was, give or take a few days: in years, or in months.
func ago(day, now time.Time) (years, months int) {
	days := now.Sub(day).Hours() / 24
	if years = int(math.Round(days / 365.25)); years > 0 && math.Abs(days-float64(years)*365.25) < 2*pastNear+2 {
		return years, 0
	}
	if years > 0 && days > 365 {
		return int(days / 365.25), 0
	}
	return 0, max(1, int(math.Round(days/30.44)))
}

// pastSays is what the voice says before a moment.
func (a *App) pastSays(st *model.Station, w *model.PastMorning, m *PastMoment) string {
	if w.Voice == "" {
		return ""
	}
	lang := "en"
	if v, ok := FindVoice(w.Voice); ok {
		lang = i18n.Match(v.Lang)
	}
	when := i18n.Plural(lang, float64(m.back.Years), "n_years_ago_on_station", "station", st.Name)
	if m.back.Years == 0 {
		when = i18n.Plural(lang, float64(m.back.Months), "n_months_ago_on_station", "station", st.Name)
	}
	if m.Who == "" || m.Kind == "episode" {
		return when
	}
	return when + " " + i18n.T(lang, "with_who_sentence", "who", m.Who)
}

// PastSound cuts a moment as it goes on air. done throws the file away.
func (a *App) PastSound(ctx context.Context, e *Engine, m *PastMoment) (file string, done func(), err error) {
	if m.file == "" {
		return "", nil, i18n.Err("this_moment_is_not_there_anymore")
	}
	if m.To-m.From > pastLonger.Seconds() {
		return "", nil, i18n.Err("this_moment_is_too_long")
	}
	src, close, err := a.nearFile(m.storage, m.file)
	if err != nil {
		return "", nil, err
	}
	defer close()
	st, w := e.Station(), a.PastMorning(e.id)
	from := max(0, m.From-0.25)
	out := a.Path("tmp", "past-"+Token(8)+".mp3")
	done = func() { _ = os.Remove(out) }
	p := airPiece{voice: w.Voice, says: a.pastSays(&st, w, m), speed: w.Speed, src: src, from: from, long: m.To + 0.5 - from, fade: 0.5, level: fmt.Sprintf("loudnorm=I=%.1f:TP=-1.5:LRA=11", showTarget(st.Broadcast))}
	if _, err = e.airPiece(ctx, p, out); err != nil {
		done()
		return "", nil, err
	}
	return out, done, nil
}

// PlayAgain puts a moment in the music of the station and, if when says so, on air: now, next, queue.
func (a *App) PlayAgain(ctx context.Context, e *Engine, m *PastMoment, title, when string) (*model.Media, error) {
	st := e.Station()
	var f model.Media
	if m.MediaID == nil || a.DB.Where("storage_id = ?", st.MediaStorageID).Limit(1).Find(&f, *m.MediaID).RowsAffected == 0 {
		tmp, done, err := a.PastSound(ctx, e, m)
		if err != nil {
			return nil, err
		}
		defer done()
		d, err := a.Driver(st.MediaStorageID)
		if err != nil {
			return nil, err
		}
		dst, err := FreeName(d, path.Join(PastDir, SafeName(m.back.Date+" "+title)+".mp3"))
		if err != nil {
			return nil, err
		}
		n, err := a.StoreUpload(st.MediaStorageID, dst, tmp)
		if err != nil {
			return nil, err
		}
		zero := 0.0
		n.Title, n.Artist, n.Artists, n.Album = title, m.Who, []string{m.Who}, st.Name
		n.SongID, n.CueIn, n.CueOut = SongID(n.Artist, n.Title), &zero, &n.Length
		if err := a.DB.Model(n).Select("Title", "Artist", "Artists", "Album", "SongID", "CueIn", "CueOut").Updates(n).Error; err != nil {
			return nil, err
		}
		f = *n
	}
	x := model.PastMark{StationID: e.id, Key: m.Key, MediaID: &f.ID}
	if when != "" {
		if err := e.QueueMedia(&f, when); err != nil {
			return nil, err
		}
		x.AiredAt = new(time.Now())
	}
	return &f, a.markPast(&x, "media_id", "aired_at")
}

// HidePast does not offer a moment anymore.
func (a *App) HidePast(e *Engine, key string) error {
	return a.markPast(&model.PastMark{StationID: e.id, Key: key, Hidden: true}, "hidden")
}

func (a *App) markPast(x *model.PastMark, what ...string) error {
	return a.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "station_id"}, {Name: "key"}}, DoUpdates: clause.AssignmentColumns(what)}).Create(x).Error
}

// PastMorning is how a station wants it.
func (a *App) PastMorning(station uint) *model.PastMorning {
	w := model.PastMorning{StationID: station, Time: 800, Speed: 1}
	a.DB.Limit(1).Find(&w, "station_id = ?", station)
	return &w
}

// tellPast runs every minute: in the morning it writes what was on air a year ago, to the stations that want it.
func (a *App) tellPast() {
	var l []model.PastMorning
	a.DB.Where("is_on").Find(&l)
	for i := range l {
		w := &l[i]
		e := a.Engine(w.StationID)
		now := time.Now().In(e.Loc())
		today, clock := now.Format(time.DateOnly), now.Hour()*100+now.Minute()
		if w.Last == today || clock < w.Time || clock > w.Time+200 { // the server was off: later than that it is not the morning anymore
			continue
		}
		a.DB.Model(w).Update("last", today)
		days := a.PastDays(e, now)
		if len(days) == 0 || days[0].Years == 0 {
			continue
		}
		slog.Info("the moments of a year ago", "station", w.StationID, "days", len(days))
		st := e.Station()
		page := a.URL("/station/" + st.UUID + "/on-this-day")
		a.Tell(w.StationID, "podcasts", func(lang string) string { return pastLetter(lang, &st, days) + "\n\n" + page })
	}
}

// pastLetter is the message: the best of each year, five lines at most.
func pastLetter(lang string, st *model.Station, days []PastDay) string {
	out := "🕰️ " + i18n.T(lang, "on_this_day_on_station", "station", st.Name)
	lines := 0
	for _, d := range days {
		for n, m := range d.Moments {
			if n >= 2 || lines >= 5 {
				break
			}
			what := cmp.Or(m.Title, short(m.Text, 90))
			switch m.Kind {
			case "loved":
				what = i18n.Plural(lang, float64(m.Hearts), "n_hearts_for_title", "title", songLine(m.Who, m.Title))
			case "first":
				what = i18n.T(lang, "first_time_of_title", "title", songLine(m.Who, m.Title))
			default:
				if m.Who != "" {
					what = m.Who + ": " + what
				}
			}
			out += fmt.Sprintf("\n\n%s. %s", d.Date[:4], what)
			lines++
		}
		if len(d.Moments) == 0 && len(d.Shows) > 0 && lines < 5 {
			out += fmt.Sprintf("\n\n%s. %s", d.Date[:4], i18n.T(lang, "who_was_live", "who", d.Shows[0].Who))
			lines++
		}
	}
	return out
}

func songLine(artist, title string) string {
	if artist == "" {
		return title
	}
	return artist + " – " + title
}
