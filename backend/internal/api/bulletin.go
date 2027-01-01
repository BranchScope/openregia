package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The weekly letter: how it is set up, the ones that are waiting for a yes, and who reads it. The addresses are only for who
// can change the profile of the station.

func (s *Server) bulletinRoutes() {
	base := station + "/letter"
	s.handle("GET", base, "station:profile", "the_weekly_letter", getLetter)
	s.handle("PUT", base, "station:profile", "change_the_weekly_letter", saveLetter)
	s.handle("POST", base+"/issues", "station:profile", "write_the_next_letter_now", writeLetter)
	s.handle("PUT", base+"/issues/{id}", "station:profile", "correct_a_letter", editLetter)
	s.handle("POST", base+"/issues/{id}/again", "station:profile", "write_a_letter_again", func(c *Ctx) error {
		b, err := waiting(c)
		if err != nil {
			return err
		}
		if err := c.App.Engine(c.Station.ID).BulletinAgain(b); err != nil {
			return err
		}
		return c.JSON(b)
	})
	s.handle("PUT", base+"/issues/{id}/state", "station:profile", "say_yes_to_a_letter_or_stop_it", s.stateOfLetter)
	s.handle("POST", base+"/issues/{id}/try", "station:profile", "send_a_letter_to_yourself", func(c *Ctx) error {
		b, err := own[model.BulletinIssue](c)
		if err != nil {
			return err
		}
		if !s.limit.Allow("letter-try:"+c.User.Email, 20, time.Hour) {
			return errSlow
		}
		if err := c.App.Engine(c.Station.ID).TryBulletin(b, c.User.Email); err != nil {
			return err
		}
		return c.JSON(map[string]string{"to": c.User.Email})
	})
	s.handle("GET", base+"/readers", "station:profile", "who_reads_the_weekly_letter", readers)
	s.handle("DELETE", base+"/readers/{id}", "station:profile", "remove_a_reader", func(c *Ctx) error {
		r, err := own[model.BulletinReader](c)
		if err != nil {
			return err
		}
		if err := c.App.Engine(c.Station.ID).DropReader(r); err != nil {
			return err
		}
		c.Audit("delete", "reader_of_the_letter", r.ID, "", nil) // who asked to be forgotten does not stay in the log
		return c.OK()
	})
}

func getLetter(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	l := []model.BulletinIssue{}
	if err := c.DB.Where("station_id = ? AND state <> 'skipped'", c.Station.ID).Order("day DESC").Limit(12).Find(&l).Error; err != nil {
		return err
	}
	var n struct {
		On      int `json:"on"`
		Waiting int `json:"waiting"`
		Aside   int `json:"aside"`
	}
	if err := c.DB.Raw(`SELECT count(*) FILTER (WHERE state = 'on') AS "on", count(*) FILTER (WHERE state = 'waiting') AS waiting, count(*) FILTER (WHERE state = 'aside') AS aside FROM bulletin_readers WHERE station_id = ?`, c.Station.ID).Scan(&n).Error; err != nil {
		return err
	}
	p := c.App.BulletinPlan(c.Station.ID)
	return c.JSON(map[string]any{"plan": p, "issues": l, "readers": n, "next": e.NextBulletin(p), "mail": c.App.MailReady(), "address": c.App.Settings().BaseURL != "", "page": c.Station.EnablePublicPage})
}

func saveLetter(c *Ctx) error {
	p := c.App.BulletinPlan(c.Station.ID)
	id := p.ID
	if err := c.Bind(p); err != nil {
		return err
	}
	p.ID, p.StationID = id, c.Station.ID
	if err := c.App.Engine(c.Station.ID).SaveBulletin(p); err != nil {
		return err
	}
	c.Audit("update", "weekly_letter", p.ID, c.Station.Name, nil)
	return c.JSON(p)
}

func writeLetter(c *Ctx) error {
	b, err := c.App.Engine(c.Station.ID).BulletinNow()
	if err != nil {
		return err
	}
	return c.JSON(b)
}

// waiting finds a letter that did not leave yet.
func waiting(c *Ctx) (*model.BulletinIssue, error) {
	b, err := own[model.BulletinIssue](c)
	if err == nil && b.State != "draft" && b.State != "ready" {
		err = bad("this_letter_already_left")
	}
	return b, err
}

