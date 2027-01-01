package api

import "openregia/internal/model"

// cleanRoutes: the copy of a recording with a better sound.
func (s *Server) cleanRoutes() {
	const at = station + "/broadcasts/{id}/clean"
	s.handle("GET", at, "station:streamers", "the_cleaned_copy_of_a_recording", getClean)
	s.handle("POST", at, "station:streamers", "make_the_cleaned_copy_of_a_recording", cleanRecording)
	s.handle("PUT", at, "station:streamers", "choose_between_a_recording_and_its_cleaned_copy", useClean)
	s.handle("DELETE", at, "station:streamers", "delete_the_cleaned_copy_of_a_recording", forgetClean)
}

func getClean(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"state": c.App.CleaningOf(l), "ready": l.CleanPath != "", "way": l.CleanWay, "size": l.CleanSize, "used": l.CleanUsed, "voices": l.VoicesPath != "", "episode": l.EpisodeID})
}

func cleanRecording(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	if l.EndedAt == nil {
		return bad("wait_for_the_end_of_the_show")
	}
	if err := c.App.CleanRecording(l); err != nil {
		return err
	}
	c.Audit("create", "recording", l.ID, showName(c, l), nil)
	return c.OK()
}

func useClean(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	var in struct {
		Used bool `json:"used"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.UseClean(l, in.Used); err != nil {
		return err
	}
	c.Audit("edit", "recording", l.ID, showName(c, l), map[string]any{"clean_used": in.Used})
	return c.OK()
}

func forgetClean(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	if err := forgetCleanOf(c, l); err != nil {
		return err
	}
	c.Audit("delete", "recording", l.ID, showName(c, l), nil)
	return c.OK()
}

func forgetCleanOf(c *Ctx, l *model.LiveSession) error {
	if s := c.App.EditOf(l.ID).Status; l.CleanUsed && (s == "waiting" || s == "working") {
		return bad("wait_until_the_file_is_ready")
	}
	return c.App.ForgetClean(c.Station, l)
}
