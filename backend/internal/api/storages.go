package api

import (
	"cmp"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
)

// storageRoutes: where music, recordings, podcasts and backups are kept.
func (s *Server) storageRoutes() {
	s.handle("GET", "/api/storage", "global:storage", "list_of_storage_locations", listStorage)

	s.handle("POST", "/api/storage", "global:storage", "create_a_storage_location", createStorage)
	s.handle("PUT", "/api/storage/{id}", "global:storage", "edit_a_storage_location", editStorage)

	s.handle("POST", "/api/storage/{id}/move", "global:storage", "copy_everything_to_another_storage", moveStorage)
	s.handle("DELETE", "/api/storage/{id}/move", "global:storage", "stop_moving_a_storage", cancelMove)
	s.handle("POST", "/api/storage/{id}/mirror", "global:storage", "keep_a_second_copy_on_another", mirrorStorage)
	s.handle("DELETE", "/api/storage/{id}", "global:storage", "delete_a_storage_location_the_files", deleteStorage)
	s.handle("GET", "/api/backups", "global:backups", "list_of_backups", func(c *Ctx) error { return c.JSON(c.App.Backups()) })
	s.handle("POST", "/api/backups", "global:backups", "create_a_backup", createBackup)

	s.handle("GET", "/api/backups/download", "super", "download_a_backup", downloadBackup)
	s.handle("GET", "/api/backups/continuous", "global:backups", "how_the_continuous_backup_is_doing", func(c *Ctx) error {
		return c.JSON(map[string]any{"state": c.App.MomentsState(), "work": c.App.MomentsWork()})
	})
	s.handle("GET", "/api/backups/moments", "super", "moments_one_can_go_back_to", func(c *Ctx) error {
		l, err := c.App.Timelines(uint(c.QInt("storage", 0, 1<<30)))
		if err != nil {
			return bad("the_storage_cant_be_reached_error", "error", core.Explain(err))
		}
		return c.JSON(l)
	})
	s.handle("POST", "/api/backups/moments", "super", "go_back_to_a_moment", goBack)
	s.handle("DELETE", "/api/backups", "global:backups", "delete_a_backup", deleteBackup)
	s.handle("GET", "/api/backups/test", "global:backups", "how_the_tests_of_the_backups_went", func(c *Ctx) error {
		return c.JSON(map[string]any{"work": c.App.TrialWork(), "tests": c.App.Trials()})
	})
	s.handle("POST", "/api/backups/test", "global:backups", "test_the_last_backup", func(c *Ctx) error {
		if err := c.App.StartTrial(); err != nil {
			return err
		}
		c.Audit("action", "backup", "", i18n.Note("tested"), nil)
		return c.JSON(c.App.TrialWork())
	})
	s.handle("DELETE", "/api/backups/test", "global:backups", "stop_the_test_of_the_backup", func(c *Ctx) error {
		c.App.StopTest("trial")
		return c.JSON(c.App.TrialWork())
	})
}

func goBack(c *Ctx) error {
	var in core.Back
	if err := c.Bind(&in); err != nil {
		return err
	}
	in.Who = c.User
	if !in.File {
		if err := c.two("restore", 0, i18n.Note("take_the_server_back_to_time", "time", in.At.UTC().Format("2006-01-02 15:04:05 UTC"))); err != nil {
			return err
		}
	}
	if err := c.App.GoBack(in); err != nil {
		return err
	}
	return c.JSON(c.App.MomentsWork())
}

func listStorage(c *Ctx) error {
	out := []model.StorageLocation{}
	c.DB.Order("type, id").Find(&out)
	bin := c.App.BinSize()
	for i := range out {
		out[i].BinBytes = bin[out[i].ID]
		c.DB.Model(&model.Station{}).Where("media_storage_id = ? OR recordings_storage_id = ? OR podcasts_storage_id = ?", out[i].ID, out[i].ID, out[i].ID).Count(&out[i].Stations)
		if t := c.App.Transfer(out[i].ID); t != nil {
			out[i].Transfer = t
		}
	}
	return c.JSON(out)
}

