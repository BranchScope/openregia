package api

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
)

type count struct {
	Name    string  `json:"name"`
	N       int64   `json:"n"`
	Unique  int64   `json:"unique"`
	Seconds float64 `json:"seconds"`
}

// decimal is a number that the CSV files write with the separator of the reader's language.
type decimal float64

// window is the chosen period plus the one before it, of the same length, for comparison.
// If the period is still in progress the comparison stops at the same point: "today at 3 pm"
// is compared with "yesterday until 3 pm", not with the whole of yesterday.
type window struct {
	from, to         time.Time
	prevFrom, prevTo time.Time
	prevEnd          time.Time // full end of the previous period, to draw its curve
	step             string
}

func (c *Ctx) window(days int) (w window, err error) {
	w.from, w.to = c.Range(days)
	if !w.to.After(w.from) {
		return w, bad("the_end_of_the_period_comes")
	}
	if w.to.Sub(w.from) > 400*24*time.Hour {
		return w, bad("choose_a_period_of_at_most_400")
	}
	n := max(int(w.to.Sub(w.from).Hours()/24+.5), 1)
	w.prevFrom, w.prevEnd = w.from.AddDate(0, 0, -n), w.to.AddDate(0, 0, -n)
	w.prevTo = w.prevEnd
	if now := time.Now(); now.Before(w.to) && now.After(w.from) {
		w.prevTo = w.prevFrom.Add(now.Sub(w.from))
	}
	if w.step = "hour"; w.to.Sub(w.from) > 72*time.Hour {
		w.step = "day"
	}
	return w, nil
}

type summary struct {
	Sessions  int64   `json:"sessions"`
	Unique    int64   `json:"unique"`
	Seconds   float64 `json:"seconds"`
	Peak      int     `json:"peak"`
	Avg       float64 `json:"avg"`
	Elsewhere float64 `json:"elsewhere"` // the seconds spent on other platforms
}

func (c *Ctx) summary(from, to time.Time) (s summary) {
	id := c.Station.ID
	c.DB.Raw(`SELECT count(*) AS sessions, count(DISTINCT hash) AS "unique", coalesce(sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), ?) - GREATEST(started_at, ?))),0) AS seconds
		FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+core.ListenSpan("l")+` && tstzrange(?, ?)`, to, from, id, from, to).Scan(&s)
	// Whoever follows on another platform counts too, except among the people: nobody tells who they are.
	c.DB.Raw(`SELECT GREATEST(a.peak, v.peak), (a.time + v.time) / GREATEST(a.samples, 1), v.time * 60 FROM
		(SELECT coalesce(max(max),0) AS peak, coalesce(sum(avg*samples),0) AS time, coalesce(sum(samples),0) AS samples FROM analytics WHERE station_id = ? AND period = 'hour' AND moment >= ? AND moment < ?) a,
		(SELECT coalesce(max(max) FILTER (WHERE kind = 'all'),0) AS peak, coalesce(sum(avg*samples) FILTER (WHERE kind <> 'all'),0) AS time FROM viewer_samples WHERE station_id = ? AND moment >= ? AND moment < ?) v`,
		id, from, to, id, from, to).Row().Scan(&s.Peak, &s.Avg, &s.Elsewhere)
	s.Seconds += s.Elsewhere
	return s
}

type point struct {
	T       time.Time `json:"t"`
	Avg     float64   `json:"avg"`
	Max     int       `json:"max"`
	Unique  int       `json:"unique"`
	Seconds float64   `json:"seconds"`
}

// buckets splits the period into hours or days of the station's time zone (which can last 23 or 25 hours).
func (c *Ctx) buckets(from, to time.Time, step string) *gorm.DB {
	if step == "day" {
		return c.DB.Raw(`SELECT g AT TIME ZONE ? AS a, (g + interval '1 day') AT TIME ZONE ? AS b FROM generate_series(?::timestamp, ?::timestamp - interval '1 day', interval '1 day') g`,
			c.Station.Timezone, c.Station.Timezone, from.Format("2006-01-02"), to.Format("2006-01-02"))
	}
	return c.DB.Raw(`SELECT g AS a, g + interval '1 hour' AS b FROM generate_series(?::timestamptz, ?::timestamptz - interval '1 hour', interval '1 hour') g`, from, to)
}

func (c *Ctx) series(from, to time.Time, step string) []point {
	out := []point{}
	id := c.Station.ID
	c.DB.Raw(`WITH d AS (?) SELECT d.a AS t, (x.time + v.time) / GREATEST(x.samples, 1) AS avg, GREATEST(x.max, v.max) AS max, l."unique", l.seconds + v.time * 60 AS seconds FROM d,
		LATERAL (SELECT coalesce(sum(avg*samples),0) AS time, coalesce(sum(samples),0) AS samples, coalesce(max(max),0) AS max FROM analytics WHERE station_id = ? AND period = 'hour' AND moment >= d.a AND moment < d.b) x,
		LATERAL (SELECT coalesce(sum(avg*samples) FILTER (WHERE kind <> 'all'),0) AS time, coalesce(max(max) FILTER (WHERE kind = 'all'),0) AS max FROM viewer_samples WHERE station_id = ? AND moment >= d.a AND moment < d.b) v,
		LATERAL (SELECT count(DISTINCT hash) AS "unique", coalesce(sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), d.b) - GREATEST(l.started_at, d.a))),0) AS seconds
			FROM listeners l WHERE l.station_id = ? AND l.device <> 'bot' AND `+core.ListenSpan("l")+` && tstzrange(d.a, d.b)) l ORDER BY d.a`, c.buckets(from, to, step), id, id, id).Scan(&out)
	return out
}

// Where a track comes from: a playlist, a live show, a request. A deleted playlist
// leaves its plays behind, and they end up in "other".
const sourceKey = `CASE WHEN p.id IS NOT NULL THEN p.id::text WHEN h.streamer_id IS NOT NULL THEN 'live' WHEN h.request_id IS NOT NULL THEN 'requests' ELSE 'other' END`

type songStat struct {
	Pos      int     `json:"pos"`
	Prev     *int    `json:"prev"` // position in the previous period
	SongID   string  `json:"song_id"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist"`
	Art      string  `json:"art"`
	Plays    int     `json:"plays"`
	Seconds  float64 `json:"seconds"`
	Air      float64 `json:"air"`
	People   int     `json:"people"`
	Delta    float64 `json:"delta"`
	Up       int     `json:"up"`
	Down     int     `json:"down"`
	UniqueID string  `json:"-"`
	ArtAt    int64   `json:"-"`
}

