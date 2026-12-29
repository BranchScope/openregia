package api

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
)

type count struct {
	Name    string  `json:"name"`
	N       int64   `json:"n"`
	Unique  int64   `json:"unique"`
	Seconds float64 `json:"seconds"`
}

// comma è un numero scritto all'italiana nei CSV: "12,5".
type comma float64

func (f comma) String() string {
	return strings.Replace(strconv.FormatFloat(float64(f), 'f', 2, 64), ".", ",", 1)
}

// window è il periodo scelto più quello che lo precede, lungo uguale, per il confronto.
// Se il periodo è ancora in corso, il confronto si ferma allo stesso punto: "oggi alle 15"
// si paragona con "ieri fino alle 15", non con tutto ieri.
type window struct {
	from, to         time.Time
	prevFrom, prevTo time.Time
	prevEnd          time.Time // fine intera del periodo precedente, per disegnarne la curva
	step             string
}

func (c *Ctx) window(days int) (w window, err error) {
	w.from, w.to = c.Range(days)
	if !w.to.After(w.from) {
		return w, bad("La fine del periodo viene prima dell'inizio")
	}
	if w.to.Sub(w.from) > 400*24*time.Hour {
		return w, bad("Scegli un periodo di al massimo 400 giorni")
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
	Sessions int64   `json:"sessions"`
	Unique   int64   `json:"unique"`
	Seconds  float64 `json:"seconds"`
	Peak     int     `json:"peak"`
	Avg      float64 `json:"avg"`
}

func (c *Ctx) summary(from, to time.Time) (s summary) {
	id := c.Station.ID
	c.DB.Raw(`SELECT count(*) AS sessions, count(DISTINCT hash) AS "unique", coalesce(sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), ?) - GREATEST(started_at, ?))),0) AS seconds
		FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+core.ListenSpan("l")+` && tstzrange(?, ?)`, to, from, id, from, to).Scan(&s)
	c.DB.Raw(`SELECT coalesce(max(max),0) AS peak, coalesce(sum(avg*samples)/NULLIF(sum(samples),0),0) AS avg FROM analytics WHERE station_id = ? AND period = 'hour' AND moment >= ? AND moment < ?`, id, from, to).
		Row().Scan(&s.Peak, &s.Avg)
	return s
}

type point struct {
	T       time.Time `json:"t"`
	Avg     float64   `json:"avg"`
	Max     int       `json:"max"`
	Unique  int       `json:"unique"`
	Seconds float64   `json:"seconds"`
}

// buckets divide il periodo in ore o in giorni del fuso della stazione (che possono durare 23 o 25 ore).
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
	c.DB.Raw(`WITH d AS (?) SELECT d.a AS t, x.avg, x.max, l."unique", l.seconds FROM d,
		LATERAL (SELECT coalesce(sum(avg*samples)/NULLIF(sum(samples),0),0) AS avg, coalesce(max(max),0) AS max FROM analytics WHERE station_id = ? AND period = 'hour' AND moment >= d.a AND moment < d.b) x,
		LATERAL (SELECT count(DISTINCT hash) AS "unique", coalesce(sum(extract(epoch FROM LEAST(coalesce(l.ended_at, now()), d.b) - GREATEST(l.started_at, d.a))),0) AS seconds
			FROM listeners l WHERE l.station_id = ? AND l.device <> 'bot' AND `+core.ListenSpan("l")+` && tstzrange(d.a, d.b)) l ORDER BY d.a`, c.buckets(from, to, step), id, id).Scan(&out)
	return out
}

// Da dove arriva un brano: una playlist, una diretta, una richiesta. Una playlist
// cancellata lascia i suoi passaggi, che finiscono in "altro".
const sourceKey = `CASE WHEN p.id IS NOT NULL THEN p.id::text WHEN h.streamer_id IS NOT NULL THEN 'dirette' WHEN h.request_id IS NOT NULL THEN 'richieste' ELSE 'altro' END`

type songStat struct {
	Pos      int     `json:"pos"`
	Prev     *int    `json:"prev"` // posizione nel periodo precedente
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
	if sort == "people" { // le persone si contano solo sui brani più ascoltati, poi si riordina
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
	var ps []struct {
		Key string
		N   int
	}
	c.DB.Raw(`SELECT `+sourceKey+` AS key, count(DISTINCT l.hash) AS n FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id
		JOIN listeners l ON l.station_id = h.station_id AND l.device <> 'bot' AND `+core.ListenSpan("l")+` && tstzrange(h.started_at, coalesce(h.ended_at, now()))
		WHERE h.station_id = ? AND h.started_at >= ? AND h.started_at < ? GROUP BY 1`, id, w.from, w.to).Scan(&ps)
	names := map[string]string{"dirette": "Dirette", "richieste": "Richieste", "altro": "Fuori playlist"}
	for i := range out {
		if n := names[out[i].Key]; n != "" {
			out[i].Name = n
		}
		for _, p := range ps {
			if p.Key == out[i].Key {
				out[i].People = p.N
			}
		}
	}
	return slices.DeleteFunc(out, func(p playlistStat) bool { return p.Plays == 0 })
}

func (s *Server) statsRoutes(base string) {
	s.handle("GET", base+"/overview", "station:reports", "Ascolti nel periodo e confronto con quello precedente (?from&to)", func(c *Ctx) error {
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
			"series": c.series(w.from, w.to, w.step), "previous_series": c.series(w.prevFrom, w.prevEnd, w.step), "heatmap": heat})
	})

	s.handle("GET", base+"/audience", "station:reports", "Da dove e con che cosa si ascolta (?from&to)", func(c *Ctx) error {
		w, err := c.window(7)
		if err != nil {
			return err
		}
		id, in := c.Station.ID, core.ListenSpan("l")+` && tstzrange(?, ?)`
		by := func(expr string, limit int) []count {
			out := []count{}
			c.DB.Raw(`SELECT `+expr+` AS name, count(*) AS n, count(DISTINCT hash) AS "unique", sum(extract(epoch FROM LEAST(coalesce(ended_at, now()), ?) - GREATEST(started_at, ?))) AS seconds
				FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+in+` GROUP BY 1 ORDER BY seconds DESC LIMIT ?`, w.to, w.from, id, w.from, w.to, limit).Scan(&out)
			return out
		}
		type stay struct { // quanto dura un ascolto: il limite superiore della fascia, in minuti
			Upto int   `json:"upto"`
			N    int64 `json:"n"`
		}
		stays := []stay{}
		c.DB.Raw(`SELECT b.upto, count(x.d) AS n FROM (VALUES (1,0),(5,1),(15,5),(30,15),(60,30),(180,60),(0,180)) b(upto, lo)
			LEFT JOIN (SELECT extract(epoch FROM coalesce(ended_at, now()) - started_at)/60 AS d FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+in+`) x
			ON x.d >= b.lo AND (b.upto = 0 OR x.d < b.upto) GROUP BY b.upto, b.lo ORDER BY b.lo`, id, w.from, w.to).Scan(&stays)
		var typical float64
		c.DB.Raw(`SELECT coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM coalesce(ended_at, now()) - started_at)),0) FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+in, id, w.from, w.to).Row().Scan(&typical)
		out := map[string]any{"countries": by("country", 30), "cities": by("CASE WHEN city = '' THEN '' ELSE city || ', ' || country END", 15), "clients": by("client", 15), "systems": by("os", 10), "devices": by("device", 7), "mounts": by("mount", 20),
			"stays": stays, "typical_seconds": typical, "returning": nil}
		if c.App.Settings().AnalyticsLevel == "full" { // nelle statistiche anonime chi torna il giorno dopo non è riconoscibile
			var back int64
			c.DB.Raw(`SELECT count(*) FROM (SELECT DISTINCT hash FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+in+`) x
				WHERE EXISTS (SELECT 1 FROM listeners o WHERE o.hash = x.hash AND o.station_id = ? AND o.started_at < ?)`, id, w.from, w.to, id, w.from).Row().Scan(&back)
			out["returning"] = back
		}
		return c.JSON(out)
	})

	s.handle("GET", base+"/songs", "station:reports", "Classifica dei brani (?sort=seconds|people|plays|gain|loss|votes&playlist&limit&format=csv)", func(c *Ctx) error {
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
			return c.CSV("classifica-"+c.Station.ShortName+".csv", []string{"posizione", "titolo", "artista", "ore ascoltate", "persone", "passaggi", "ascoltatori in media", "variazione media", "mi piace", "non mi piace"}, func(add func(...any)) {
				for _, r := range rows {
					add(r.Pos, r.Title, r.Artist, comma(r.Seconds/3600), r.People, r.Plays, comma(r.Seconds/max(r.Air, 1)), comma(r.Delta), r.Up, r.Down)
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
	})

	s.handle("GET", base+"/songs/{song}", "station:reports", "Andamento di un brano (?playlist)", func(c *Ctx) error {
		w, err := c.window(7)
		if err != nil {
			return err
		}
		c.App.FillListened()
		id, song, src := c.Station.ID, c.R.PathValue("song"), "TRUE"
		only := func(a ...any) []any { return a }
		if pl := c.Q("playlist"); pl != "" { // solo i passaggi che arrivano da quella playlist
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
		c.DB.Raw(`SELECT h.started_at, coalesce(p.name, CASE WHEN h.streamer_id IS NOT NULL THEN 'Dirette' WHEN h.request_id IS NOT NULL THEN 'Richieste' ELSE '' END) AS source, h.listeners_start, h.delta, coalesce(h.listen_seconds,0) AS seconds
			FROM song_histories h LEFT JOIN playlists p ON p.id = h.playlist_id WHERE h.station_id = ? AND h.song_id = ? AND h.started_at >= ? AND h.started_at < ? AND `+src+` ORDER BY h.started_at DESC LIMIT 50`, only(id, song, w.from, w.to)...).Scan(&plays)
		return c.JSON(map[string]any{"step": w.step, "series": pts, "plays": plays})
	})

	s.handle("GET", base+"/playlists", "station:reports", "Classifica delle playlist (?format=csv)", func(c *Ctx) error {
		w, err := c.window(7)
		if err != nil {
			return err
		}
		c.App.FillListened()
		rows := c.playlistStats(w)
		if c.Q("format") == "csv" {
			return c.CSV("playlist-"+c.Station.ShortName+".csv", []string{"playlist", "ore ascoltate", "ore in onda", "ascoltatori in media", "persone", "passaggi", "brani diversi", "variazione media"}, func(add func(...any)) {
				for _, r := range rows {
					add(r.Name, comma(r.Seconds/3600), comma(r.Air/3600), comma(r.Seconds/max(r.Air, 1)), r.People, r.Plays, r.Songs, comma(r.Delta))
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
		silent := []string{} // attive, ma nel periodo non hanno trasmesso nulla
		c.DB.Raw(`SELECT name FROM playlists p WHERE station_id = ? AND is_enabled AND NOT EXISTS (SELECT 1 FROM song_histories h WHERE h.playlist_id = p.id AND h.station_id = p.station_id AND h.started_at >= ? AND h.started_at < ?) ORDER BY name`,
			c.Station.ID, w.from, w.to).Scan(&silent)
		return c.JSON(map[string]any{"step": w.step, "times": times, "rows": rows, "cells": cells, "silent": silent})
	})
}
