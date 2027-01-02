package api

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
)

var userName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,40}$`)

// djRoutes: who goes live, their past shows, and who sends music by SFTP.
func (s *Server) djRoutes() {
	register(s, streamers)
	s.handle("POST", station+"/streamers/{id}/art", "station:streamers", "upload_the_djs_photo", uploadStreamerArt)
	s.handle("GET", station+"/broadcasts", "station:reports", "past_live_shows", pastShows)

	s.handle("GET", station+"/broadcasts/{id}/audio", "station:streamers", "listen_to_or_download_the_recording", recordingAudio)
	s.handle("GET", station+"/broadcasts/{id}/video", "station:streamers", "watch_or_download_the_video_of_a_live_show", recordingVideo)
	s.handle("GET", station+"/broadcasts/{id}/voices", "station:streamers", "download_each_voice_of_a_live_show", recordingVoices)
	s.handle("DELETE", station+"/broadcasts/{id}/video", "station:streamers", "delete_the_video_of_a_live_show", deleteRecordingVideo)
	s.handle("DELETE", station+"/broadcasts/{id}", "station:streamers", "delete_the_live_show", deleteLiveSession)
	s.handle("GET", station+"/connection", "station:view", "details_to_connect_a_dj_program", connectionDetails)
	register(s, sftpUsers)
	s.feedRoutes()
}

var streamers = resource[model.Streamer]{
	path: "streamers", perm: "streamers", class: "dj", name: (*model.Streamer).Name,
	query:    func(_ *Ctx, q *gorm.DB) *gorm.DB { return q.Preload("Schedule", "event_id IS NULL") },
	defaults: func(_ *Ctx, d *model.Streamer) { d.IsActive, d.RemindMinutes = true, 60 },
	// The recordings of a DJ stay under their name, unless who deletes the DJ wants them gone too.
	parting: func(c *Ctx, d *model.Streamer) error {
		if c.Q("recordings") == "delete" {
			var list []model.LiveSession
			if err := c.DB.Where("streamer_id = ? AND ended_at IS NOT NULL", d.ID).Find(&list).Error; err != nil {
				return err
			}
			for i := range list {
				if err := c.App.DeleteRecording(c.Station, &list[i]); err != nil {
					return err
				}
				if err := c.DB.Delete(&list[i]).Error; err != nil {
					return err
				}
			}
		}
		return c.DB.Model(&model.LiveSession{}).Where("streamer_id = ?", d.ID).Updates(map[string]any{"streamer_id": nil, "host": d.Name()}).Error
	},
	leaving: func(c *Ctx, d *model.Streamer) func() {
		c.DB.Where("streamer_id = ? OR taken_by = ?", d.ID, d.ID).Delete(&model.Shift{})
		c.DB.Where("streamer_id = ?", d.ID).Delete(&model.DJChat{})
		c.DB.Where("streamer_id = ?", d.ID).Delete(&model.Feed{})
		c.DB.Model(&model.Event{}).Where("streamer_id = ?", d.ID).Update("streamer_id", nil)
		return func() {}
	},
	check: func(c *Ctx, old, d *model.Streamer) error {
		d.Username = strings.TrimSpace(d.Username)
		if !userName.MatchString(d.Username) || strings.EqualFold(d.Username, "source") {
			return bad("the_username_can_contain_letters_numbers_dots")
		}
		if d.Password != "" {
			if strings.ContainsAny(d.Password, ":,") || len(d.Password) < 6 {
				return bad("the_password_needs_at_least_6")
			}
			d.PasswordHash = core.HashPassword(d.Password)
		} else if old == nil {
			return bad("choose_a_password_for_the_dj")
		}
		d.Password = ""
		d.RemindMinutes = int(clamp(float64(d.RemindMinutes), 0, 24*60))
		if d.IsActive && old != nil && !old.IsActive {
			d.BlockedUntil = nil
		}
		var n int64
		c.DB.Model(&model.Streamer{}).Where("station_id = ? AND lower(username) = lower(?) AND id <> ?", c.Station.ID, d.Username, d.ID).Count(&n)
		if n > 0 {
			return bad("a_dj_with_this_username_already")
		}
		was := &model.Streamer{}
		if old != nil {
			was = old
		}
		if err := checkSpan(was.Span(), d.Span()); err != nil {
			return err
		}
		if (old == nil || d.PasswordHash != was.PasswordHash || d.IsActive && !was.IsActive || !sameTime(d.EndsAt, was.EndsAt)) && !core.CanStation(c.User.Lasts(d.EndsAt), c.Station.ID, "streamers") {
			return bad("your_own_access_ends_before")
		}
		return checkSchedule(d.Schedule)
	},
	saved: func(_ *Ctx, tx *gorm.DB, _, d *model.Streamer) error { return saveSchedule(tx, nil, &d.ID, d.Schedule) },
	after: func(c *Ctx, old, d *model.Streamer) {
		c.App.Engine(c.Station.ID).DJsChanged()
		c.App.DoorsChanged()
		if old == nil || d != nil && (d.IsActive || !old.IsActive) {
			return
		}
		e := c.App.Engine(c.Station.ID) // who may not go live anymore does not stay live either
		if l := e.Live(); l != nil && l.StreamerID == old.ID {
			e.KickLive(0)
		}
	},
}

func uploadStreamerArt(c *Ctx) error {
	d, err := own[model.Streamer](c)
	if err != nil {
		return err
	}
	if err := c.App.SaveImage(c.R.Body, c.App.Path("art", "streamer", itoa(d.ID)+".jpg"), 1000); err != nil {
		return err
	}
	c.DB.Model(d).Update("art_at", time.Now().Unix())
	c.newPicture("dj", d.ID, d.Name(), true)
	return c.OK()
}

func pastShows(c *Ctx) error {
	q := c.DB.Model(&model.LiveSession{}).Where("station_id = ?", c.Station.ID)
	if id := c.QInt("streamer", 0, 1<<30); id > 0 {
		q = q.Where("streamer_id = ?", id)
	}
	var all struct {
		Total, Kept, Size int64
	}
	q.Session(&gorm.Session{}).Select(`count(*) AS total, count(*) FILTER (WHERE recording_path <> '' OR video_path <> '') AS kept,
		coalesce(sum(coalesce(recording_size, 0) + coalesce(edited_size, 0) + coalesce(clean_size, 0) + coalesce(video_size, 0) + coalesce(voices_size, 0)), 0) AS size`).Scan(&all)
	out := []model.LiveSession{}
	q.Preload("Streamer").Order("started_at DESC").Limit(c.QInt("limit", 50, 200)).Offset(c.QInt("offset", 0, 1<<30)).Find(&out)
	inPodcasts(c, out)
	c.App.MatchesOf(out)
	return c.JSON(map[string]any{"total": all.Total, "kept": all.Kept, "size": all.Size, "rows": out})
}

// inPodcasts says in which podcast each recording is. An episode that was deleted no longer counts.
func inPodcasts(c *Ctx, list []model.LiveSession) {
	var ids []uint
	for _, l := range list {
		if l.EpisodeID != nil {
			ids = append(ids, *l.EpisodeID)
		}
	}
	if ids == nil {
		return
	}
	var eps []model.Episode
	c.DB.Select("id", "podcast_id").Where("id IN ?", ids).Find(&eps)
	for i := range list {
		l := &list[i]
		k := slices.IndexFunc(eps, func(e model.Episode) bool { return l.EpisodeID != nil && e.ID == *l.EpisodeID })
		if k < 0 {
			l.EpisodeID = nil
		} else {
			l.PodcastID = eps[k].PodcastID
		}
	}
}

// liveSession is the live show asked for, with its DJ.
func liveSession(c *Ctx) (*model.LiveSession, error) {
	var l model.LiveSession
	return &l, c.DB.Preload("Streamer").Where("station_id = ?", c.Station.ID).First(&l, c.ID("id")).Error
}

// showName is how the log calls a live show: who was on, and when.
func showName(c *Ctx, l *model.LiveSession) string {
	return l.Who() + ", " + l.StartedAt.In(c.Loc()).Format("2006-01-02 15:04")
}

func recordingAudio(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil || l.RecordingPath == "" {
		return errNotFound
	}
	file := l.RecordingPath
	if c.Q("edited") == "1" {
		if file = l.EditedPath; file == "" {
			return errNotFound
		}
	} else if c.Q("clean") == "1" {
		if file = l.CleanPath; file == "" {
			return errNotFound
		}
	}
	d, err := c.App.Driver(c.Station.RecordingsStorageID)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", audio.Mime(file))
	return serveFile(c, d, file, strings.ReplaceAll(file, "/", "_"), c.Q("download") == "1")
}

func recordingVideo(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil || l.VideoPath == "" {
		return errNotFound
	}
	d, err := c.App.Driver(c.Station.RecordingsStorageID)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "video/mp4")
	return serveFile(c, d, l.VideoPath, strings.ReplaceAll(l.VideoPath, "/", "_"), c.Q("download") == "1")
}

func recordingVoices(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil || l.VoicesPath == "" {
		return errNotFound
	}
	d, err := c.App.Driver(c.Station.RecordingsStorageID)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", "application/zip")
	return serveFile(c, d, l.VoicesPath, strings.ReplaceAll(l.VoicesPath, "/", "_"), true)
}

func deleteRecordingVideo(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	if err := c.App.DeleteShowVideo(c.Station, l); err != nil {
		return err
	}
	c.Audit("delete", "recording", l.ID, showName(c, l), nil)
	return c.OK()
}

func deleteLiveSession(c *Ctx) error {
	l, err := liveSession(c)
	if err != nil {
		return err
	}
	if err := c.App.DeleteRecording(c.Station, l); err != nil {
		return err
	}
	if err := c.DB.Delete(l).Error; err != nil {
		return err
	}
	c.Audit("delete", "recording", l.ID, showName(c, l), nil)
	return c.OK()
}

func connectionDetails(c *Ctx) error {
	return c.JSON(map[string]string{"stream_port": c.App.Cfg.PublicStream, "shoutcast_port": c.App.Cfg.PublicShout, "sftp_port": c.App.Cfg.PublicSFTP, "mount": "/" + c.Station.ShortName, "base_url": c.App.Settings().BaseURL})
}

var sftpUsers = resource[model.SftpUser]{
	path: "sftp-users", perm: "media", class: "sftp_user", name: func(u *model.SftpUser) string { return u.Username },
	check: func(c *Ctx, old, u *model.SftpUser) error {
		if err := c.lasting("media"); err != nil {
			return err
		}
		if !userName.MatchString(u.Username) {
			return bad("the_username_can_contain_letters_numbers")
		}
		if u.Password != "" {
			if err := core.ValidPassword(u.Password); err != nil {
				return err
			}
			u.PasswordHash = core.HashPassword(u.Password)
		}
		for _, l := range strings.Split(strings.TrimSpace(u.PublicKeys), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(l)); err != nil {
					return bad("one_of_the_public_keys_isnt")
				}
			}
		}
		if old == nil && u.PasswordHash == "" && u.PublicKeys == "" {
			return bad("a_password_or_a_public_key")
		}
		u.Password = ""
		return nil
	},
}
