package core

import (
	"math"
	"slices"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// planner gathers all that is needed to choose the next tracks.
func (e *Engine) planner(pls []*model.Playlist, queue []model.QueueItem) *planner {
	b := e.st.Load().Broadcast
	p := &planner{pls: pls, items: dbItems{db: e.app.DB}, recent: e.recent(queue), rnd: newRand(), dup: time.Duration(b.DuplicateWindow) * time.Minute, loc: e.Loc(), adsGap: time.Duration(b.AdsGap) * time.Minute}
	if b.VotesWeight > 0 && e.st.Load().EnableVotes {
		p.weight, p.votes = float64(min(b.VotesWeight, 100))/100, e.app.opinions(e.id)
	}
	p.ads, p.clocks = e.campaigns(), e.clocksNow()
	e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&p.announce)
	if slices.ContainsFunc(pls, func(p *model.Playlist) bool { return p.Mix }) && len(p.recent) > 0 {
		e.rememberTempo(p)
	}
	e.tune(p)
	if h := e.st.Load().Host; h.Enabled && e.app.BotsOn() {
		p.host = &h
	}
	for _, pl := range pls {
		if _, songs, ever := p.lastPlayed(pl); pl.Type == model.PlaylistPerSongs && pl.IsEnabled && !ever && songs < pl.PerSongs {
			var n int
			e.app.DB.Raw(`SELECT count(*) FROM (SELECT 1 FROM song_histories WHERE station_id = ? AND visible AND started_at <= ?
				AND started_at > coalesce((SELECT max(started_at) FROM song_histories WHERE playlist_id IN ?), '-infinity') LIMIT ?) AS x`, e.id, time.Now().Add(-e.memory()), lineup(pl), pl.PerSongs).Scan(&n)
			if p.before == nil {
				p.before = map[uint]int{}
			}
			p.before[pl.ID] = n
		}
	}
	return p
}

// opinions sums up the votes of the last six months, from -1 to 1. A couple of votes count little: one person alone
// does not decide what everybody hears.
func (a *App) opinions(station uint) map[string]float64 {
	var rows []struct {
		SongID   string
		Up, Down float64
	}
	a.DB.Model(&model.SongVote{}).Select("song_id, count(*) FILTER (WHERE value > 0) AS up, count(*) FILTER (WHERE value < 0) AS down").
		Where("station_id = ? AND created_at > ?", station, time.Now().AddDate(0, -6, 0)).Group("song_id").Scan(&rows)
	out := make(map[string]float64, len(rows))
	for _, r := range rows {
		out[r.SongID] = (r.Up - r.Down) / (r.Up + r.Down + 2)
	}
	return out
}

// At full weight a favorite comes back within the same round 6 times out of 10, and a disliked track is left out of
// 8 rounds out of 10: nothing takes over, nothing disappears.
const (
	mostAgain = 0.6
	mostLeft  = 0.8
)

// opinion of a track, already multiplied by how much votes count here.
func (p *planner) opinion(pl *model.Playlist, it plItem) float64 {
	if p.weight == 0 || pl.IsJingle || (pl.Order != model.OrderShuffle && pl.Order != model.OrderRandom) {
		return 0
	}
	return p.weight * p.votes[it.SongID]
}

// byTaste draws the order of a playlist played at random: the more a track is liked, the closer to the top.
func (p *planner) byTaste(pl *model.Playlist, list []plItem) []plItem {
	if p.weight == 0 || pl.Order != model.OrderRandom {
		return list
	}
	keys := make(map[uint]float64, len(list))
	for _, it := range list {
		w := p.opinion(pl, it)
		if w > 0 {
			w *= 2
		} else {
			w *= mostLeft
		}
		keys[it.RowID] = math.Pow(p.rnd.Float64(), 1/(1+w))
	}
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b plItem) int {
		switch d := keys[b.RowID] - keys[a.RowID]; {
		case d > 0:
			return 1
		case d < 0:
			return -1
		}
		return 0
	})
	return out
}

