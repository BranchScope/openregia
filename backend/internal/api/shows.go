package api

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/model"
)

type showTime struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type showView struct {
	ID       uint             `json:"id"`
	Name     string           `json:"name"`
	Text     string           `json:"text"`
	Hosts    []string         `json:"hosts"`
	Art      string           `json:"art"`
	Podcast  *uint            `json:"podcast"`
	Alerts   bool             `json:"alerts"`
	OnAir    bool             `json:"on_air"`
	Times    []showTime       `json:"times"` // the next seven days
	Episodes int64            `json:"episodes"`
	Break    *model.ShowBreak `json:"break,omitempty"`
	Season   int              `json:"season,omitempty"` // the one going on
}

func viewShow(c *Ctx, sh *model.Show) showView {
	v := showView{ID: sh.ID, Name: sh.Name, Text: sh.Text, Hosts: sh.Hosts, Alerts: sh.Alerts, OnAir: c.App.Engine(sh.StationID).ShowOnAir(sh), Times: []showTime{},
		Art: fmt.Sprintf("/api/public/%s/shows/%d/art.jpg?v=%d", c.Station.ShortName, sh.ID, sh.ArtAt)}
	if v.Hosts == nil {
		v.Hosts = []string{}
	}
	now := time.Now().In(c.Loc())
	if len(sh.Seasons) > 0 {
		if v.Break = c.App.Engine(sh.StationID).ShowBreak(sh.ID, now); v.Break == nil {
			v.Season = core.ShowSeasonAt(sh, now)
		}
	}
	for _, s := range c.App.ShowSlots(sh, now, now.AddDate(0, 0, 7)) {
		if t := (showTime{s.Start, s.End}); !s.Point && !slices.Contains(v.Times, t) {
			v.Times = append(v.Times, t)
		}
	}
	if sh.PodcastID != nil {
		c.DB.Model(&model.Episode{}).Where("podcast_id IN (SELECT id FROM podcasts WHERE id = ? AND station_id = ? AND is_enabled) AND "+core.PublishedRows, *sh.PodcastID, sh.StationID).Count(&v.Episodes)
		if v.Episodes > 0 {
			v.Podcast = sh.PodcastID
		}
	}
	return v
}

func (s *Server) showRoutes() {
	register(s, shows)

	const base = station + "/shows/{id}"

	s.handle("GET", base+"/poster", "station:view", "poster_of_a_show", showPoster)
	s.handle("POST", base+"/art", "station:podcasts", "upload_the_picture_of_the_show", uploadShowArt)
	s.handle("GET", base+"/recordings", "station:podcasts", "recordings_of_a_show", showRecordings)
	s.handle("POST", base+"/recordings/{recording}", "station:podcasts", "publish_a_recording_as_an_episode", publishRecording)
	s.handle("PUT", base+"/recordings/{recording}", "station:podcasts", "number_an_episode", numberRecording)
}

