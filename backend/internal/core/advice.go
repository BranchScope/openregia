package core

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"openregia/internal/model"
	"openregia/internal/schedule"
)

// Advice: what the last weeks of listening suggest to change.
//
// Everything rests on one question: how many people go away while something is on, against how many would have gone away
// anyway at that hour with that many people listening. Chance alone makes some tracks look bad, the more so on a small radio:
// only what chance can hardly explain is told, and always with the numbers it comes from.

const (
	adviceDays  = 60
	adviceLeast = 100 // people who left: with fewer, no advice
	adviceMost  = 12
	// How far from what is expected, in standard deviations. Hundreds of tracks are compared at the same time, and every kind
	// of music in every hour of the week: with the usual 2 some would be blamed by chance every day.
	adviceSure = 3.3
	adviceHour = 4
)

type Advice struct {
	Days   int       `json:"days"`
	Left   int       `json:"left"` // people who went away, all together
	Needed int       `json:"needed"`
	Off    bool      `json:"off"` // the statistics of the listeners are turned off
	Tips   []Tip     `json:"tips"`
	MadeAt time.Time `json:"made_at"`
}

// Tip is a piece of advice, with its reason.
type Tip struct {
	Kind     string  `json:"kind"` // song_loses, song_keeps, playlist_loses, playlist_keeps, genre_more, genre_less, ads, jingles, voices, live_keeps, empty_peak
	Name     string  `json:"name"`
	Artist   string  `json:"artist,omitempty"`
	ID       uint    `json:"id,omitempty"`
	Day      int     `json:"day"`  // 0 Sunday. -1: every day
	Hour     int     `json:"hour"` // -1: always
	Left     int     `json:"left"`
	Expected float64 `json:"expected"`
	Plays    int     `json:"plays"`
	Share    float64 `json:"share"`  // how much of that hour it has now, 0-1
	People   float64 `json:"people"` // listening, on average
	sure     float64
}

// aired is a track that went on air, with who went away meanwhile.
type aired struct {
	ID         uint
	SongID     string
	MediaID    *uint
	PlaylistID *uint
	StreamerID *uint
	CampaignID *uint
	AnnounceID *uint
	Visible    bool
	Title      string
	Artist     string
	Genre      string
	Playlist   string
	StartedAt  time.Time
	Minutes    float64
	Heads      float64 // listening, on average
	Left       int
	Burst      int // the most who went away in the same second
}

// Advice reads the last weeks again at most once an hour.
func (e *Engine) Advice() *Advice {
	return e.advice.get(time.Hour, func() (*Advice, error) {
		now := time.Now()
		a := &Advice{Days: adviceDays, Needed: adviceLeast, MadeAt: now, Tips: []Tip{}, Off: e.app.Settings().AnalyticsLevel == "none"}
		if a.Off {
			return a, nil
		}
		rows, err := e.whatAired(now.AddDate(0, 0, -adviceDays), now)
		if err != nil {
			return a, err
		}
		a.Left, a.Tips = advise(rows, e.Loc())
		if a.Left >= adviceLeast {
			a.Tips = append(a.Tips, e.emptyPeak(now)...)
		}
		return a, nil
	})
}