// artistStat adds up the tracks of an artist, the ones played together with others too.
type artistStat struct {
	Pos      int     `json:"pos"`
	Name     string  `json:"name"`
	Songs    int     `json:"songs"`
	Plays    int     `json:"plays"`
	Seconds  float64 `json:"seconds"`
	Air      float64 `json:"air"`
	Art      string  `json:"art"`
	UniqueID string  `json:"-"`
	ArtAt    int64   `json:"-"`
}

func (c *Ctx) artistStats(w window, sort string, limit int) []artistStat {
	order := "seconds DESC, plays DESC"
	if sort == "plays" {
		order = "plays DESC, seconds DESC"
	}
	out := []artistStat{}
	c.DB.Raw(`WITH plays AS (SELECT h.song_id, h.started_at, coalesce(h.listen_seconds, 0) AS seconds, extract(epoch FROM coalesce(h.ended_at, now()) - h.started_at) AS air, trim(a.name) AS name, m.unique_id, m.art_at
			FROM song_histories h LEFT JOIN media m ON m.id = h.media_id
			CROSS JOIN LATERAL jsonb_array_elements_text(CASE WHEN jsonb_typeof(m.artists) = 'array' AND m.artists <> '[]' THEN m.artists ELSE jsonb_build_array(h.artist) END) a(name)
			WHERE h.station_id = ? AND h.visible AND h.streamer_id IS NULL AND h.started_at >= ? AND h.started_at < ? AND trim(a.name) <> '')
		SELECT mode() WITHIN GROUP (ORDER BY name) AS name, count(DISTINCT song_id) AS songs, count(*) AS plays, sum(seconds) AS seconds, sum(air) AS air,
			(array_agg(unique_id ORDER BY started_at DESC) FILTER (WHERE art_at > 0))[1] AS unique_id, (array_agg(art_at ORDER BY started_at DESC) FILTER (WHERE art_at > 0))[1] AS art_at
		FROM plays GROUP BY lower(name) ORDER BY `+order+`, 1 LIMIT ?`, c.Station.ID, w.from, w.to, limit).Scan(&out)
	for i := range out {
		o := &out[i]
		o.Pos, o.Art = i+1, "/api/public/"+c.Station.ShortName+"/art/default"
		if o.UniqueID != "" {
			o.Art = fmt.Sprintf("/api/public/%s/art/%s?v=%d", c.Station.ShortName, o.UniqueID, o.ArtAt)
		}
	}
	return out
}

