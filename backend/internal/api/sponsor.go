package api

import (
	"cmp"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// A sponsor has a page of their own, behind an address that only they have. There they send a recording, ask for days and hours and
// read how it goes. What they ask for waits for somebody of the station.

func (s *Server) sponsorRoutes() {
	const base = station + "/campaigns/{id}/page"
	s.handle("GET", base, "station:playlists", "the_page_of_a_sponsor", sponsorDoor)
	s.handle("PUT", base, "station:playlists", "choose_where_the_answers_to_a_sponsor_go", saveSponsorDoor)
	s.handle("POST", base, "station:playlists", "new_address_for_the_page_of_a_sponsor", func(c *Ctx) error { return openSponsorDoor(c, true) })
	s.handle("DELETE", base, "station:playlists", "close_the_page_of_a_sponsor", func(c *Ctx) error { return openSponsorDoor(c, false) })

	const asks = station + "/sponsor-asks"
	s.handle("GET", asks, "station:playlists", "what_the_sponsors_ask_for", listAsks)
	s.handle("GET", asks+"/{id}/audio", "station:playlists", "hear_what_a_sponsor_sent", func(c *Ctx) error {
		x, err := c.ask("station_id = ? AND state <> 'draft'", c.Station.ID)
		if err != nil {
			return err
		}
		return c.askAudio(x)
	})
	s.handle("POST", asks+"/{id}/answer", "station:playlists", "say_yes_or_no_to_a_sponsor", answerAsk)

	const page = "/api/public/{station}/sponsor/{key}"
	open := func(method, sub, summary string, fn func(c *Ctx, d *model.SponsorDoor) error) {
		s.handle(method, page+sub, "public", summary, func(c *Ctx) error {
			if !s.limit.Allow("sponsor|"+c.Net(), 120, time.Minute) {
				return errSlow
			}
			c.W.Header().Set("Cache-Control", "no-store")
			c.W.Header().Set("X-Robots-Tag", "noindex")
			c.W.Header().Set("Referrer-Policy", "no-referrer")
			d := c.App.DoorOf(c.Station.ID, c.R.PathValue("key"))
			if d == nil {
				return errNotFound
			}
			return fn(c, d)
		})
	}
	open("GET", "", "what_a_sponsor_sees", sponsorPage)
	open("GET", "/report", "report_for_the_sponsor_format_csv", func(c *Ctx, d *model.SponsorDoor) error { return sendReport(c, d.Campaign) })
	open("POST", "/recording", "a_sponsor_uploads_a_recording", s.takeAd)
	open("POST", "/asks", "a_sponsor_asks_for_something", s.sendAsk)
	open("DELETE", "/asks/{id}", "a_sponsor_takes_back_what_they_asked", func(c *Ctx, d *model.SponsorDoor) error {
		x, err := c.ask("campaign_id = ? AND state IN ('draft', 'waiting')", d.CampaignID)
		if err != nil {
			return err
		}
		if err := c.App.DropAsk(x); err != nil {
			return err
		}
		c.asksChanged()
		return c.OK()
	})
	open("GET", "/asks/{id}/audio", "a_sponsor_hears_what_they_sent", func(c *Ctx, d *model.SponsorDoor) error {
		x, err := c.ask("campaign_id = ?", d.CampaignID)
		if err != nil {
			return err
		}
		return c.askAudio(x)
	})
}

// ask is the request in the address, if it is one of those.
func (c *Ctx) ask(where string, args ...any) (*model.SponsorAsk, error) {
	var x model.SponsorAsk
	if c.DB.Where(where, args...).First(&x, c.ID("id")).Error != nil {
		return nil, errNotFound
	}
	return &x, nil
}

func (c *Ctx) askAudio(x *model.SponsorAsk) error {
	f, err := os.Open(c.App.AskPath(x.ID))
	if err != nil {
		return errNotFound
	}
	defer f.Close()
	c.W.Header().Set("Content-Type", "audio/mpeg")
	c.W.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(c.W, c.R, "", x.CreatedAt, f)
	return nil
}

func (c *Ctx) asksChanged() {
	c.App.Bus.Publish(c.Station.ID, "sponsors", map[string]bool{}, false)
}

// ---------------------------------------------------------------- the station

func (c *Ctx) door() (*model.Campaign, *model.SponsorDoor, error) {
	x, err := own[model.Campaign](c)
	if err != nil {
		return nil, nil, err
	}
	return x, c.App.SponsorDoor(x), nil
}

func sponsorDoor(c *Ctx) error {
	_, d, err := c.door()
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"url": c.App.Engine(c.Station.ID).DoorURL(d), "mail": d.Mail, "seen_at": d.SeenAt, "mail_ready": c.App.MailReady()})
}

