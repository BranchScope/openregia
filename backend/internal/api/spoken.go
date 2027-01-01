package api

import (
	"strings"

	"openregia/internal/core"
	"openregia/internal/model"
)

// spokenRoutes: what was said in the recordings and in the episodes, to look through it.
func (s *Server) spokenRoutes() {
	const base = station + "/words"

	s.handle("GET", base, "station:podcasts", "how_many_recordings_have_their_words", wordsWork)
	s.handle("POST", base, "station:podcasts", "write_down_what_is_said_in_all_the_recordings", writeWords)
	s.handle("GET", base+"/search", "station:podcasts", "search_what_was_said", searchWords)
}

func wordsWork(c *Ctx) error {
	w, err := c.App.WordsWork(c.Station.ID)
	if err != nil {
		return err
	}
	able, fast, precise := c.App.Hears()
	return c.JSON(map[string]any{"work": w, "able": able, "fast": fast, "precise": precise, "prefer_precise": core.Precise()})
}

func writeWords(c *Ctx) error {
	var in model.WordsHunt
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !oneOf(in.Mode, "", core.DoublesOnce, core.DoublesAlways) {
		return bad("invalid_data")
	}
	if able, _, _ := c.App.Hears(); !able && in.Mode != "" {
		return bad("this_installation_cannot_recognize_speech")
	}
	if err := c.App.WriteWords(c.Station.ID, in); err != nil {
		return err
	}
	return c.OK()
}

func searchWords(c *Ctx) error {
	q := strings.TrimSpace(c.Q("q"))
	if len(q) > 300 {
		return bad("the_text_is_too_long")
	}
	r, err := c.App.FindWords(c.R.Context(), c.Station.ID, q, c.QInt("offset", 0, 1<<30), c.QInt("limit", 30, 100))
	if err != nil {
		return err
	}
	return c.JSON(r)
}

// spokenState is what a page needs to show the words of something, or to ask for them.
func (c *Ctx) spokenState(t *core.Transcript, now core.Listening, about map[string]any) error {
	able, fast, precise := c.App.Hears()
	return c.JSON(map[string]any{"state": now, "transcript": t, "able": able, "fast": fast, "precise": precise, "prefer_precise": core.Precise(), "recording": about})
}

func episodeTranscript(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	t, now := c.App.EpisodeWords(e)
	return c.spokenState(t, now, map[string]any{"id": e.ID, "start": e.CreatedAt, "host": e.Title, "here": e.MediaPath != "" || e.MediaID != nil})
}

func writeEpisodeTranscript(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	var in struct {
		Precise bool `json:"precise"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.ListenToEpisode(p, e, in.Precise); err != nil {
		return err
	}
	return c.OK()
}