type playlistStat struct {
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Plays       int     `json:"plays"`
	Songs       int     `json:"songs"`
	Air         float64 `json:"air"`
	Seconds     float64 `json:"seconds"`
	PrevSeconds float64 `json:"prev_seconds"`
	People      int     `json:"people"`
	Delta       float64 `json:"delta"`
}

func (c *Ctx) songStats(w window, sort, playlist string, limit int) []songStat {
	order, ok := map[string]string{
		"seconds": "seconds DESC", "people": "seconds DESC", "plays": "plays DESC", "gain": "delta DESC", "loss": "delta ASC", "votes": "coalesce(v.up,0) - coalesce(v.down,0) DESC",
	}[sort]
	if !ok {
		order = "seconds DESC"
	}
	where := map[string]string{"gain": "WHERE cur.delta > 0", "loss": "WHERE cur.delta < 0", "votes": "WHERE v.song_id IS NOT NULL", "seconds": "WHERE cur.seconds > 0", "people": "WHERE cur.seconds > 0"}[sort]
	fetch := limit
	if sort == "people" { // people are counted only for the most played tracks, then the list is sorted again
		fetch = max(limit, 200)
	}
	id := c.Station.ID
	src := "TRUE"
	args := []any{id, w.from, w.to}
	if playlist != "" {
		src = sourceKey + " = ?"
		args = append(args, playlist)
	}
	args = append(args, id, w.prevFrom, w.prevTo, id, w.from, w.to, c.Station.MediaStorageID, fetch)
	out := []songStat{}
	c.DB.Raw(`WITH cur AS (SELECT h.song_id, max(h.title) AS title, max(h.artist) AS artist, max(h.media_id) AS media_id, count(*) AS plays, coalesce(sum(h.listen_seconds),0) AS seconds,
			coalesce(sum(extract(epoch FROM coalesce(h.ended_at, now()) - h.started_at)),0) AS air, coalesce(avg(h.delta) FILTER (WHERE h.ended_at IS NOT NULL),0) AS delta
			FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id WHERE h.station_id = ? AND h.visible AND h.song_id <> '' AND h.started_at >= ? AND h.started_at < ? AND `+src+` GROUP BY h.song_id),
		old AS (SELECT song_id, rank() OVER (ORDER BY sum(listen_seconds) DESC) AS prev FROM song_histories
			WHERE station_id = ? AND visible AND song_id <> '' AND started_at >= ? AND started_at < ? GROUP BY song_id HAVING sum(listen_seconds) > 0),
		v AS (SELECT song_id, count(*) FILTER (WHERE value > 0) AS up, count(*) FILTER (WHERE value < 0) AS down FROM song_votes WHERE station_id = ? AND created_at >= ? AND created_at < ? GROUP BY song_id)
		SELECT cur.song_id, cur.title, cur.artist, cur.plays, cur.seconds, cur.air, cur.delta, old.prev, coalesce(v.up,0) AS up, coalesce(v.down,0) AS down, coalesce(m.unique_id,'') AS unique_id, coalesce(m.art_at,0) AS art_at
		FROM cur LEFT JOIN old USING (song_id) LEFT JOIN v USING (song_id) LEFT JOIN media m ON m.id = cur.media_id AND m.storage_id = ? `+where+` ORDER BY `+order+`, cur.plays DESC, cur.title LIMIT ?`, args...).Scan(&out)
	if len(out) == 0 {
		return out
	}
	ids := make([]string, len(out))
	for i := range out {
		ids[i] = out[i].SongID
	}
	var ps []struct {
		SongID string
		N      int
	}
	args = []any{id, w.from, w.to, ids}
	if playlist != "" {
		args = append(args, playlist)
	}
	c.DB.Raw(`SELECT h.song_id, count(DISTINCT l.hash) AS n FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id JOIN listeners l ON l.station_id = h.station_id AND l.device <> 'bot' AND `+core.ListenSpan("l")+` && tstzrange(h.started_at, coalesce(h.ended_at, now()))
		WHERE h.station_id = ? AND h.started_at >= ? AND h.started_at < ? AND h.song_id IN ? AND `+src+` GROUP BY 1`, args...).Scan(&ps)
	people := map[string]int{}
	for _, p := range ps {
		people[p.SongID] = p.N
	}
	for i := range out {
		o := &out[i]
		o.People = people[o.SongID]
		o.Art = "/api/public/" + c.Station.ShortName + "/art/default"
		if o.UniqueID != "" && o.ArtAt > 0 {
			o.Art = fmt.Sprintf("/api/public/%s/art/%s?v=%d", c.Station.ShortName, o.UniqueID, o.ArtAt)
		}
	}
	if sort == "people" {
		slices.SortStableFunc(out, func(a, b songStat) int { return b.People - a.People })
		out = out[:min(len(out), limit)]
	}
	for i := range out {
		out[i].Pos = i + 1
	}
	return out
}

