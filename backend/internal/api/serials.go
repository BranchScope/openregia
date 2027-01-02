package api

import (
	"math"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// serialView is a serial with what the page needs to know.
type serialView struct {
	*model.Serial
	NextAt *time.Time        `json:"next_at"`
	LastOn *time.Time        `json:"ends_at"`
	Artist string            `json:"artist"`
	Ideas  []core.SerialIdea `json:"ideas"`
	Hears  bool              `json:"hears"` // this installation can recognize speech
}

// serialRoutes: long recordings that go on air a part at a time. Who looks after the schedule does it.
func (s *Server) serialRoutes() {
	const base = station + "/serials"
	s.handle("GET", base, "station:view", "recordings_in_installments", func(c *Ctx) error {
		l := []model.Serial{}
		if err := c.DB.Omit("quiet").Where("station_id = ?", c.Station.ID).Order("id DESC").Find(&l).Error; err != nil {
			return err
		}
		out := make([]serialView, len(l))
		for i := range l {
			out[i].Serial = &l[i]
			out[i].NextAt, out[i].LastOn = c.App.SerialDates(&l[i])
		}
		return c.JSON(out)
	})
	s.handle("POST", base, "station:playlists", "divide_a_recording_into_parts", func(c *Ctx) error {
		in := struct {
			MediaID uint `json:"media_id"`
			Minutes int  `json:"minutes"`
		}{Minutes: 30}
		if err := c.Bind(&in); err != nil {
			return err
		}
		var m model.Media
		if c.DB.Where("storage_id = ?", c.Station.MediaStorageID).First(&m, in.MediaID).Error != nil {
			return bad("choose_the_recording")
		}
		if strings.HasPrefix(m.Path, core.SerialDir+"/") || m.Length < 120 {
			return bad("choose_a_longer_recording")
		}
		if m.Length > core.SerialLong.Seconds() {
			return bad("this_recording_is_too_long")
		}
		title := m.Title
		if title == "" {
			title = strings.TrimSuffix(m.Path[strings.LastIndexByte(m.Path, '/')+1:], ".mp3")
		}
		x := model.Serial{StationID: c.Station.ID, MediaID: m.ID, Title: clip(title, 150), Length: m.Length, Minutes: max(1, min(in.Minutes, 600)), Time: 2100, Days: []int{}, Speed: 1,
			Marks: []model.SerialMark{}, Quiet: [][2]float64{}, Parts: []model.SerialPart{}, State: "dividing", CreatedAt: time.Now()}
		if err := c.DB.Create(&x).Error; err != nil {
			return err
		}
		c.Audit("create", "serial", x.ID, x.Title, nil)
		go c.App.TendSerials()
		return c.JSON(x)
	})
	one := func(method, path, perm, title string, f func(*Ctx, *model.Serial) error) {
		s.handle(method, base+"/{id}"+path, "station:"+perm, title, func(c *Ctx) error {
			x, err := own[model.Serial](c)
			if err != nil {
				return err
			}
			return f(c, x)
		})
	}
	show := func(c *Ctx, x *model.Serial) error {
		v := serialView{Serial: x, Ideas: c.App.SerialIdeas(x)}
		v.Hears, _, _ = c.App.Hears()
		v.NextAt, v.LastOn = c.App.SerialDates(x)
		c.DB.Model(&model.Media{}).Where("id = ?", x.MediaID).Select("artist").Scan(&v.Artist)
		return c.JSON(v)
	}
	one("GET", "", "view", i18n.Note("a_recording_in_installments"), show)
	one("PUT", "", "playlists", i18n.Note("change_a_recording_in_installments"), func(c *Ctx, x *model.Serial) error {
		if x.State == "dividing" {
			return bad("it_is_still_being_divided")
		}
		in := *x
		if err := c.Bind(&in); err != nil {
			return err
		}
		if in.Title = clip(in.Title, 150); in.Title == "" {
			return bad("give_it_a_title")
		}
		if err := checkHours(in.Days, in.Time, in.Time); err != nil {
			return err
		}
		if in.Begins != "" {
			if _, err := time.Parse(time.DateOnly, in.Begins); err != nil {
				return bad("this_time_is_not_valid")
			}
		}
		if _, ok := core.FindVoice(in.Voice); !ok && in.Voice != "" {
			return bad("choose_a_voice")
		}
		parts, err := checkParts(in.Parts, x.Length)
		if err != nil {
			return err
		}
		next, at := in.Next, x.At
		if in.At == 0 { // from the beginning of the part again
			at = 0
		}
		if next < 0 || next > len(parts) {
			return bad("there_is_no_such_part")
		}
		if next != x.Next || next < len(parts) && next < len(x.Parts) && parts[next].From != x.Parts[next].From { // from the beginning of another one
			at = 0
		}
		if in.IsOn && next >= len(parts) {
			return bad("all_the_parts_were_on_air")
		}
		if x.State == "failed" {
			x.State, x.Error = "ready", ""
		}
		if next != x.Next || at != x.At { // whatever was on air has been counted by hand
			x.MadeAt = nil
		}
		x.Title, x.Time, x.Days, x.Begins, x.Voice, x.Speed, x.IsOn, x.Parts, x.Next, x.At = in.Title, in.Time, in.Days, in.Begins, in.Voice, max(0.5, min(in.Speed, 2)), in.IsOn, parts, next, at
		if err := c.DB.Model(x).Select("Title", "Time", "Days", "Begins", "Voice", "Speed", "IsOn", "Parts", "Next", "At", "MadeAt", "State", "Error").Updates(x).Error; err != nil {
			return err
		}
		if err := c.App.SetSerial(x); err != nil {
			return err
		}
		c.Audit("update", "serial", x.ID, x.Title, nil)
		s.app.Bus.Publish(c.Station.ID, "serials", nil, false)
		return show(c, x)
	})
	one("POST", "/divide", "playlists", i18n.Note("divide_it_again"), func(c *Ctx, x *model.Serial) error {
		in := struct {
			Minutes  int  `json:"minutes"`
			Chapters bool `json:"by_chapters"`
		}{x.Minutes, x.Chapters}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if x.IsOn || x.State == "dividing" || x.State == "making" {
			return bad("turn_it_off_before_dividing_it_again")
		}
		x.Minutes, x.Chapters = max(1, min(in.Minutes, 600)), in.Chapters && len(x.Marks) > 0
		x.Parts, x.Next, x.At, x.State, x.Error = core.SerialDivide(x), 0, 0, "ready", ""
		if len(x.Quiet) == 0 && len(x.Marks) == 0 { // the first time did not work
			x.State = "dividing"
		}
		if err := c.DB.Model(x).Select("Minutes", "Chapters", "Parts", "Next", "At", "State", "Error").Updates(x).Error; err != nil {
			return err
		}
		if x.State == "dividing" {
			go c.App.TendSerials()
		}
		c.Audit("update", "serial", x.ID, x.Title, nil)
		return show(c, x)
	})
	one("POST", "/ideas", "playlists", i18n.Note("propose_what_happened_before"), func(c *Ctx, x *model.Serial) error {
		var in struct {
			Part int `json:"part"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if in.Part < 0 || in.Part >= len(x.Parts) {
			return bad("there_is_no_such_part")
		}
		if err := c.App.ThinkOfSerial(x, in.Part); err != nil {
			return &Error{400, err, ""}
		}
		return show(c, x)
	})
	one("DELETE", "", "playlists", i18n.Note("delete_a_recording_in_installments"), func(c *Ctx, x *model.Serial) error {
		if err := c.App.DropSerial(x); err != nil {
			return err
		}
		c.Audit("delete", "serial", x.ID, x.Title, nil)
		s.app.Bus.Publish(c.Station.ID, "serials", nil, false)
		return c.OK()
	})
}

// checkParts wants them one after the other, from the beginning to the end.
func checkParts(l []model.SerialPart, length float64) ([]model.SerialPart, error) {
	if len(l) == 0 || len(l) > core.SerialParts {
		return nil, bad("the_parts_do_not_fit_together")
	}
	out := slices.Clone(l)
	for i := range out {
		p := &out[i]
		if i > 0 && math.Abs(p.From-out[i-1].To) > 0.05 || !(p.To-p.From >= 5) || p.From < 0 {
			return nil, bad("the_parts_do_not_fit_together")
		}
		if i > 0 {
			p.From = out[i-1].To
		}
		p.Title = clip(p.Title, 120)
		if len([]rune(p.Recap)) > core.SerialRecap {
			return nil, bad("the_text_is_too_long")
		}
		p.Recap = clip(p.Recap, core.SerialRecap)
	}
	if out[0].From > 0.05 || math.Abs(out[len(out)-1].To-length) > 1 {
		return nil, bad("the_parts_do_not_fit_together")
	}
	return out, nil
}