func saveSponsorDoor(c *Ctx) error {
	x, d, err := c.door()
	if err != nil {
		return err
	}
	var in struct{ Mail string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if d.Mail = ""; strings.TrimSpace(in.Mail) != "" {
		if d.Mail, err = normEmail(in.Mail); err != nil {
			return err
		}
	}
	if err := c.DB.Omit("Campaign").Save(d).Error; err != nil {
		return err
	}
	c.Audit("update", "page_of_a_sponsor", x.ID, x.Name, nil)
	return sponsorDoor(c)
}

func openSponsorDoor(c *Ctx, on bool) error {
	x, d, err := c.door()
	if err != nil {
		return err
	}
	if err := c.App.OpenSponsorDoor(d, on); err != nil {
		return err
	}
	c.Audit("update", "page_of_a_sponsor", x.ID, x.Name, nil)
	return sponsorDoor(c)
}

func listAsks(c *Ctx) error {
	type row struct {
		model.SponsorAsk
		Sponsor string             `json:"sponsor"`
		Now     *model.SponsorPlan `json:"now"` // the days and the hours of today, when they ask for others
	}
	show := func(q string, args ...any) []row {
		var l []model.SponsorAsk
		c.DB.Preload("Campaign").Where("station_id = ?", c.Station.ID).Where(q, args...).Order("coalesce(answered_at, created_at) DESC").Limit(200).Find(&l)
		out := []row{}
		for _, x := range l {
			if x.Campaign == nil {
				continue
			}
			r := row{SponsorAsk: x, Sponsor: x.Campaign.Name}
			if x.Plan != nil {
				r.Now = planOf(x.Campaign)
			}
			out = append(out, r)
		}
		return out
	}
	done := show("state IN ('yes', 'no')")
	return c.JSON(map[string]any{"waiting": show("state = 'waiting'"), "answered": done[:min(len(done), 20)]})
}

func planOf(m *model.Campaign) *model.SponsorPlan {
	return &model.SponsorPlan{StartDate: m.StartDate, EndDate: m.EndDate, Days: m.Days, StartTime: m.StartTime, EndTime: m.EndTime, PerDay: m.PerDay}
}

// answerAsk says yes or no. Only a yes changes what goes on air, and only for that sponsor.
func answerAsk(c *Ctx) error {
	x, err := c.ask("station_id = ? AND state <> 'draft'", c.Station.ID)
	if err != nil {
		return err
	}
	in := struct {
		Yes     bool
		Instead *bool
		Answer  string
	}{}
	if err := c.Bind(&in); err != nil {
		return err
	}
	var m model.Campaign
	if err := c.DB.Where("station_id = ?", c.Station.ID).First(&m, x.CampaignID).Error; err != nil {
		return errNotFound
	}
	now := time.Now()
	state := "no"
	if in.Yes {
		state = "yes"
	}
	// Two people may answer at the same time: the first one counts.
	r := c.DB.Model(x).Where("state = 'waiting'").Select("State", "Answer", "AnsweredAt", "AnsweredBy").
		Updates(&model.SponsorAsk{State: state, Answer: core.Clip(strings.TrimSpace(core.Clean(in.Answer)), 1000), AnsweredAt: &now, AnsweredBy: core.Called(c.User)})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return bad("somebody_answered_already")
	}
	if in.Yes {
		if err := c.sayYes(x, &m, in.Instead); err != nil {
			c.DB.Model(x).Select("State", "Answer", "AnsweredAt", "AnsweredBy").Updates(&model.SponsorAsk{State: "waiting"})
			return err
		}
	} else {
		c.Audit("action", "sponsor", m.ID, m.Name, nil)
	}
	_ = os.Remove(c.App.AskPath(x.ID)) // it is in the music, or nobody needs it any more
	c.App.TellSponsor(c.App.SponsorDoor(&m), x)
	c.asksChanged()
	return c.OK()
}