// whatAired gives every track of a period, with how many people went away during it.
func (e *Engine) whatAired(from, to time.Time) ([]aired, error) {
	// Players keep some seconds in reserve, and it takes a moment to turn a radio off: who goes away in the first seconds of
	// a track was hearing the one before. Whoever is back within two minutes never went away: a tunnel, a change of network.
	// The listeners of the period are read once: looking for the same person again in the whole archive took minutes.
	var lost []struct {
		ID       uint
		N, Burst int
	}
	err := e.app.DB.Raw(`WITH s AS MATERIALIZED (SELECT id, hash, device, started_at, ended_at FROM listeners
			WHERE station_id = @id AND started_at < CAST(@to AS timestamptz) + interval '2 minutes' AND (ended_at IS NULL OR ended_at >= @from)),
		gone AS (SELECT l.ended_at, count(*) OVER (PARTITION BY date_trunc('second', l.ended_at)) AS same FROM s l
			WHERE l.ended_at >= @from AND l.ended_at < @to AND l.device <> 'bot' AND l.ended_at - l.started_at > interval '30 seconds' AND NOT EXISTS (
				SELECT 1 FROM s n WHERE n.hash = l.hash AND n.hash <> '' AND n.id <> l.id
					AND n.started_at > l.started_at AND n.started_at < l.ended_at + interval '2 minutes' AND coalesce(n.ended_at, now()) > l.ended_at))
		SELECT h.id, count(*) AS n, max(g.same) AS burst FROM gone g CROSS JOIN LATERAL (SELECT id FROM song_histories
			WHERE station_id = @id AND started_at <= g.ended_at - interval '5 seconds' ORDER BY started_at DESC LIMIT 1) h GROUP BY h.id`, map[string]any{"id": e.id, "from": from, "to": to}).Scan(&lost).Error
	if err != nil {
		return nil, err
	}
	var rows []aired
	err = e.app.DB.Raw(`SELECT h.id, h.song_id, h.media_id, h.playlist_id, h.streamer_id, h.campaign_id, h.announce_id, h.visible, h.title, h.artist, coalesce(m.genre, '') AS genre, coalesce(p.name, '') AS playlist,
			h.started_at, extract(epoch FROM h.ended_at - h.started_at) / 60 AS minutes, (h.listeners_start + h.listeners_end) / 2.0 AS heads
		FROM song_histories h LEFT JOIN media m ON m.id = h.media_id LEFT JOIN playlists p ON p.id = h.playlist_id
		WHERE h.station_id = ? AND h.started_at >= ? AND h.started_at < ? AND h.ended_at IS NOT NULL ORDER BY h.started_at`,
		e.id, from, to).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	at := make(map[uint]*aired, len(rows))
	for i := range rows {
		at[rows[i].ID] = &rows[i]
	}
	for _, l := range lost {
		if r := at[l.ID]; r != nil {
			r.Left, r.Burst = l.N, l.Burst
		}
	}
	return rows, nil
}

// tally is what happened while something was on.
type tally struct {
	tip      Tip
	left     int
	expected float64
	time     float64 // minutes on air
	heads    float64 // people, times minutes
	plays    int
}

func (t *tally) add(x *aired, rate float64) {
	t.left += x.Left
	t.expected += x.Heads * x.Minutes * rate
	t.time += x.Minutes
	t.heads += x.Heads * x.Minutes
	t.plays++
}

// verdict tells whether something is far from what was expected: above 0 it loses people, below it keeps them. 0: who knows.
// part is how much was heard of it against what it is compared with: the less there is to compare, the less is certain.
func (t *tally) verdict(more, less float64, plays int, part, sure float64) float64 {
	if t.plays < plays || t.expected <= 0 {
		return 0
	}
	n, e := float64(t.left), t.expected
	z := 2 * (math.Sqrt(n+3./8) - math.Sqrt(e+3./8)) / math.Sqrt(1+part) // Anscombe: this way a count behaves like a normal variable, even a small one
	switch {
	case n >= 8 && n/e >= more && z >= sure:
		return z
	case e >= 10 && n/e <= less && z <= -sure:
		return z
	}
	return 0
}

func (t *tally) told(kind string, z float64) Tip {
	x := t.tip
	x.Kind, x.Left, x.Expected, x.Plays, x.sure = kind, t.left, t.expected, t.plays, math.Abs(z)
	if t.time > 0 {
		x.People = t.heads / t.time
	}
	return x
}

