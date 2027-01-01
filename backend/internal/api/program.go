package api

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
)

// What plays among the tracks at its own moment: sponsors, and announcements read by a synthetic voice.

var spokenCode = regexp.MustCompile(`\{[^{}]*\}`)

var isDate = regexp.MustCompile(`^\d{4}-\d\d-\d\d$`)

// checkHours checks the days and the hours in which something may play.
func checkHours(days []int, start, end int) error {
	for _, d := range days {
		if d < 1 || d > 7 {
			return bad("this_time_is_not_valid")
		}
	}
	for _, t := range []int{start, end} {
		if t < 0 || t > 2359 || t%100 > 59 {
			return bad("this_time_is_not_valid")
		}
	}
	return nil
}

type campaignPlay struct {
	At        time.Time      `json:"at"`
	Title     string         `json:"title"`
	Seconds   float64        `json:"seconds"`
	Listeners int            `json:"listeners"`
	Areas     *string        `json:"-"`
	Heard     map[string]int `gorm:"-" json:"heard,omitempty"` // by area
}

func (s *Server) programRoutes() {
	register(s, campaigns)

	s.handle("GET", station+"/campaigns/{id}/report", "station:view", "report_for_the_sponsor_format_csv", campaignReport)

	register(s, announcements)

	const base = station
	s.handle("GET", base+"/voices", "station:view", "voices_for_the_announcements", listVoices)
	s.handle("GET", base+"/places", "station:playlists", "look_for_a_city", s.findPlaces)
	s.handle("GET", base+"/feed", "station:playlists", "try_a_site_with_news", s.tryFeed)
	s.handle("GET", base+"/host/words", "station:view", "what_the_automatic_host_would_say", hostWords)
	s.handle("POST", base+"/host/play", "station:broadcast", "have_the_automatic_host_talk_now", hostPlay)
	s.handle("GET", base+"/areas", "station:view", "where_the_ads_can_change_with_the_place", func(c *Ctx) error {
		same := []string{} // what is not encoded here
		for _, m := range c.App.Engine(c.Station.ID).Mounts() {
			if m.RelayURL != "" || stream.LazyFormats[m.Format] == "" {
				same = append(same, m.Name)
			}
		}
		return c.JSON(map[string]any{"installed": c.App.Geo.Info()["installed"], "same": same})
	})
	s.handle("GET", base+"/announcements/now", "station:view", "what_the_announcements_would_say_now", announcementsNow)
	s.handle("POST", base+"/announcements/{id}/play", "station:broadcast", "put_an_announcement_on_air", playAnnouncement)
	s.handle("POST", base+"/announcements/listen", "station:playlists", "hear_an_announcement", hearAnnouncement)
}

var campaigns = resource[model.Campaign]{
	path: "campaigns", perm: "playlists", class: "sponsor", name: func(m *model.Campaign) string { return m.Name },
	defaults: func(c *Ctx, m *model.Campaign) {
		m.IsEnabled, m.PerDay, m.CreatedAt, m.Days, m.Spots = true, 6, time.Now(), []int{}, []uint{}
	},
	check: func(c *Ctx, _, m *model.Campaign) error {
		if m.Name = strings.TrimSpace(m.Name); m.Name == "" {
			return bad("give_the_sponsor_a_name")
		}
		m.Sector = strings.TrimSpace(m.Sector)
		if err := checkPlan(m); err != nil {
			return err
		}
		var ids []uint
		c.DB.Model(&model.Media{}).Where("id IN ? AND storage_id = ?", append(m.Spots, 0), c.Station.MediaStorageID).Pluck("id", &ids)
		m.Spots = slices.DeleteFunc(m.Spots, func(id uint) bool { return !slices.Contains(ids, id) })
		return checkVersions(c, m)
	},
	parting: func(c *Ctx, m *model.Campaign) error {
		c.App.DropAsks("campaign_id = ?", m.ID)
		c.App.DropAdParts(m.ID, 0)
		return nil
	},
	after: func(c *Ctx, old, now *model.Campaign) {
		if now == nil { // its months go with it
			c.DB.Where("station_id = ? AND campaign_id = ?", c.Station.ID, old.ID).Delete(&model.MonthPage{})
			c.DB.Where("station_id = ? AND campaign_id = ?", c.Station.ID, old.ID).Delete(&model.MonthSent{})
		}
		c.App.Engine(c.Station.ID).MarkDirty()
		if old != nil && len(old.Versions) > 0 || now != nil && len(now.Versions) > 0 {
			c.App.SyncLocal(c.Station.ID)
		}
	},
	show: func(c *Ctx, l []*model.Campaign) {
		now := time.Now().In(c.Loc())
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		for _, m := range l {
			all := slices.Clone(m.Spots)
			for _, v := range m.Versions {
				all = append(all, v.Spots...)
			}
			var ms []model.Media
			c.DB.Where("id IN ?", append(all, 0)).Find(&ms)
			files := func(spots []uint) []model.CampaignSpot {
				out := []model.CampaignSpot{}
				for _, id := range spots {
					if i := slices.IndexFunc(ms, func(x model.Media) bool { return x.ID == id }); i >= 0 {
						out = append(out, model.CampaignSpot{ID: id, Title: cmp.Or(ms[i].Title, ms[i].Path), Length: ms[i].Length})
					}
				}
				return out
			}
			m.Files = files(m.Spots)
			for i := range m.Versions {
				m.Versions[i].Files = files(m.Versions[i].Spots)
			}
			c.DB.Raw(`SELECT count(*) AS total, count(*) FILTER (WHERE started_at >= ?) AS today FROM song_histories WHERE station_id = ? AND campaign_id = ?`, today, c.Station.ID, m.ID).Row().Scan(&m.Total, &m.Today)
		}
	},
}