// heardJustNow tells whether a track played a short while ago.
func (p *planner) heardJustNow(song string, at time.Time) bool {
	for _, h := range p.recent {
		if h.SongID == song && song != "" {
			return at.Sub(h.At) < max(p.dup, time.Hour)
		}
	}
	return false
}

// ---------------------------------------------------------------- what plays at its own moment

// LinkAfter puts a recording in a playlist played in order, right after one of its tracks (0: before them all).
func (a *App) LinkAfter(p *model.Playlist, media, song uint) error {
	if p.Order != model.OrderSequential || p.Source != model.SourceSongs {
		return i18n.Err("links_go_in_playlists_played_in_order")
	}
	return a.DB.Transaction(func(tx *gorm.DB) error {
		at := 0
		if song > 0 {
			var pm model.PlaylistMedia
			if err := tx.Where("playlist_id = ?", p.ID).First(&pm, song).Error; err != nil {
				return err
			}
			at = pm.Position
		}
		next := model.PlaylistMedia{Pending: true}
		if err := tx.Where("playlist_id = ? AND position > ?", p.ID, at).Order("position, id").Limit(1).Find(&next).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND position > ?", p.ID, at).UpdateColumn("position", modelExpr("position + 1")).Error; err != nil {
			return err
		}
		return tx.Create(&model.PlaylistMedia{PlaylistID: p.ID, MediaID: media, Position: at + 1, Pending: next.Pending}).Error // it plays in this round only if what follows it does
	})
}

// campaign is an advertiser with its recordings, played in turn.
type campaign struct {
	*model.Campaign
	spots []plItem
	plays int // since the beginning
}

// lastTrack is how long before the end of its hours the last ad is due.
const lastTrack = 6 * time.Minute

// hours returns the part of a day in which something may play.
func hours(from, to int, days []int, start, end string, day time.Time) (schedule.Occurrence, bool) {
	if from == to { // all day
		o, ok := schedule.OnDay(model.ScheduleItem{Days: days, StartDate: start, EndDate: end}, day)
		o.End = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, day.Location())
		return o, ok
	}
	return schedule.OnDay(model.ScheduleItem{StartTime: from, EndTime: to, Days: days, StartDate: start, EndDate: end}, day)
}

// hoursAt returns the hours of the day (or of the night begun yesterday) that hold this instant.
func hoursAt(from, to int, days []int, start, end string, at time.Time) (schedule.Occurrence, bool) {
	noon := time.Date(at.Year(), at.Month(), at.Day(), 12, 0, 0, 0, at.Location())
	for _, d := range []int{0, -1} {
		if o, ok := hours(from, to, days, start, end, noon.AddDate(0, 0, d)); ok && !at.Before(o.Start) && at.Before(o.End) {
			return o, true
		}
	}
	return schedule.Occurrence{}, false
}

