package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

func (s *Server) standbyRoutes() {
	// ------------------------------------------------ for the standby server, with its key
	peer := func(method, p, summary string, h Handler) {
		s.handle(method, "/api/standby/"+p, "public", summary, func(c *Ctx) error {
			if !c.App.StandbyKey(c.R.Header.Get("X-Standby-Key")) {
				return &Error{403, i18n.Err("the_key_of_the_standby_server"), ""}
			}
			return h(c)
		})
	}
	peer("POST", "hello", "The standby server says it is there", standbyHello)
	peer("GET", "snapshot", "Database, images and keys for the standby server", standbySnapshot)

	peer("GET", "key", "The key of the secrets, closed for the standby server", func(c *Ctx) error { return c.JSON(c.App.HandKey(c.R.Header.Get("X-Standby-Key"))) })
	peer("GET", "files", "Files of a storage, for the standby server", standbyFiles)
	peer("GET", "file", "One file of a storage, for the standby server", standbyFile)

	// ------------------------------------------------ for administrators

	s.handle("GET", "/api/standby", "super", "standby_server", standbyView)
	s.handle("POST", "/api/standby/code", "super", "create_the_code_that_pairs", pairStandby)
	s.handle("DELETE", "/api/standby/code", "super", "unpair_the_standby_server", unpairStandby)
	s.handle("POST", "/api/standby/join", "public", "turn_this_server_into_the_standby", s.joinMain)
	s.handle("PUT", "/api/standby", "super", "settings_of_the_standby_server", editStandby)
	s.handle("POST", "/api/standby/{action}", "super", "work_on_the_standby_server_copy", standbyAction)
}

func standbyHello(c *Ctx) error {
	var in struct {
		Address, Version string
		Copied           *time.Time
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Address != "" {
		if err := validURL(in.Address); err != nil {
			return err
		}
	}
	if err := c.App.StandbyHello(in.Address, in.Version, in.Copied); err != nil {
		return err
	}
	return c.JSON(map[string]string{"version": core.Version})
}

func standbySnapshot(c *Ctx) error {
	f, err := c.App.Snapshot()
	if err != nil {
		return err
	}
	defer os.Remove(f)
	c.W.Header().Set("Content-Type", "application/gzip")
	http.ServeFile(c.W, c.R, f)
	return nil
}

func localStorage(c *Ctx) (storage.Driver, error) {
	var l model.StorageLocation
	if err := c.DB.Where("adapter = 'local' AND type <> ?", model.StoreBackup).First(&l, c.QInt("storage", 0, 1<<30)).Error; err != nil {
		return nil, err
	}
	return c.App.Store.For(&l)
}

func standbyFiles(c *Ctx) error {
	d, err := localStorage(c)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "application/x-ndjson")
	out := json.NewEncoder(c.W)
	if err := d.Walk(c.R.Context(), func(i storage.Info) error { return out.Encode(i) }); err != nil {
		panic(http.ErrAbortHandler) // cut short: the other side must not think that this is everything
	}
	return out.Encode(storage.Info{})
}

func standbyFile(c *Ctx) error {
	d, err := localStorage(c)
	if err != nil {
		return err
	}
	p := storage.Clean(c.Q("path"))
	if _, err := storage.Exists(d, p); err != nil {
		return err // it cannot be read, which is not the same as not being there: the other server would delete its copy
	}
	return serveFile(c, d, p, "", false)
}

func standbyView(c *Ctx) error {
	if st := c.App.StandbyState(); st != nil {
		st.Key, st.DNSToken = "", ""
		return c.JSON(map[string]any{"role": "standby", "state": st})
	}
	p := c.App.StandbyPeer()
	paired := p.KeyHash != ""
	p.KeyHash = ""
	return c.JSON(map[string]any{"role": "main", "paired": paired, "peer": p, "version": core.Version})
}

func pairStandby(c *Ctx) error {
	if c.App.StandbyState() != nil {
		return bad("this_is_already_a_standby_server")
	}
	var in struct{ Address string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := validURL(in.Address); err != nil {
		return err
	}
	code, err := c.App.NewStandbyCode(in.Address)
	if err != nil {
		return err
	}
	c.Audit("create", "standby_server", "", "", nil)
	return c.JSON(map[string]string{"code": code})
}

func unpairStandby(c *Ctx) error {
	if err := c.App.ForgetStandby(); err != nil {
		return err
	}
	c.Audit("delete", "standby_server", "", "", nil)
	return c.OK()
}

func (s *Server) joinMain(c *Ctx) error {
	setupMu.Lock()
	defer setupMu.Unlock()
	if !s.limit.Allow("setup|"+c.Net(), 10, 10*time.Minute) {
		return errSlow
	}
	var in struct{ Code, Address, Setup string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	var n int64
	c.DB.Model(&model.User{}).Count(&n)
	if n > 0 && (c.User == nil || !core.IsSuper(c.User)) {
		return errDenied
	}
	if n == 0 && !c.App.SetupCodeOK(in.Setup) {
		return &Error{403, i18n.Err("the_setup_code_isnt_right"), "setup_code"}
	}
	if in.Address != "" {
		if err := validURL(in.Address); err != nil {
			return err
		}
	}
	if err := c.App.JoinMain(in.Code, in.Address); err != nil {
		return err
	}
	return c.OK()
}

func editStandby(c *Ctx) error {
	st := c.App.StandbyState()
	if st == nil {
		return bad("this_isnt_a_standby_server")
	}
	in := st.StandbyConfig
	in.DNSToken = ""
	if err := c.Bind(&in); err != nil {
		return err
	}
	in.Address, in.DNSName = strings.TrimRight(strings.TrimSpace(in.Address), "/"), strings.ToLower(strings.TrimSpace(in.DNSName))
	if in.Address != "" {
		if err := validURL(in.Address); err != nil {
			return err
		}
	}
	if in.DNSToken == "" {
		in.DNSToken = st.DNSToken
	}
	if in.DNSName == "" {
		in.DNSToken = ""
	} else if !domainName.MatchString(in.DNSName) {
		return bad("only_write_the_domain_for_example")
	} else if in.DNSToken == "" {
		return bad("the_cloudflare_key_is_missing")
	} else if _, err := c.App.CheckDNS(c.R.Context(), in.DNSToken, in.DNSName); err != nil {
		return err
	}
	c.App.SetStandby(func(s *core.StandbyConfig) {
		s.Address, s.Wait, s.Every, s.DNSToken, s.DNSName, s.DNSIP = in.Address, in.Wait, in.Every, in.DNSToken, in.DNSName, strings.TrimSpace(in.DNSIP)
	})
	return standbyView(c)
}

func standbyAction(c *Ctx) error {
	if c.App.StandbyState() == nil {
		return bad("this_isnt_a_standby_server")
	}
	switch c.R.PathValue("action") {
	case "copy":
		go func() { _ = c.App.CopyMain(c.App.Context()) }()
	case "on":
		c.App.TakeOver()
	case "off":
		go c.App.GiveBack()
	case "promote":
		c.App.Promote()
	default:
		return errNotFound
	}
	return c.OK()
}
