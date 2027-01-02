package api

import (
	"cmp"
	"errors"
	"image/color"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
	"openregia/internal/video"
)

// The "on air" light: the broker of a smart home, and the keys that do one thing each. See core/home.go.

const maxDeckKeys = 64

func (s *Server) homeRoutes() {
	s.handle("GET", station+"/home", "station:webhooks", "the_smart_home_of_the_station", showHome)
	s.handle("PUT", station+"/home", "station:webhooks", "connect_the_station_to_a_smart_home", saveHome)
	register(s, deckKeys)
	s.handle("POST", station+"/keys/{id}/again", "station:webhooks", "another_address_for_a_key", func(c *Ctx) error {
		k, err := deckKeys.find(c)
		if err == nil {
			err = c.lasting("webhooks")
		}
		if err != nil {
			return err
		}
		k.Key = core.Token(24)
		k.Hash = core.HashToken(k.Key)
		if err := c.DB.Model(k).Select("key", "hash").Updates(k).Error; err != nil {
			return err
		}
		c.Audit("update", "key_of_a_keypad", k.ID, k.Name, nil)
		return c.JSON(k)
	})
	// Who has the address needs nothing else: programs for keypads can open an address, and not much more.
	s.handle("GET", "/api/key/{key}", "public", "press_a_key", s.pressKey)
	s.handle("POST", "/api/key/{key}", "public", "press_a_key", s.pressKey)
	s.handle("GET", "/api/key/{key}/state", "public", "how_a_key_is_now", s.keyState)
	s.handle("GET", "/api/key/{key}/picture.png", "public", "the_picture_of_a_key", s.keyPicture)
}

func homeOf(c *Ctx) (*model.SmartHome, error) {
	h := &model.SmartHome{StationID: c.Station.ID, Buttons: true, Topic: "openregia/" + c.Station.ShortName}
	err := c.DB.Where("station_id = ?", c.Station.ID).First(h).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = nil
	}
	return h, err
}

func showHome(c *Ctx) error {
	h, err := homeOf(c)
	if err != nil {
		return err
	}
	if h.Password != "" {
		h.Password = hidden
	}
	return c.JSON(struct {
		*model.SmartHome
		State core.HomeState `json:"state"`
	}{h, c.App.Engine(c.Station.ID).HomeState()})
}

func saveHome(c *Ctx) error {
	old, err := homeOf(c)
	if err != nil {
		return err
	}
	h := *old
	if err := c.Bind(&h); err != nil {
		return err
	}
	h.ID, h.StationID = old.ID, c.Station.ID
	if h.Password == hidden {
		if h.Password = old.Password; h.Address != old.Address && old.Password != "" && !vault.Locked(old.Password) {
			return bad("type_the_secret_again")
		}
	}
	if h.IsEnabled && h.Buttons && !(old.IsEnabled && old.Buttons) && !core.CanStation(c.User, c.Station.ID, "broadcast") { // they would do from home what they cannot do here
		return errDenied
	}
	if err := c.App.CheckHome(&h); err != nil {
		return err
	}
	if h.IsEnabled && h.Address == "" {
		return bad("write_the_address_of_the_broker")
	}
	if err := c.DB.Save(&h).Error; err != nil {
		return err
	}
	c.Audit("update", "settings", "", i18n.Note("smart_home"), nil)
	c.App.TendHomes()
	return showHome(c)
}

var deckKeys = resource[model.DeckKey]{
	path: "keys", perm: "webhooks", class: "key_of_a_keypad", name: func(k *model.DeckKey) string { return k.Name },
	defaults: func(_ *Ctx, k *model.DeckKey) { k.Do = "mic" },
	check: func(c *Ctx, old, k *model.DeckKey) error {
		if old == nil {
			if err := c.lasting("webhooks"); err != nil {
				return err
			}
			var n int64
			if c.DB.Model(&model.DeckKey{}).Where("station_id = ?", c.Station.ID).Count(&n); n >= maxDeckKeys {
				return bad("there_are_already_n_keys", "n", maxDeckKeys)
			}
			k.Key, k.UsedAt = core.Token(24), nil
			k.Hash = core.HashToken(k.Key)
		} else {
			k.Key, k.Hash, k.UsedAt = old.Key, old.Hash, old.UsedAt
		}
		need, ok := map[string]string{"mic": "studio", "pad": "studio", "skip": "broadcast", "automation": "webhooks", "light": "view", "listeners": "view"}[k.Do]
		if !ok {
			return bad("choose_what_the_key_does")
		}
		if (old == nil || old.Do != k.Do) && !core.CanStation(c.User, c.Station.ID, need) {
			return errDenied
		}
		var there any
		name := ""
		switch k.Do {
		case "pad":
			var p model.Pad
			if c.DB.Preload("Media").Where("station_id = ?", c.Station.ID).First(&p, k.Target).Error == nil {
				there, name = p, core.PadName(&p)
			}
		case "automation":
			var x model.Automation
			if c.DB.Where("station_id = ?", c.Station.ID).First(&x, k.Target).Error == nil {
				there, name = x, x.Name
			}
		default:
			there, k.Target, name = true, 0, c.App.T(map[string]string{"mic": "home_microphone", "skip": "home_skip", "light": "home_on_air", "listeners": "home_listeners"}[k.Do])
		}
		if there == nil {
			return bad("choose_what_the_key_does")
		}
		k.Name = cmp.Or(core.Clip(core.OneLine(k.Name), 40), core.Clip(name, 40))
		return nil
	},
	hide: func(k *model.DeckKey) { k.Key = "" },
}

