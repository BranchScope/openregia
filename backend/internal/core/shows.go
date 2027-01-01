package core

import (
	"cmp"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/storage"
)

// A show gathers what people know as one thing: the playlists and the DJs it is made of, with their times, its hosts,
// its recordings, the podcast these become, and the alerts for whoever does not want to miss it.

func utoa(n uint) string { return strconv.FormatUint(uint64(n), 10) }

// ShowTimes puts together the times of the playlists and of the DJs of a show.
func (a *App) ShowTimes(sh *model.Show) []model.ScheduleItem {
	var out []model.ScheduleItem
	a.DB.Where(`playlist_id IN (SELECT id FROM playlists WHERE station_id = ? AND id IN ? AND is_enabled) OR event_id IS NULL AND streamer_id IN (SELECT id FROM streamers WHERE station_id = ? AND id IN ? AND is_active)`,
		sh.StationID, append(sh.Playlists, 0), sh.StationID, append(sh.Streamers, 0)).Order("id").Find(&out)
	return out
}

// ShowOnAir tells whether a show is on air: its DJ is live, or it is the time of one of its playlists.
func (e *Engine) ShowOnAir(sh *model.Show) bool {
	if !e.Running() {
		return false
	}
	if l := e.Live(); l != nil {
		return slices.Contains(sh.Streamers, l.StreamerID)
	}
	if len(sh.Playlists) == 0 {
		return false
	}
	var items []model.ScheduleItem
	e.app.DB.Where("playlist_id IN (SELECT id FROM playlists WHERE station_id = ? AND id IN ? AND is_enabled)", sh.StationID, sh.Playlists).Find(&items)
	return schedule.Active(items, time.Now().In(e.Loc()))
}

// alertShows runs every minute: the shows made of playlists start by the clock.
func (a *App) alertShows() {
	for _, e := range a.running() {
		now := time.Now().In(e.Loc())
		var list []model.Show
		a.DB.Where("station_id = ? AND is_enabled AND alerts", e.id).Find(&list)
		for _, sh := range list {
			if len(sh.Playlists) == 0 {
				continue
			}
			var items []model.ScheduleItem
			a.DB.Where("playlist_id IN (SELECT id FROM playlists WHERE station_id = ? AND id IN ? AND is_enabled)", e.id, sh.Playlists).Find(&items)
			for _, s := range schedule.Between(items, now.Add(-3*time.Minute), now.Add(time.Second)) {
				if !s.Point && !s.Start.After(now) && now.Sub(s.Start) < 3*time.Minute && (sh.AlertedAt == nil || sh.AlertedAt.Before(s.Start)) {
					a.showStarts(e, &sh)
					break
				}
			}
		}
	}
}

// alertLive tells who follows the show of a DJ that the DJ is on air. Coming back after a drop is not a new start.
func (e *Engine) alertLive(streamer uint) {
	defer caught("shows")
	var list []model.Show
	e.app.DB.Where("station_id = ? AND is_enabled AND alerts AND streamers @> ?::jsonb", e.id, "["+utoa(streamer)+"]").Find(&list)
	for _, sh := range list {
		if sh.AlertedAt == nil || time.Since(*sh.AlertedAt) > 3*time.Hour {
			e.app.showStarts(e, &sh)
		}
	}
}

func (a *App) showStarts(e *Engine, sh *model.Show) {
	r := a.DB.Model(&model.Show{}).Where("id = ? AND alerted_at IS NOT DISTINCT FROM ?", sh.ID, sh.AlertedAt).Update("alerted_at", time.Now()) // only one of two that arrive together
	if r.Error != nil || r.RowsAffected == 0 {
		return
	}
	st := e.Station()
	if st.EnablePublicPage {
		go a.alert(&st, sh)
	}
}

func (a *App) ShowArt(id uint) string { return a.Path("art", "show", utoa(id)+".jpg") }

// ShowEpisode turns the recording of a live show into an episode of the podcast of its show, creating the podcast the first time.
func (a *App) ShowEpisode(sh *model.Show, l *model.LiveSession) (*model.Episode, error) {
	st := a.Engine(sh.StationID).Station()
	if l.RecordingPath == "" {
		return nil, i18n.Err("this_show_was_not_recorded")
	}
	var p model.Podcast
	if sh.PodcastID == nil || a.DB.Where("station_id = ?", sh.StationID).First(&p, *sh.PodcastID).Error != nil {
		p = model.Podcast{Title: sh.Name, Description: sh.Text, Author: strings.Join(sh.Hosts, ", ")}
		if err := a.newPodcast(&st, &p); err != nil {
			return nil, err
		}
		if f, err := os.Open(a.ShowArt(sh.ID)); err == nil {
			if a.SaveImage(f, a.Path("art", "podcast", utoa(p.ID)+".jpg"), 3000) == nil {
				a.DB.Model(&p).Update("art_at", time.Now().Unix())
			}
			f.Close()
		}
		sh.PodcastID = &p.ID
		if err := a.DB.Model(sh).Update("podcast_id", p.ID).Error; err != nil {
			return nil, err
		}
	}
	return a.episodeOf(&st, &p, l, sh.Name, strings.Join(sh.Hosts, ", "))
}

func (a *App) newPodcast(st *model.Station, p *model.Podcast) error {
	p.StationID, p.StorageID, p.GUID, p.Language, p.Author = st.ID, st.PodcastsStorageID, Token(16), a.Settings().Locale, cmp.Or(p.Author, st.Name)
	p.Categories, p.IsEnabled, p.Source, p.CreatedAt = []string{}, true, "manual", time.Now()
	return a.DB.Create(p).Error
}