var shows = resource[model.Show]{
	path: "shows", perm: "podcasts", class: "show", name: func(m *model.Show) string { return m.Name },
	defaults: func(_ *Ctx, m *model.Show) {
		m.IsEnabled, m.Alerts, m.CreatedAt, m.Hosts, m.Playlists, m.Streamers, m.Seasons = true, true, time.Now(), []string{}, []uint{}, []uint{}, []model.ShowSeason{}
	},
	check: func(c *Ctx, old, m *model.Show) error {
		if m.Name = strings.TrimSpace(m.Name); m.Name == "" || len([]rune(m.Name)) > 120 {
			return bad("give_the_show_a_name")
		}
		if m.Text = strings.TrimSpace(m.Text); len([]rune(m.Text)) > 5000 {
			return bad("the_text_is_too_long")
		}
		hosts := []string{}
		for _, h := range m.Hosts {
			if h = strings.TrimSpace(h); h != "" && len(hosts) < 20 && !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
		m.Hosts = hosts
		m.Announce = max(-1, min(m.Announce, 7*24*60))
		mine := func(table any, ids []uint) []uint {
			var ok []uint
			c.DB.Model(table).Where("station_id = ? AND id IN ?", c.Station.ID, append(ids, 0)).Order("id").Pluck("id", &ok)
			if ok == nil {
				ok = []uint{}
			}
			return ok
		}
		m.Playlists, m.Streamers = mine(&model.Playlist{}, m.Playlists), mine(&model.Streamer{}, m.Streamers)
		var err error
		if m.Seasons, err = core.CheckShowSeasons(m.Seasons); err != nil {
			return err
		}
		if m.BreakPlaylist != 0 && c.DB.Where("station_id = ? AND NOT is_jingle AND source <> ?", c.Station.ID, model.SourceRemote).First(&model.Playlist{}, m.BreakPlaylist).Error != nil {
			m.BreakPlaylist = 0
		}
		if m.PodcastID != nil && len(mine(&model.Podcast{}, []uint{*m.PodcastID})) == 0 {
			m.PodcastID = nil
		}
		if old != nil {
			m.ArtAt, m.AnnouncedFor, m.ReturnedFor = old.ArtAt, old.AnnouncedFor, old.ReturnedFor
		}
		return nil
	},
	after: func(c *Ctx, old, m *model.Show) {
		if m == nil {
			c.App.DeleteShow(old)
		}
		if m != nil && len(m.Seasons) > 0 || old != nil && len(old.Seasons) > 0 {
			c.App.Engine(c.Station.ID).SeasonsChanged()
		}
	},
	show: func(c *Ctx, l []*model.Show) {
		for _, m := range l {
			v := viewShow(c, m)
			if m.Break = v.Break; m.Seasons == nil {
				m.Seasons = []model.ShowSeason{}
			}
			m.Art, m.Times = v.Art, len(v.Times)
			if len(v.Times) > 0 {
				m.Next = &v.Times[0].Start
			}
			c.DB.Model(&model.PushSub{}).Where("station_id = ? AND shows @> ?::jsonb", c.Station.ID, "["+itoa(m.ID)+"]").Count(&m.Followers)
		}
	},
}

func findShow(c *Ctx) (*model.Show, error) {
	return own[model.Show](c)
}

func showPoster(c *Ctx) error {
	m, err := findShow(c)
	if err != nil {
		return err
	}
	return poster(c, m, c.Lang())
}

func uploadShowArt(c *Ctx) error {
	m, err := findShow(c)
	if err != nil {
		return err
	}
	if err := c.App.SaveImage(c.R.Body, c.App.ShowArt(m.ID), 1600); err != nil {
		return err
	}
	c.DB.Model(m).Update("art_at", time.Now().Unix())
	c.newPicture("show", m.ID, m.Name, true)
	return c.OK()
}

func showRecordings(c *Ctx) error {
	m, err := findShow(c)
	if err != nil {
		return err
	}
	out := []recording{}
	c.DB.Raw(`SELECT l.id, l.started_at AS start, l.ended_at AS "end", coalesce(nullif(s.display_name, ''), s.username) AS host, l.recording_size AS size, l.season, l.number, e.id AS episode
		FROM live_sessions l JOIN streamers s ON s.id = l.streamer_id LEFT JOIN episodes e ON e.id = l.episode_id
		WHERE l.station_id = ? AND l.streamer_id IN ? AND l.recording_path <> '' ORDER BY l.started_at DESC LIMIT 100`, c.Station.ID, append(m.Streamers, 0)).Scan(&out)
	return c.JSON(out)
}

func publishRecording(c *Ctx) error {
	m, err := findShow(c)
	if err != nil {
		return err
	}
	var l model.LiveSession
	if err := c.DB.Where("station_id = ? AND streamer_id IN ?", c.Station.ID, append(m.Streamers, 0)).First(&l, c.ID("recording")).Error; err != nil {
		return err
	}
	if l.EpisodeID != nil && c.DB.Select("id").First(&model.Episode{}, *l.EpisodeID).Error == nil {
		return bad("this_recording_is_already_an_episode")
	}
	e, err := c.App.ShowEpisode(m, &l)
	if err != nil {
		return err
	}
	c.Audit("create", "episode", e.ID, e.Title, nil)
	return c.JSON(map[string]any{"podcast": m.PodcastID, "episode": e.ID})
}

// numberRecording puts right the number of an episode: of the recording, and of what was published from it.
func numberRecording(c *Ctx) error {
	m, err := findShow(c)
	if err != nil {
		return err
	}
	var in struct{ Season, Number int }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Season < 0 || in.Season > 9999 || in.Number < 0 || in.Number > 99999 {
		return bad("write_a_number")
	}
	var l model.LiveSession
	if err := c.DB.Where("station_id = ? AND streamer_id IN ?", c.Station.ID, append(m.Streamers, 0)).First(&l, c.ID("recording")).Error; err != nil {
		return err
	}
	set := map[string]any{"season": in.Season, "number": in.Number}
	err = c.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&l).Updates(set).Error; err != nil || l.EpisodeID == nil {
			return err
		}
		return tx.Model(&model.Episode{}).Where("id = ?", *l.EpisodeID).Updates(set).Error
	})
	if err != nil {
		return err
	}
	c.Audit("update", "show", m.ID, m.Name, nil)
	return c.OK()
}