func saveStorage(c *Ctx, l *model.StorageLocation) error {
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
			l.Path = path.Join(root, l.Type, cmp.Or(core.Slug(l.Name), strings.ToLower(core.Token(6))))
		}
		l.Path = path.Clean(l.Path)
		if !storage.Under(l.Path, root) || l.Path == root {
			return bad("the_path_must_be_inside_folder", "folder", root)
		}
		for _, d := range []string{"stations", "art", "keys", "tmp", "uploads", "geo", "waveforms", "prints", "cache", "branding", "voices", "speech", "transcripts", "clips", "messages", "submissions", "continuous", "waiting", "lines", "mirrors", "openregia.log", "standby.json", "reels"} {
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
	defer storage.Close(d)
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

func createStorage(c *Ctx) error {
	l := &model.StorageLocation{Adapter: "local"}
	if err := saveStorage(c, l); err != nil {
		return err
	}
	c.Audit("create", "storage", l.ID, l.Name, nil)
	return c.JSON(l)
}

func editStorage(c *Ctx) error {
	var l model.StorageLocation
	if err := c.DB.First(&l, c.ID("id")).Error; err != nil {
		return err
	}
	if err := saveStorage(c, &l); err != nil {
		return err
	}
	c.Audit("update", "storage", l.ID, l.Name, nil)
	return c.JSON(l)
}

func storageFree(c *Ctx, id uint) error {
	var n int64
	c.DB.Raw(`SELECT (SELECT count(*) FROM stations WHERE media_storage_id = @id OR recordings_storage_id = @id OR podcasts_storage_id = @id)
		+ (SELECT count(*) FROM podcasts WHERE storage_id = @id) + (SELECT count(*) FROM stations WHERE (air_log->>'storage_id')::bigint = @id)
		+ (SELECT count(*) FROM air_parts WHERE storage_id = @id)`, map[string]any{"id": id}).Scan(&n)
	if n > 0 {
		return bad("the_storage_is_used")
	}
	c.DB.Model(&model.StorageLocation{}).Where("mirror_id = ? OR move_to = ? OR id = ? AND move_to > 0", id, id, id).Count(&n)
	if n > 0 {
		return bad("another_storage_is_using")
	}
	if s := c.App.Settings(); s.BackupEnabled && s.BackupStorageID == id || s.BackupContinuous && s.BackupContinuousStorage == id {
		return bad("the_backups_go_to_this_storage")
	}
	return nil
}

// target checks the storage that receives a copy: it must be empty of other uses.
func copyTarget(c *Ctx) (*model.StorageLocation, *model.StorageLocation, error) {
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

func moveStorage(c *Ctx) error {
	l, to, err := copyTarget(c)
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
	if err := storageFree(c, to.ID); err != nil {
		return err
	}
	if err := c.App.MoveStorage(l.ID, to.ID); err != nil {
		return err
	}
	c.Audit("update", "storage", l.ID, l.Name, map[string]any{"move_to": []any{"", to.Name}})
	return c.OK()
}

func cancelMove(c *Ctx) error {
	c.App.CancelMove(c.ID("id"))
	return c.OK()
}

func mirrorStorage(c *Ctx) error {
	l, to, err := copyTarget(c)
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
		if err := storageFree(c, to.ID); err != nil {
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
}

func deleteStorage(c *Ctx) error {
	id := c.ID("id")
	if err := storageFree(c, id); err != nil {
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
		kind := "tracks"
		if l.Type == model.StoreBackup {
			kind = "backup"
		}
		if err := c.two(kind, 0, i18n.Note("delete_the_storage_name_and_its_files", "name", l.Name)); err != nil {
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
	c.App.ForgetTracks(id)
	if err := c.DB.Delete(&model.StorageLocation{}, id).Error; err != nil {
		return err
	}
	c.App.Store.Forget(id)
	c.Audit("delete", "storage", id, "", nil)
	return c.OK()
}

func createBackup(c *Ctx) error {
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
}

func chosenBackup(c *Ctx) (storage.Driver, string, error) {
	var l model.StorageLocation
	if err := c.DB.Where("type = ?", model.StoreBackup).First(&l, c.QInt("storage", 0, 1<<30)).Error; err != nil {
		return nil, "", err
	}
	p := storage.Clean(c.Q("path"))
	if !core.IsBackup(p) {
		return nil, "", errNotFound
	}
	d, err := c.App.Store.For(&l)
	return d, p, err
}

func downloadBackup(c *Ctx) error { // it contains the password hashes: administrators only
	d, p, err := chosenBackup(c)
	if err != nil {
		return err
	}
	return serveFile(c, d, p, path.Base(p), true)
}

func deleteBackup(c *Ctx) error {
	d, p, err := chosenBackup(c)
	if err != nil {
		return err
	}
	if err := c.two("backup", 0, i18n.Note("delete_the_backup_name", "name", p)); err != nil {
		return err
	}
	if err := d.Delete(p); err != nil {
		return err
	}
	c.Audit("delete", "backup", "", p, nil)
	return c.OK()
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