// keyOf finds a key by its address.
func (s *Server) keyOf(c *Ctx) (*model.DeckKey, error) {
	if !s.limit.Allow("key|"+c.Net(), 1200, time.Minute) { // a whole keypad that looks at its pictures every second
		return nil, errSlow
	}
	var k model.DeckKey
	key := c.R.PathValue("key")
	if len(key) < 20 || s.app.DB.Where("hash = ?", core.HashToken(key)).Limit(1).Find(&k).RowsAffected == 0 {
		if !s.limit.Allow("no-key|"+c.Net(), 30, time.Minute) {
			return nil, errSlow
		}
		return nil, errNotFound
	}
	c.W.Header().Set("Cache-Control", "no-store")
	c.W.Header().Set("Referrer-Policy", "no-referrer")
	return &k, nil
}

func (s *Server) pressKey(c *Ctx) error {
	k, err := s.keyOf(c)
	if err != nil {
		return err
	}
	if c.R.Header.Get("Sec-Purpose") != "" || c.R.Header.Get("Purpose") != "" { // a browser that guesses what will be opened next
		return bad("invalid_data")
	}
	if !s.limit.Allow("press|"+itoa(k.ID), 60, time.Minute) {
		return errSlow
	}
	if err := s.app.Engine(k.StationID).Press(k.Do, k.Target, k.Now); err != nil {
		return err
	}
	if k.UsedAt == nil || time.Since(*k.UsedAt) > time.Minute {
		s.app.DB.Model(k).Update("used_at", time.Now())
	}
	return c.JSON(s.faceOf(k))
}

func (s *Server) keyState(c *Ctx) error {
	k, err := s.keyOf(c)
	if err != nil {
		return err
	}
	return c.JSON(s.faceOf(k))
}

func (s *Server) keyPicture(c *Ctx) error {
	k, err := s.keyOf(c)
	if err != nil {
		return err
	}
	f := s.faceOf(k)
	tag := `"` + core.HashToken(f.Color + "|" + f.Name + "|" + f.Text)[:16] + `"`
	c.W.Header().Set("Cache-Control", "no-cache")
	c.W.Header().Set("ETag", tag)
	if c.R.Header.Get("If-None-Match") == tag {
		c.W.WriteHeader(http.StatusNotModified)
		return nil
	}
	n, _ := strconv.ParseUint(strings.TrimPrefix(f.Color, "#"), 16, 32)
	c.W.Header().Set("Content-Type", "image/png")
	_, err = c.W.Write(video.Key(color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}, f.Name, f.Text))
	return err
}

// keyFace is what a key shows.
type keyFace struct {
	Name  string `json:"name"`
	Do    string `json:"do"`
	On    bool   `json:"on"`
	Text  string `json:"text"`
	Color string `json:"color"`
}

const (
	keyRed  = "#c9281e"
	keyDark = "#26302f"
	keyTeal = "#2f6f73"
)

func (s *Server) faceOf(k *model.DeckKey) keyFace {
	e, word := s.app.Engine(k.StationID), s.app.T
	f := keyFace{Name: k.Name, Do: k.Do, Color: keyDark}
	switch k.Do {
	case "mic":
		if f.On = e.MicOpen(); f.On {
			f.Color, f.Text = keyRed, word("key_open")
		} else {
			f.Text = word("key_closed")
		}
	case "light":
		switch np := e.NowPlaying(); {
		case np.Live.Active:
			f.On, f.Color, f.Text = true, keyRed, word("key_live")
		case np.Online:
			f.Color, f.Text = keyTeal, word("key_music")
		default:
			f.Text = word("key_off")
		}
	case "listeners":
		np := e.NowPlaying()
		f.On, f.Name, f.Text = np.Listeners.Total > 0, strconv.Itoa(np.Listeners.Total), k.Name
	case "skip":
		f.On, f.Color = !e.NowPlaying().Live.Active, keyTeal
	case "pad":
		var p model.Pad
		if f.Color = keyTeal; s.app.DB.Where("station_id = ?", k.StationID).Limit(1).Find(&p, k.Target).RowsAffected > 0 {
			f.On, f.Color = true, p.Color
		}
	case "automation":
		f.On, f.Color = true, keyTeal
	}
	return f
}
