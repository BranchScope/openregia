package core

import (
	"math"
	"slices"
	"sort"
	"time"

	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The energy of the day: the station draws how charged the music has to be, hour by hour, and the AutoDJ looks there first.
// The other rules come before: a track that has just played does not come back because it is the right one for the hour.

// mood is the curve, and the music it chooses from.
type mood struct {
	days  [][]int
	ranks []float64 // the energy of the library: the calmest track, one in a hundred, two in a hundred... the most charged
	loc   *time.Location
}

// energyWidths are how far from the curve a track may be, in the order they are tried.
var energyWidths = []float64{12, 25}

// target is what the curve wants at a moment. Between an hour and the next it goes straight.
func (m *mood) target(at time.Time) float64 {
	l := at.In(m.loc)
	point := func(t time.Time) float64 { return float64(m.days[(int(t.Weekday())+6)%7][t.Hour()]) }
	here := point(l)
	return here + (point(l.Add(time.Hour))-here)*float64(l.Minute())/60
}

// rank is the place of an energy among those of the library, from 0 to 100.
func (m *mood) rank(energy float64) float64 {
	lo := sort.SearchFloat64s(m.ranks, energy)
	hi := sort.Search(len(m.ranks), func(i int) bool { return m.ranks[i] > energy })
	return max(0, min(float64(lo+hi-1)/2, float64(len(m.ranks)-1)))
}

// around gives the energies that are near a place on the scale.
func (m *mood) around(target, width float64) (low, high float64) {
	at := func(x float64) float64 { return m.ranks[int(math.Round(max(0, min(x, 100))))] }
	return at(target - width), max(at(target+width), 0.01)
}

func (m *mood) note(it plItem, at time.Time) string {
	if it.Energy < 0 {
		return i18n.Note("energy_not_measured_yet")
	}
	return i18n.Note("energy_of_the_track_and_of_the_hour", "n", int(m.rank(it.Energy)+0.5), "wanted", int(m.target(at)+0.5))
}

// FlatDays is a curve that wants the same all week.
func FlatDays(v int) [][]int {
	out := make([][]int, 7)
	for d := range out {
		out[d] = slices.Repeat([]int{v}, 24)
	}
	return out
}

// CheckEnergy refuses a curve that is not one.
func CheckEnergy(c *model.EnergyCurve) error {
	ok := len(c.Days) == 7
	for _, d := range c.Days {
		ok = ok && len(d) == 24 && !slices.ContainsFunc(d, func(v int) bool { return v < 0 || v > 100 })
	}
	if !ok {
		return i18n.Err("the_curve_has_to_be_seven_days")
	}
	return nil
}

// SaveEnergy keeps the curve, and has the queue made again with it.
func (e *Engine) SaveEnergy(a *App, c model.EnergyCurve) error {
	if err := CheckEnergy(&c); err != nil {
		return err
	}
	if err := a.DB.Model(&model.Station{ID: e.id}).Select("Energy").Updates(&model.Station{Energy: c}).Error; err != nil {
		return err
	}
	e.Reload()
	e.MarkDirty()
	if c.Enabled {
		go e.app.MeasureMissing()
	}
	return nil
}

// ranksNow is how the energies of the library are spread, a hundred steps. Empty while there is too little to tell.
func (e *Engine) ranksNow() []float64 {
	return e.ranks.get(2*time.Minute, func() (out []float64, err error) {
		var all []float64
		if err = e.app.DB.Raw(`SELECT x.energy FROM media_energies x JOIN media m ON m.id = x.media_id WHERE m.storage_id = ? AND x.energy >= 0 ORDER BY x.energy`, e.st.Load().MediaStorageID).Scan(&all).Error; err != nil || len(all) < 5 {
			return nil, err
		}
		for i := range 101 {
			out = append(out, all[int(math.Round(float64(i)*float64(len(all)-1)/100))])
		}
		return out, nil
	})
}

// Measured is how far the server is with the music of a station.
type Measured struct {
	Done  int64   `json:"done"`
	Total int64   `json:"total"`
	Left  float64 `json:"left"` // seconds. 0: nobody knows yet
}

// choosable are the tracks the AutoDJ picks from for a station, one by one: what the age and the energy have a say in.
const choosable = `SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id JOIN media m ON m.id = pm.media_id
	WHERE p.station_id = ? AND coalesce(p.season_on, p.is_enabled) AND p.source = 'songs' AND NOT p.is_jingle AND m.length > 30`

func (e *Engine) Measured() (m Measured) {
	e.app.DB.Raw(`SELECT count(DISTINCT c.media_id) AS total, count(DISTINCT x.media_id) AS done FROM (`+choosable+`) c LEFT JOIN media_energies x ON x.media_id = c.media_id`, e.id).Scan(&m)
	if pace := e.app.pace.Load(); pace > 0 {
		m.Left = float64(m.Total-m.Done) * float64(pace) / 1000
	}
	return
}

// needEnergy tells which tracks have to be listened to: those of the stations that look at how music sounds.
const needEnergy = `m.analyzed AND m.length > 30 AND NOT EXISTS (SELECT 1 FROM media_energies x WHERE x.media_id = m.id)
	AND EXISTS (SELECT 1 FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id JOIN stations s ON s.id = p.station_id
		WHERE pm.media_id = m.id AND (p.is_enabled OR p.season_on) AND p.source = 'songs' AND NOT p.is_jingle AND (s.energy @> '{"enabled":true}' OR s.rotation @> '{"enabled":true}'))`

func (a *App) keepEnergy(id uint, energy float64) {
	a.DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&model.MediaEnergy{MediaID: id, Energy: energy})
	for _, e := range a.Engines() { // each track moves the scale, a lot while there are few
		e.ranks.forget()
	}
}