func (c *Ctx) sayYes(x *model.SponsorAsk, m *model.Campaign, instead *bool) error {
	old, before := *m, toMap(m)
	var cols []string
	var added *model.Media
	if p := x.Plan; p != nil {
		m.StartDate, m.EndDate, m.Days, m.StartTime, m.EndTime, m.PerDay = p.StartDate, p.EndDate, p.Days, p.StartTime, p.EndTime, p.PerDay
		cols = []string{"StartDate", "EndDate", "Days", "StartTime", "EndTime", "PerDay"}
	} else {
		store, err := c.store()
		if err != nil {
			return err
		}
		if added, err = c.App.KeepAd(x, m, store, c.Lang()); err != nil {
			return err
		}
		if m.Spots = append(m.Spots, added.ID); instead != nil && *instead || instead == nil && x.Instead {
			m.Spots = []uint{added.ID}
		}
		cols = []string{"Spots"}
	}
	err := campaigns.check(c, &old, m)
	if err == nil {
		err = c.DB.Model(m).Select(cols).Updates(m).Error
	}
	if err != nil {
		if added != nil { // it does not go with the recordings of the areas: nothing stays halfway
			_ = c.App.DeletePath(c.Station.MediaStorageID, added.Path)
		}
		return err
	}
	c.Audit("update", "sponsor", m.ID, m.Name, diff(before, toMap(m)))
	campaigns.after(c, &old, m)
	return nil
}

// ---------------------------------------------------------------- the sponsor

func sponsorPage(c *Ctx, d *model.SponsorDoor) error {
	m := d.Campaign
	campaigns.show(c, []*model.Campaign{m})
	if now := time.Now(); d.SeenAt == nil || now.Sub(*d.SeenAt) > time.Hour || d.Locale != c.Lang() {
		c.DB.Model(d).Updates(map[string]any{"seen_at": now, "locale": c.Lang()})
	}
	asks := []model.SponsorAsk{}
	if err := c.DB.Where("campaign_id = ?", m.ID).Order("id DESC").Limit(30).Find(&asks).Error; err != nil {
		return err
	}
	for i := range asks {
		asks[i].AnsweredBy = "" // the station answers, not one of them
	}
	type recording struct {
		Title  string  `json:"title"`
		Length float64 `json:"length"`
	}
	l := []recording{}
	for _, f := range m.Files {
		l = append(l, recording{f.Title, f.Length})
	}
	return c.JSON(map[string]any{"station": c.Station.Name, "timezone": c.Station.Timezone, "branding": publicBranding(c.Station), "sponsor": m.Name, "is_enabled": m.IsEnabled, "plan": planOf(m),
		"recordings": l, "today": m.Today, "total": m.Total, "asks": asks, "by_mail": d.Mail != "" && c.App.MailReady(),
		"most_seconds": int(core.AdMost.Seconds()), "most_bytes": core.AdBytes, "most_waiting": core.AdWaiting, "kept_days": int(core.AdKept.Hours() / 24)})
}

// mayAsk keeps a sponsor from filling the disk, or the page of who has to answer.
func (c *Ctx) mayAsk(d *model.SponsorDoor) error {
	var n int64
	if c.DB.Model(&model.SponsorAsk{}).Where("campaign_id = ? AND state IN ('draft', 'waiting')", d.CampaignID).Count(&n); n >= core.AdWaiting {
		return bad("there_are_already_n_requests_waiting", "n", core.AdWaiting)
	}
	return nil
}

