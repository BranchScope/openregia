package api

import (
	"strings"

	"openregia/internal/core"
	"openregia/internal/model"
)

type experimentRow struct {
	*model.Experiment
	Answer *core.TrialAnswer `json:"answer"`
}

func (s *Server) experimentRoutes(base string) {
	s.handle("GET", base+"/experiments", "station:reports", "the_experiments_and_what_they_say", listExperiments)
	s.handle("GET", base+"/experiments/things", "station:playlists", "what_an_experiment_can_compare", experimentThings)
	s.handle("POST", base+"/experiments", "station:playlists", "start_an_experiment_at_midnight", startExperiment)
	s.handle("POST", base+"/experiments/{x}/stop", "station:playlists", "stop_an_experiment", stopExperiment)
	s.handle("DELETE", base+"/experiments/{x}", "station:playlists", "delete_an_experiment", deleteExperiment)
}

func listExperiments(c *Ctx) error {
	var l []model.Experiment
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("id DESC").Limit(100).Find(&l).Error; err != nil {
		return err
	}
	e, rows := c.App.Engine(c.Station.ID), make([]experimentRow, len(l))
	for i := range l {
		if l[i].State == "running" {
			if err := e.Measure(&l[i]); err != nil {
				return err
			}
		}
		rows[i] = experimentRow{&l[i], core.Judge(&l[i])}
	}
	return c.JSON(map[string]any{"off": c.App.Settings().AnalyticsLevel == "none", "rows": rows})
}

// experimentThings are the clocks, the playlists and the jingles to choose from.
func experimentThings(c *Ctx) error {
	type thing struct {
		ID    uint   `json:"id"`
		Name  string `json:"name"`
		Of    string `json:"of,omitempty"` // the playlist of a jingle
		On    bool   `json:"on"`
		Hours int    `json:"hours,omitempty"`
	}
	clocks, playlists, jingles := []thing{}, []thing{}, []thing{}
	var cs []model.Clock
	if err := c.DB.Where("station_id = ?", c.Station.ID).Order("name, id").Find(&cs).Error; err != nil {
		return err
	}
	for _, x := range cs {
		clocks = append(clocks, thing{ID: x.ID, Name: x.Name, On: x.IsEnabled, Hours: len(x.Hours)})
	}
	if err := c.DB.Raw(`SELECT id, name, is_enabled AS on FROM playlists WHERE station_id = ? AND NOT (source = ? AND remote_type <> 'playlist') ORDER BY name, id`, c.Station.ID, model.SourceRemote).Scan(&playlists).Error; err != nil {
		return err
	}
	if err := c.DB.Raw(`SELECT DISTINCT ON (m.title, m.id) m.id, m.title AS name, p.name AS of, p.is_enabled AS on FROM playlist_media x JOIN playlists p ON p.id = x.playlist_id JOIN media m ON m.id = x.media_id
		WHERE p.station_id = ? AND p.is_jingle ORDER BY m.title, m.id, p.is_enabled DESC LIMIT 1000`, c.Station.ID).Scan(&jingles).Error; err != nil {
		return err
	}
	return c.JSON(map[string]any{"clock": clocks, "playlist": playlists, "jingle": jingles})
}

func startExperiment(c *Ctx) error {
	var in struct {
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		A     uint   `json:"a"`
		B     uint   `json:"b"`
		Weeks int    `json:"weeks"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	x := model.Experiment{Name: strings.TrimSpace(in.Name), Swap: model.Swap{Kind: in.Kind, A: in.A, B: in.B, Days: max(0, min(in.Weeks, 9)) * 7}}
	if x.Name == "" || len([]rune(x.Name)) > 80 {
		return bad("give_the_experiment_a_name")
	}
	if err := c.App.StartExperiment(c.Station, &x); err != nil {
		return err
	}
	c.Audit("create", "experiment", x.ID, x.Name, map[string]any{"a": x.AName, "b": x.BName, "days": x.Swap.Days})
	return listExperiments(c)
}

func (c *Ctx) experiment() (*model.Experiment, error) {
	var x model.Experiment
	err := c.DB.Where("station_id = ?", c.Station.ID).First(&x, c.ID("x")).Error
	return &x, err
}

func stopExperiment(c *Ctx) error {
	x, err := c.experiment()
	if err != nil {
		return err
	}
	if x.State == "running" {
		if err := c.App.Engine(c.Station.ID).Measure(x); err != nil {
			return err
		}
		if err := c.App.EndExperiment(x, "stopped"); err != nil {
			return err
		}
		c.Audit("update", "experiment", x.ID, x.Name, map[string]any{"state": "stopped"})
	}
	return listExperiments(c)
}

func deleteExperiment(c *Ctx) error {
	x, err := c.experiment()
	if err != nil {
		return err
	}
	if err := c.App.EndExperiment(x, "stopped"); err != nil {
		return err
	}
	if err := c.DB.Delete(x).Error; err != nil {
		return err
	}
	c.Audit("delete", "experiment", x.ID, x.Name, nil)
	return listExperiments(c)
}
