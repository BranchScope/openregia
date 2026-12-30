package api

import (
	"cmp"
	"slices"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
)

// The people who follow the station on other platforms: the lives sent to Telegram, Twitch, YouTube and Kick, and the
// calls of Telegram and Discord. Each one is counted once a minute, so an answer is worth a minute of everybody in it.

type placeStat struct {
	Platform    string  `json:"platform"`
	Name        string  `json:"name"`
	Seconds     float64 `json:"seconds"` // everyone's time added up
	PrevSeconds float64 `json:"prev_seconds"`
	Air         float64 `json:"air"` // how long the station was there
	Peak        int     `json:"peak"`
	Avg         float64 `json:"avg"`
}

type viewerPoint struct {
	T        time.Time `json:"t"`
	Platform string    `json:"platform"`
	Seconds  float64   `json:"seconds"`
	Avg      float64   `json:"avg"`
	Max      int       `json:"max"`
}

type show struct { // a live or a call, from when it started to when it ended
	Kind    string    `json:"kind"`
	Name    string    `json:"name"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Seconds float64   `json:"seconds"`
	Air     float64   `json:"air"`
	Peak    int       `json:"peak"`
	Avg     float64   `json:"avg"`
}

// platformNames lists where viewers can be counted, in the order in which the control panel shows them.
func platformNames() map[string]string {
	m := map[string]string{"discord": "Discord"}
	for _, p := range core.VideoPlatforms {
		if p.Counts != "" {
			m[p.Type] = p.Name
		}
	}
	return m
}

// platformStats adds up each platform in the period. "only" picks one of them.
func (c *Ctx) platformStats(w window, only string) []placeStat {
	out := []placeStat{}
	c.DB.Raw(`SELECT platform, coalesce(sum(avg*samples*60) FILTER (WHERE moment >= ?),0) AS seconds, coalesce(sum(avg*samples*60) FILTER (WHERE moment < ?),0) AS prev_seconds,
			coalesce(sum(samples*60) FILTER (WHERE moment >= ?),0) AS air, coalesce(max(max) FILTER (WHERE moment >= ?),0) AS peak
		FROM viewer_samples WHERE station_id = ? AND kind <> 'all' AND (? = '' OR platform = ?) AND ((moment >= ? AND moment < ?) OR (moment >= ? AND moment < ?)) GROUP BY platform ORDER BY seconds DESC, platform`,
		w.from, w.from, w.from, w.from, c.Station.ID, only, only, w.from, w.to, w.prevFrom, w.prevTo).Scan(&out)
	names := platformNames()
	for i := range out {
		o := &out[i]
		o.Name, o.Avg = cmp.Or(names[o.Platform], o.Platform), o.Seconds/max(o.Air, 60)
	}
	return out
}

func (c *Ctx) viewerPoints(from, to time.Time, step, only string) []viewerPoint {
	out := []viewerPoint{}
	c.DB.Raw(`WITH d AS (?) SELECT d.a AS t, v.platform, sum(v.avg*v.samples*60) AS seconds, sum(v.avg*v.samples)/sum(v.samples) AS avg, max(v.max) AS max
		FROM d JOIN viewer_samples v ON v.station_id = ? AND v.kind <> 'all' AND (? = '' OR v.platform = ?) AND v.moment >= d.a AND v.moment < d.b GROUP BY 1, 2 ORDER BY 1, 2`, c.buckets(from, to, step), c.Station.ID, only, only).Scan(&out)
	return out
}

// shows puts back together the lives and the calls of a platform: a pause of a quarter of an hour ends one.
func (c *Ctx) shows(w window, platform string, limit int) []show {
	out := []show{}
	c.DB.Raw(`WITH x AS (SELECT *, CASE WHEN moment - lag(moment) OVER v <= interval '15 minutes' THEN 0 ELSE 1 END AS starts FROM viewer_samples
			WHERE station_id = ? AND kind <> 'all' AND platform = ? AND moment >= ? AND moment < ? WINDOW v AS (PARTITION BY kind, ref_id ORDER BY moment)),
		y AS (SELECT *, sum(starts) OVER (PARTITION BY kind, ref_id ORDER BY moment) AS n FROM x)
		SELECT kind, (array_agg(name ORDER BY moment DESC))[1] AS name, min(moment) AS start, max(moment) + interval '5 minutes' AS "end", sum(avg*samples*60) AS seconds, sum(samples*60) AS air, max(max) AS peak, sum(avg*samples)/sum(samples) AS avg
		FROM y GROUP BY kind, ref_id, n ORDER BY start DESC LIMIT ?`, c.Station.ID, platform, w.from, w.to, limit).Scan(&out)
	for i := range out {
		if now := time.Now(); out[i].End.After(now) {
			out[i].End = now
		}
	}
	return out
}

func (s *Server) platformRoutes(base string) {
	s.handle("GET", base+"/platforms", "station:reports", "who_follows_on_the_other_platforms", func(c *Ctx) error {
		w, err := c.window(7)
		if err != nil {
			return err
		}
		one := c.Q("platform")
		if one != "" && platformNames()[one] == "" {
			return bad("unknown_platform")
		}
		if c.Q("format") == "csv" {
			list := c.platformStats(w, one)
			return c.CSV("platforms-"+c.Station.ShortName+".csv", i18n.Keys("platform", "name", "start", "end", "hours_listened", "average", "peak"), func(add func(...any)) {
				for _, p := range list {
					for _, x := range c.shows(w, p.Platform, 100000) {
						add(p.Name, x.Name, x.Start.In(c.Loc()), x.End.In(c.Loc()), decimal(x.Seconds/3600), decimal(x.Avg), x.Peak)
					}
				}
			})
		}
		var times []time.Time
		c.DB.Raw(`SELECT d.a FROM (?) d ORDER BY 1`, c.buckets(w.from, w.to, w.step)).Scan(&times)
		out := map[string]any{"step": w.step, "times": times, "rows": c.platformStats(w, one), "cells": c.viewerPoints(w.from, w.to, w.step, one), "now": c.watchingNow()}
		if one != "" {
			out["shows"] = c.shows(w, one, 100)
		}
		return c.JSON(out)
	})
}

type nowThere struct {
	Kind     string `json:"kind"`
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Viewers  *int   `json:"viewers"`
	Why      string `json:"why,omitempty"` // why the viewers are not known
}

// watchingNow lists the places where the station is on air at this moment.
func (c *Ctx) watchingNow() []nowThere {
	out := []nowThere{}
	for _, x := range c.App.Elsewhere(c.Station.ID) {
		v := nowThere{Kind: x.Kind, Platform: x.Platform, Name: x.Name, Viewers: x.N}
		if x.Err != nil {
			v.Why = i18n.Error(c.Lang(), x.Err)
		}
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b nowThere) int { return deref(b.Viewers) - deref(a.Viewers) })
	return out
}

func deref(n *int) int {
	if n == nil {
		return -1
	}
	return *n
}