// takeAd keeps a recording to one side: the sponsor hears it again before sending it. It arrives in pieces, like the music.
func (s *Server) takeAd(c *Ctx, d *model.SponsorDoor) error {
	if total, _ := strconv.ParseInt(c.Q("total"), 10, 64); total <= 0 || total > core.AdBytes {
		return bad("upload_interrupted_or_file_too_large")
	}
	if err := c.mayAsk(d); err != nil {
		return err
	}
	if offset, _ := strconv.ParseInt(c.Q("offset"), 10, 64); offset == 0 { // a file begins here, whatever its name is
		if !s.limit.Allow("ad|"+itoa(d.ID), 20, time.Hour) {
			return errSlow
		}
		c.App.DropAdParts(d.CampaignID, 1) // two at most: what never arrives whole must not fill the disk
	}
	tmp, err := receivePart(c, core.AdPart(d.CampaignID))
	if err != nil {
		return err
	}
	if tmp == "" {
		return c.JSON(map[string]any{"done": false})
	}
	defer os.Remove(tmp)
	name := path.Base(strings.ReplaceAll(core.Clean(c.Q("name")), "\\", "/"))
	name = clip(strings.TrimSuffix(name, path.Ext(name)), 80)
	x := &model.SponsorAsk{CampaignID: d.CampaignID, StationID: c.Station.ID, State: "draft", Name: cmp.Or(strings.Trim(name, "./ "), i18n.T(c.Lang(), "recording")), CreatedAt: time.Now()}
	if err := c.App.TakeAd(x, tmp); err != nil {
		return &Error{400, err, ""}
	}
	return c.JSON(map[string]any{"done": true, "ask": x})
}

// sendAsk puts a request in front of the station: a recording that was just uploaded, or days and hours.
func (s *Server) sendAsk(c *Ctx, d *model.SponsorDoor) error {
	var in struct {
		ID      uint
		Instead bool
		Note    string
		Plan    *model.SponsorPlan
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("ask|"+itoa(d.ID), 30, time.Hour) {
		return errSlow
	}
	note := core.Clip(strings.TrimSpace(core.Clean(in.Note)), 1000)
	x := &model.SponsorAsk{CampaignID: d.CampaignID, StationID: c.Station.ID, CreatedAt: time.Now()}
	if in.ID > 0 {
		if c.DB.Where("campaign_id = ? AND state = 'draft'", d.CampaignID).First(x, in.ID).Error != nil {
			return errNotFound
		}
		x.Instead = in.Instead
	} else {
		if in.Plan == nil {
			return bad("invalid_data")
		}
		if err := c.mayAsk(d); err != nil {
			return err
		}
		m := *d.Campaign // what would be refused to the station is refused here too
		p := in.Plan
		if p.Days == nil {
			p.Days = []int{}
		}
		m.StartDate, m.EndDate, m.Days, m.StartTime, m.EndTime, m.PerDay = p.StartDate, p.EndDate, p.Days, p.StartTime, p.EndTime, p.PerDay
		if len(p.Days) > 7 {
			return bad("invalid_data")
		}
		if err := checkPlan(&m); err != nil {
			return err
		}
		x.Plan = p
	}
	x.State, x.Note = "waiting", note
	if err := c.DB.Omit("Campaign").Save(x).Error; err != nil {
		return err
	}
	c.asksChanged()
	name, page := d.Campaign.Name, c.App.URL("/station/"+c.Station.UUID+"/sponsors")
	c.App.Tell(c.Station.ID, "playlists", func(lang string) string {
		id := i18n.Key("name_sent_a_recording")
		if x.Plan != nil {
			id = i18n.Key("name_asks_for_days_and_hours")
		}
		return "📣 " + i18n.T(lang, id, "name", name) + "\n\n" + page
	})
	return c.JSON(x)
}