// advise compares every track, list, kind of music and break with what is usual at its hour.
func advise(rows []aired, loc *time.Location) (left int, tips []Tip) {
	tips = []Tip{}
	rows = slices.DeleteFunc(slices.Clone(rows), func(x aired) bool {
		return x.Minutes <= 0 || x.Minutes > 24*60 || x.Heads <= 0 && x.Left == 0 ||
			x.Burst >= max(4, int(x.Heads*0.3)) // everybody at the same instant: the server was restarted, or its network went down
	})
	var all tally
	var hours [24]tally
	for i := range rows {
		x := &rows[i]
		x.Heads = max(x.Heads, 0.5)
		all.add(x, 1)
		hours[x.StartedAt.In(loc).Hour()].add(x, 1)
	}
	if left = all.left; left < adviceLeast {
		return left, tips
	}
	usual := float64(all.left) / all.heads
	rate := func(h int) float64 { // an hour with little to say borrows from the whole day
		const lend = 20
		return (float64(hours[h].left) + lend) / (hours[h].heads + lend/usual)
	}

	songs, lists, breaks := map[string]*tally{}, map[uint]*tally{}, map[string]*tally{}
	in := func(m map[string]*tally, k string, tip Tip) *tally {
		if m[k] == nil {
			tip.Day, tip.Hour = -1, -1
			m[k] = &tally{tip: tip}
		}
		return m[k]
	}
	for i := range rows {
		x := &rows[i]
		r := rate(x.StartedAt.In(loc).Hour())
		switch {
		case x.StreamerID != nil:
			in(breaks, "live", Tip{}).add(x, r)
		case x.CampaignID != nil:
			in(breaks, "ads", Tip{}).add(x, r)
		case x.AnnounceID != nil:
			in(breaks, "voices", Tip{}).add(x, r)
		case !x.Visible:
			in(breaks, "jingles", Tip{}).add(x, r)
		case x.MediaID != nil:
			in(songs, x.SongID, Tip{Name: x.Title, Artist: x.Artist, ID: *x.MediaID}).add(x, r)
		}
		if x.PlaylistID != nil && x.Visible && x.StreamerID == nil {
			if lists[*x.PlaylistID] == nil {
				lists[*x.PlaylistID] = &tally{tip: Tip{Name: x.Playlist, ID: *x.PlaylistID, Day: -1, Hour: -1}}
			}
			lists[*x.PlaylistID].add(x, r)
		}
	}
	tell := func(t *tally, plays int, more, less float64, loses, keeps string) {
		if z := t.verdict(more, less, plays, t.heads/max(all.heads-t.heads, 1), adviceSure); z > 0 && loses != "" {
			tips = append(tips, t.told(loses, z))
		} else if z < 0 && keeps != "" {
			tips = append(tips, t.told(keeps, z))
		}
	}
	for _, t := range songs {
		tell(t, 4, 1.6, 0.5, "song_loses", "song_keeps")
	}
	if len(lists) > 1 {
		for _, t := range lists {
			tell(t, 20, 1.3, 0.75, "playlist_loses", "playlist_keeps")
		}
	}
	for k, t := range breaks {
		switch k {
		case "live":
			tell(t, 1, 1.5, 0.75, "live_loses", "live_keeps")
		default:
			tell(t, 10, 1.4, 0, k, "")
		}
	}
	tips = append(tips, adviseGenres(rows, loc)...)

	slices.SortStableFunc(tips, func(a, b Tip) int { return cmp.Or(cmp.Compare(b.sure, a.sure), strings.Compare(a.Name, b.Name)) })
	return left, few(tips)
}

// few keeps the best of each kind: ten tracks to take away are a chore, not advice.
func few(tips []Tip) []Tip {
	out, n := []Tip{}, map[string]int{}
	for _, t := range tips {
		if n[t.Kind]++; n[t.Kind] <= 3 && len(out) < adviceMost {
			out = append(out, t)
		}
	}
	return out
}

