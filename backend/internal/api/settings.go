package api

import (
	"cmp"
	"io"
	"regexp"
	"strconv"
	"strings"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

var domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

func settingsView(s *core.Settings) map[string]any {
	m := toMap(s)
	delete(m, "secret")
	delete(m, "smtp_password")
	m["has_smtp_password"] = s.SMTPPassword != ""
	delete(m, "turn_password")
	m["has_turn_password"] = s.TurnPassword != ""
	return m
}

// checkSettings puts new settings in order, and refuses those that cannot work.
func checkSettings(c *Ctx, old, n *core.Settings) error {
	if !core.IsSuper(c.User) { // from here one could read everyone's email, and with it get into their accounts
		n.AutoUpdate, n.AutoUpdateFrom, n.AutoUpdateTo = old.AutoUpdate, old.AutoUpdateFrom, old.AutoUpdateTo
		n.BaseURL, n.HTTPSDomain, n.SpareDomain, n.ForceHTTPS, n.TrustProxy = old.BaseURL, old.HTTPSDomain, old.SpareDomain, old.ForceHTTPS, old.TrustProxy
		n.SMTPHost, n.SMTPPort, n.SMTPSecure, n.SMTPUser, n.SMTPPassword, n.SMTPFrom, n.SMTPFromName = old.SMTPHost, old.SMTPPort, old.SMTPSecure, old.SMTPUser, old.SMTPPassword, old.SMTPFrom, old.SMTPFromName
	}
	n.HTTP3 = old.HTTP3               // it has a switch of its own: see turnHTTP3
	n.VideoCard = old.VideoCard       // the same: see turnCard
	n.DatabaseCare = old.DatabaseCare // and turnDatabase
	n.Secret, n.SetupDone, n.BackupLast, n.BackupLastError = old.Secret, true, old.BackupLast, old.BackupLastError
	n.BackupContinuousID, n.BackupContinuousDays = old.BackupContinuousID, min(max(n.BackupContinuousDays, 1), 90)
	if n.SMTPPassword == "" {
		n.SMTPPassword = old.SMTPPassword
	}
	if n.TurnURL = strings.TrimSpace(n.TurnURL); n.TurnURL == "" {
		n.TurnUser, n.TurnPassword = "", ""
	} else if n.TurnPassword == "" {
		n.TurnPassword = old.TurnPassword
	}
	if n.BackupEncrypt && !old.BackupEncrypt && !c.App.Recoverable() { // with the server gone, nobody could open them anymore
		return bad("encrypted_backups_need_a_way")
	}
	n.StunURL = strings.TrimSpace(n.StunURL)
	for _, x := range []struct{ urls, kinds string }{{n.StunURL, "stun stuns"}, {n.TurnURL, "turn turns"}} {
		for _, u := range strings.Fields(x.urls) {
			kind, rest, _ := strings.Cut(u, ":")
			if u == "none" && x.kinds == "stun stuns" {
				continue
			}
			if !oneOf(kind, strings.Fields(x.kinds)...) || rest == "" {
				return bad("this_address_starts_with_kind", "address", u, "kind", strings.Fields(x.kinds)[0]+":")
			}
		}
	}
	n.BaseURL = strings.TrimRight(strings.TrimSpace(n.BaseURL), "/")
	if n.BaseURL != "" {
		if err := validURL(n.BaseURL); err != nil {
			return err
		}
	}
	if n.HTTPSDomain = strings.ToLower(strings.TrimSpace(n.HTTPSDomain)); n.HTTPSDomain != "" && !domainName.MatchString(n.HTTPSDomain) {
		return bad("only_write_the_domain_for_example")
	}
	if n.SpareDomain = strings.ToLower(strings.TrimSpace(n.SpareDomain)); n.SpareDomain != "" && !domainName.MatchString(n.SpareDomain) {
		return bad("only_write_the_domain_for_example")
	} else if n.SpareDomain != "" && (n.BaseURL == "" && n.HTTPSDomain == "" || n.SpareDomain == n.HTTPSDomain || "https://"+n.SpareDomain == n.BaseURL) {
		return bad("the_spare_domain_is_another_one")
	}
	if n.Locale = i18n.Match(n.Locale); n.Locale == "" {
		return bad("unknown_language")
	}
	if !oneOf(n.AnalyticsLevel, "full", "anonymous", "none") {
		return bad("invalid_statistics_level")
	}
	if !oneOf(n.AutoUpdate, "", "fixes", "all") || min(n.AutoUpdateFrom, n.AutoUpdateTo) < 0 || max(n.AutoUpdateFrom, n.AutoUpdateTo) > 23 {
		return bad("choose_the_hours_of_the_updates")
	}
	if n.BackupTime/100 > 23 || n.BackupTime%100 > 59 || n.BackupTime < 0 {
		return bad("invalid_backup_time")
	}
	if n.MainStationID != 0 && c.DB.First(&model.Station{}, n.MainStationID).Error != nil {
		return bad("station_not_found")
	}
	n.SyncMinutes, n.CacheGB = min(max(n.SyncMinutes, 1), 1440), min(max(n.CacheGB, 1), 100000)
	return nil
}

func (s *Server) settingsRoutes() {
	s.handle("GET", "/api/settings", "global:settings", "system_settings", getSettings)
	s.handle("PUT", "/api/settings", "global:settings", "change_the_settings", putSettings)
	s.handle("POST", "/api/settings/test-email", "global:settings", "send_a_test_email", testEmail)
	s.handle("POST", "/api/settings/geo", "global:settings", "download_or_upload_the_geolocation_database", installGeo)
	s.handle("DELETE", "/api/settings/geo", "global:settings", "remove_the_geolocation_database", func(c *Ctx) error { c.App.RemoveGeo(); return c.OK() })
	s.handle("GET", "/api/custom-fields", "user", "custom_fields", listFields)

	s.handle("POST", "/api/custom-fields", "global:custom_fields", "create_a_field", createField)
	s.handle("PUT", "/api/custom-fields/{id}", "global:custom_fields", "edit_a_field", editField)
	s.handle("DELETE", "/api/custom-fields/{id}", "global:custom_fields", "delete_a_field", deleteField)
	s.changeRoutes()
	s.accessRoutes()
	s.twoRoutes()
}

func getSettings(c *Ctx) error {
	m := settingsView(c.App.Settings())
	m["geo"] = c.App.Geo.Info()
	m["cert"], m["spare_cert"] = c.App.Cert(), c.App.SpareCert()
	m["ports"] = map[string]string{"stream": c.App.Cfg.PublicStream, "shoutcast": c.App.Cfg.PublicShout, "sftp": c.App.Cfg.PublicSFTP}
	return c.JSON(m)
}

func putSettings(c *Ctx) error {
	b, err := io.ReadAll(io.LimitReader(c.R.Body, 1<<20))
	if err != nil {
		return err
	}
	c.sent = b
	if err := twoSettings(c, b); err != nil {
		return err
	}
	var old, now core.Settings
	err = c.App.UpdateSettings(func(n *core.Settings) error {
		old = *n
		if err := patch(n, b); err != nil {
			return err
		}
		if err := checkSettings(c, &old, n); err != nil {
			return err
		}
		now = *n
		return nil
	})
	if err != nil {
		return err
	}
	c.Audit("update", "settings", "", "", diff(settingsView(&old), settingsView(&now)))
	return c.JSON(settingsView(&now))
}

// twoSettings stops the settings that would do by themselves what takes two yeses: to keep fewer backups, to empty the bin sooner,
// or to have the emails of the others, where the links to choose a new password are.
func twoSettings(c *Ctx, b []byte) error {
	old := c.App.Settings()
	n := *old
	if patch(&n, b) != nil {
		return nil // it says so later
	}
	kind, what := "", []string{}
	add := func(k, note string) {
		if need, _ := c.App.NeedsTwo(k, 0); need { // also when it is done: what takes one yes was not in what they were asked
			kind, what = k, append(what, note)
		}
	}
	if n.BinDays < old.BinDays {
		add("tracks", i18n.Note("keep_deleted_tracks_for_n_days", "n", n.BinDays))
	}
	if n.BackupKeep > 0 && (n.BackupKeep < old.BackupKeep || old.BackupKeep <= 0) || n.BackupContinuousDays < old.BackupContinuousDays {
		add("backup", i18n.Note("keep_n_backups_and_days_of_the_continuous_one", "n", n.BackupKeep, "days", n.BackupContinuousDays))
	}
	if core.IsSuper(c.User) && (n.SMTPHost != old.SMTPHost || n.SMTPPort != old.SMTPPort || n.BaseURL != old.BaseURL) {
		add("admins", i18n.Note("change_the_mail_server_or_the_address", "server", cmp.Or(n.SMTPHost, "-"), "address", cmp.Or(n.BaseURL, "-")))
	}
	if kind == "" {
		return nil
	}
	return c.two(kind, 0, together(what))
}

func testEmail(c *Ctx) error {
	var in struct{ To string }
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.SendMail([]string{in.To}, i18n.T(c.Lang(), "test_from_name", "name", c.App.Settings().InstanceName), i18n.T(c.Lang(), "if_you_can_read_this_message")); err != nil {
		return &Error{400, err, ""}
	}
	return c.OK()
}

func installGeo(c *Ctx) error {
	if strings.HasPrefix(c.R.Header.Get("Content-Type"), "application/octet-stream") {
		if err := c.App.InstallGeo(c.R.Body); err != nil {
			return err
		}
	} else if err := c.App.DownloadGeo(); err != nil {
		return bad("download_failed_error", "error", core.Explain(err))
	}
	return c.JSON(c.App.Geo.Info())
}

func listFields(c *Ctx) error {
	out := []model.CustomField{}
	c.DB.Order("id").Find(&out)
	return c.JSON(out)
}

func saveField(c *Ctx, f *model.CustomField) error {
	var in model.CustomField
	if err := c.Bind(&in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return bad("give_the_field_a_name")
	}
	f.Name, f.AutoTag = strings.TrimSpace(in.Name), strings.TrimSpace(in.AutoTag)
	if f.ShortName == "" {
		f.ShortName = strings.ReplaceAll(cmp.Or(core.Slug(in.ShortName), core.Slug(in.Name)), "-", "_")
		for i := 1; f.ShortName == ""; i++ { // a name in letters a program would not understand
			var n int64
			if s := "field_" + strconv.Itoa(i); c.DB.Model(&model.CustomField{}).Where("short_name = ?", s).Count(&n).Error != nil || n == 0 {
				f.ShortName = s
			}
		}
	}
	return c.DB.Save(f).Error
}

func createField(c *Ctx) error {
	f := &model.CustomField{}
	if err := saveField(c, f); err != nil {
		return err
	}
	return c.JSON(f)
}

func editField(c *Ctx) error {
	var f model.CustomField
	if err := c.DB.First(&f, c.ID("id")).Error; err != nil {
		return err
	}
	if err := saveField(c, &f); err != nil {
		return err
	}
	return c.JSON(f)
}

func deleteField(c *Ctx) error {
	var f model.CustomField
	if err := c.DB.First(&f, c.ID("id")).Error; err != nil {
		return err
	}
	if err := c.DB.Delete(&f).Error; err != nil {
		return err
	}
	// What was written in it goes too: another field with the same name must not find it again.
	if err := c.DB.Exec(`UPDATE media SET custom = custom - ?::text WHERE jsonb_exists(custom, ?)`, f.ShortName, f.ShortName).Error; err != nil {
		return err
	}
	return c.OK()
}