// giveWay waits until the processor is free, or nobody is live: a little for each track, so that it ends one day even where
// there is never much to spare.
func (a *App) giveWay(free func() bool) {
	for range 6 {
		if free() {
			return
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// PlayedEnergy is a track that went on air, and how charged it is.
type PlayedEnergy struct {
	At      time.Time `json:"at"`
	Seconds float64   `json:"seconds"`
	Energy  float64   `json:"energy"` // its place in the library. -1: not measured
	Title   string    `json:"title"`
	Artist  string    `json:"artist"`
}

// EnergyOf is a day as it went on air.
func (e *Engine) EnergyOf(day time.Time) []PlayedEnergy {
	out := []PlayedEnergy{}
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, e.Loc())
	e.app.DB.Raw(`SELECT h.started_at AS at, h.duration AS seconds, h.title, h.artist, coalesce(x.energy, -1) AS energy FROM song_histories h LEFT JOIN media_energies x ON x.media_id = h.media_id
		WHERE h.station_id = ? AND h.started_at >= ? AND h.started_at < ? AND h.visible AND h.media_id IS NOT NULL ORDER BY h.started_at`, e.id, from, from.AddDate(0, 0, 1)).Scan(&out)
	m := mood{ranks: e.ranksNow()}
	for i := range out {
		if out[i].Energy >= 0 {
			if len(m.ranks) == 0 {
				out[i].Energy = -1
				continue
			}
			out[i].Energy = math.Round(m.rank(out[i].Energy))
		}
	}
	return out
}

// EnergySample is a track to listen to, to understand what a height of the curve means.
type EnergySample struct {
	MediaID uint    `json:"media_id"`
	Title   string  `json:"title"`
	Artist  string  `json:"artist"`
	Energy  float64 `json:"energy"`
}

// EnergySamples picks three tracks for each of some heights.
func (e *Engine) EnergySamples(heights ...float64) [][]EnergySample {
	out := [][]EnergySample{}
	m := mood{ranks: e.ranksNow()}
	if len(m.ranks) == 0 {
		return out
	}
	for _, h := range heights {
		l := []EnergySample{}
		want := m.ranks[int(h)]
		e.app.DB.Raw(`SELECT m.id AS media_id, m.title, m.artist, x.energy FROM media_energies x JOIN media m ON m.id = x.media_id WHERE x.energy >= 0 AND m.id IN (`+choosable+`) ORDER BY abs(x.energy - ?), m.id LIMIT 3`, e.id, want).Scan(&l)
		for i := range l {
			l[i].Energy = math.Round(m.rank(l[i].Energy))
		}
		out = append(out, l)
	}
	return out
}
