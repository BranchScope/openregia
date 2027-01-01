package api

import (
	"io"
	"net/http"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

func (s *Server) alexaRoutes() {
	base := station + "/alexa"
	s.handle("GET", base, "station:webhooks", "the_alexa_skill_of_the_station", alexaState)
	s.handle("PUT", base, "station:webhooks", "change_the_alexa_skill", saveAlexa)
	s.handle("POST", base+"/try", "station:webhooks", "check_that_amazon_can_reach_it", tryAlexa)
	s.handle("GET", base+"/package", "station:webhooks", "the_alexa_skill_ready_to_publish", alexaPackage)
}

func alexaState(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	st := e.Station()
	x := st.Alexa
	if x.Locale == "" {
		x.Locale = core.AlexaLanguage(c.App.Settings().Locale)
	}
	if x.Name == "" {
		x.Name = core.AlexaGuess(st.Name, x.Locale)
	}
	out := struct {
		model.Alexa
		Saved     bool            `json:"saved"` // the name was chosen, not only proposed
		Languages []string        `json:"languages"`
		Address   string          `json:"address"`
		Secure    bool            `json:"secure"` // that address is one Amazon accepts
		Stream    string          `json:"stream"`
		Texts     core.AlexaTexts `json:"texts"`
		Call      core.AlexaCall  `json:"call"`
	}{x, st.Alexa.Name != "", core.AlexaLanguages(), e.AlexaURL(), core.AlexaCanOpen(e.AlexaURL()), e.AlexaStream(), e.AlexaTexts(x), c.App.LastAlexa(st.ID)}
	return c.JSON(out)
}

func saveAlexa(c *Ctx) error {
	x := c.Station.Alexa
	if err := c.Bind(&x); err != nil {
		return err
	}
	if err := c.App.Engine(c.Station.ID).SaveAlexa(c.DB, x); err != nil {
		return err
	}
	c.Audit("update", "alexa_skill", "", c.Station.Name, nil)
	return alexaState(c)
}

func tryAlexa(c *Ctx) error {
	if err := c.App.Engine(c.Station.ID).TryAlexa(c.R.Context()); err != nil {
		return err
	}
	return c.OK()
}

func alexaPackage(c *Ctx) error {
	b, err := c.App.Engine(c.Station.ID).AlexaPackage()
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "application/zip")
	c.W.Header().Set("Content-Disposition", contentDisposition("alexa-"+c.Station.ShortName+".zip"))
	_, err = c.W.Write(b)
	return err
}

// alexa is where Amazon asks what to do. What it did not sign gets a 400, as its rules want.
func (s *Server) alexa(c *Ctx) error {
	c.W.Header().Set("X-OpenRegia", c.App.Who()) // so the check knows that we answered
	if !c.Station.Alexa.Enabled {
		return errNotFound
	}
	if !s.limit.Allow("alexa|"+c.Net(), 1200, time.Minute) {
		return errSlow
	}
	b, err := io.ReadAll(http.MaxBytesReader(c.W, c.R.Body, 64<<10))
	if err != nil {
		return &Error{400, err, ""}
	}
	r, err := c.App.Engine(c.Station.ID).AskAlexa(c.R.Context(), c.R.Header, b, func() bool { return s.limit.Allow("alexa-certificate|"+c.Net(), 10, time.Minute) })
	if err != nil {
		return &Error{400, err, ""}
	}
	return c.JSON(r)
}

func alexaPicture(c *Ctx) error {
	if !c.Station.Alexa.Enabled {
		return errNotFound
	}
	b, err := c.App.Engine(c.Station.ID).AlexaPicture(c.R.PathValue("file"))
	if err != nil {
		return err
	}
	if b == nil {
		return errNotFound
	}
	c.W.Header().Set("Content-Type", "image/png")
	c.W.Header().Set("Cache-Control", "public, max-age=86400")
	_, err = c.W.Write(b)
	return err
}