// adviseGenres looks for the music that suits an hour, on one day of the week or on all of them.
func adviseGenres(rows []aired, loc *time.Location) []Tip {
	type slot struct{ day, hour int }
	type kind struct {
		slot
		genre string
	}
	whole, by, names := map[slot]*tally{}, map[kind]*tally{}, map[string]string{}
	for i := range rows {
		x := &rows[i]
		if x.StreamerID != nil || !x.Visible || x.Genre == "" {
			continue
		}
		name := strings.TrimSpace(strings.FieldsFunc(x.Genre+";", func(r rune) bool { return r == ';' || r == '/' || r == ',' })[0])
		if name == "" {
			continue
		}
		g := strings.ToLower(name)
		names[g] = cmp.Or(names[g], name)
		at := x.StartedAt.In(loc)
		for _, s := range []slot{{int(at.Weekday()), at.Hour()}, {-1, at.Hour()}} {
			if whole[s] == nil {
				whole[s] = &tally{}
			}
			whole[s].add(x, 0)
			k := kind{s, g}
			if by[k] == nil {
				by[k] = &tally{tip: Tip{Name: names[g], Day: s.day, Hour: s.hour}}
			}
			by[k].add(x, 0)
		}
	}
	found := map[kind]Tip{}
	for k, t := range by {
		w := whole[k.slot]
		others := w.heads - t.heads
		if others <= 0 || t.plays < 8 || w.plays-t.plays < 8 {
			continue
		}
		t.expected = t.heads * float64(w.left-t.left) / others
		t.tip.Share = t.time / w.time
		sure := adviceSure
		if k.day >= 0 {
			sure = adviceHour
		}
		switch z := t.verdict(1.5, 0.6, 8, t.heads/others, sure); {
		case z < 0 && t.tip.Share < 0.5:
			found[k] = t.told("genre_more", z)
		case z > 0 && t.tip.Share > 0.1:
			found[k] = t.told("genre_less", z)
		}
	}
	out := []Tip{}
	for k, t := range found {
		if k.day >= 0 { // it holds on every day: no need to say it for one
			if x, ok := found[kind{slot{-1, k.hour}, k.genre}]; ok && x.Kind == t.Kind {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// emptyPeak finds the hour of the week with most people, in the weeks before a day, and nobody at the microphone.
func (e *Engine) emptyPeak(until time.Time) []Tip {
	var rows []struct {
		Moment time.Time
		Avg    float64
	}
	e.app.DB.Model(&model.Analytics{}).Select("moment", "avg").Where("station_id = ? AND period = 'hour' AND moment >= ? AND moment < ?", e.id, until.AddDate(0, 0, -adviceDays), until).Scan(&rows)
	type slot struct{ day, hour int }
	sum, n := map[slot]float64{}, map[slot]int{}
	all := 0.
	for _, r := range rows {
		at := r.Moment.In(e.Loc())
		s := slot{int(at.Weekday()), at.Hour()}
		sum[s] += r.Avg
		n[s]++
		all += r.Avg
	}
	best, most := slot{}, 0.
	for s, v := range sum {
		if v /= float64(n[s]); n[s] >= 4 && (v > most || v == most && (s.day < best.day || s.day == best.day && s.hour < best.hour)) {
			best, most = s, v
		}
	}
	if most < 5 || most < 1.5*all/float64(max(len(rows), 1)) {
		return nil
	}
	var items []model.ScheduleItem
	e.app.DB.Where("streamer_id IN (SELECT id FROM streamers WHERE station_id = ? AND is_active)", e.id).Find(&items)
	var shows []model.Show
	e.app.DB.Where("station_id = ? AND is_enabled", e.id).Find(&shows)
	for i := range shows {
		items = append(items, e.app.ShowTimes(&shows[i])...)
	}
	day := time.Now().In(e.Loc())
	for int(day.Weekday()) != best.day {
		day = day.AddDate(0, 0, 1)
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), best.hour, 0, 0, 0, e.Loc())
	if len(schedule.Between(items, from, from.Add(time.Hour))) > 0 {
		return nil
	}
	return []Tip{{Kind: "empty_peak", Day: best.day, Hour: best.hour, People: most}}
}
