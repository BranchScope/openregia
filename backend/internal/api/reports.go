package api

import (
	"cmp"
	"database/sql"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

func (s *Server) reportRoutes() {
	const base = station + "/reports"

	s.statsRoutes(base)
	s.monthRoutes(base)

	// ------------------------------------------------ listeners
	s.handle("GET", base+"/listeners/live", "station:reports", "who_is_listening_right_now", func(c *Ctx) error { return c.JSON(c.App.LiveListeners(c.Station.ID)) })
	s.handle("DELETE", base+"/listeners/live/{id}", "station:broadcast", "disconnect_a_listener", kickListener)
	s.handle("GET", base+"/listeners", "station:reports", "listening_history_format_csv", listenersReport)
	s.handle("GET", base+"/map", "station:reports", "points_on_the_map", mapReport)

	// ------------------------------------------------ track history
	s.handle("GET", base+"/timeline", "station:reports", "tracks_played_on_air_format_csv", timeline)

	// ------------------------------------------------ likes and requests
	s.handle("GET", base+"/votes", "station:reports", "how_much_tracks_are_liked", votesReport)
	s.handle("GET", base+"/hearts", "station:reports", "the_tracks_in_peoples_hearts", heartsReport)
	s.handle("GET", base+"/requests", "station:view", "listener_requests", listRequests)
	s.handle("POST", base+"/requests/{id}/accept", "station:broadcast", "approve_a_request", acceptRequest)
	s.handle("DELETE", base+"/requests/{id}", "station:broadcast", "reject_a_request", rejectRequest)

	// ------------------------------------------------ royalties
	s.handle("GET", base+"/royalties", "station:reports", "list_of_tracks_for_royalties_format", royalties)
	s.handle("GET", base+"/royalties/missing", "station:reports", "tracks_with_credits_missing", creditsMissing)
	s.handle("POST", base+"/royalties/missing", "station:media", "look_for_the_missing_credits", lookUpCredits)
}

func kickListener(c *Ctx) error {
	n, _ := strconv.ParseUint(c.R.PathValue("id"), 10, 64)
	if !c.App.KickListener(c.Station.ID, n) {
		return bad("this_listener_has_already_left")
	}
	return c.OK()
}

func listenersReport(c *Ctx) error {
	from, to := c.Range(1)
	q := c.DB.Model(&model.Listener{}).Where("station_id = ? AND started_at < ? AND coalesce(ended_at, now()) > ?", c.Station.ID, to, from)
	if v := c.Q("country"); v != "" {
		q = q.Where("country = ?", v)
	}
	if v := c.QInt("min", 0, 1<<30); v > 0 {
		q = q.Where("extract(epoch FROM coalesce(ended_at, now()) - started_at) >= ?", v)
	}
	end := func(l *model.Listener) {
		e := time.Now()
		if l.EndedAt != nil {
			e = *l.EndedAt
		}
		l.Seconds = e.Sub(l.StartedAt).Seconds()
	}
	if c.Q("format") == "csv" {
		loc := c.Loc()
		return c.CSV("listeners-"+c.Station.ShortName+".csv", i18n.Keys("start", "end", "seconds", "ip", "stream", "program", "system", "device", "country", "region", "city", "user_agent"), func(add func(...any)) {
			rows, err := q.Order("started_at").Rows()
			if err != nil {
				return
			}
			defer rows.Close()
			for rows.Next() {
				var l model.Listener
				if c.DB.ScanRows(rows, &l) != nil {
					return
				}
				end(&l)
				f := ""
				if l.EndedAt != nil {
					f = l.EndedAt.In(loc).Format("2006-01-02 15:04:05")
				}
				add(l.StartedAt.In(loc).Format("2006-01-02 15:04:05"), f, int(l.Seconds), l.IP, l.Mount, l.Client, l.OS, l.Device, l.Country, l.Region, l.City, l.UserAgent)
			}
		})
	}
	var total int64
	q.Count(&total)
	out := []model.Listener{}
	q.Order("started_at DESC").Limit(c.QInt("limit", 100, 500)).Offset(c.QInt("offset", 0, 1<<30)).Find(&out)
	for i := range out {
		end(&out[i])
	}
	return c.JSON(map[string]any{"total": total, "rows": out})
}

func mapReport(c *Ctx) error {
	from, to := c.Range(7)
	var out []struct {
		Lat     float64 `json:"lat"`
		Lon     float64 `json:"lon"`
		City    string  `json:"city"`
		Country string  `json:"country"`
		N       int     `json:"n"`
	}
	c.DB.Raw(`SELECT lat, lon, max(city) AS city, max(country) AS country, count(*) AS n FROM
		(SELECT round(lat::numeric,1)::float8 AS lat, round(lon::numeric,1)::float8 AS lon, hash, max(city) AS city, max(country) AS country FROM listeners l
			WHERE station_id = ? AND `+core.ListenSpan("l")+` && tstzrange(?, ?) AND (lat <> 0 OR lon <> 0) GROUP BY 1, 2, 3) x
		GROUP BY 1, 2 ORDER BY n DESC, lat, lon LIMIT 1000`, c.Station.ID, from, to).Scan(&out)
	return c.JSON(out)
}

func timeline(c *Ctx) error {
	from, to := c.Range(1)
	q := c.DB.Table("song_histories h").Joins("LEFT JOIN playlists p ON p.id = h.playlist_id").Joins("LEFT JOIN streamers d ON d.id = h.streamer_id").
		Where("h.station_id = ? AND h.started_at >= ? AND h.started_at < ?", c.Station.ID, from, to)
	if t := strings.TrimSpace(c.Q("q")); t != "" {
		q = q.Where("(h.title || ' ' || h.artist || ' ' || h.album) ILIKE ?", "%"+core.Like(t)+"%")
	}
	if c.Q("jingles") != "1" {
		q = q.Where("h.visible")
	}
	type row struct {
		model.SongHistory
		Playlist string `json:"playlist"`
		Streamer string `json:"streamer"`
	}
	sel := "h.*, coalesce(p.name, h.relayed, '') AS playlist, coalesce(nullif(d.display_name,''), d.username, '') AS streamer"
	if c.Q("format") == "csv" {
		var rows []row
		q.Select(sel).Order("h.started_at").Scan(&rows)
		loc := c.Loc()
		return c.CSV("played-"+c.Station.ShortName+".csv", i18n.Keys("date", "time", "title", "artist", "album", "length", "listeners", "change", "playlist", "dj", "request"), func(add func(...any)) {
			for _, r := range rows {
				t := r.StartedAt.In(loc)
				req := ""
				if r.RequestID != nil {
					req = i18n.T(c.Lang(), "yes")
				}
				add(t.Format("2006-01-02"), t.Format("15:04:05"), r.Title, r.Artist, r.Album, clock(r.Duration), r.ListenersStart, r.Delta, r.Playlist, r.Streamer, req)
			}
		})
	}
	var total int64
	q.Count(&total)
	rows := []row{}
	q.Select(sel).Order("h.started_at DESC").Limit(c.QInt("limit", 100, 500)).Offset(c.QInt("offset", 0, 1<<30)).Scan(&rows)
	return c.JSON(map[string]any{"total": total, "rows": rows})
}

func votesReport(c *Ctx) error {
	from, to := c.Range(30)
	var out []struct {
		SongID string `json:"song_id"`
		Title  string `json:"title"`
		Artist string `json:"artist"`
		Up     int    `json:"up"`
		Down   int    `json:"down"`
	}
	c.DB.Raw(`SELECT song_id, max(title) AS title, max(artist) AS artist, count(*) FILTER (WHERE value > 0) AS up, count(*) FILTER (WHERE value < 0) AS down FROM song_votes
		WHERE station_id = ? AND created_at >= ? AND created_at < ? GROUP BY song_id ORDER BY sum(value) DESC, count(*) DESC LIMIT 200`, c.Station.ID, from, to).Scan(&out)
	return c.JSON(out)
}

func listRequests(c *Ctx) error {
	q := c.DB.Model(&model.SongRequest{}).Where("station_id = ?", c.Station.ID)
	if c.Q("status") == "played" {
		q = q.Where("played_at IS NOT NULL").Order("played_at DESC")
	} else {
		q = q.Where("played_at IS NULL").Order("id")
	}
	out := []model.SongRequest{}
	q.Preload("Media").Limit(200).Find(&out)
	return c.JSON(out)
}

func acceptRequest(c *Ctx) error {
	id := c.ID("id")
	var r model.SongRequest
	if c.DB.Preload("Media").Where("station_id = ? AND id = ? AND played_at IS NULL", c.Station.ID, id).First(&r).Error != nil {
		return errNotFound
	}
	if err := c.App.Engine(c.Station.ID).AcceptRequest(id); err != nil {
		return err
	}
	title := ""
	if r.Media != nil {
		title = songLine(r.Media)
	}
	c.Audit("update", "request", id, title, nil)
	return c.OK()
}

func rejectRequest(c *Ctx) error {
	id := c.ID("id")
	r := c.DB.Where("station_id = ? AND id = ? AND played_at IS NULL", c.Station.ID, id).Delete(&model.SongRequest{})
	if r.RowsAffected == 0 {
		return errNotFound
	}
	var q model.QueueItem // if it was already queued, it leaves the queue too
	if c.DB.Where("station_id = ? AND request_id = ?", c.Station.ID, id).First(&q).Error == nil {
		_ = c.App.Engine(c.Station.ID).QueueRemove(q.ID)
	}
	c.App.Bus.Publish(c.Station.ID, "request", nil, false)
	return c.OK()
}

func creditsMissing(c *Ctx) error {
	rows := missingCredits(c)
	short := []creditRow{}
	noComposer, noISRC := 0, 0
	for _, r := range rows {
		if r.Composer == "" {
			noComposer++
		}
		if r.ISRC == "" || r.Label == "" {
			noISRC++
		}
		if r.Composer == "" || r.ISRC == "" || r.Label == "" {
			short = append(short, r)
		}
	}
	return c.JSON(map[string]any{"tracks": len(rows), "without_composer": noComposer, "without_recording": noISRC, "rows": short[:min(len(short), 200)], "total": len(short), "lookup": c.App.CreditsLookup(c.Station.ID)})
}

func lookUpCredits(c *Ctx) error {
	var ids []uint
	for _, r := range missingCredits(c) {
		if r.Composer == "" || r.ISRC == "" || r.Label == "" {
			ids = append(ids, r.ID)
		}
	}
	c.App.LookUpCredits(c.Station.ID, ids[:min(len(ids), 3000)])
	return c.JSON(c.App.CreditsLookup(c.Station.ID))
}

func clock(sec float64) string {
	n := int(sec + .5)
	return fmt.Sprintf("%02d:%02d:%02d", n/3600, n/60%60, n%60)
}

type creditRow struct {
	ID       uint   `json:"id"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Composer string `json:"composer"`
	Label    string `json:"label"`
	ISRC     string `gorm:"column:isrc" json:"isrc"`
	Plays    int    `json:"plays"`
}

// missingCredits lists the tracks played in the period, the most played first, with what societies ask for.
func missingCredits(c *Ctx) []creditRow {
	from, to := c.Range(30)
	var rows []creditRow
	c.DB.Raw(`SELECT m.id, m.title, m.artist, m.composer, m.label, m.isrc, count(*) AS plays FROM (
			SELECT media_id FROM song_histories WHERE station_id = @id AND visible AND started_at >= @from AND started_at < @to
			UNION ALL SELECT media_id FROM instead_plays WHERE station_id = @id AND started_at >= @from AND started_at < @to) h
		JOIN media m ON m.id = h.media_id GROUP BY m.id ORDER BY plays DESC, m.id`, sql.Named("id", c.Station.ID), sql.Named("from", from), sql.Named("to", to)).Scan(&rows)
	return rows
}

type royaltyRow struct {
	StartedAt time.Time
	EndedAt   time.Time
	Title     string
	Artist    string
	Album     string
	Label     string
	Composer  string
	ISRC      string `gorm:"column:isrc"`
	Seconds   float64
	Audience  int64
	Plays     int64
	Playlist  string
	Heard     *int64 // who heard it, when it was not everybody
}

// countAudience counts the listeners of each play: the ones who came before it ended, without the ones who had left before it began.
// Looking for them play by play took minutes on a month of a large radio.
func (c *Ctx) countAudience(rows []royaltyRow) error {
	if len(rows) == 0 {
		return nil
	}
	from, to := rows[0].StartedAt, rows[0].EndedAt
	for _, r := range rows {
		if r.EndedAt.After(to) {
			to = r.EndedAt
		}
	}
	l, err := c.DB.Raw(`SELECT (extract(epoch FROM started_at)*1000000)::bigint, (extract(epoch FROM ended_at)*1000000)::bigint FROM listeners l
		WHERE station_id = ? AND device <> 'bot' AND (ended_at IS NULL OR ended_at > started_at) AND `+core.ListenSpan("l")+` && tstzrange(?, ?)`, c.Station.ID, from, to).Rows()
	if err != nil {
		return err
	}
	defer l.Close()
	var came, left []int64
	for l.Next() {
		var a int64
		var b *int64 // still here
		if err := l.Scan(&a, &b); err != nil {
			return err
		}
		if came = append(came, a); b != nil {
			left = append(left, *b)
		}
	}
	slices.Sort(came)
	slices.Sort(left)
	for i := range rows {
		if rows[i].Heard != nil {
			rows[i].Audience = *rows[i].Heard
			continue
		}
		rows[i].Audience = heardBetween(came, left, rows[i].StartedAt.UnixMicro(), rows[i].EndedAt.UnixMicro())
	}
	return l.Err()
}

// heardBetween counts who was there at some time between two moments, from the sorted moments people came and left.
func heardBetween(came, left []int64, from, to int64) int64 {
	if to <= from {
		return 0
	}
	in, _ := slices.BinarySearch(came, to)
	out, _ := slices.BinarySearch(left, from+1)
	return int64(in - out)
}

// royalties prepares the data collecting societies such as SIAE, SCF or SoundExchange need.
// The audience of a track is the number of listeners connected at any time while it played.
func royalties(c *Ctx) error {
	from, to := c.Range(30)
	if to.Sub(from) > 100*24*time.Hour {
		return bad("choose_a_period_of_at_most")
	}
	var rows []royaltyRow
	err := c.DB.Raw(`SELECT h.started_at, h.title, h.artist, h.album, coalesce(m.label,g.label,'') AS label, coalesce(m.composer,g.composer,'') AS composer, coalesce(m.isrc,g.isrc,'') AS isrc, coalesce(p.name,'') AS playlist,
			CASE WHEN h.ended_at IS NOT NULL THEN extract(epoch FROM h.ended_at - h.started_at) ELSE h.duration END AS seconds, 1 AS plays, coalesce(h.ended_at, now()) AS ended_at, NULL::bigint AS heard
		FROM song_histories h LEFT JOIN media m ON m.id = h.media_id LEFT JOIN past_credits g ON g.media_id = h.media_id LEFT JOIN playlists p ON p.id = h.playlist_id
		WHERE h.station_id = @id AND h.visible AND h.started_at >= @from AND h.started_at < @to AND (h.title <> '' OR h.artist <> '')
		UNION ALL SELECT h.started_at, h.title, h.artist, h.album, coalesce(m.label,g.label,''), coalesce(m.composer,g.composer,''), coalesce(m.isrc,g.isrc,''), '', h.seconds, 1, h.started_at + h.seconds * interval '1 second', h.listeners
		FROM instead_plays h LEFT JOIN media m ON m.id = h.media_id LEFT JOIN past_credits g ON g.media_id = h.media_id WHERE h.station_id = @id AND h.started_at >= @from AND h.started_at < @to AND (h.title <> '' OR h.artist <> '')
		ORDER BY started_at`, sql.Named("id", c.Station.ID), sql.Named("from", from), sql.Named("to", to)).Scan(&rows).Error
	if err == nil {
		err = c.countAudience(rows)
	}
	if err != nil {
		return err
	}
	loc := c.Loc()
	name := fmt.Sprintf("%s-%s-%s", c.Station.ShortName, from.Format("20060102"), to.AddDate(0, 0, -1).Format("20060102"))
	if c.Q("format") == "plays" {
		return c.CSV("plays-"+name+".csv", i18n.Keys("date", "time", "title", "performer", "composer", "album", "label_record_company", "isrc", "length", "program_on_the_radio", "listeners"), func(add func(...any)) {
			for _, r := range rows {
				t := r.StartedAt.In(loc)
				add(t.Format("2006-01-02"), t.Format("15:04:05"), r.Title, r.Artist, r.Composer, r.Album, r.Label, r.ISRC, clock(r.Seconds), r.Playlist, r.Audience)
			}
		})
	}
	var keys []string
	sum := map[string]*royaltyRow{}
	for _, r := range rows {
		k := core.SongID(r.Artist, r.Title)
		if s, ok := sum[k]; ok {
			s.Plays, s.Seconds, s.Audience = s.Plays+1, s.Seconds+r.Seconds, s.Audience+r.Audience
			s.ISRC, s.Label, s.Composer, s.Album = cmp.Or(s.ISRC, r.ISRC), cmp.Or(s.Label, r.Label), cmp.Or(s.Composer, r.Composer), cmp.Or(s.Album, r.Album)
			continue
		}
		x := r
		sum[k] = &x
		keys = append(keys, k)
	}
	if c.Q("format") == "soundexchange" { // text separated by "^", one line per track
		c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.W.Header().Set("Content-Disposition", contentDisposition("soundexchange-"+name+".txt"))
		cl := strings.NewReplacer("^", " ", "\r", " ", "\n", " ")
		var b strings.Builder
		b.WriteString("NAME_OF_SERVICE^TRANSMISSION_CATEGORY^FEATURED_ARTIST^SOUND_RECORDING_TITLE^ISRC^ALBUM_TITLE^MARKETING_LABEL^ACTUAL_TOTAL_PERFORMANCES\r\n")
		for _, k := range keys {
			r := sum[k]
			b.WriteString(strings.Join([]string{cl.Replace(c.Station.Name), "A", cl.Replace(r.Artist), cl.Replace(r.Title), r.ISRC, cl.Replace(r.Album), cl.Replace(r.Label), strconv.FormatInt(r.Audience, 10)}, "^") + "\r\n")
		}
		_, err := io.WriteString(c.W, b.String())
		return err
	}
	switch c.Q("format") {
	case "authors": // who wrote the music: SIAE, SACEM, GEMA, SGAE, PRS…
		return c.CSV("authors-"+name+".csv", i18n.Keys("title", "composer", "performer", "plays", "total_length"), func(add func(...any)) {
			for _, k := range keys {
				r := sum[k]
				add(r.Title, r.Composer, r.Artist, r.Plays, clock(r.Seconds))
			}
		})
	case "producers": // who recorded it: SCF, PPL, GVL, SCPP, AGEDI…
		return c.CSV("recordings-"+name+".csv", i18n.Keys("title", "performer", "album", "label_record_company", "isrc", "plays", "total_length"), func(add func(...any)) {
			for _, k := range keys {
				r := sum[k]
				add(r.Title, r.Artist, r.Album, r.Label, r.ISRC, r.Plays, clock(r.Seconds))
			}
		})
	}
	return c.CSV("tracks-"+name+".csv", i18n.Keys("title", "performer", "composer", "album", "label_record_company", "isrc", "plays", "total_length", "total_listens"), func(add func(...any)) {
		for _, k := range keys {
			r := sum[k]
			add(r.Title, r.Artist, r.Composer, r.Album, r.Label, r.ISRC, r.Plays, clock(r.Seconds), r.Audience)
		}
	})
}