// special returns an announcement or an ad when its moment has come.
func (p *planner) special(at time.Time) *pick {
	local := at.In(p.loc)
	for _, a := range p.announce {
		o, ok := hoursAt(a.StartTime, a.EndTime, a.Days, "", "", local)
		if !ok || p.clockSays(a.ID, local) {
			continue
		}
		due := hourOf(local).Add(time.Duration(a.Minute) * time.Minute)
		if due.After(local) {
			due = due.Add(-time.Hour)
		}
		if local.Sub(due) >= 10*time.Minute || due.Before(o.Start) {
			continue
		}
		if !slices.ContainsFunc(p.recent, func(h played) bool { return h.Announce == a.ID && !h.At.Before(due) }) {
			return &pick{Playlist: &model.Playlist{IsJingle: true}, Announce: a, Log: []string{i18n.Note("at_minute_minute_of_every_hour", "minute", a.Minute)}}
		}
	}
	if len(p.recent) > 0 && p.recent[0].Campaign != 0 { // one at a time: music in between
		return nil
	}
	var best *campaign
	var late float64
	for _, c := range p.ads {
		o, ok := hoursAt(c.StartTime, c.EndTime, c.Days, c.StartDate, c.EndDate, local)
		if !ok || len(c.spots) == 0 {
			continue
		}
		today, last := 0, time.Time{}
		near := false
		for _, h := range p.recent {
			if h.Campaign == 0 {
				continue
			}
			if h.Campaign == c.ID && !h.At.Before(o.Start) {
				today++
				if h.At.After(last) {
					last = h.At
				}
			}
			if other := p.ad(h.Campaign); other != nil && other.ID != c.ID && c.Sector != "" && artistKey(other.Sector) == artistKey(c.Sector) && at.Sub(h.At) < p.adsGap {
				near = true
			}
		}
		n := max(c.PerDay, 1)
		if near || today >= n {
			continue
		}
		// The plays are spread over the hours: the first one half a step in, then one at every step.
		// They are all out some minutes before the end: the track on air then may be long.
		all := o.End.Sub(o.Start)
		step := (all - min(lastTrack, all/4)) / time.Duration(n)
		wait := local.Sub(o.Start.Add(step*time.Duration(today) + step/2))
		if wait < 0 || (today > 0 && at.Sub(last) < min(step/2, o.End.Sub(local)/time.Duration(n-today+1))) { // late, and little time left: closer together
			continue
		}
		if l := float64(wait) / float64(step); best == nil || l > late {
			best, late = c, l
		}
	}
	if best == nil {
		if p.hostTalks(local) {
			return &pick{Playlist: &model.Playlist{IsJingle: true}, Host: true, Log: []string{i18n.Note("tracks_between_two_breaks", "n", max(p.host.Every, 1))}}
		}
		return nil
	}
	best.plays++
	return &pick{Playlist: &model.Playlist{IsJingle: true}, Campaign: best.Campaign, Item: best.spots[(best.plays-1)%len(best.spots)],
		Log: []string{i18n.Note("sponsor_name", "name", best.Name)}}
}

// hostTalks tells whether it is time for the synthetic voice to present the tracks. It never follows other words.
func (p *planner) hostTalks(at time.Time) bool {
	if p.host == nil {
		return false
	}
	if _, ok := hoursAt(p.host.StartTime, p.host.EndTime, p.host.Days, "", "", at); !ok {
		return false
	}
	songs := 0
	for i, h := range p.recent {
		if h.Host || h.Announce != 0 && i == 0 {
			return h.Host && songs >= max(p.host.Every, 1)
		}
		if !h.Jingle {
			songs++
		}
	}
	return songs >= max(p.host.Every, 1)
}

func (p *planner) ad(id uint) *campaign {
	for _, c := range p.ads {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// campaigns reads the active campaigns with the recordings they play. The next recording follows the last one.
func (e *Engine) campaigns() []*campaign {
	var list []*model.Campaign
	e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&list)
	var out []*campaign
	for _, c := range list {
		x := &campaign{Campaign: c}
		if c.IsEnabled && len(c.Spots) > 0 {
			var ms []model.Media
			e.app.DB.Where("id IN ? AND storage_id = ? AND length > 0", c.Spots, e.st.Load().MediaStorageID).Find(&ms)
			for _, id := range c.Spots {
				if i := slices.IndexFunc(ms, func(m model.Media) bool { return m.ID == id }); i >= 0 {
					x.spots = append(x.spots, plItem{MediaID: id, SongID: ms[i].SongID, Title: ms[i].Title, Artist: ms[i].Artist})
				}
			}
			var n int64
			e.app.DB.Model(&model.SongHistory{}).Where("campaign_id = ?", c.ID).Count(&n)
			var q int64
			e.app.DB.Model(&model.QueueItem{}).Where("campaign_id = ?", c.ID).Count(&q)
			x.plays = int(n + q)
		}
		out = append(out, x)
	}
	return out
}
