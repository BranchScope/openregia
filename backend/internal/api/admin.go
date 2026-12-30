package api

import (
	"cmp"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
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
		n.BaseURL, n.HTTPSDomain, n.ForceHTTPS, n.TrustProxy = old.BaseURL, old.HTTPSDomain, old.ForceHTTPS, old.TrustProxy
		n.SMTPHost, n.SMTPPort, n.SMTPSecure, n.SMTPUser, n.SMTPPassword, n.SMTPFrom, n.SMTPFromName = old.SMTPHost, old.SMTPPort, old.SMTPSecure, old.SMTPUser, old.SMTPPassword, old.SMTPFrom, old.SMTPFromName
	}
	n.Secret, n.SetupDone, n.BackupLast, n.BackupLastError = old.Secret, true, old.BackupLast, old.BackupLastError
	if n.SMTPPassword == "" {
		n.SMTPPassword = old.SMTPPassword
	}
	if n.TurnURL = strings.TrimSpace(n.TurnURL); n.TurnURL == "" {
		n.TurnUser, n.TurnPassword = "", ""
	} else if n.TurnPassword == "" {
		n.TurnPassword = old.TurnPassword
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
	if n.Locale = i18n.Match(n.Locale); n.Locale == "" {
		return bad("unknown_language")
	}
	if !oneOf(n.AnalyticsLevel, "full", "anonymous", "none") {
		return bad("invalid_statistics_level")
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

func (s *Server) adminRoutes() {
	s.handle("GET", "/api/settings", "global:settings", "system_settings", func(c *Ctx) error {
		m := settingsView(c.App.Settings())
		m["geo"] = c.App.Geo.Info()
		m["cert"] = c.App.Cert()
		m["ports"] = map[string]string{"stream": c.App.Cfg.PublicStream, "shoutcast": c.App.Cfg.PublicShout, "sftp": c.App.Cfg.PublicSFTP}
		return c.JSON(m)
	})
	s.handle("PUT", "/api/settings", "global:settings", "change_the_settings", func(c *Ctx) error {
		b, err := io.ReadAll(io.LimitReader(c.R.Body, 1<<20))
		if err != nil {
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
	})
	s.handle("POST", "/api/settings/test-email", "global:settings", "send_a_test_email", func(c *Ctx) error {
		var in struct{ To string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := c.App.SendMail([]string{in.To}, i18n.T(c.Lang(), "test_from_name", "name", c.App.Settings().InstanceName), i18n.T(c.Lang(), "if_you_can_read_this_message")); err != nil {
			return &Error{400, err, ""}
		}
		return c.OK()
	})
	s.handle("POST", "/api/settings/geo", "global:settings", "download_or_upload_the_geolocation_database", func(c *Ctx) error {
		if strings.HasPrefix(c.R.Header.Get("Content-Type"), "application/octet-stream") {
			if err := c.App.InstallGeo(c.R.Body); err != nil {
				return err
			}
		} else if err := c.App.DownloadGeo(); err != nil {
			return bad("download_failed_error", "error", core.Explain(err))
		}
		return c.JSON(c.App.Geo.Info())
	})
	s.handle("DELETE", "/api/settings/geo", "global:settings", "remove_the_geolocation_database", func(c *Ctx) error { c.App.RemoveGeo(); return c.OK() })

	// ------------------------------------------------ users and roles
	s.handle("GET", "/api/permissions", "user", "available_permissions", func(c *Ctx) error {
		return c.JSON(map[string]any{"global": core.GlobalActions, "station": core.StationActions})
	})
	s.handle("GET", "/api/users", "global:users", "list_of_users", func(c *Ctx) error {
		out := []model.User{}
		c.DB.Preload("Roles").Order("name, email").Find(&out)
		for i := range out {
			out[i].IsSuperRole = core.IsSuper(&out[i])
		}
		return c.JSON(out)
	})
	saveUser := func(c *Ctx, u *model.User) error {
		create := u.ID == 0
		var in struct {
			Name, Email *string
			Password    string
			RoleIDs     *[]uint `json:"role_ids"`
			Disable2FA  bool    `json:"disable_2fa"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !create && !core.Covers(c.User, u.Roles) {
			return errDenied // whoever manages users cannot take over someone with more permissions
		}
		if in.Name != nil {
			u.Name = strings.TrimSpace(*in.Name)
		}
		if in.Email != nil || create {
			e, err := normEmail(cmp.Or(ptr(in.Email)))
			if err != nil {
				return err
			}
			u.Email = e
			var n int64
			if c.DB.Model(&model.User{}).Where("email = ? AND id <> ?", e, u.ID).Count(&n); n > 0 {
				return bad("a_user_with_this_email_address")
			}
		}
		if in.Password != "" || create {
			if err := core.ValidPassword(in.Password); err != nil {
				return err
			}
			u.PasswordHash = core.HashPassword(in.Password)
		}
		if in.Disable2FA {
			u.TotpSecret, u.RecoveryCodes = "", nil
		}
		var roles []model.Role
		if in.RoleIDs != nil {
			c.DB.Preload("Permissions").Where("id IN ?", append(*in.RoleIDs, 0)).Find(&roles)
			for _, r := range roles {
				if !core.Covers(c.User, []model.Role{r}) {
					return bad("the_role_role_has_permissions_you", "role", r.Name)
				}
			}
			if !create && core.IsSuper(u) && !slices.ContainsFunc(roles, func(r model.Role) bool { return r.IsSuper }) && superCount(c.DB) <= 1 {
				return bad("at_least_one_administrator_must_remain")
			}
		}
		return c.DB.Transaction(func(tx *gorm.DB) error {
			if create {
				u.CreatedAt, u.Locale, u.Theme = time.Now(), "", "system"
			}
			if err := tx.Omit(clause.Associations).Save(u).Error; err != nil {
				return err
			}
			if in.RoleIDs != nil {
				if err := tx.Model(u).Omit("Roles.*").Association("Roles").Replace(roles); err != nil {
					return err
				}
			}
			if in.Password != "" && !create {
				return tx.Where("user_id = ?", u.ID).Delete(&model.Session{}).Error
			}
			return nil
		})
	}
	s.handle("POST", "/api/users", "global:users", "create_a_user", func(c *Ctx) error {
		u := &model.User{}
		if err := saveUser(c, u); err != nil {
			return err
		}
		c.Audit("create", "user", u.ID, u.Email, nil)
		return c.JSON(u)
	})
	s.handle("PUT", "/api/users/{id}", "global:users", "edit_a_user", func(c *Ctx) error {
		u, err := c.App.UserByID(c.ID("id"))
		if err != nil {
			return err
		}
		if err := saveUser(c, u); err != nil {
			return err
		}
		c.Audit("update", "user", u.ID, u.Email, nil)
		return c.JSON(u)
	})
	s.handle("DELETE", "/api/users/{id}", "global:users", "delete_a_user", func(c *Ctx) error {
		u, err := c.App.UserByID(c.ID("id"))
		if err != nil {
			return err
		}
		if u.ID == c.User.ID {
			return bad("you_cant_delete_your_own_account")
		}
		if !core.Covers(c.User, u.Roles) {
			return errDenied
		}
		for _, m := range []any{&model.Session{}, &model.ApiKey{}, &model.Passkey{}, &model.LoginToken{}} {
			c.DB.Where("user_id = ?", u.ID).Delete(m)
		}
		if err := c.DB.Select("Roles").Delete(u).Error; err != nil {
			return err
		}
		c.Audit("delete", "user", u.ID, u.Email, nil)
		return c.OK()
	})
	s.handle("GET", "/api/roles", "global:users", "list_of_roles", func(c *Ctx) error {
		out := []model.Role{}
		c.DB.Preload("Permissions").Order("id").Find(&out)
		for i := range out {
			c.DB.Table("user_roles").Where("role_id = ?", out[i].ID).Count(&out[i].UserCount)
		}
		return c.JSON(out)
	})
	saveRole := func(c *Ctx, r *model.Role) error {
		if r.IsSuper {
			return bad("the_administrator_role_cant_be_changed")
		}
		var in model.Role
		if err := c.Bind(&in); err != nil {
			return err
		}
		if strings.TrimSpace(in.Name) == "" {
			return bad("give_the_role_a_name")
		}
		for _, g := range in.Global { // nobody can grant more than they have
			if !core.CanGlobal(c.User, g) {
				return bad("you_cant_grant_a_permission_you")
			}
		}
		for _, p := range in.Permissions {
			for _, a := range p.Actions {
				if !core.CanStation(c.User, p.StationID, a) {
					return bad("you_cant_grant_a_permission_you")
				}
			}
		}
		r.Name, r.Global = strings.TrimSpace(in.Name), in.Global
		return c.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Omit(clause.Associations).Save(r).Error; err != nil {
				return err
			}
			tx.Where("role_id = ?", r.ID).Delete(&model.RolePermission{})
			r.Permissions = nil
			for _, p := range in.Permissions {
				if len(p.Actions) == 0 {
					continue
				}
				p.ID, p.RoleID = 0, r.ID
				if err := tx.Create(&p).Error; err != nil {
					return err
				}
				r.Permissions = append(r.Permissions, p)
			}
			return nil
		})
	}
	s.handle("POST", "/api/roles", "global:users", "create_a_role", func(c *Ctx) error {
		r := &model.Role{}
		if err := saveRole(c, r); err != nil {
			return err
		}
		c.Audit("create", "role", r.ID, r.Name, nil)
		return c.JSON(r)
	})
	s.handle("PUT", "/api/roles/{id}", "global:users", "edit_a_role", func(c *Ctx) error {
		var r model.Role
		if err := c.DB.Preload("Permissions").First(&r, c.ID("id")).Error; err != nil {
			return err
		}
		if !core.Covers(c.User, []model.Role{r}) {
			return errDenied
		}
		if err := saveRole(c, &r); err != nil {
			return err
		}
		c.Audit("update", "role", r.ID, r.Name, nil)
		return c.JSON(r)
	})
	s.handle("DELETE", "/api/roles/{id}", "global:users", "delete_a_role", func(c *Ctx) error {
		var r model.Role
		if err := c.DB.Preload("Permissions").First(&r, c.ID("id")).Error; err != nil {
			return err
		}
		if !core.Covers(c.User, []model.Role{r}) {
			return errDenied
		}
		if r.IsSuper {
			return bad("the_administrator_role_cant_be_deleted")
		}
		c.DB.Exec("DELETE FROM user_roles WHERE role_id = ?", r.ID)
		if err := c.DB.Delete(&r).Error; err != nil {
			return err
		}
		c.Audit("delete", "role", r.ID, r.Name, nil)
		return c.OK()
	})

	// ------------------------------------------------ storage
	s.handle("GET", "/api/storage", "global:storage", "list_of_storage_locations", func(c *Ctx) error {
		out := []model.StorageLocation{}
		c.DB.Order("type, id").Find(&out)
		for i := range out {
			c.DB.Model(&model.Station{}).Where("media_storage_id = ? OR recordings_storage_id = ? OR podcasts_storage_id = ?", out[i].ID, out[i].ID, out[i].ID).Count(&out[i].Stations)
			if t := c.App.Transfer(out[i].ID); t != nil {
				out[i].Transfer = t
			}
		}
		return c.JSON(out)
	})
	saveStorage := func(c *Ctx, l *model.StorageLocation) error {
		b, err := io.ReadAll(io.LimitReader(c.R.Body, 1<<20))
		if err != nil {
			return err
		}
		old := *l
		if err := patch(l, b); err != nil {
			return err
		}
		l.MoveTo, l.MirrorID, l.MirrorAt, l.MirrorError, l.UsedBytes = old.MoveTo, old.MirrorID, old.MirrorAt, old.MirrorError, old.UsedBytes
		if l.ID != 0 {
			l.Type = old.Type
		}
		if !oneOf(l.Type, model.StoreMedia, model.StoreRecordings, model.StorePodcasts, model.StoreBackup) || !oneOf(l.Adapter, "local", "s3", "sftp") {
			return bad("invalid_storage_type")
		}
		if l.SecretKey != "" {
			l.S3SecretKey = l.SecretKey
		}
		if l.ID != 0 && l.Adapter == "sftp" && old.SftpHost != "" && !strings.EqualFold(l.SftpHost, old.SftpHost) && l.Password == "" { // it would go to whoever is at the new address
			return bad("type_the_secret_again")
		}
		if l.Password != "" {
			if strings.Contains(l.Password, "PRIVATE KEY") {
				l.SftpKey, l.SftpPassword = l.Password, ""
			} else {
				l.SftpPassword, l.SftpKey = l.Password, ""
			}
		}
		if l.Adapter == "local" {
			root := path.Clean(c.App.Cfg.DataDir)
			if l.Path == "" {
				l.Path = path.Join(root, l.Type, core.Slug(cmp.Or(l.Name, core.Token(5))))
			}
			l.Path = path.Clean(l.Path)
			if !storage.Under(l.Path, root) || l.Path == root {
				return bad("the_path_must_be_inside_folder", "folder", root)
			}
			for _, d := range []string{"stations", "art", "keys", "tmp", "uploads", "geo", "waveforms", "cache", "branding", "voices", "speech", "transcripts", "clips", "messages", "openregia.log", "standby.json"} {
				if storage.Under(l.Path, path.Join(root, d)) {
					return bad("this_folder_is_reserved_for_openregia")
				}
			}
		}
		if strings.TrimSpace(l.Name) == "" {
			l.Name = l.Adapter + " " + l.Path
		}
		d, err := c.App.Store.Build(l)
		if err != nil {
			return bad("the_storage_cant_be_reached_error", "error", core.Explain(err))
		}
		tmp := c.App.Path("tmp", core.Token(8)) // a real test: writes, reads back and deletes a file
		_ = os.WriteFile(tmp, []byte("openregia"), 0o600)
		defer os.Remove(tmp)
		if err := d.Put("openregia-test.txt", tmp); err != nil {
			var hk *storage.HostKeyError
			if errors.As(err, &hk) {
				return &Error{409, hk, "host_key:" + hk.Fingerprint}
			}
			return bad("cant_write_to_the_storage_error", "error", core.Explain(err))
		}
		if _, err := d.Stat("openregia-test.txt"); err != nil {
			return bad("cant_read_back_from_the_storage", "error", err)
		}
		_ = d.Delete("openregia-test.txt")
		return c.DB.Save(l).Error
	}
	s.handle("POST", "/api/storage", "global:storage", "create_a_storage_location", func(c *Ctx) error {
		l := &model.StorageLocation{Adapter: "local"}
		if err := saveStorage(c, l); err != nil {
			return err
		}
		c.Audit("create", "storage", l.ID, l.Name, nil)
		return c.JSON(l)
	})
	s.handle("PUT", "/api/storage/{id}", "global:storage", "edit_a_storage_location", func(c *Ctx) error {
		var l model.StorageLocation
		if err := c.DB.First(&l, c.ID("id")).Error; err != nil {
			return err
		}
		if err := saveStorage(c, &l); err != nil {
			return err
		}
		c.Audit("update", "storage", l.ID, l.Name, nil)
		return c.JSON(l)
	})
	storageUsed := func(c *Ctx, id uint) error {
		var n int64
		c.DB.Raw(`SELECT (SELECT count(*) FROM stations WHERE media_storage_id = @id OR recordings_storage_id = @id OR podcasts_storage_id = @id)
			+ (SELECT count(*) FROM podcasts WHERE storage_id = @id)`, map[string]any{"id": id}).Scan(&n)
		if n > 0 {
			return bad("the_storage_is_used")
		}
		c.DB.Model(&model.StorageLocation{}).Where("mirror_id = ? OR move_to = ? OR id = ? AND move_to > 0", id, id, id).Count(&n)
		if n > 0 {
			return bad("another_storage_is_using")
		}
		return nil
	}
	// target checks the storage that receives a copy: it must be empty of other uses.
	target := func(c *Ctx) (*model.StorageLocation, *model.StorageLocation, error) {
		var in struct {
			To uint `json:"to"`
		}
		var l, to model.StorageLocation
		if err := c.Bind(&in); err != nil {
			return nil, nil, err
		}
		if err := c.DB.First(&l, c.ID("id")).Error; err != nil {
			return nil, nil, err
		}
		if in.To == 0 {
			return &l, nil, nil
		}
		if in.To == l.ID || l.Type == model.StoreBackup || c.DB.Where("type = ?", l.Type).First(&to, in.To).Error != nil {
			return nil, nil, bad("choose_another_storage_with_the_same")
		}
		if to.QuotaBytes > 0 && l.UsedBytes > to.QuotaBytes {
			return nil, nil, bad("there_isnt_enough_space_in_name", "name", to.Name)
		}
		if l.Adapter == to.Adapter && l.Path == to.Path && l.S3Bucket == to.S3Bucket && l.S3Endpoint == to.S3Endpoint && l.SftpHost == to.SftpHost {
			return nil, nil, bad("the_two_storages_are_the_same")
		}
		return &l, &to, nil
	}
	s.handle("POST", "/api/storage/{id}/move", "global:storage", "copy_everything_to_another_storage", func(c *Ctx) error {
		l, to, err := target(c)
		if err != nil {
			return err
		}
		if to == nil {
			return bad("choose_another_storage_with_the_same")
		}
		if to.ID == l.MirrorID { // the second copy becomes the main one
			c.DB.Model(l).Updates(map[string]any{"mirror_id": 0, "mirror_at": nil, "mirror_error": ""})
		} else if to.MirrorID != 0 {
			return bad("another_storage_is_using")
		}
		if err := storageUsed(c, to.ID); err != nil {
			return err
		}
		if err := c.App.MoveStorage(l.ID, to.ID); err != nil {
			return err
		}
		c.Audit("update", "storage", l.ID, l.Name, map[string]any{"move_to": []any{"", to.Name}})
		return c.OK()
	})
	s.handle("DELETE", "/api/storage/{id}/move", "global:storage", "stop_moving_a_storage", func(c *Ctx) error {
		c.App.CancelMove(c.ID("id"))
		return c.OK()
	})
	s.handle("POST", "/api/storage/{id}/mirror", "global:storage", "keep_a_second_copy_on_another", func(c *Ctx) error {
		l, to, err := target(c)
		if err != nil {
			return err
		}
		if to == nil {
			c.App.CancelMove(l.ID)
			c.DB.Model(l).Updates(map[string]any{"mirror_id": 0, "mirror_at": nil, "mirror_error": ""})
			c.Audit("update", "storage", l.ID, l.Name, map[string]any{"mirror": []any{"", ""}})
			return c.OK()
		}
		if to.ID != l.MirrorID {
			if err := storageUsed(c, to.ID); err != nil {
				return err
			}
			if to.MirrorID != 0 {
				return bad("another_storage_is_using")
			}
			c.DB.Model(l).Updates(map[string]any{"mirror_id": to.ID, "mirror_at": nil, "mirror_error": ""})
			c.Audit("update", "storage", l.ID, l.Name, map[string]any{"mirror": []any{"", to.Name}})
		}
		go c.App.Mirror(l.ID)
		return c.OK()
	})
	s.handle("DELETE", "/api/storage/{id}", "global:storage", "delete_a_storage_location_the_files", func(c *Ctx) error {
		id := c.ID("id")
		if err := storageUsed(c, id); err != nil {
			return err
		}
		if c.Q("files") == "true" {
			var l model.StorageLocation
			if err := c.DB.First(&l, id).Error; err != nil {
				return err
			}
			if l.Adapter != "local" {
				return bad("only_files_on_this_server_can")
			}
			var ls []model.StorageLocation
			c.DB.Where("id <> ? AND adapter = 'local'", id).Find(&ls)
			for _, o := range ls {
				if storage.Under(o.Path, l.Path) || storage.Under(l.Path, o.Path) {
					return bad("the_folder_is_shared_with_name", "name", o.Name)
				}
			}
			d, err := c.App.Store.Build(&l)
			if err != nil {
				return err
			}
			files, err := d.List("")
			if err != nil {
				return err
			}
			for _, f := range files {
				if err := d.Delete(f.Path); err != nil {
					return err
				}
			}
		}
		c.DB.Where("storage_id = ?", id).Delete(&model.Media{})
		c.DB.Delete(&model.StorageLocation{}, id)
		c.Audit("delete", "storage", id, "", nil)
		return c.OK()
	})

	// ------------------------------------------------ custom fields
	s.handle("GET", "/api/custom-fields", "user", "custom_fields", func(c *Ctx) error {
		out := []model.CustomField{}
		c.DB.Order("id").Find(&out)
		return c.JSON(out)
	})
	saveField := func(c *Ctx, f *model.CustomField) error {
		var in model.CustomField
		if err := c.Bind(&in); err != nil {
			return err
		}
		if strings.TrimSpace(in.Name) == "" {
			return bad("give_the_field_a_name")
		}
		f.Name, f.AutoTag = strings.TrimSpace(in.Name), strings.TrimSpace(in.AutoTag)
		if f.ShortName == "" {
			f.ShortName = strings.ReplaceAll(core.Slug(cmp.Or(in.ShortName, in.Name)), "-", "_")
		}
		return c.DB.Save(f).Error
	}
	s.handle("POST", "/api/custom-fields", "global:custom_fields", "create_a_field", func(c *Ctx) error {
		f := &model.CustomField{}
		if err := saveField(c, f); err != nil {
			return err
		}
		return c.JSON(f)
	})
	s.handle("PUT", "/api/custom-fields/{id}", "global:custom_fields", "edit_a_field", func(c *Ctx) error {
		var f model.CustomField
		if err := c.DB.First(&f, c.ID("id")).Error; err != nil {
			return err
		}
		if err := saveField(c, &f); err != nil {
			return err
		}
		return c.JSON(f)
	})
	s.handle("DELETE", "/api/custom-fields/{id}", "global:custom_fields", "delete_a_field", func(c *Ctx) error {
		c.DB.Delete(&model.CustomField{}, c.ID("id"))
		return c.OK()
	})

	// ------------------------------------------------ backups
	s.handle("GET", "/api/backups", "global:backups", "list_of_backups", func(c *Ctx) error { return c.JSON(c.App.Backups()) })
	s.handle("POST", "/api/backups", "global:backups", "create_a_backup", func(c *Ctx) error {
		var in struct {
			StorageID uint `json:"storage_id"`
			Media     bool `json:"media"`
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		name, err := c.App.Backup(in.StorageID, in.Media)
		if err != nil {
			return &Error{400, err, ""}
		}
		c.Audit("create", "backup", "", name, nil)
		return c.JSON(map[string]string{"path": name})
	})
	backup := func(c *Ctx) (storage.Driver, string, error) {
		var l model.StorageLocation
		if err := c.DB.Where("type = ?", model.StoreBackup).First(&l, c.QInt("storage", 0, 1<<30)).Error; err != nil {
			return nil, "", err
		}
		p := storage.Clean(c.Q("path"))
		if !strings.HasSuffix(p, ".tar.gz") {
			return nil, "", errNotFound
		}
		d, err := c.App.Store.For(&l)
		return d, p, err
	}
	s.handle("GET", "/api/backups/download", "super", "download_a_backup", func(c *Ctx) error { // it contains the password hashes: administrators only
		d, p, err := backup(c)
		if err != nil {
			return err
		}
		return serveFile(c, d, p, path.Base(p), true)
	})
	s.handle("DELETE", "/api/backups", "global:backups", "delete_a_backup", func(c *Ctx) error {
		d, p, err := backup(c)
		if err != nil {
			return err
		}
		if err := d.Delete(p); err != nil {
			return err
		}
		c.Audit("delete", "backup", "", p, nil)
		return c.OK()
	})

	// ------------------------------------------------ activity log and status
	s.handle("GET", "/api/audit", "global:logs", "activity_log", func(c *Ctx) error {
		q := c.DB.Model(&model.AuditLog{})
		if v := c.Q("q"); v != "" {
			l := "%" + strings.ToLower(v) + "%"
			q = q.Where("lower(user_name) LIKE ? OR lower(target) LIKE ? OR lower(class) LIKE ?", l, l, l)
		}
		var total int64
		q.Count(&total)
		out := []model.AuditLog{}
		q.Order("id DESC").Limit(c.QInt("limit", 50, 200)).Offset(c.QInt("offset", 0, 1<<30)).Find(&out)
		for i := range out { // up to 1.4 these were written without a mark
			if out[i].Class == i18n.Note("broadcast") {
				out[i].Target = i18n.Note(out[i].Target)
			}
		}
		return c.JSON(map[string]any{"total": total, "rows": out})
	})
	s.handle("GET", "/api/system/azuracast", "super", "progress_of_the_move", func(c *Ctx) error { return c.JSON(c.App.Move()) })
	s.handle("POST", "/api/system/azuracast", "super", "move_from_azuracast", func(c *Ctx) error {
		if err := c.App.MoveFromAzuraCast(c.R.Body, c.User); err != nil {
			return err
		}
		return c.JSON(c.App.Move())
	})
	s.handle("GET", "/api/system/updates", "super", "updates_of_openregia", func(c *Ctx) error { return c.JSON(c.App.Updates()) })
	s.handle("POST", "/api/system/updates/check", "super", "look_for_updates_now", func(c *Ctx) error {
		if !s.limit.Allow("updates", 6, 10*time.Minute) {
			return errSlow
		}
		_ = c.App.CheckUpdates() // what went wrong is in the answer
		return c.JSON(c.App.Updates())
	})
	s.handle("POST", "/api/system/updates", "super", "install_an_update", func(c *Ctx) error {
		var in struct{ Version string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := c.App.Update(in.Version); err != nil {
			return err
		}
		c.Audit("update", "system", "", core.Version+" → "+in.Version, nil)
		return c.OK()
	})
	s.handle("POST", "/api/system/bots", "super", "turn_the_bots_on_or_off", func(c *Ctx) error {
		var in struct{ On bool }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if err := c.App.TurnBots(in.On); err != nil {
			return err
		}
		c.Audit("update", "system", "", "bots: "+strconv.FormatBool(in.On), nil)
		return c.JSON(c.App.Updates())
	})
	s.handle("GET", "/api/system/logs", "global:logs", "openregias_log", func(c *Ctx) error {
		return c.JSON(map[string]string{"text": core.Tail(c.App.Path("openregia.log"), 200_000)})
	})
	var net struct {
		sync.Mutex
		at       time.Time
		rx, tx   uint64
		rxs, txs float64
	}
	s.handle("GET", "/api/system", "user", "server_status", func(c *Ctx) error {
		if len(core.GlobalActions) > 0 && !core.CanGlobal(c.User, "logs") && !core.CanGlobal(c.User, "settings") {
			return errDenied
		}
		pc, _ := cpu.Percent(200*time.Millisecond, false)
		vm, _ := mem.VirtualMemory()
		du, _ := disk.Usage(c.App.Cfg.DataDir)
		la, _ := load.Avg()
		net.Lock()
		if io, err := psnet.IOCounters(false); err == nil && len(io) > 0 {
			if dt := time.Since(net.at).Seconds(); dt > 1 {
				if !net.at.IsZero() {
					net.rxs, net.txs = float64(io[0].BytesRecv-net.rx)/dt, float64(io[0].BytesSent-net.tx)/dt
				}
				net.at, net.rx, net.tx = time.Now(), io[0].BytesRecv, io[0].BytesSent
			}
		}
		rx, tx := net.rxs, net.txs
		net.Unlock()
		res := map[string]any{"version": core.Version, "go": runtime.Version(), "started_at": c.App.Started, "cpus": runtime.NumCPU(), "net_in": rx, "net_out": tx, "analysis_pending": c.App.Jobs.Pending()}
		if len(pc) > 0 {
			res["cpu"] = pc[0]
		}
		if vm != nil {
			res["mem_used"], res["mem_total"] = vm.Used, vm.Total
		}
		if du != nil {
			res["disk_used"], res["disk_total"], res["disk_free"] = du.Used, du.Total, du.Free
		}
		if la != nil {
			res["load"] = la.Load1
		}
		var sts []model.Station
		c.DB.Order("name").Find(&sts)
		svc := []any{}
		for _, st := range sts {
			n, _ := c.App.Hub.Count(st.ID)
			svc = append(svc, map[string]any{"id": st.ID, "uuid": st.UUID, "name": st.Name, "short_name": st.ShortName, "status": c.App.Engine(st.ID).Status(), "listeners": n.Total})
		}
		res["stations"] = svc
		return c.JSON(res)
	})
}

func superCount(db *gorm.DB) (n int64) {
	db.Table("user_roles").Joins("JOIN roles ON roles.id = user_roles.role_id").Where("roles.is_super").Distinct("user_id").Count(&n)
	return
}

func ptr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// serveFile sends a file from a storage location, with range support (needed to seek in the audio).
func serveFile(c *Ctx, d storage.Driver, p, name string, download bool) error {
	i, err := d.Stat(p)
	if err != nil || i.Dir {
		return errNotFound
	}
	f, err := d.Open(p)
	if err != nil {
		return errNotFound
	}
	defer f.Close()
	if download {
		c.W.Header().Set("Content-Disposition", contentDisposition(name))
	}
	http.ServeContent(c.W, c.R, name, time.Unix(i.Mtime, 0), f)
	return nil
}