func poster(c *Ctx, sh *model.Show, lang string) error {
	b, err := c.App.ShowPoster(sh, c.Q("shape"), lang)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "image/jpeg")
	c.W.Header().Set("Cache-Control", "max-age=60")
	_, err = c.W.Write(b)
	return err
}

// publicShows are the pages of the shows, and the alerts for whoever follows them.
func (s *Server) publicShows(pub func(method, sub, summary string, open bool, fn Handler)) {
	pub("GET", "/shows/{id}/poster.jpg", "poster_of_a_show", true, publicPoster)

	pub("GET", "/shows", "the_shows_of_the_station", false, listShows)
	pub("GET", "/shows/{id}", "a_show_with_its_times", false, showPage)
	pub("GET", "/shows/{id}/art.jpg", "picture_of_a_show", true, showArt)
	pub("GET", "/alerts", "the_key_for_the_alerts", false, alertsKey)
	pub("POST", "/alerts", "follow_a_show_or_stop", false, s.followShow)
}

func publicPoster(c *Ctx) error {
	var m model.Show
	if err := c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).First(&m, c.ID("id")).Error; err != nil {
		return err
	}
	return poster(c, &m, c.App.Settings().Locale)
}

func publicShow(c *Ctx) (*model.Show, error) {
	var m model.Show
	return &m, c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).First(&m, c.ID("id")).Error
}

func listShows(c *Ctx) error {
	var list []model.Show
	c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).Order("lower(name), id").Find(&list)
	out := []showView{}
	for i := range list {
		out = append(out, viewShow(c, &list[i]))
	}
	slices.SortStableFunc(out, func(a, b showView) int { // first the one on air, then the next ones
		at := func(v showView) time.Time {
			if v.OnAir {
				return time.Time{}
			}
			if len(v.Times) == 0 {
				return time.Now().AddDate(1, 0, 0)
			}
			return v.Times[0].Start
		}
		return at(a).Compare(at(b))
	})
	return c.JSON(out)
}

func showPage(c *Ctx) error {
	m, err := publicShow(c)
	if err != nil {
		return err
	}
	return c.JSON(viewShow(c, m))
}

func showArt(c *Ctx) error {
	m, err := publicShow(c)
	if err == nil && m.ArtAt > 0 && serveImage(c, c.App.ShowArt(m.ID)) {
		return nil
	}
	if err == nil { // the photo of its DJ is better than nothing
		for _, id := range m.Streamers {
			if serveImage(c, c.App.Path("art", "streamer", itoa(id)+".jpg")) {
				return nil
			}
		}
	}
	return defaultArt(c)
}