func editLetter(c *Ctx) error {
	b, err := waiting(c)
	if err != nil {
		return err
	}
	var in struct {
		Title, Words string
		Parts        []model.BulletinPart
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Title = core.Clip(core.OneLine(in.Title), 150); in.Title == "" {
		return bad("write_a_title")
	}
	here := "/" + c.Station.ShortName
	path := func(s string) string { // the links stay those of the station
		if s == here || strings.HasPrefix(s, here+"/") {
			return s
		}
		return ""
	}
	parts := []model.BulletinPart{}
	for _, p := range in.Parts {
		p.Title, p.Link, p.Open = core.Clip(core.OneLine(p.Title), 150), path(p.Link), core.Clip(core.OneLine(p.Open), 100)
		for i := range p.Items {
			x := &p.Items[i]
			x.Title, x.Text, x.Link = core.Clip(core.OneLine(x.Title), 200), core.Clip(core.OneLine(x.Text), 400), path(x.Link)
		}
		if p.Items = slices.DeleteFunc(p.Items, func(x model.BulletinItem) bool { return x.Title == "" }); len(p.Items) > 0 && len(p.Items) <= 40 && len(parts) < 10 {
			parts = append(parts, p)
		}
	}
	b.Title, b.Words, b.Parts, b.Edited = in.Title, core.Clip(strings.TrimSpace(in.Words), 5000), parts, true
	r := c.DB.Model(b).Where("state IN ('draft', 'ready')").Select("Title", "Words", "Parts", "Edited").Updates(b)
	if r.Error == nil && r.RowsAffected == 0 {
		return bad("this_letter_already_left")
	}
	if r.Error != nil {
		return r.Error
	}
	return c.JSON(b)
}

// stateOfLetter: ready is the yes, draft takes it back, skipped throws it away, sending sends it now, stopped stops it.
func (s *Server) stateOfLetter(c *Ctx) error {
	b, err := own[model.BulletinIssue](c)
	if err != nil {
		return err
	}
	var in struct{ State string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	from := []string{"draft", "ready"}
	switch in.State {
	case "ready", "draft", "skipped":
	case "sending":
		if err := c.App.Engine(c.Station.ID).StartBulletin(b); err != nil {
			return err
		}
		c.Audit("update", "weekly_letter", b.ID, b.Title, map[string]any{"state": in.State})
		return c.OK()
	case "stopped":
		from = []string{"sending"}
	default:
		return bad("invalid_data")
	}
	r := c.DB.Model(b).Where("state IN ?", from).Update("state", in.State)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected == 0 {
		return bad("this_letter_already_left")
	}
	c.Audit("update", "weekly_letter", b.ID, b.Title, map[string]any{"state": in.State})
	return c.JSON(b)
}

func readers(c *Ctx) error {
	q := c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC")
	if c.Q("format") == "csv" {
		var l []model.BulletinReader
		if err := q.Where("state = 'on'").Find(&l).Error; err != nil {
			return err
		}
		c.Audit("export", "reader_of_the_letter", 0, c.Station.Name, nil)
		return c.CSV("letter-"+c.Station.ShortName+".csv", i18n.Keys("email", "confirmed_at"), func(add func(...any)) {
			for _, r := range l {
				add(r.Email, r.ConfirmedAt)
			}
		})
	}
	if s := strings.ToLower(strings.TrimSpace(c.Q("search"))); s != "" {
		q = q.Where("strpos(email, ?) > 0", s)
	}
	if s := c.Q("state"); s != "" {
		q = q.Where("state = ?", s)
	}
	l := []model.BulletinReader{}
	if err := q.Limit(200).Find(&l).Error; err != nil {
		return err
	}
	return c.JSON(l)
}

// ---------------------------------------------------------------- from outside

func (s *Server) askLetter(c *Ctx) error {
	if !c.App.BulletinOn(c.Station.ID) {
		return errNotFound
	}
	if !s.limit.Allow("letter:"+c.Net(), 5, time.Hour) || !s.limit.Allow("letter-all:"+c.Station.ShortName, 300, time.Hour) {
		return errSlow
	}
	var in struct{ Email string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).AskBulletin(in.Email); err != nil {
		return err
	}
	return c.OK()
}

// reader opens what belongs to the link of a reader. It works also when the letter and the page of the station are off: who wants
// to stop it always can.
func (s *Server) reader(fn func(*Ctx, *core.Engine, *model.BulletinReader) error) Handler {
	return func(c *Ctx) error {
		if !s.limit.Allow("letter-key:"+c.Net(), 60, time.Minute) {
			return errSlow
		}
		e := c.App.Engine(c.Station.ID)
		r := e.BulletinReader(c.R.PathValue("key"))
		if r == nil {
			return errNotFound
		}
		return fn(c, e, r)
	}
}

func readerPage(c *Ctx, _ *core.Engine, r *model.BulletinReader) error {
	return c.JSON(map[string]any{"station": c.Station.Name, "accent": c.Station.Branding.Accent, "on": r.State == "on", "email": r.Email})
}

func confirmLetter(c *Ctx, e *core.Engine, r *model.BulletinReader) error {
	if err := e.ConfirmBulletin(r); err != nil {
		return err
	}
	return c.OK()
}

// stopLetter also answers the button of the mail programs (RFC 8058), which sends nothing but this.
func stopLetter(c *Ctx, e *core.Engine, r *model.BulletinReader) error {
	if err := e.DropReader(r); err != nil {
		return err
	}
	return c.OK()
}

// Who opens the address of the button by hand gets the page: a program that only looks at the links must not stop anything.
func stopPage(c *Ctx) error {
	http.Redirect(c.W, c.R, "/"+c.Station.ShortName+"/letter/"+c.R.PathValue("key"), http.StatusSeeOther)
	return nil
}
