package api

import (
	"fmt"
	"math"
	"time"

	"openregia/internal/core"
)

func togetherOn(c *Ctx) bool { return c.Station.EnableTogether && c.Station.EnableHLS }

// together is asked every few seconds by each device.
func (s *Server) together(c *Ctx) error {
	var in struct {
		Code   string  `json:"code"`
		Device string  `json:"device"`
		Ready  float64 `json:"ready"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !togetherOn(c) || !core.TogetherCode.MatchString(in.Code) || !core.TogetherCode.MatchString(in.Device) || math.IsNaN(in.Ready) || math.IsInf(in.Ready, 0) {
		return errNotFound
	}
	if !s.limit.Allow("together|"+c.Net(), 600, time.Minute) {
		return errSlow
	}
	r := c.App.Together(c.Station, in.Code, in.Device, in.Ready)
	if r == nil {
		return errNotFound
	}
	return c.JSON(r)
}

// serverClock is asked several times in a row: the fastest answer says how far the clock of a device is from ours.
func (s *Server) serverClock(c *Ctx) error {
	if !togetherOn(c) {
		return errNotFound
	}
	if !s.limit.Allow("clock|"+c.Net(), 1200, time.Minute) {
		return errSlow
	}
	c.W.Header().Set("Cache-Control", "no-store")
	c.W.Header().Set("Content-Type", "text/plain")
	_, err := fmt.Fprintf(c.W, "%.3f", float64(time.Now().UnixMicro())/1000)
	return err
}

// togetherLink is the link of a room, and the picture of it for the camera of a phone.
func (s *Server) togetherLink(c *Ctx) error {
	if !togetherOn(c) || !core.TogetherCode.MatchString(c.Q("code")) {
		return errNotFound
	}
	if !s.limit.Allow("together-link|"+c.Net(), 60, time.Minute) {
		return errSlow
	}
	scheme := "http://"
	if c.App.Secure(c.R) {
		scheme = "https://"
	}
	link := scheme + c.R.Host + "/" + c.Station.ShortName + "/together?with=" + c.Q("code")
	img, err := squareOf(link)
	if err != nil {
		return err
	}
	return c.JSON(map[string]string{"link": link, "image": img})
}
