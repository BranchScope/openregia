package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"openregia/internal/core"
)

// The page with what the directories of stations ask, and what is public of it.

func (s *Server) foundRoutes() {
	base := station + "/found"
	s.handle("GET", base, "station:profile", "what_the_directories_of_stations_ask", foundCard)
	s.handle("PUT", base, "station:profile", "change_what_the_directories_ask", saveFound)
	s.handle("GET", base+"/logo", "station:profile", "the_logo_in_the_size_a_directory_asks", func(c *Ctx) error {
		b, err := c.App.Engine(c.Station.ID).FoundLogo(c.Q("size"), c.Q("clear") != "")
		if err != nil {
			return err
		}
		if b == nil {
			return errNotFound
		}
		name := c.Station.ShortName + "-" + c.Q("size")
		if c.Q("clear") != "" {
			name += "-clear"
		}
		c.W.Header().Set("Content-Type", "image/png")
		c.W.Header().Set("Content-Disposition", contentDisposition(name+".png"))
		_, err = c.W.Write(b)
		return err
	})
	s.handle("POST", base+"/check", "station:profile", "look_for_the_station_in_the_open_directory", func(c *Ctx) error {
		var in struct {
			Name string `json:"name"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !s.limit.Allow("directory", 10, time.Minute) { // it is free, and of everybody
			return errSlow
		}
		ctx, cancel := context.WithTimeout(c.R.Context(), 25*time.Second)
		defer cancel()
		x, err := c.App.Engine(c.Station.ID).AskDirectory(ctx, in.Name)
		if err != nil {
			return err
		}
		return c.JSON(x)
	})
	s.mux.HandleFunc("GET "+core.CarPath, func(w http.ResponseWriter, r *http.Request) {
		if !s.limit.Allow("cars|"+core.NetOf(s.app.ClientIP(r)), 60, time.Minute) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		b, err := s.app.CarFile(time.Now())
		if err != nil || b == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = w.Write(b)
	})
}

func foundCard(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).FoundCard()) }

func saveFound(c *Ctx) error {
	old := c.Station.Found
	x := old
	x.Languages, x.Genres, x.Sent, x.Waves = nil, nil, nil, nil // what comes takes the place of what was there, and does not mix with it
	if err := c.Bind(&x); err != nil {
		return err
	}
	if x.Languages == nil {
		x.Languages = old.Languages
	}
	if x.Genres == nil {
		x.Genres = old.Genres
	}
	if x.Sent == nil {
		x.Sent = old.Sent
	}
	if x.Waves == nil {
		x.Waves = old.Waves
	}
	if err := c.App.Engine(c.Station.ID).SaveFound(c.DB, x); err != nil {
		return err
	}
	c.Audit("update", "directories", "", c.Station.Name, nil)
	return foundCard(c)
}

// publicLogo is the logo on its color, in the sizes of the cars and of the directories.
func publicLogo(c *Ctx) error {
	size, ok := strings.CutSuffix(c.R.PathValue("size"), ".png")
	if !ok || !c.Station.EnablePublicPage && !c.Station.Found.Cars && !c.Station.Found.Tell {
		return errNotFound
	}
	b, err := c.App.Engine(c.Station.ID).FoundLogo(size, false)
	if err != nil {
		return err
	}
	if b == nil {
		return errNotFound
	}
	c.W.Header().Set("Content-Type", "image/png")
	c.W.Header().Set("Cache-Control", "public, max-age=86400")
	c.W.Header().Set("Access-Control-Allow-Origin", "*")
	_, err = c.W.Write(b)
	return err
}