// checkPlan checks the days, the hours and how many times.
func checkPlan(m *model.Campaign) error {
	for _, d := range []string{m.StartDate, m.EndDate} {
		if d != "" && !isDate.MatchString(d) {
			return bad("invalid_date")
		}
	}
	if m.StartDate != "" && m.EndDate != "" && m.EndDate < m.StartDate {
		return bad("the_end_of_the_period_comes")
	}
	if m.PerDay < 1 || m.PerDay > 200 {
		return bad("choose_from_1_to_200_plays_a_day")
	}
	return checkHours(m.Days, m.StartTime, m.EndTime)
}

var isCountry = regexp.MustCompile(`^[A-Z]{2}$`)

// checkVersions checks the ads that change with the place.
func checkVersions(c *Ctx, m *model.Campaign) error {
	if len(m.Versions) == 0 {
		m.Versions = []model.CampaignVersion{}
		return nil
	}
	if len(m.Versions) > 20 {
		return bad("at_most_n_areas", "n", 20)
	}
	if len(m.Spots) == 0 {
		return bad("everybody_else_needs_a_recording_too")
	}
	length := map[uint]float64{}
	var ms []model.Media
	ids := slices.Clone(m.Spots)
	for _, v := range m.Versions {
		ids = append(ids, v.Spots...)
	}
	c.DB.Select("id", "length").Where("id IN ? AND storage_id = ?", ids, c.Station.MediaStorageID).Find(&ms)
	for _, x := range ms {
		length[x.ID] = x.Length
	}
	names := map[string]bool{}
	for i := range m.Versions {
		v := &m.Versions[i]
		v.Files = nil
		if v.Name = core.Clip(strings.TrimSpace(v.Name), 80); v.Name == "" {
			return bad("give_each_area_a_name")
		}
		if names[v.Name] {
			return bad("two_areas_have_the_same_name", "name", v.Name)
		}
		names[v.Name] = true
		v.Countries = slices.DeleteFunc(v.Countries, func(s string) bool { return !isCountry.MatchString(s) })
		v.Places = slices.DeleteFunc(v.Places, func(p model.Place) bool {
			return p.Name == "" || p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180
		})
		if len(v.Places) == 0 && len(v.Countries) == 0 {
			return bad("choose_where_name_is_heard", "name", v.Name)
		}
		if v.Km = min(max(v.Km, 0), 2000); v.Km == 0 {
			v.Km = 50
		}
		v.Spots = slices.DeleteFunc(v.Spots, func(id uint) bool { _, ok := length[id]; return !ok })
		if len(v.Spots) == 0 {
			return bad("name_needs_a_recording", "name", v.Name)
		}
		for k, id := range m.Spots {
			if l := length[v.Spots[k%len(v.Spots)]]; l > length[id]+1 {
				return bad("the_recording_of_name_is_too_long", "name", v.Name, "most", int(length[id]+0.5), "long", int(l+0.5))
			}
		}
	}
	return nil
}

func campaignReport(c *Ctx) error {
	m, err := own[model.Campaign](c)
	if err != nil {
		return err
	}
	return sendReport(c, m)
}

