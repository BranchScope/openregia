package api

import (
	"time"

	"openregia/internal/i18n"
)

// My tracks. The key of a list travels in the body of the request and after the # of its link: it never ends up in the log of a server on the way.

func (s *Server) publicHearts(pub func(method, sub, summary string, open bool, fn Handler)) {
	pub("POST", "/hearts", "keep_a_track_among_ones_own", false, s.leaveHeart)
	pub("POST", "/hearts/list", "the_tracks_of_a_list", false, s.openHearts)
	pub("POST", "/hearts/link", "the_private_link_of_a_list", false, s.linkHearts)
	pub("POST", "/hearts/join", "put_two_lists_together", false, s.joinHearts)
	pub("POST", "/hearts/delete", "delete_a_list_of_tracks", false, s.dropHearts)
}

func (s *Server) leaveHeart(c *Ctx) error {
	var in struct {
		Key    string
		SongID string `json:"song_id"`
		On     bool
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.On && !c.Station.EnableHearts {
		return errNotFound
	}
	// Behind one address there can be all the phones of a telephone company.
	if !s.limit.Allow("heart:"+c.Net(), 300, time.Hour) || in.On && in.Key == "" && !s.limit.Allow("heart-list:"+c.Net(), 60, time.Hour) {
		return errSlow
	}
	key, err := c.App.Heart(c.Station.ID, in.Key, in.SongID, in.On)
	if err != nil {
		return err
	}
	return c.JSON(map[string]string{"key": key})
}

func (s *Server) openHearts(c *Ctx) error {
	var in struct{ Key string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("hearts:"+c.Net(), 600, time.Hour) {
		return errSlow
	}
	rows, err := c.App.Hearts(c.Station, in.Key)
	if err != nil {
		return err
	}
	if rows == nil {
		return errNotFound
	}
	return c.JSON(rows)
}

// linkHearts draws the link of a list. Only of one that exists: this is not a place where anybody can have any drawing.
func (s *Server) linkHearts(c *Ctx) error {
	var in struct{ Key string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("heart:"+c.Net(), 300, time.Hour) {
		return errSlow
	}
	if !c.App.HasHearts(c.Station.ID, in.Key) {
		return errNotFound
	}
	url := c.App.URL("/" + c.Station.ShortName + "/my-tracks#" + in.Key)
	img, err := squareOf(url)
	if err != nil {
		return err
	}
	return c.JSON(map[string]string{"url": url, "image": img})
}

func (s *Server) joinHearts(c *Ctx) error {
	var in struct{ From, Into string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("heart:"+c.Net(), 300, time.Hour) {
		return errSlow
	}
	if err := c.App.JoinHearts(c.Station.ID, in.From, in.Into); err != nil {
		return err
	}
	return c.OK()
}

func (s *Server) dropHearts(c *Ctx) error {
	var in struct{ Key string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !s.limit.Allow("heart:"+c.Net(), 300, time.Hour) {
		return errSlow
	}
	if err := c.App.DropHearts(c.Station.ID, in.Key); err != nil {
		return err
	}
	return c.OK()
}

func heartsReport(c *Ctx) error {
	from, to := c.Range(30)
	rows, err := c.App.Loved(c.Station, c.Q("by"), from, to)
	if err != nil {
		return err
	}
	if c.Q("format") == "csv" {
		return c.CSV("hearts-"+c.Station.ShortName+".csv", i18n.Keys("title", "artist", "hearts", "hearts_in_the_period", "plays", "times_heard", "hearts_expected"), func(add func(...any)) {
			for _, r := range rows {
				add(r.Title, r.Artist, r.Hearts, r.Fresh, r.Plays, int(r.Heard+.5), decimal(r.Expected))
			}
		})
	}
	var tot struct {
		People int `json:"people"`
		Hearts int `json:"hearts"`
		Fresh  int `json:"fresh"`
	}
	c.DB.Raw(`SELECT count(DISTINCT list_id) AS people, count(*) AS hearts, count(*) FILTER (WHERE created_at >= ? AND created_at < ?) AS fresh FROM hearts WHERE station_id = ?`, from, to, c.Station.ID).Scan(&tot)
	return c.JSON(map[string]any{"enabled": c.Station.EnableHearts, "total": tot, "rows": rows})
}
