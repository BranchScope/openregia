package api

import (
	"cmp"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// boardRoutes: the team's board. Whoever may see the station reads it, writes on it and ticks what is done. What somebody wrote is
// changed only by them, or by who runs the station.
func (s *Server) boardRoutes() {
	const base = station + "/board"

	s.handle("GET", base, "station:view", "the_board_of_the_team", listBoard)
	s.handle("GET", base+"/people", "station:view", "who_can_be_asked_to_do_something", func(c *Ctx) error { return c.JSON(c.App.BoardPeople(c.Station.ID)) })
	s.handle("POST", base, "station:view", "add_something_to_the_board", s.writeBoard)
	s.handle("PUT", base+"/{id}", "station:view", "change_something_on_the_board", s.changeBoard)
	s.handle("PUT", base+"/{id}/done", "station:view", "say_that_something_is_done", doneBoard)
	s.handle("DELETE", base+"/{id}", "station:view", "take_something_off_the_board", deleteBoard)
}

const boardDone = 50 // of those that are done, how many are shown

// boardView adds the names to what is written.
type boardView struct {
	model.BoardItem
	Who     string        `json:"who"`
	Track   *boardTrack   `json:"track"`
	Episode *boardEpisode `json:"episode"`
	Mine    bool          `json:"mine"` // whoever asks may change it
}

type boardTrack struct {
	ID     uint   `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}

type boardEpisode struct {
	ID      uint   `json:"id"`
	Title   string `json:"title"`
	Podcast uint   `json:"podcast_id"`
}

func (c *Ctx) boardViews(l []model.BoardItem) []boardView {
	out := make([]boardView, len(l))
	for i, x := range l {
		v := &out[i]
		v.BoardItem, v.Mine = x, c.User != nil && c.mayChangeBoard(&x)
		if u := x.User; u != nil {
			v.Who = core.Called(u)
		} else if d := x.Streamer; d != nil {
			v.Who = cmp.Or(d.DisplayName, d.Username)
		}
		if m := x.Media; m != nil {
			v.Track = &boardTrack{m.ID, cmp.Or(m.Title, m.Path), m.Artist}
		}
		if e := x.Episode; e != nil {
			v.Episode = &boardEpisode{e.ID, e.Title, e.PodcastID}
		}
	}
	return out
}

func (c *Ctx) boardItems(where string, args ...any) []boardView {
	var l []model.BoardItem
	c.DB.Preload("User").Preload("Streamer").Preload("Media").Preload("Episode").Where("station_id = ? AND done_at IS NULL", c.Station.ID).Where(where, args...).
		Order("day = '', day, id DESC").Limit(core.BoardOpen + 100).Find(&l)
	return c.boardViews(l)
}

func listBoard(c *Ctx) error {
	var done []model.BoardItem
	c.DB.Preload("User").Preload("Streamer").Preload("Media").Preload("Episode").Where("station_id = ? AND done_at IS NOT NULL", c.Station.ID).Order("done_at DESC").Limit(boardDone).Find(&done)
	return c.JSON(map[string]any{"open": c.boardItems("TRUE"), "done": c.boardViews(done), "me": c.User.ID})
}

func (c *Ctx) boardItem() (*model.BoardItem, error) {
	var x model.BoardItem
	if c.DB.Where("station_id = ?", c.Station.ID).First(&x, c.ID("id")).Error != nil {
		return nil, errNotFound
	}
	return &x, nil
}

func (c *Ctx) mayChangeBoard(x *model.BoardItem) bool {
	return x.ByID == c.User.ID || core.CanStation(c.User, c.Station.ID, "profile")
}

// checkBoard looks at what people wrote. Everything it names has to be of this station.
func (c *Ctx) checkBoard(x *model.BoardItem) error {
	x.Text = core.Clip(strings.TrimSpace(x.Text), 2000)
	if x.Text == "" {
		return bad("write_something_first")
	}
	if !oneOf(x.Kind, "todo", "shift", "note") {
		return bad("invalid_data")
	}
	if x.Kind == "note" {
		x.UserID, x.StreamerID, x.Day = nil, nil, ""
	}
	if _, err := time.Parse(time.DateOnly, x.Day); x.Day != "" && err != nil {
		return bad("invalid_data")
	}
	if x.UserID != nil {
		x.StreamerID = nil
		if u, err := c.App.UserByID(*x.UserID); err != nil || !core.CanStation(u, c.Station.ID, "view") {
			return bad("this_person_does_not_work_here")
		}
	}
	var n int64
	if x.StreamerID != nil {
		if c.DB.Model(&model.Streamer{}).Where("id = ? AND station_id = ?", *x.StreamerID, c.Station.ID).Count(&n); n == 0 {
			return bad("this_person_does_not_work_here")
		}
	}
	if x.MediaID != nil {
		x.EpisodeID = nil
		if c.DB.Model(&model.Media{}).Where("id = ? AND storage_id = ?", *x.MediaID, c.Station.MediaStorageID).Count(&n); n == 0 {
			return errNotFound
		}
	}
	if x.EpisodeID != nil {
		if c.DB.Model(&model.Episode{}).Where("id = ? AND podcast_id IN (SELECT id FROM podcasts WHERE station_id = ?)", *x.EpisodeID, c.Station.ID).Count(&n); n == 0 {
			return errNotFound
		}
	}
	return nil
}

type boardWords struct {
	Kind      string
	Text      string
	Day       string
	UserID    *uint `json:"user_id"`
	DJ        *uint `json:"dj_id"`
	MediaID   *uint `json:"media_id"`
	EpisodeID *uint `json:"episode_id"`
}

// takeBoard fills an item with what was sent.
func (c *Ctx) takeBoard(x *model.BoardItem) error {
	var in boardWords
	if err := c.Bind(&in); err != nil {
		return err
	}
	x.Kind, x.Text, x.Day, x.UserID, x.StreamerID, x.MediaID, x.EpisodeID = in.Kind, core.Clean(in.Text), in.Day, in.UserID, in.DJ, in.MediaID, in.EpisodeID
	return c.checkBoard(x)
}

func (s *Server) writeBoard(c *Ctx) error {
	x := &model.BoardItem{StationID: c.Station.ID, ByID: c.User.ID, ByName: core.Called(c.User), CreatedAt: time.Now()}
	if err := c.takeBoard(x); err != nil {
		return err
	}
	if err := s.addBoard(c, x, 0); err != nil {
		return err
	}
	return c.JSON(x)
}

// addBoard keeps something new and tells who has to act. Each message leaves the station, so there are not too many. It is written
// by somebody with an account, or by that DJ.
func (s *Server) addBoard(c *Ctx, x *model.BoardItem, byDJ uint) error {
	if !s.limit.Allow("board:"+itoa(x.ByID)+":"+itoa(byDJ), 60, 10*time.Minute) {
		return errSlow
	}
	var n int64
	if c.DB.Model(&model.BoardItem{}).Where("station_id = ? AND done_at IS NULL", c.Station.ID).Count(&n); n >= core.BoardOpen {
		return bad("the_board_is_full", "n", itoa(core.BoardOpen))
	}
	if x.Day != "" && x.Day <= time.Now().In(c.Loc()).Format(time.DateOnly) {
		x.Reminded = x.Day // they read it now
	}
	if err := c.DB.Create(x).Error; err != nil {
		return err
	}
	c.Audit("create", "board_item", x.ID, clip(x.Text, 60), nil)
	c.App.TellBoard(x, byDJ)
	c.boardChanged(x)
	return nil
}

func (c *Ctx) boardChanged(x *model.BoardItem) {
	c.App.Bus.Publish(c.Station.ID, "board", map[string]uint{"id": x.ID}, false)
}

func same(a, b *uint) bool { return a == b || a != nil && b != nil && *a == *b }

func (s *Server) changeBoard(c *Ctx) error {
	x, err := c.boardItem()
	if err != nil {
		return err
	}
	if !c.mayChangeBoard(x) {
		return bad("only_who_wrote_it_can_change_it")
	}
	old, before := *x, toMap(x)
	if err := c.takeBoard(x); err != nil {
		return err
	}
	if x.Day < old.Day {
		x.Reminded = ""
	}
	if !s.limit.Allow("board:"+itoa(c.User.ID)+":0", 60, 10*time.Minute) {
		return errSlow
	}
	if err := c.DB.Model(x).Select("Kind", "Text", "Day", "UserID", "StreamerID", "MediaID", "EpisodeID", "Reminded").Updates(x).Error; err != nil {
		return err
	}
	c.Audit("update", "board_item", x.ID, clip(x.Text, 60), diff(before, toMap(x)))
	if (x.UserID != nil || x.StreamerID != nil) && !(same(x.UserID, old.UserID) && same(x.StreamerID, old.StreamerID)) { // it is somebody else's now
		c.App.TellBoard(x, 0)
	}
	c.boardChanged(x)
	return c.JSON(x)
}

func doneBoard(c *Ctx) error {
	x, err := c.boardItem()
	if err != nil {
		return err
	}
	var in struct{ Done bool }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.tickBoard(x, in.Done, core.Called(c.User)); err != nil {
		return err
	}
	return c.OK()
}

func (c *Ctx) tickBoard(x *model.BoardItem, done bool, who string) error {
	if done == (x.DoneAt != nil) {
		return nil
	}
	x.DoneAt, x.DoneBy = nil, ""
	if done {
		now := time.Now()
		x.DoneAt, x.DoneBy = &now, who
	}
	if err := c.DB.Model(x).Select("DoneAt", "DoneBy").Updates(x).Error; err != nil {
		return err
	}
	c.boardChanged(x)
	return nil
}

func deleteBoard(c *Ctx) error {
	x, err := c.boardItem()
	if err != nil {
		return err
	}
	if !c.mayChangeBoard(x) {
		return bad("only_who_wrote_it_can_change_it")
	}
	if err := c.DB.Delete(x).Error; err != nil {
		return err
	}
	c.Audit("delete", "board_item", x.ID, clip(x.Text, 60), nil)
	c.boardChanged(x)
	return c.OK()
}