// sendReport is the same for who runs the station and for the sponsor.
func sendReport(c *Ctx, m *model.Campaign) error {
	w, err := c.window(30)
	if err != nil {
		return err
	}
	plays := []campaignPlay{}
	c.DB.Raw(`SELECT started_at AS at, title, coalesce(extract(epoch FROM ended_at - started_at), duration) AS seconds, listeners_start AS listeners, areas
		FROM song_histories WHERE station_id = ? AND campaign_id = ? AND started_at >= ? AND started_at < ? ORDER BY started_at`, c.Station.ID, m.ID, w.from, w.to).Scan(&plays)
	type area struct {
		Name  string `json:"name"`
		Heard int    `json:"heard"`
	}
	areas := []area{}
	for _, v := range m.Versions {
		areas = append(areas, area{Name: v.Name})
	}
	for i := range plays {
		p := &plays[i]
		if p.Areas == nil || json.Unmarshal([]byte(*p.Areas), &p.Heard) != nil {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(p.Heard)) {
			k := slices.IndexFunc(areas, func(a area) bool { return a.Name == name })
			if k < 0 { // it is not there any more
				k, areas = len(areas), append(areas, area{Name: name})
			}
			areas[k].Heard += p.Heard[name]
		}
	}
	if c.Q("format") == "csv" {
		head := i18n.Keys("date", "time", "recording", "seconds", "listeners")
		for _, a := range areas {
			head = append(head, a.Name)
		}
		return c.CSV("sponsor-"+core.Slug(m.Name)+".csv", head, func(add func(...any)) {
			for _, p := range plays {
				at := p.At.In(c.Loc())
				row := []any{at.Format("2006-01-02"), at.Format("15:04:05"), p.Title, int(p.Seconds + 0.5), p.Listeners}
				for _, a := range areas {
					row = append(row, p.Heard[a.Name])
				}
				add(row...)
			}
		})
	}
	type day struct {
		Day       string `json:"day"`
		Plays     int    `json:"plays"`
		Listeners int    `json:"listeners"` // how many times somebody was listening
	}
	days, heard := []day{}, 0
	for _, p := range plays {
		d := p.At.In(c.Loc()).Format("2006-01-02")
		if len(days) == 0 || days[len(days)-1].Day != d {
			days = append(days, day{Day: d})
		}
		x := &days[len(days)-1]
		x.Plays++
		x.Listeners += p.Listeners
		heard += p.Listeners
	}
	slices.Reverse(plays)
	return c.JSON(map[string]any{"name": m.Name, "from": w.from, "to": w.to, "total": len(plays), "heard": heard, "areas": areas, "days": days, "plays": plays[:min(len(plays), 300)]})
}

var announcements = resource[model.Announcement]{
	path: "announcements", perm: "playlists", class: "announcement", name: func(m *model.Announcement) string { return m.Name },
	defaults: func(c *Ctx, m *model.Announcement) { m.IsEnabled, m.Speed, m.Days, m.NewsCount = true, 1, []int{}, 4 },
	check: func(c *Ctx, old, m *model.Announcement) error {
		if len(m.Cities) == 0 || old != nil && m.City != old.City && slices.Equal(m.Cities, old.Cities) { // who only knows about one city
			if m.Cities = []model.Place{}; m.City != "" {
				m.Cities = append(m.Cities, model.Place{Name: m.City, Lat: m.Lat, Lon: m.Lon})
			}
		} else {
			m.Cities = m.Cities[:min(len(m.Cities), core.MaxCities)]
			m.City, m.Lat, m.Lon = m.Cities[0].Name, m.Cities[0].Lat, m.Cities[0].Lon
		}
		if m.Name = strings.TrimSpace(m.Name); m.Name == "" {
			return bad("give_the_announcement_a_name")
		}
		if m.Minute < 0 || m.Minute > 59 {
			return bad("this_time_is_not_valid")
		}
		if m.Text = strings.TrimSpace(m.Text); m.Text == "" {
			return bad("write_what_the_voice_should_say")
		}
		if len([]rune(m.Text)) > 600 {
			return bad("the_text_is_too_long")
		}
		if _, ok := core.FindVoice(m.Voice); !ok {
			return bad("choose_a_voice")
		}
		for _, code := range spokenCode.FindAllString(m.Text, -1) {
			if !slices.Contains([]string{"{station}", "{time}", "{day}", "{city}", "{degrees}", "{sky}", "{news}"}, code) {
				return bad("the_voice_does_not_know_code", "code", code)
			}
		}
		if m.City == "" && (strings.Contains(m.Text, "{degrees}") || strings.Contains(m.Text, "{sky}")) {
			return bad("choose_the_city_for_the_weather")
		}
		feeds := []string{}
		for _, f := range m.Feeds {
			if f = strings.TrimSpace(f); f == "" || slices.Contains(feeds, f) {
				continue
			}
			if !strings.HasPrefix(f, "http://") && !strings.HasPrefix(f, "https://") {
				return bad("invalid_address")
			}
			feeds = append(feeds, clip(f, 500))
		}
		if m.Feeds = feeds[:min(len(feeds), core.MaxFeeds)]; len(m.Feeds) == 0 && strings.Contains(m.Text, "{news}") {
			return bad("add_the_site_the_news_comes_from")
		}
		m.NewsCount = max(1, min(m.NewsCount, core.MaxHeadlines))
		for _, id := range []**uint{&m.IntroID, &m.BedID} {
			if *id != nil && c.DB.Where("storage_id = ?", c.Station.MediaStorageID).First(&model.Media{}, **id).Error != nil {
				*id = nil
			}
		}
		m.Speed = max(0.5, min(m.Speed, 2))
		return checkHours(m.Days, m.StartTime, m.EndTime)
	},
	after: func(c *Ctx, old, m *model.Announcement) {
		if m == nil {
			c.clocksWithout(func(x model.ClockSlot) bool { return x.Do == model.ClockAnnounce && x.AnnounceID == old.ID })
		}
		c.App.Engine(c.Station.ID).MarkDirty()
		if m != nil { // ready before the first time it is needed
			go func() { _ = c.App.PrepareVoice(context.WithoutCancel(c.R.Context()), m.Voice) }()
		}
	},
}