func (c *Ctx) playlistStats(w window) []playlistStat {
	id := c.Station.ID
	out := []playlistStat{}
	c.DB.Raw(`SELECT `+sourceKey+` AS key, coalesce(max(p.name),'') AS name, count(*) FILTER (WHERE h.started_at >= ?) AS plays, count(DISTINCT h.song_id) FILTER (WHERE h.started_at >= ?) AS songs,
			coalesce(sum(extract(epoch FROM coalesce(h.ended_at, now()) - h.started_at)) FILTER (WHERE h.started_at >= ?),0) AS air,
			coalesce(sum(h.listen_seconds) FILTER (WHERE h.started_at >= ?),0) AS seconds, coalesce(sum(h.listen_seconds) FILTER (WHERE h.started_at < ?),0) AS prev_seconds,
			coalesce(avg(h.delta) FILTER (WHERE h.started_at >= ? AND h.ended_at IS NOT NULL),0) AS delta
		FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id WHERE h.station_id = ? AND ((h.started_at >= ? AND h.started_at < ?) OR (h.started_at >= ? AND h.started_at < ?)) GROUP BY 1 ORDER BY seconds DESC, air DESC`,
		w.from, w.from, w.from, w.from, w.from, w.from, id, w.from, w.to, w.prevFrom, w.prevTo).Scan(&out)
	people := c.peopleBySource(w)
	names := map[string]string{"live": i18n.Note("live_shows"), "requests": i18n.Note("requests"), "other": i18n.Note("outside_any_playlist")}
	for i := range out {
		if n := names[out[i].Key]; n != "" {
			out[i].Name = n
		}
		out[i].People = people[out[i].Key]
	}
	return slices.DeleteFunc(out, func(p playlistStat) bool { return p.Plays == 0 })
}

// onAirOf is a stretch of time in which a source was on air.
type onAirOf struct {
	Key      string
	From, To int64
	last     int64 // the latest end up to here
}

