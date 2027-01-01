package api

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// outflow counts what goes out to who asked for an episode.
type outflow struct {
	http.ResponseWriter
	sent int64
}

func (m *outflow) Write(b []byte) (int, error) {
	n, err := m.ResponseWriter.Write(b)
	m.sent += int64(n)
	return n, err
}

// ReadFrom leaves the copy to the system, as without a meter.
func (m *outflow) ReadFrom(r io.Reader) (int64, error) {
	n, err := io.Copy(m.ResponseWriter, r)
	m.sent += n
	return n, err
}

func (m *outflow) Unwrap() http.ResponseWriter { return m.ResponseWriter }

// countEpisode gives somebody the sound of an episode, and writes down how much of it they took.
func countEpisode(c *Ctx, p *model.Podcast, e *model.Episode, serve func() error) error {
	m := &outflow{ResponseWriter: c.W}
	x := core.PodcastAsk{IP: c.IP(), UA: c.R.UserAgent(), Since: time.Now()}
	if u, err := url.Parse(c.R.Referer()); err == nil {
		x.Page = u.Host != "" && u.Host == c.R.Host
	}
	c.W = m
	err := serve()
	c.W = m.ResponseWriter
	if err != nil {
		return err
	}
	h := m.Header()
	x.Size, _ = strconv.ParseInt(h.Get("Content-Length"), 10, 64)
	if part, ok := strings.CutPrefix(h.Get("Content-Range"), "bytes "); ok { // "bytes 100-199/5000"
		span, size, _ := strings.Cut(part, "/")
		from, _, _ := strings.Cut(span, "-")
		x.From, _ = strconv.ParseInt(from, 10, 64)
		x.Size, _ = strconv.ParseInt(size, 10, 64)
	}
	if c.R.Method == http.MethodGet && !strings.HasPrefix(h.Get("Content-Type"), "multipart/") {
		x.Sent = m.sent
	}
	c.App.CountEpisode(c.Station, p, e, x)
	return nil
}

func heardEpisode(c *Ctx) error {
	_, e, err := publicEpisode(c)
	if err != nil {
		return err
	}
	var in struct {
		Pieces [][2]float64 `json:"pieces"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.Pieces) > 50 || !c.S.limit.Allow("heard:"+c.Net(), 600, time.Hour) {
		return bad("too_many_attempts_try_again")
	}
	c.App.HeardEpisode(c.Station, e, c.IP(), c.R.UserAgent(), in.Pieces)
	return c.JSON(map[string]any{"ok": true})
}

// ---------------------------------------------------------------- the numbers

type episodeCount struct {
	ID        uint    `json:"id"`
	Title     string  `json:"title"`
	PodcastID uint    `json:"podcast_id"`
	Podcast   string  `json:"podcast"`
	Listens   int64   `json:"listens"`
	Before    int64   `json:"before"` // in the period before
	Asks      int64   `json:"asks"`
	Ever      int64   `json:"ever"`
	Share     float64 `json:"share"` // how much of it the people of our page heard, 0-1. Below zero: nobody knows
}

// podcastReport counts who listened to the podcasts, next to the requests for the files.
func podcastReport(c *Ctx) error {
	w, err := c.window(30)
	if err != nil {
		return err
	}
	c.App.SavePlays()
	id, podcast, loc := c.Station.ID, c.QInt("podcast", 0, 1<<31-1), c.Loc()
	day := func(t time.Time) string { return t.In(loc).Format("2006-01-02") } // the end is a midnight: that day is out
	from, to := day(w.from), day(w.to.Add(-time.Second))
	where := "station_id = @id AND day BETWEEN @from AND @to AND (@podcast = 0 OR podcast_id = @podcast)"
	args := map[string]any{"id": id, "podcast": podcast, "from": from, "to": to, "was": day(w.prevFrom), "then": day(w.prevTo.Add(-time.Second))}

	episodes := []episodeCount{}
	c.DB.Raw(`SELECT x.*, coalesce(e.title, '') AS title, coalesce(p.title, '') AS podcast FROM (
			SELECT episode_id AS id, max(podcast_id) AS podcast_id, count(*) FILTER (WHERE counted AND day BETWEEN @from AND @to) AS listens, count(*) FILTER (WHERE counted AND day BETWEEN @was AND @then) AS before,
				coalesce(sum(asks) FILTER (WHERE day BETWEEN @from AND @to), 0) AS asks, count(*) FILTER (WHERE counted) AS ever,
				coalesce(avg((SELECT sum((h->>1)::float - (h->>0)::float) FROM jsonb_array_elements(heard) h) / NULLIF(length, 0)) FILTER (WHERE jsonb_typeof(heard) = 'array' AND day BETWEEN @from AND @to), -1) AS share
			FROM episode_plays WHERE station_id = @id AND (@podcast = 0 OR podcast_id = @podcast) GROUP BY episode_id) x
		JOIN episodes e ON e.id = x.id JOIN podcasts p ON p.id = e.podcast_id WHERE x.asks > 0 OR x.before > 0 ORDER BY listens DESC, asks DESC, x.id DESC LIMIT 200`, args).Scan(&episodes)
	if c.Q("format") == "csv" {
		return c.CSV("podcasts-"+from+".csv", i18n.Keys("podcast", "episode", "listens", "requests_for_the_file"), func(add func(...any)) {
			for _, e := range episodes {
				add(e.Podcast, e.Title, e.Listens, e.Asks)
			}
		})
	}
	var sum struct {
		Listens int64 `json:"listens"`
		Before  int64 `json:"before"`
		Asks    int64 `json:"asks"`
		Robots  int64 `json:"robots"` // requests
		Short   int64 `json:"short"`  // people who took less than a minute
	}
	c.DB.Raw(`SELECT count(*) FILTER (WHERE counted) AS listens, coalesce(sum(asks), 0) AS asks, coalesce(sum(asks) FILTER (WHERE device = 'bot'), 0) AS robots, count(*) FILTER (WHERE NOT counted AND device <> 'bot') AS short,
		(SELECT count(*) FROM episode_plays WHERE station_id = @id AND counted AND day BETWEEN @was AND @then AND (@podcast = 0 OR podcast_id = @podcast)) AS before FROM episode_plays WHERE `+where, args).Scan(&sum)
	type cell struct {
		T    string `json:"t"`
		N    int64  `json:"n"`
		Asks int64  `json:"asks"`
	}
	days := []cell{}
	c.DB.Raw(`SELECT to_char(g, 'YYYY-MM-DD') AS t, count(*) FILTER (WHERE counted) AS n, coalesce(sum(asks), 0) AS asks FROM generate_series(CAST(@from AS date), CAST(@to AS date), interval '1 day') g
		LEFT JOIN episode_plays ON day = to_char(g, 'YYYY-MM-DD') AND `+where+` GROUP BY g ORDER BY g`, args).Scan(&days)
	by := func(column string) []count {
		out := []count{}
		c.DB.Raw(`SELECT `+column+` AS name, count(*) AS n FROM episode_plays WHERE counted AND `+where+` GROUP BY 1 ORDER BY 2 DESC, 1 LIMIT 30`, args).Scan(&out)
		return out
	}
	var since *string
	c.DB.Raw("SELECT min(day) FROM episode_plays WHERE station_id = ?", id).Scan(&since)
	return c.JSON(map[string]any{"from": w.from, "to": w.to, "since": since, "level": c.App.Settings().AnalyticsLevel, "summary": sum, "days": days, "episodes": episodes, "countries": by("country"), "apps": by("client"), "devices": by("device")})
}