func listVoices(c *Ctx) error {
	return c.JSON(map[string]any{"on": c.App.BotsOn(), "voices": c.App.Voices(), "natural": c.App.NaturalVoices()})
}

func (s *Server) findPlaces(c *Ctx) error {
	q := strings.TrimSpace(c.Q("q"))
	if len([]rune(q)) < 2 {
		return c.JSON([]core.Place{})
	}
	if !s.limit.Allow("places", 30, time.Minute) {
		return errSlow
	}
	l, err := c.App.Places(c.R.Context(), q, c.Lang())
	if err != nil {
		return bad("the_search_for_cities_doesnt_answer")
	}
	return c.JSON(l)
}

func (s *Server) tryFeed(c *Ctx) error {
	if !s.limit.Allow("feed:"+c.Net(), 30, time.Minute) {
		return errSlow
	}
	l, err := c.App.CheckFeed(c.R.Context(), strings.TrimSpace(c.Q("url")))
	if err != nil {
		return bad("there_are_no_headlines_at_this_address")
	}
	return c.JSON(l)
}

func hostWords(c *Ctx) error {
	h := c.Station.Host
	if x := c.Q("host"); x != "" { // before saving
		if err := json.Unmarshal([]byte(x), &h); err != nil {
			return bad("invalid_data")
		}
	}
	if err := core.CheckHost(&h); err != nil {
		return &Error{400, err, ""}
	}
	turn, _ := strconv.Atoi(c.Q("turn"))
	say := c.App.Engine(c.Station.ID).HostExample(&h, max(turn, 0))
	return c.JSON(map[string]string{"text": core.Plain(say), "say": say})
}

func hostPlay(c *Ctx) error {
	if err := c.App.Engine(c.Station.ID).HostNow(); err != nil {
		return &Error{400, err, ""}
	}
	return c.OK()
}

// What they would say if they went on air now, with the time and the weather in their place.
func announcementsNow(c *Ctx) error {
	var l []model.Announcement
	if err := c.DB.Where("station_id = ?", c.Station.ID).Find(&l).Error; err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.R.Context(), 10*time.Second)
	defer cancel()
	out := map[uint]string{}
	for i := range l {
		out[l[i].ID] = core.Plain(c.App.Engine(c.Station.ID).Words(ctx, &l[i], time.Now()))
	}
	return c.JSON(out)
}

func playAnnouncement(c *Ctx) error {
	var n model.Announcement
	if c.DB.Where("station_id = ?", c.Station.ID).First(&n, "id = ?", c.R.PathValue("id")).Error != nil {
		return errNotFound
	}
	ctx, cancel := context.WithTimeout(c.R.Context(), 3*time.Minute) // the first time the voice has to be downloaded
	defer cancel()
	if err := c.App.Engine(c.Station.ID).PlayAnnouncement(ctx, &n, c.Q("when") != "next"); err != nil {
		return &Error{400, err, ""}
	}
	c.Audit("action", "announcement", n.ID, n.Name, nil)
	return c.OK()
}

// Listening before going on air: the text comes back too, with the time and the weather of now.
func hearAnnouncement(c *Ctx) error {
	var in model.Announcement
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len([]rune(in.Text)) > 600 {
		return bad("the_text_is_too_long")
	}
	ctx, cancel := context.WithTimeout(c.R.Context(), 3*time.Minute) // the first time the voice has to be downloaded
	defer cancel()
	_, file, err := c.App.Engine(c.Station.ID).Announce(ctx, &in, time.Now())
	if err != nil {
		return &Error{400, err, ""}
	}
	c.W.Header().Set("Content-Type", "audio/wav")
	c.W.Header().Set("Cache-Control", "no-store")
	http.ServeFile(c.W, c.R, file)
	return nil
}