// peopleBySource counts how many different people heard each source. The database would have to join every listen
// with all the tracks heard in it, tens of millions of rows for a year of a busy station: here a listen only goes
// through the tracks it met.
func (c *Ctx) peopleBySource(w window) map[string]int {
	var air []onAirOf
	c.DB.Raw(`SELECT `+sourceKey+` AS key, (extract(epoch FROM h.started_at)*1000)::bigint AS "from", (extract(epoch FROM coalesce(h.ended_at, now()))*1000)::bigint AS "to"
		FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id WHERE h.station_id = ? AND h.started_at >= ? AND h.started_at < ? ORDER BY h.started_at`, c.Station.ID, w.from, w.to).Scan(&air)
	out := map[string]int{}
	if len(air) == 0 {
		return out
	}
	heard := map[string]map[int64]struct{}{}
	for i := range air {
		heard[air[i].Key] = map[int64]struct{}{}
		air[i].last = max(air[i].To, air[max(i-1, 0)].last)
	}
	rows, err := c.DB.Raw(`SELECT hashtextextended(hash, 0), (extract(epoch FROM started_at)*1000)::bigint, (extract(epoch FROM coalesce(ended_at, now()))*1000)::bigint
		FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+core.ListenSpan("l")+` && tstzrange(?, ?)`, c.Station.ID, w.from, w.to.Add(24*time.Hour)).Rows()
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var who, from, to int64
		if rows.Scan(&who, &from, &to) != nil {
			return out
		}
		first, _ := slices.BinarySearchFunc(air, from, func(a onAirOf, t int64) int { return cmp.Compare(a.last, t+1) })
		for before := ""; first < len(air) && air[first].From < to; first++ {
			if a := &air[first]; a.To > from && a.Key != before {
				heard[a.Key][who], before = struct{}{}, a.Key
			}
		}
	}
	for k, h := range heard {
		out[k] = len(h)
	}
	return out
}

func (s *Server) statsRoutes(base string) {
	s.handle("GET", base+"/overview", "station:reports", "listening_in_the_period_compared", listeningReport)

	s.platformRoutes(base)
	s.handle("GET", base+"/audience", "station:reports", "where_and_how_people_listen", audienceReport)

	s.handle("GET", base+"/songs", "station:reports", "track_chart_sort_seconds_people_plays", songChart)

	s.handle("GET", base+"/artists", "station:reports", "artist_chart_sort_seconds_plays", artistChart)

	s.handle("GET", base+"/songs/{song}", "station:reports", "a_track_over_time_playlist", songReport)

	s.handle("GET", base+"/playlists", "station:reports", "playlist_chart_format_csv", playlistChart)

	s.numberRoutes(base)
	s.handle("GET", base+"/podcasts", "station:reports", "podcasts_counted_by_the_rules_of_advertisers", podcastReport)

	s.handle("GET", base+"/advice", "station:reports", "advice_from_the_statistics", func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).Advice()) })
}

func listeningReport(c *Ctx) error {
	w, err := c.window(7)
	if err != nil {
		return err
	}
	type cell struct {
		Dow  int     `json:"dow"`
		Hour int     `json:"hour"`
		Avg  float64 `json:"avg"`
	}
	heat, tz := []cell{}, c.Station.Timezone
	c.DB.Raw(`SELECT extract(isodow FROM moment AT TIME ZONE ?)::int AS dow, extract(hour FROM moment AT TIME ZONE ?)::int AS hour, sum(avg*samples)/NULLIF(sum(samples),0) AS avg
		FROM analytics WHERE station_id = ? AND period = 'hour' AND moment >= ? AND moment < ? GROUP BY 1, 2 ORDER BY 1, 2`, tz, tz, c.Station.ID, w.from, w.to).Scan(&heat)
	return c.JSON(map[string]any{"from": w.from, "to": w.to, "step": w.step, "level": c.App.Settings().AnalyticsLevel, "summary": c.summary(w.from, w.to), "previous": c.summary(w.prevFrom, w.prevTo),
		"series": c.series(w.from, w.to, w.step), "previous_series": c.series(w.prevFrom, w.prevEnd, w.step), "heatmap": heat,
		"platforms": c.platformStats(w, ""), "platform_cells": c.viewerPoints(w.from, w.to, w.step, "")})
}

func audienceReport(c *Ctx) error {
	w, err := c.window(7)
	if err != nil {
		return err
	}
	id, in := c.Station.ID, core.ListenSpan("l")+` && tstzrange(?, ?)`
	// All the rankings at once: the listens are read a single time, and whoever comes back every day counts as one row.
	var all []struct {
		Part, N, Unique int64
		Name            string
		Seconds         float64
	}
	c.DB.Raw(`WITH l AS MATERIALIZED (SELECT hash, country, CASE WHEN city = '' THEN '' ELSE city || ', ' || country END AS city, client, os, device, mount, count(*) AS n,
			sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), ?) - GREATEST(started_at, ?))) AS seconds FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+in+` GROUP BY 1, 2, 3, 4, 5, 6, 7),
		g AS (SELECT grouping(country, city, client, os, device, mount) AS part, coalesce(country, city, client, os, device, mount, '') AS name, sum(n) AS n, count(DISTINCT hash) AS "unique", sum(seconds) AS seconds
			FROM l GROUP BY GROUPING SETS ((country), (city), (client), (os), (device), (mount)))
		SELECT * FROM (SELECT *, row_number() OVER (PARTITION BY part ORDER BY seconds DESC, name) AS pos FROM g) x WHERE pos <= 30 ORDER BY part, pos`, w.to, w.from, id, w.from, w.to).Scan(&all)
	by := func(column, limit int) []count { // column counts from the left in grouping(): its bit is the one missing
		out := []count{}
		for _, x := range all {
			if x.Part == 63&^(32>>column) && len(out) < limit {
				out = append(out, count{Name: x.Name, N: x.N, Unique: x.Unique, Seconds: x.Seconds})
			}
		}
		return out
	}
	type stay struct { // how long a listen lasts: the upper limit of the range, in minutes
		Upto int   `json:"upto"`
		N    int64 `json:"n"`
	}
	stays := []stay{}
	var typical float64
	for _, m := range []int{1, 5, 15, 30, 60, 180, 0} {
		stays = append(stays, stay{Upto: m})
	}
	_ = c.DB.Raw(`SELECT coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY d),0)*60, count(*) FILTER (WHERE d < 1), count(*) FILTER (WHERE d >= 1 AND d < 5), count(*) FILTER (WHERE d >= 5 AND d < 15), count(*) FILTER (WHERE d >= 15 AND d < 30),
			count(*) FILTER (WHERE d >= 30 AND d < 60), count(*) FILTER (WHERE d >= 60 AND d < 180), count(*) FILTER (WHERE d >= 180)
		FROM (SELECT extract(epoch FROM coalesce(ended_at, now()) - started_at)/60 AS d FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+in+`) x`, id, w.from, w.to).
		Row().Scan(&typical, &stays[0].N, &stays[1].N, &stays[2].N, &stays[3].N, &stays[4].N, &stays[5].N, &stays[6].N)
	out := map[string]any{"countries": by(0, 30), "cities": by(1, 15), "clients": by(2, 15), "systems": by(3, 10), "devices": by(4, 7), "mounts": by(5, 20),
		"stays": stays, "typical_seconds": typical, "returning": nil}
	if c.App.Settings().AnalyticsLevel == "full" { // with anonymous statistics, someone coming back the next day cannot be recognized
		var back int64
		c.DB.Raw(`SELECT count(*) FROM (SELECT DISTINCT hash FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+in+`) x
			WHERE EXISTS (SELECT 1 FROM listeners o WHERE o.hash = x.hash AND o.station_id = ? AND o.started_at < ?)`, id, w.from, w.to, id, w.from).Row().Scan(&back)
		out["returning"] = back
	}
	return c.JSON(out)
}

