package api

import (
	"net/http"
	"strconv"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// How the AutoDJ chooses: the rotation of a big station, the energy of the day, and the way a track goes into the next one.

func (s *Server) programmingRoutes() {
	s.handle("GET", station+"/rotation", "station:view", "how_often_the_new_music_plays", rotationState)
	s.handle("PUT", station+"/rotation", "station:playlists", "change_how_often_the_new_music_plays", saveRotation)
	s.handle("POST", station+"/rotation/try", "station:view", "what_a_rotation_would_do", tryRotation)
	s.handle("POST", station+"/rotation/move", "station:playlists", "put_tracks_in_a_group_of_the_rotation", moveTracks)
	s.handle("GET", station+"/energy", "station:view", "the_energy_of_the_day", energyState)
	s.handle("PUT", station+"/energy", "station:playlists", "change_the_energy_of_the_day", saveEnergy)
	s.handle("GET", station+"/energy/played", "station:view", "the_energy_of_what_went_on_air", energyPlayed)
	s.handle("GET", station+"/joints", "station:view", "the_joints_between_the_tracks_to_come", listJoints)
	s.handle("GET", station+"/joints/sound", "station:playlists", "hear_a_joint", hearJoint)
	s.handle("GET", station+"/joints/fixed", "station:view", "the_joints_that_were_fixed", fixedJoints)
	s.handle("POST", station+"/joints/fixed", "station:playlists", "fix_a_joint", fixJoint)
	s.handle("DELETE", station+"/joints/fixed/{id}", "station:playlists", "give_a_joint_back_to_the_automatic_choice", freeJoint)
}

func rotationState(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	r := e.Current().Rotation
	if r.Groups == nil {
		r.Groups = []model.RotationGroup{}
	}
	return c.JSON(struct {
		model.Rotation
		Styles []model.Rotation     `json:"styles"`
		Report *core.RotationReport `json:"report"`
	}{r, core.RotationStyles, e.Rotating(r)})
}

func saveRotation(c *Ctx) error {
	var r model.Rotation
	if err := c.Bind(&r); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).SaveRotation(c.App, r); err != nil {
		return err
	}
	c.Audit("update", "rotation", "", c.Station.Name, map[string]any{"enabled": r.Enabled})
	return rotationState(c)
}

// tryRotation tells where the tracks would be, before anybody turns anything on.
func tryRotation(c *Ctx) error {
	var r model.Rotation
	if err := c.Bind(&r); err != nil {
		return err
	}
	if err := core.CheckRotation(&r); err != nil {
		return err
	}
	return c.JSON(c.App.Engine(c.Station.ID).Rotating(r))
}

func moveTracks(c *Ctx) error {
	var in struct {
		MediaIDs []uint `json:"media_ids"`
		Group    int    `json:"group"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.MediaIDs) == 0 || len(in.MediaIDs) > 1000 {
		return bad("invalid_data")
	}
	e := c.App.Engine(c.Station.ID)
	if err := e.Move(c.DB, in.MediaIDs, in.Group); err != nil {
		return err
	}
	return rotationState(c)
}

func energyState(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	x := e.Current().Energy
	if core.CheckEnergy(&x) != nil {
		x.Days = core.FlatDays(50)
	}
	return c.JSON(struct {
		model.EnergyCurve
		Saved    bool                  `json:"saved"` // somebody has drawn it
		Measured core.Measured         `json:"measured"`
		Samples  [][]core.EnergySample `json:"samples"` // the calmest tracks, those in the middle, the most charged
	}{x, len(e.Current().Energy.Days) > 0, e.Measured(), e.EnergySamples(5, 50, 95)})
}

func saveEnergy(c *Ctx) error {
	var x model.EnergyCurve
	if err := c.Bind(&x); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).SaveEnergy(c.App, x); err != nil {
		return err
	}
	c.Audit("update", "energy_of_the_day", "", c.Station.Name, map[string]any{"enabled": x.Enabled})
	return energyState(c)
}

func energyPlayed(c *Ctx) error {
	day, err := time.ParseInLocation("2006-01-02", c.Q("day"), c.Loc())
	if err != nil {
		return bad("invalid_data")
	}
	return c.JSON(c.App.Engine(c.Station.ID).EnergyOf(day))
}

func listJoints(c *Ctx) error {
	from, err := time.Parse(time.RFC3339, c.Q("from"))
	if err != nil {
		return bad("invalid_data")
	}
	l, err := c.App.Engine(c.Station.ID).Joints(c.R.Context(), from, from.Add(time.Duration(max(c.QInt("minutes", 120, 720), 10))*time.Minute), c.Q("jingles") != "")
	if err != nil {
		return err
	}
	return c.JSON(l)
}

// hearJoint plays two tracks where they meet: as they will, or as somebody would like them to, when the three numbers are there.
func hearJoint(c *Ctx) error {
	h := core.JointAsk{From: uint(c.QInt("from", 0, 1<<31)), To: uint(c.QInt("to", 0, 1<<31)), Jingles: [2]bool{c.Q("from_jingle") != "", c.Q("to_jingle") != ""}, Mix: c.Q("mix") != "", Always: c.Q("always") != ""}
	if c.Q("out") != "" {
		h.Try = &model.Passage{}
		for k, v := range map[string]*float64{"out": &h.Try.Out, "in": &h.Try.In, "long": &h.Try.Long} {
			x, err := strconv.ParseFloat(c.Q(k), 64)
			if err != nil {
				return bad("invalid_data")
			}
			*v = x
		}
	}
	file, err := c.App.Engine(c.Station.ID).Hear(c.R.Context(), h)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "audio/mpeg")
	c.W.Header().Set("Cache-Control", "private, no-cache")
	http.ServeFile(c.W, c.R, file)
	return nil
}

func fixedJoints(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).FixedJoints()) }

// fixJoint keeps how two tracks go together. To hold whatever they meet it changes the tracks themselves, and that is for whoever
// takes care of the music.
func fixJoint(c *Ctx) error {
	var in struct {
		model.Passage
		Always bool `json:"always"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Always && !core.CanStation(c.User, c.Station.ID, "media") {
		return errDenied
	}
	if err := c.App.Engine(c.Station.ID).FixPassage(c.DB, in.Passage, in.Always); err != nil {
		return err
	}
	if in.Always {
		c.App.Bus.Publish(c.Station.ID, "media", nil, false)
	}
	return fixedJoints(c)
}

func freeJoint(c *Ctx) error {
	if err := c.App.Engine(c.Station.ID).FreePassage(c.DB, c.ID("id")); err != nil {
		return err
	}
	return fixedJoints(c)
}
