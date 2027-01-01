package api

import (
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// The phone number of a station: what the VoIP provider gave, and whether it works.

type phoneAnswer struct {
	model.PhoneLine
	Set   bool   `json:"set"` // a password is saved
	Up    bool   `json:"up"`
	Error string `json:"error"`
	Code  int    `json:"code"`
	Ready bool   `json:"ready"` // this server can talk with the browser of the host, without which nobody can be put on air
}

func phoneOf(c *Ctx) model.PhoneLine {
	p := model.PhoneLine{StationID: c.Station.ID, Transport: "udp", Blocked: []string{}}
	c.DB.Where("station_id = ?", c.Station.ID).First(&p)
	return p
}

func showPhone(c *Ctx) error { return phoneSays(c, phoneOf(c)) }

func phoneSays(c *Ctx, p model.PhoneLine) error {
	s := c.App.PhoneState(c.Station.ID)
	out := phoneAnswer{PhoneLine: p, Set: p.Password != "" && !vault.Locked(p.Password), Up: s.Up, Error: s.Error, Code: s.Code, Ready: c.App.RTC != nil}
	out.Password = ""
	return c.JSON(out)
}

var hostName = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func (s *Server) savePhone(c *Ctx) error {
	p := phoneOf(c)
	old := p
	b, err := readBody(c)
	if err != nil {
		return err
	}
	if err := patch(&p, b); err != nil {
		return err
	}
	p.ID, p.StationID = old.ID, old.StationID
	p.Number, p.Server = core.Clip(core.OneLine(p.Number), 40), strings.ToLower(strings.TrimSpace(p.Server))
	for _, x := range []string{"sips:", "sip:"} {
		p.Server = strings.TrimPrefix(p.Server, x)
	}
	p.User, p.Login = core.Clip(core.OneLine(p.User), 80), core.Clip(core.OneLine(p.Login), 80)
	if u, h, ok := strings.Cut(p.User, "@"); ok { // some write it as an address
		p.User = u
		if p.Server == "" {
			p.Server = strings.ToLower(h)
		}
	}
	if p.Password == "" && (old.Server == "" || sameHost("sip://"+p.Server, "sip://"+old.Server)) {
		p.Password = old.Password
	} else if p.Password == "" && old.Password != "" && p.Server != "" { // it would go to whoever is at the new address
		return bad("type_the_secret_again")
	}
	p.Blocked = core.Numbers(p.Blocked)
	if !slices.Contains([]string{"udp", "tcp", "tls"}, p.Transport) {
		return bad("invalid_address")
	}
	if p.IsEnabled || p.Server != "" {
		h := p.Server
		if x, port, err := net.SplitHostPort(h); err == nil {
			h = x
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				return bad("invalid_address")
			}
		}
		if ip, err := netip.ParseAddr(strings.Trim(h, "[]")); err != nil && !hostName.MatchString(h) {
			return bad("invalid_address")
		} else if err == nil {
			if err := c.App.CheckAddress("http://" + net.JoinHostPort(ip.String(), "5060")); err != nil {
				return err
			}
		}
	}
	if p.IsEnabled && (p.User == "" || strings.ContainsAny(p.User, " <>\";:/")) {
		return bad("write_the_user_of_the_phone_number")
	}
	if p.IsEnabled && (p.Password == "" || vault.Locked(p.Password)) {
		return bad("write_the_password_of_the_phone_number")
	}
	if err := c.DB.Save(&p).Error; err != nil {
		return err
	}
	c.Audit("update", "phone", p.ID, p.Number, nil)
	c.App.TendPhones()
	if p.IsEnabled {
		c.App.WaitPhone(c.Station.ID)
	}
	s.rooms.phones(c.Station.ID)
	return phoneSays(c, p)
}