func songChart(c *Ctx) error {
	w, err := c.window(7)
	if err != nil {
		return err
	}
	c.App.FillListened()
	limit := c.QInt("limit", 50, 200)
	if c.Q("format") == "csv" {
		limit = 100000
	}
	rows := c.songStats(w, c.Q("sort"), c.Q("playlist"), limit)
	if c.Q("format") == "csv" {
		return c.CSV("track-chart-"+c.Station.ShortName+".csv", i18n.Keys("position", "title", "artist", "hours_listened", "people", "plays", "average_listeners", "average_change", "likes", "dislikes"), func(add func(...any)) {
			for _, r := range rows {
				add(r.Pos, r.Title, r.Artist, decimal(r.Seconds/3600), r.People, r.Plays, decimal(r.Seconds/max(r.Air, 1)), decimal(r.Delta), r.Up, r.Down)
			}
		})
	}
	var tot struct {
		Songs   int64   `json:"songs"`
		Plays   int64   `json:"plays"`
		Seconds float64 `json:"seconds"`
		Air     float64 `json:"air"`
	}
	c.DB.Raw(`SELECT count(DISTINCT song_id) AS songs, count(*) AS plays, coalesce(sum(listen_seconds),0) AS seconds, coalesce(sum(extract(epoch FROM coalesce(ended_at, now()) - started_at)),0) AS air
		FROM song_histories WHERE station_id = ? AND visible AND song_id <> '' AND started_at >= ? AND started_at < ?`, c.Station.ID, w.from, w.to).Scan(&tot)
	return c.JSON(map[string]any{"total": tot, "rows": rows})
}

func artistChart(c *Ctx) error {
	w, err := c.window(7)
	if err != nil {
		return err
	}
	c.App.FillListened()
	limit := c.QInt("limit", 50, 200)
	if c.Q("format") == "csv" {
		limit = 100000
	}
	rows := c.artistStats(w, c.Q("sort"), limit)
	if c.Q("format") == "csv" {
		return c.CSV("artist-chart-"+c.Station.ShortName+".csv", i18n.Keys("position", "artist", "hours_listened", "tracks", "plays", "average_listeners"), func(add func(...any)) {
			for _, r := range rows {
				add(r.Pos, r.Name, decimal(r.Seconds/3600), r.Songs, r.Plays, decimal(r.Seconds/max(r.Air, 1)))
			}
		})
	}
	return c.JSON(map[string]any{"rows": rows})
}

