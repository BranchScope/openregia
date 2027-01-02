package api

import (
	"slices"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// shiftLogRoutes: the sheet of each live show, for who comes next. See core/shiftlog.go.
func (s *Server) shiftLogRoutes() {
	const base = station + "/shift-log"
	s.handle("GET", base, "station:view", "the_sheets_of_the_last_shows", listSheets)
	s.handle("PUT", base, "station:profile", "choose_for_how_long_the_sheets_are_kept", func(c *Ctx) error {
		var in model.ShiftLogConfig
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := c.App.Engine(c.Station.ID).SaveShiftLog(c.App, in); err != nil {
			return err
		}
		c.Audit("update", "shift_log", c.Station.ID, c.Station.Name, map[string]any{"days": in.Days})
		return c.OK()
	})
	s.handle("GET", base+"/{id}", "station:view", "the_sheet_of_a_show", func(c *Ctx) error {
		x, err := c.sheet()
		if err != nil {
			return err
		}
		return c.JSON(c.wholeSheet(x, core.CanStation(c.User, c.Station.ID, "studio")))
	})
	s.handle("PUT", base+"/{id}", "station:studio", "write_two_lines_on_a_sheet", func(c *Ctx) error {
		x, err := c.sheet()
		if err != nil {
			return err
		}
		var in struct {
			Notes string `json:"notes"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := c.App.NoteShift(x, core.Called(c.User), in.Notes); err != nil {
			return err
		}
		c.Audit("update", "shift_log", x.ID, x.Host, nil)
		return c.OK()
	})
	s.handle("DELETE", base+"/{id}", "station:profile", "delete_the_sheet_of_a_show", func(c *Ctx) error {
		x, err := c.sheet()
		if err != nil {
			return err
		}
		c.DB.Delete(x)
		c.Audit("delete", "shift_log", x.ID, x.Host, nil)
		return c.OK()
	})
	s.handle("PUT", station+"/messages/{id}/mark", "station:studio", "mark_a_message_for_who_comes_next", func(c *Ctx) error {
		var in struct {
			Marked bool `json:"marked"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		c.DB.Model(&model.StudioMessage{}).Where("id = ? AND station_id = ?", c.ID("id"), c.Station.ID).Update("marked", in.Marked)
		return c.OK()
	})
}

func (c *Ctx) sheet() (*model.ShiftLog, error) {
	var x model.ShiftLog
	if c.DB.Where("station_id = ?", c.Station.ID).First(&x, c.ID("id")).Error != nil {
		return nil, errNotFound
	}
	return &x, nil
}

// wholeSheet adds what is kept elsewhere, and goes away from there: the messages that were marked, and the names of the guests.
type wholeSheet struct {
	model.ShiftLog
	Marked []model.StudioMessage `json:"marked"`
	Names  []string              `json:"names"`
	Mine   bool                  `json:"mine"`
}

func (c *Ctx) wholeSheet(x *model.ShiftLog, messages bool) wholeSheet {
	v := wholeSheet{ShiftLog: *x, Marked: []model.StudioMessage{}, Names: []string{}}
	to := time.Now()
	if x.EndedAt != nil {
		to = *x.EndedAt
	}
	if messages {
		c.DB.Where("station_id = ? AND marked AND created_at BETWEEN ? AND ?", x.StationID, x.StartedAt, to).Order("id").Limit(100).Find(&v.Marked)
	}
	if c.Station.Consent.Since != nil && len(x.Sessions) > 0 {
		for _, l := range c.App.GuestsIn(x.StationID, x.Sessions) {
			for _, g := range l {
				if g.Name != "" && !slices.Contains(v.Names, g.Name) {
					v.Names = append(v.Names, g.Name)
				}
			}
		}
		slices.Sort(v.Names)
	}
	return v
}

// sheetLine is a sheet in the list, without its tracks.
type sheetLine struct {
	model.ShiftLog
	Tracks []model.ShiftTrack `json:"tracks,omitempty"`
	Mine   bool               `json:"mine"`
}

const sheetsShown = 10

func listSheets(c *Ctx) error {
	out := struct {
		Days int         `json:"days"`
		Last []sheetLine `json:"last"`
		More bool        `json:"more"`
	}{Days: c.App.Engine(c.Station.ID).Current().ShiftLog.Days, Last: []sheetLine{}}
	if out.Days == 0 {
		return c.JSON(out)
	}
	var own uint // the DJ that an account is when it goes live from the browser
	c.DB.Model(&model.Streamer{}).Where("station_id = ? AND username = ?", c.Station.ID, "studio-"+itoa(c.User.ID)).Pluck("id", &own)
	l := c.App.ShiftSheets(c.Station.ID, uint(c.QInt("before", 0, 1<<31-1)), sheetsShown+1)
	if out.More = len(l) > sheetsShown; out.More {
		l = l[:sheetsShown]
	}
	for _, x := range l {
		out.Last = append(out.Last, sheetLine{ShiftLog: x, Mine: own != 0 && x.StreamerID == own})
	}
	return c.JSON(out)
}

// djSheets are the last two for a DJ without an account: none when the station does not keep them.
func (c *Ctx) djSheets(d *model.Streamer) []wholeSheet {
	out := []wholeSheet{}
	if c.App.Engine(c.Station.ID).Current().ShiftLog.Days == 0 {
		return out
	}
	for _, x := range c.App.ShiftSheets(c.Station.ID, 0, 2) {
		v := c.wholeSheet(&x, false)
		v.Mine = x.StreamerID == d.ID
		out = append(out, v)
	}
	return out
}

func noteSheet(c *Ctx, d *model.Streamer, in shiftAsk) error {
	var x model.ShiftLog
	if c.DB.Where("station_id = ? AND streamer_id = ?", c.Station.ID, d.ID).First(&x, in.ID).Error != nil {
		return errNotFound
	}
	return c.App.NoteShift(&x, d.Name(), in.Note)
}