// RecordingEpisode publishes a recording in a podcast, which is created if it is a new one.
func (a *App) RecordingEpisode(st *model.Station, l *model.LiveSession, p *model.Podcast, title string) (*model.Episode, error) {
	if l.RecordingPath == "" {
		return nil, i18n.Err("this_show_was_not_recorded")
	}
	if p.ID == 0 {
		if err := a.newPodcast(st, p); err != nil {
			return nil, err
		}
	}
	return a.episode(st, p, l, title, "")
}

// episodeOf copies a recording into a podcast, with its day next to the title.
func (a *App) episodeOf(st *model.Station, p *model.Podcast, l *model.LiveSession, title, about string) (*model.Episode, error) {
	return a.episode(st, p, l, title+", "+l.StartedAt.In(a.Engine(st.ID).Loc()).Format("2006-01-02"), about)
}

func (a *App) episode(st *model.Station, p *model.Podcast, l *model.LiveSession, title, about string) (*model.Episode, error) {
	e := &model.Episode{PodcastID: p.ID, GUID: Token(12), Title: title, Description: about, PublishAt: Ptr(time.Now()), CreatedAt: time.Now()}
	if err := a.DB.Create(e).Error; err != nil {
		return nil, err
	}
	if err := a.episodeSound(st, p, l, e); err != nil {
		a.DB.Delete(e)
		return nil, err
	}
	return e, a.DB.Model(l).Update("episode_id", e.ID).Error
}

// ReplaceEpisode puts the sound a recording has now, edited or cleaned, in the episode already made from it.
func (a *App) ReplaceEpisode(st *model.Station, l *model.LiveSession) error {
	var e model.Episode
	if err := a.DB.Preload("Podcast").First(&e, *l.EpisodeID).Error; err != nil {
		return err
	}
	old := e.MediaPath
	if e.MediaID != nil {
		old = "" // it was in the library, and stays there
	}
	if err := a.episodeSound(st, e.Podcast, l, &e); err != nil {
		return err
	}
	if old != "" && old != e.MediaPath {
		if d, err := a.Driver(e.Podcast.StorageID); err == nil {
			_ = a.Discard(e.Podcast.StorageID, d, old)
		}
	}
	return nil
}

// episodeSound fills an episode with a recording, with its cleaned copy if that is the one to use, or with the edited one if there is one.
func (a *App) episodeSound(st *model.Station, p *model.Podcast, l *model.LiveSession, e *model.Episode) error {
	from, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	to, err := a.Driver(p.StorageID)
	if err != nil {
		return err
	}
	file := cmp.Or(l.EditedPath, l.Sound())
	in, err := from.Open(file)
	if err != nil {
		return i18n.Err("the_recording_is_no_longer_there")
	}
	defer in.Close()
	ext := strings.ToLower(path.Ext(file))
	tmp, err := os.CreateTemp(a.Path("tmp"), "episode-*"+ext)
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	size, err := io.Copy(tmp, in)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	info, err := audio.Probe(tmp.Name())
	if err != nil {
		return i18n.Err("the_file_isnt_valid_audio")
	}
	dst := storage.Clean("podcast-" + utoa(p.ID) + "/" + utoa(e.ID) + "-" + strconv.FormatInt(time.Now().Unix(), 36) + ext)
	if err := to.Put(dst, tmp.Name()); err != nil {
		return err
	}
	name := SafeName(e.Title) + ext
	e.MediaPath, e.MediaName, e.Mime, e.Size, e.Length, e.MediaID = dst, name, audio.Mime(name), size, info.Duration, nil
	var cuts []audio.Cut
	if l.EditedPath != "" {
		cuts = l.Cuts
	}
	if e.RecordingID != nil && *e.RecordingID == l.ID {
		e.Chapters = moveChapters(e.Chapters, e.Cuts, cuts)
	}
	e.RecordingID, e.Cuts = &l.ID, cuts
	return a.SaveSound(p, e)
}

// publishLive publishes a new recording by itself, for the shows that want so.
func (a *App) publishLive(l *model.LiveSession) {
	var list []model.Show
	a.DB.Where("station_id = ? AND is_enabled AND auto_publish AND streamers @> ?::jsonb", l.StationID, "["+utoa(l.StreamerID)+"]").Order("id").Limit(1).Find(&list)
	for _, sh := range list {
		if no := a.Against(l.StationID, l.ID, "podcast"); no > 0 {
			slog.Info("recording not published by itself: not every guest agrees", "station", l.StationID, "recording", l.ID, "guests", no)
			return
		}
		if _, err := a.ShowEpisode(&sh, l); err != nil {
			slog.Error("recording not published", "station", l.StationID, "show", sh.ID, "err", err)
		}
	}
}

// DeleteShow removes what a show leaves behind. Its podcast stays.
func (a *App) DeleteShow(sh *model.Show) {
	a.discardLocal(filepath.Clean(a.ShowArt(sh.ID)))
	a.DB.Exec("UPDATE push_subs SET shows = coalesce((SELECT jsonb_agg(x) FROM jsonb_array_elements(shows) x WHERE x <> to_jsonb(?::int)), '[]') WHERE "+followsShow, sh.ID, sh.StationID, "["+utoa(sh.ID)+"]")
	a.DB.Where("station_id = ? AND "+followsNone, sh.StationID).Delete(&model.PushSub{})
}