func songReport(c *Ctx) error {
	w, err := c.window(7)
	if err != nil {
		return err
	}
	c.App.FillListened()
	id, song, src := c.Station.ID, c.R.PathValue("song"), "TRUE"
	only := func(a ...any) []any { return a }
	if pl := c.Q("playlist"); pl != "" { // only the plays that come from that playlist
		src, only = sourceKey+" = ?", func(a ...any) []any { return append(a, pl) }
	}
	type pt struct {
		T       time.Time `json:"t"`
		Seconds float64   `json:"seconds"`
		Plays   int       `json:"plays"`
	}
	pts := []pt{}
	c.DB.Raw(`WITH d AS (?) SELECT d.a AS t, coalesce(sum(h.listen_seconds),0) AS seconds, count(h.id) AS plays FROM d
		LEFT JOIN (song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id) ON h.station_id = ? AND h.song_id = ? AND h.started_at >= d.a AND h.started_at < d.b AND `+src+`
		GROUP BY d.a ORDER BY d.a`, only(c.buckets(w.from, w.to, w.step), id, song)...).Scan(&pts)
	type play struct {
		StartedAt      time.Time `json:"started_at"`
		Source         string    `json:"source"`
		ListenersStart int       `json:"listeners_start"`
		Delta          int       `json:"delta"`
		Seconds        float64   `json:"seconds"`
	}
	plays := []play{}
	c.DB.Raw(`SELECT h.started_at, coalesce(p.name, CASE WHEN h.streamer_id IS NOT NULL THEN 'i18n:["Live shows"]' WHEN h.request_id IS NOT NULL THEN 'i18n:["Requests"]' ELSE '' END) AS source, h.listeners_start, h.delta, coalesce(h.listen_seconds,0) AS seconds
		FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id WHERE h.station_id = ? AND h.song_id = ? AND h.started_at >= ? AND h.started_at < ? AND `+src+` ORDER BY h.started_at DESC LIMIT 50`, only(id, song, w.from, w.to)...).Scan(&plays)
	return c.JSON(map[string]any{"step": w.step, "series": pts, "plays": plays})
}

func playlistChart(c *Ctx) error {
	w, err := c.window(7)
	if err != nil {
		return err
	}
	c.App.FillListened()
	rows := c.playlistStats(w)
	if c.Q("format") == "csv" {
		return c.CSV("playlist-chart-"+c.Station.ShortName+".csv", i18n.Keys("playlist", "hours_listened", "hours_on_air", "average_listeners", "people", "plays", "different_tracks", "average_change"), func(add func(...any)) {
			for _, r := range rows {
				add(r.Name, decimal(r.Seconds/3600), decimal(r.Air/3600), decimal(r.Seconds/max(r.Air, 1)), r.People, r.Plays, r.Songs, decimal(r.Delta))
			}
		})
	}
	type cell struct {
		T       time.Time `json:"t"`
		Key     string    `json:"key"`
		Seconds float64   `json:"seconds"`
	}
	cells := []cell{}
	c.DB.Raw(`WITH d AS (?) SELECT d.a AS t, `+sourceKey+` AS key, coalesce(sum(h.listen_seconds),0) AS seconds FROM d JOIN song_histories h ON h.station_id = ? AND h.started_at >= d.a AND h.started_at < d.b
		LEFT JOIN playlists p ON p.id = h.playlist_id GROUP BY 1, 2 HAVING sum(h.listen_seconds) > 0 ORDER BY 1`, c.buckets(w.from, w.to, w.step), c.Station.ID).Scan(&cells)
	times := []time.Time{}
	c.DB.Raw(`WITH d AS (?) SELECT a FROM d ORDER BY a`, c.buckets(w.from, w.to, w.step)).Scan(&times)
	silent := []string{} // active, but nothing aired from them in the period
	c.DB.Raw(`SELECT name FROM playlists p WHERE station_id = ? AND is_enabled AND NOT EXISTS (SELECT 1 FROM song_histories h WHERE h.playlist_id = p.id AND h.station_id = p.station_id AND h.started_at >= ? AND h.started_at < ?) ORDER BY name`,
		c.Station.ID, w.from, w.to).Scan(&silent)
	return c.JSON(map[string]any{"step": w.step, "times": times, "rows": rows, "cells": cells, "silent": silent})
}