func alertsKey(c *Ctx) error {
	k, err := c.App.PushKey()
	if err != nil {
		return err
	}
	return c.JSON(map[string]string{"key": k})
}

// The browser hands over the address where it receives alerts. Without a show or an event it only asks which ones it follows.
func (s *Server) followShow(c *Ctx) error {
	if !s.limit.Allow("alerts:"+c.Net(), 60, 10*time.Minute) {
		return errSlow
	}
	var in struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Show  uint `json:"show"`
		Event uint `json:"event"`
		On    bool `json:"on"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !core.PushAllowed(in.Endpoint) || len(in.Keys.P256dh) > 200 || len(in.Keys.Auth) > 100 {
		return bad("this_browser_cannot_receive_alerts")
	}
	var sub model.PushSub
	c.DB.Where("station_id = ? AND endpoint = ?", c.Station.ID, in.Endpoint).Limit(1).Find(&sub)
	if sub.Shows == nil {
		sub.Shows = []uint{}
	}
	if sub.Events == nil {
		sub.Events = []uint{}
	}
	if in.Show != 0 || in.Event != 0 {
		list, id := &sub.Shows, in.Show
		if in.Event != 0 {
			list, id = &sub.Events, in.Event
		}
		if in.On && !canFollow(c, in.Show, in.Event) {
			return errNotFound
		}
		*list = slices.DeleteFunc(*list, func(x uint) bool { return x == id })
		if in.On {
			*list = append(*list, id)
		}
		sub.StationID, sub.Endpoint, sub.Key, sub.Auth, sub.Locale = c.Station.ID, in.Endpoint, in.Keys.P256dh, in.Keys.Auth, c.Lang()
		if sub.CreatedAt.IsZero() {
			sub.CreatedAt = time.Now()
			var n int64 // every one of them is a message to send
			if c.DB.Model(&model.PushSub{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= 20000 {
				return errSlow
			}
		}
		var err error
		if len(sub.Shows)+len(sub.Events) > 0 {
			err = c.DB.Save(&sub).Error
		} else if sub.ID != 0 {
			err = c.DB.Delete(&sub).Error // nothing left to say: the address is forgotten
		}
		if err != nil {
			return err
		}
	}
	return c.JSON(map[string]any{"shows": sub.Shows, "events": sub.Events})
}

func canFollow(c *Ctx, show, event uint) bool {
	if event == 0 {
		return c.DB.Where("station_id = ? AND is_enabled AND alerts", c.Station.ID).First(&model.Show{}, show).Error == nil
	}
	var v model.Event
	return c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).First(&v, event).Error == nil && v.CanRemind(time.Now())
}

// named gives the public schedule the name of the shows, in place of the one of a playlist or of a DJ.
func named(c *Ctx, items []calItem) []calItem {
	var list []model.Show
	c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).Order("id").Find(&list)
	if len(list) == 0 {
		return slices.DeleteFunc(items, func(x calItem) bool { return x.Kind == "break" })
	}
	for i := range items {
		x := &items[i]
		for _, sh := range list {
			if x.Kind == "break" && sh.ID == x.ID || x.Kind == "playlist" && slices.Contains(sh.Playlists, x.ID) || x.Kind == "streamer" && slices.Contains(sh.Streamers, x.ID) {
				x.Show, x.Title = sh.ID, sh.Name
				break
			}
		}
	}
	return slices.DeleteFunc(items, func(x calItem) bool { return x.Kind == "break" && x.Show == 0 }) // a show that is hidden
}

type recording struct {
	ID      uint       `json:"id"`
	Start   time.Time  `json:"start"`
	End     *time.Time `json:"end"`
	Host    string     `json:"host"`
	Size    int64      `json:"size"`
	Episode *uint      `json:"episode"`
	Season  int        `json:"season"`
	Number  int        `json:"number"`
}
