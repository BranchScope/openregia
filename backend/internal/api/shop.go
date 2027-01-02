package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// The places where the radio plays on a tablet, and what is said only there.

var shopPlaces = resource[model.ShopPlace]{
	path: "shops", perm: "profile", class: "shop_place", name: func(p *model.ShopPlace) string { return p.Name },
	defaults: func(c *Ctx, p *model.ShopPlace) { p.Hours, p.Silent = []model.ShopHours{}, 15 },
	check: func(c *Ctx, old, p *model.ShopPlace) error {
		if old == nil { // it is of no use without its link
			p.Key = core.Token(18)
			p.Hash = core.HashToken(p.Key)
		}
		return asBad(core.CheckShop(p))
	},
	after: func(c *Ctx, old, v *model.ShopPlace) { c.App.ShopsChanged() },
	show: func(c *Ctx, l []*model.ShopPlace) {
		e, may := c.App.Engine(c.Station.ID), c.User != nil && core.CanStation(c.User, c.Station.ID, "profile")
		for _, p := range l {
			if p.Now = e.ShopNow(p, time.Now()); may {
				p.Link = e.ShopURL(p)
			}
		}
	},
}

var shopSays = resource[model.ShopSay]{
	path: "shop-announcements", perm: "profile", class: "shop_say", name: func(s *model.ShopSay) string { return s.Name },
	defaults: func(c *Ctx, s *model.ShopSay) {
		s.IsEnabled, s.What, s.Speed, s.Days, s.At, s.Places = true, "text", 1, []int{}, []int{}, []uint{}
	},
	check: func(c *Ctx, old, s *model.ShopSay) error { return asBad(c.App.Engine(c.Station.ID).CheckShopSay(s)) },
}

func asBad(err error) error {
	if err == nil {
		return nil
	}
	return &Error{400, err, ""}
}

func (s *Server) shopRoutes() {
	register(s, shopPlaces)
	register(s, shopSays)
	link := func(on bool) Handler {
		return func(c *Ctx) error {
			p, err := shopPlaces.find(c)
			if err != nil {
				return err
			}
			if err := c.App.ShopLink(p, on); err != nil {
				return err
			}
			c.Audit("update", "shop_place", p.ID, p.Name, nil)
			return shopPlaces.answer(c, p)
		}
	}
	s.handle("POST", station+"/shops/{id}/link", "station:profile", "a_new_link_for_the_tablet_of_a_place", link(true))
	s.handle("DELETE", station+"/shops/{id}/link", "station:profile", "close_the_link_of_a_place", link(false))
	s.handle("POST", station+"/shop-announcements/listen", "station:profile", "hear_what_is_said_in_a_place", func(c *Ctx) error {
		in := model.ShopSay{What: "text", Speed: 1, Every: 60, Name: "-"}
		if err := c.Bind(&in); err != nil {
			return err
		}
		in.Name, in.Places = "-", nil
		e := c.App.Engine(c.Station.ID)
		if err := e.CheckShopSay(&in); err != nil {
			return asBad(err)
		}
		ctx, cancel := context.WithTimeout(c.R.Context(), 3*time.Minute) // the first time the voice has to be downloaded
		defer cancel()
		file, err := e.ShopHear(ctx, &in, &model.ShopPlace{Name: clip(c.Q("place"), 80)}, time.Now())
		if err != nil {
			return asBad(err)
		}
		return sendShopSound(c, file, "no-store")
	})
}

func sendShopSound(c *Ctx, file, keep string) error {
	c.W.Header().Set("Content-Type", "audio/mpeg")
	c.W.Header().Set("Cache-Control", keep)
	http.ServeFile(c.W, c.R, file)
	return nil
}

func (s *Server) publicShops(pub func(method, sub, summary string, open bool, fn Handler)) {
	place := func(fn func(c *Ctx, e *core.Engine, p *model.ShopPlace) error) Handler {
		return func(c *Ctx) error {
			if !s.limit.Allow("place|"+c.Net(), 300, time.Minute) { // a shopping center may have many behind one address
				return errSlow
			}
			p := c.App.ShopOf(c.Station.ID, c.R.PathValue("key"))
			if p == nil || !c.Station.IsEnabled {
				return errNotFound
			}
			c.W.Header().Set("X-Robots-Tag", "noindex")
			return fn(c, c.App.Engine(c.Station.ID), p)
		}
	}
	see := func(c *Ctx, e *core.Engine, p *model.ShopPlace) error {
		x, err := e.ShopPlan(p, time.Now())
		if err != nil {
			return err
		}
		c.W.Header().Set("Cache-Control", "no-store")
		np := e.NowPlaying()
		streams := []map[string]any{}
		for _, m := range np.Mounts {
			if m.Kind == "mount" {
				streams = append(streams, map[string]any{"url": m.URL, "format": m.Format, "default": m.IsDefault})
			}
		}
		out := map[string]any{"station": c.Station.Name, "branding": publicBranding(c.Station), "plan": x, "online": np.Online, "streams": streams, "song": nil, "standby": c.App.StandbyAddress()}
		if np.Live.Active {
			out["song"] = map[string]string{"title": np.Live.Streamer, "artist": ""}
		} else if np.Now != nil {
			out["song"] = map[string]string{"title": np.Now.Title, "artist": np.Now.Artist}
		}
		return c.JSON(out)
	}
	pub("GET", "/place/{key}", "what_the_tablet_of_a_place_has_to_do", true, place(see))
	pub("POST", "/place/{key}", "how_the_tablet_of_a_place_is_doing", true, place(func(c *Ctx, e *core.Engine, p *model.ShopPlace) error {
		r := core.ShopReport{Volume: -1}
		if err := c.Bind(&r); err != nil {
			return err
		}
		c.App.ShopSays(p, r)
		return see(c, e, p)
	}))
	pub("GET", "/place/{key}/say/{id}", "what_is_said_in_a_place", true, place(func(c *Ctx, e *core.Engine, p *model.ShopPlace) error {
		at, _ := strconv.ParseInt(c.Q("at"), 10, 64)
		ctx, cancel := context.WithTimeout(c.R.Context(), time.Minute)
		defer cancel()
		file, err := e.ShopSound(ctx, p, c.ID("id"), time.UnixMilli(at), time.Now())
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) && c.R.Context().Err() == nil { // why is for the station, not for who has the link
				slog.Warn("an announcement of a place could not be made", "station", c.Station.ID, "place", p.ID, "error", err)
			}
			return errNotFound
		}
		return sendShopSound(c, file, "private, max-age=86400")
	}))
	pub("GET", "/place/{key}/manifest.webmanifest", "manifest_to_install_the_page", true, place(func(c *Ctx, e *core.Engine, p *model.ShopPlace) error {
		st := c.Station
		typ := "image/svg+xml"
		if st.Branding.Logo != "" {
			typ = "image/png"
		}
		at := "/" + st.ShortName + "/place/" + c.R.PathValue("key")
		c.W.Header().Set("Content-Type", "application/manifest+json")
		m := app(st.Name, at, at, "/api/public/"+st.ShortName+"/branding/logo?v="+st.Branding.Logo, typ, st)
		m["name"], m["display"] = p.Name+", "+st.Name, "fullscreen"
		return c.JSON(m)
	}))
}
