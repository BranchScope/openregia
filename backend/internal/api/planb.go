package api

import (
	"time"

	"openregia/internal/model"
)

// planRoutes: what goes on air when the host of a show is not there. See core/planb.go.
func (s *Server) planRoutes() {
	const base = station + "/plan-b"
	s.handle("GET", base, "station:view", "what_goes_on_air_without_the_host", getPlanB)
	s.handle("PUT", base, "station:streamers", "choose_what_goes_on_air_without_the_host", savePlanB)
	s.handle("POST", base+"/stop", "station:broadcast", "stop_what_is_on_air_without_the_host", func(c *Ctx) error {
		if err := c.App.Engine(c.Station.ID).StopPlan(); err != nil {
			return err
		}
		c.Audit("stop", "plan_b", c.Station.ID, c.Station.Name, nil)
		return c.OK()
	})
}

// planView is a time when it was needed, with the names.
type planView struct {
	model.PlanRun
	Host string `json:"host"`
	Show string `json:"show"`
}

func (c *Ctx) planView(r *model.PlanRun) *planView {
	if r == nil {
		return nil
	}
	v := &planView{PlanRun: *r}
	var d model.Streamer
	if c.DB.Where("station_id = ?", r.StationID).First(&d, r.StreamerID).Error == nil {
		v.Host = d.Name()
	}
	if r.ShowID != 0 {
		c.DB.Model(&model.Show{}).Where("id = ? AND station_id = ?", r.ShowID, r.StationID).Pluck("name", &v.Show)
	}
	return v
}

type planShow struct {
	ID   uint         `json:"id"`
	Name string       `json:"name"`
	Plan *model.PlanB `json:"plan"` // none: as for all
}

type planThing struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type planRecording struct {
	ID     uint      `json:"id"`
	Who    string    `json:"who"`
	At     time.Time `json:"at"`
	Length float64   `json:"length"`
	No     int       `json:"no"` // guests who did not agree to a rerun
}

func getPlanB(c *Ctx) error {
	st := c.Station
	out := struct {
		Plan       model.PlanB     `json:"plan"`
		Shows      []planShow      `json:"shows"`
		Now        *planView       `json:"now"`
		Last       []*planView     `json:"last"`
		Playlists  []planThing     `json:"playlists"`
		Recordings []planRecording `json:"recordings"`
		Prepared   []planThing     `json:"prepared"`
	}{Plan: c.App.Engine(st.ID).Current().PlanB, Shows: []planShow{}, Now: c.planView(c.App.Engine(st.ID).PlanNow()), Last: []*planView{}, Playlists: []planThing{}, Recordings: []planRecording{}, Prepared: []planThing{}}
	var shows []model.Show
	c.DB.Where("station_id = ? AND jsonb_array_length(coalesce(nullif(streamers, 'null'), '[]')) > 0", st.ID).Order("lower(name)").Find(&shows)
	for _, sh := range shows {
		out.Shows = append(out.Shows, planShow{sh.ID, sh.Name, sh.PlanB})
	}
	var runs []model.PlanRun
	c.DB.Where("station_id = ?", st.ID).Order("id DESC").Limit(10).Find(&runs)
	for i := range runs {
		out.Last = append(out.Last, c.planView(&runs[i]))
	}
	c.DB.Model(&model.Playlist{}).Select("id", "name").Where("station_id = ? AND source = ? AND NOT is_jingle AND id NOT IN (SELECT playlist_id FROM prepared_shows WHERE playlist_id IS NOT NULL)", st.ID, model.SourceSongs).Order("lower(name)").Scan(&out.Playlists)
	c.DB.Model(&model.PreparedShow{}).Select("id", "title AS name").Where("station_id = ? AND media_id IS NOT NULL", st.ID).Order("id DESC").Scan(&out.Prepared)
	var lives []model.LiveSession
	c.DB.Preload("Streamer").Where("station_id = ? AND recording_path <> '' AND ended_at IS NOT NULL", st.ID).Order("started_at DESC").Limit(60).Find(&lives)
	for i := range lives {
		l := &lives[i]
		out.Recordings = append(out.Recordings, planRecording{l.ID, l.Who(), l.StartedAt, l.Length(), c.App.Against(st.ID, l.ID, "replay")})
	}
	return c.JSON(out)
}

// savePlanB changes the plan of a show, or the one of every other with show 0. Without a plan, a show does as the others.
func savePlanB(c *Ctx) error {
	var in struct {
		Show uint         `json:"show"`
		Plan *model.PlanB `json:"plan"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	e := c.App.Engine(c.Station.ID)
	what, id := c.Station.Name, c.Station.ID
	was := &e.Current().PlanB
	var sh *model.Show
	if in.Show != 0 {
		sh = &model.Show{}
		if c.DB.Where("station_id = ?", c.Station.ID).First(sh, in.Show).Error != nil {
			return bad("show_not_found")
		}
		what, id, was = sh.Name, sh.ID, sh.PlanB
	}
	if in.Plan == nil && sh == nil {
		in.Plan = new(model.PlanB)
	} else if in.Plan != nil {
		if err := c.App.CheckPlanB(c.Station, sh, in.Plan, was); err != nil {
			return err
		}
	}
	var err error
	if sh != nil {
		err = c.DB.Model(sh).Select("PlanB").Updates(&model.Show{PlanB: in.Plan}).Error
	} else {
		err = c.DB.Model(&model.Station{ID: id}).Select("PlanB").Updates(&model.Station{PlanB: *in.Plan}).Error
	}
	if err != nil {
		return err
	}
	e.Reload()
	c.Audit("update", "plan_b", id, what, nil)
	return c.OK()
}
