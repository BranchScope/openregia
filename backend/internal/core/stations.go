package core

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// How a station is born, copied and deleted.

// freeShortName is the first address nobody has yet, beginning with the one given.
func (a *App) freeShortName(base string) string {
	for i, s := 1, base; ; s = base + "-" + strconv.Itoa(i) {
		var n int64
		if a.DB.Model(&model.Station{}).Where("short_name = ?", s).Count(&n); n == 0 {
			return s
		}
		i++
	}
}

// DropFallback is for an emergency track nobody wants any more. Its file stays: the engine that is on air may be playing it,
// and would end without it. See tidyFallbacks.
func (a *App) DropFallback(st *model.Station) {
	if st.FallbackPath != "" {
		_ = os.Chtimes(st.FallbackPath, time.Time{}, time.Now())
	}
}

// tidyFallbacks takes away the emergency tracks of before, when no engine is playing them and nobody can undo any more. A copied
// station once had the same file as the original.
func (e *Engine) tidyFallbacks() {
	l, _ := filepath.Glob(e.dir("courtesy-*"))
	for _, f := range l {
		var n int64
		if i, err := os.Stat(f); err == nil && time.Since(i.ModTime()) > time.Duration(e.app.Settings().BinDays)*24*time.Hour &&
			e.app.DB.Model(&model.Station{}).Where("fallback_path = ?", f).Count(&n).Error == nil && n == 0 {
			os.Remove(f)
		}
	}
}

func (a *App) CreateStation(st *model.Station) error {
	st.ShortName = Slug(st.ShortName)
	if st.ShortName == "" {
		st.ShortName = Slug(st.Name)
	}
	if st.ShortName == "" && strings.TrimSpace(st.Name) != "" { // a name in letters an address cannot have
		st.ShortName = a.freeShortName("radio")
	}
	if err := ValidShortName(st.ShortName); err != nil {
		return err
	}
	if _, err := time.LoadLocation(st.Timezone); err != nil || st.Timezone == "" {
		st.Timezone = "UTC"
	}
	if st.Broadcast.CrossfadeType == "" {
		st.Broadcast = model.DefaultBroadcast()
		st.Broadcast.LiveMessage = a.T(i18n.Key("live"))
	}
	st.ID, st.UUID, st.ApiSecret, st.HarborPass, st.CreatedAt = 0, "", Token(24), Token(18), time.Now()
	tx := a.DB.Begin()
	defer tx.Rollback()
	for _, x := range []struct {
		typ  string
		dst  *uint
		name string
	}{{model.StoreMedia, &st.MediaStorageID, i18n.Key("station_music")}, {model.StoreRecordings, &st.RecordingsStorageID, i18n.Key("station_recordings")}, {model.StorePodcasts, &st.PodcastsStorageID, i18n.Key("station_podcasts")}} {
		if *x.dst != 0 {
			continue
		}
		l := &model.StorageLocation{Type: x.typ, Name: a.T(x.name, "station", st.Name), Adapter: "local", Path: a.Path(x.typ, st.ShortName)}
		if err := tx.Create(l).Error; err != nil {
			return err
		}
		*x.dst = l.ID
	}
	if err := tx.Create(st).Error; err != nil {
		if strings.Contains(err.Error(), "duplicat") {
			return i18n.Err("a_station_with_this_address_already")
		}
		return err
	}
	if err := ApplyQuality(tx, st.ID, QualitySets["best"]); err != nil {
		return err
	}
	tx.Create(&model.Playlist{StationID: st.ID, Name: a.T(i18n.Key("general_rotation")), Description: a.T(i18n.Key("all_the_uploaded_music_when_nothing")), IsEnabled: true, Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, Weight: 3, AvoidDuplicates: true, InRequests: true, InOnDemand: true, Color: "#2f6f73", CreatedAt: time.Now(),
		Folders: []model.PlaylistFolder{{Path: ""}}}) // the root: whatever gets uploaded goes on air by itself
	if err := tx.Commit().Error; err != nil {
		return err
	}
	a.Engine(st.ID).Reload()
	return nil
}

var reserved = map[string]bool{"api": true, "listen": true, "hls": true, "assets": true, "login": true, "setup": true, "recover": true, "station": true, "stations": true, "system": true, "account": true, "embed": true, "dj": true, "podcast": true, "admin": true, "internal": true, "locales": true, "live": true, "docs": true}

func ValidShortName(s string) error {
	if s == "" || Slug(s) != s {
		return i18n.Err("the_short_address_can_only_contain")
	}
	if reserved[s] {
		return i18n.Err("the_address_name_is_reserved_choose", "name", s)
	}
	return nil
}

// DeleteStation stops the processes before touching the database, so none is left orphaned.
func (a *App) DeleteStation(id uint, files bool) error {
	var st model.Station
	if err := a.DB.First(&st, id).Error; err != nil {
		return err
	}
	a.dropEngine(id)
	defer a.TendPhones()
	defer a.TendHomes()
	a.syncRelayMounts(&model.Station{ID: id}, nil)
	var clips []model.Clip
	a.DB.Where("station_id = ?", id).Find(&clips)
	for i := range clips {
		_ = a.DeleteClip(&clips[i])
	}
	var pods, lives []uint
	a.DB.Model(&model.LiveSession{}).Where("station_id = ?", id).Pluck("id", &lives)
	for _, l := range lives {
		a.discardWords(recordingKey(l))
	}
	var messages []model.StudioMessage
	a.DB.Where("station_id = ? AND length > 0", id).Find(&messages)
	for i := range messages {
		a.DropMessage(&messages[i])
	}
	a.DropPractices("station_id = ?", id)
	if files {
		var air []model.AirPart
		a.DB.Where("station_id = ?", id).Find(&air)
		a.DropAir(air)
	}
	os.RemoveAll(a.Path("air", utoa(id)))
	var prepared []uint
	a.DB.Model(&model.PreparedShow{}).Where("station_id = ?", id).Pluck("id", &prepared)
	for _, p := range prepared {
		a.discardLocal(a.talkDir(p))
	}
	var reels []uint
	a.DB.Model(&model.Reel{}).Where("station_id = ?", id).Pluck("id", &reels)
	for _, r := range reels {
		a.discardLocal(a.reelDir(r))
	}
	var serials []model.Serial
	a.DB.Where("station_id = ?", id).Find(&serials)
	for i := range serials {
		a.forgetSerialWords(&serials[i])
	}
	var casts []uint
	a.DB.Model(&model.Newscast{}).Where("station_id = ?", id).Pluck("id", &casts)
	for _, x := range casts {
		a.DropCast(x)
	}
	a.DropAsks("station_id = ?", id)
	a.DB.Model(&model.TelegramChat{}).Where("station_id = ?", id).Update("station_id", 0)
	a.DB.Model(&model.Podcast{}).Where("station_id = ?", id).Pluck("id", &pods)
	if len(pods) > 0 {
		for _, p := range pods {
			a.ForgetPodcastWords(p)
		}
		a.DB.Where("podcast_id IN ?", pods).Delete(&model.Episode{})
	}
	var events []uint
	a.DB.Model(&model.Event{}).Where("station_id = ?", id).Pluck("id", &events)
	for _, e := range events {
		a.discardLocal(a.EventArt(e))
	}
	var faces []uint
	a.DB.Model(&model.MemoryPerson{}).Where("station_id = ? AND art_at > 0", id).Pluck("id", &faces)
	for _, p := range faces {
		a.discardLocal(a.PersonArt(p))
	}
	a.DB.Where("station_id = ?", id).Delete(&model.MemoryPerson{})
	var old []uint
	a.DB.Model(&model.Tape{}).Where("station_id = ?", id).Pluck("id", &old)
	for _, t := range old {
		a.StopTape(t)
		a.discardWords(tapeKey(t))
	}
	var open []model.ArchiveItem
	a.DB.Select("id", "pictures").Where("station_id = ?", id).Find(&open)
	for _, x := range open {
		a.discardWords(archiveKey(x.ID))
		for _, p := range x.Pictures {
			a.discardLocal(a.ArchiveArt(x.ID, p.ID))
		}
	}
	var posters []uint
	a.DB.Model(&model.Poster{}).Where("station_id = ? AND art_at > 0", id).Pluck("id", &posters)
	for _, p := range posters {
		a.discardLocal(a.PosterArt(p))
	}
	a.DB.Exec(`DELETE FROM schedule_items WHERE playlist_id IN (SELECT id FROM playlists WHERE station_id = ?) OR streamer_id IN (SELECT id FROM streamers WHERE station_id = ?)`, id, id)
	for _, m := range []any{&model.Season{}, &model.YearPage{}, &model.Poster{}, &model.Post{}, &model.SocialAccount{}, &model.Serial{}, &model.PastMark{}, &model.PastMorning{}, &model.MemoryVisit{}, &model.MemoryEntry{}, &model.ArchivePiece{}, &model.ArchiveItem{}, &model.ArchiveAsk{}, &model.Tape{}, &model.NewsItem{}, &model.Newscast{}, &model.NewsDesk{}, &model.Bed{}, &model.Reel{}, &model.SmartHome{}, &model.DeckKey{}, &model.ListenerDay{}, &model.PersonCode{}, &model.InsteadPlay{}, &model.Experiment{}, &model.EpisodePlay{}, &model.PreparedShow{}, &model.BoardItem{}, &model.QueueItem{}, &model.Playlist{}, &model.LiveSession{}, &model.PlanRun{}, &model.ShiftLog{}, &model.GuestConsent{}, &model.Feed{}, &model.PhoneLine{}, &model.Streamer{}, &model.Clock{}, &model.RotationDate{}, &model.Passage{}, &model.Rundown{}, &model.Goal{}, &model.Language{}, &model.MatchStep{}, &model.Match{}, &model.Gift{}, &model.GiftDoor{}, &model.SupportPlan{}, &model.Supporter{}, &model.Computer{}, &model.Eye{}, &model.Fetch{}, &model.Mount{}, &model.HlsStream{}, &model.Relay{}, &model.SongHistory{}, &model.SongRequest{}, &model.SongVote{}, &model.ChartWeek{}, &model.GivenShow{}, &model.TakenShow{}, &model.Quiz{}, &model.VenueNight{}, &model.MonthPost{}, &model.OpenNumbers{}, &model.ShopPlace{}, &model.ShopSay{}, &model.StatusStop{}, &model.StatusWork{}, &model.AdSales{}, &model.Quote{}, &model.BulletinPlan{}, &model.BulletinIssue{}, &model.BulletinReader{}, &model.MonthSponsor{}, &model.MonthPage{}, &model.MonthSent{}, &model.Campaign{}, &model.Announcement{},
		&model.StudioMessage{}, &model.Pad{}, &model.Jingle{}, &model.Audition{}, &model.Submission{}, &model.Shift{}, &model.DJChat{}, &model.Automation{}, &model.Alarm{}, &model.Listener{}, &model.Analytics{}, &model.Webhook{}, &model.LiveVideo{}, &model.ViewerSample{}, &model.Show{}, &model.PushSub{}, &model.HeartList{}, &model.RoomMessage{}, &model.RoomPerson{}, &model.Event{}, &model.BotCall{}, &model.BotAccount{}, &model.SftpUser{}, &model.Podcast{}, &model.AirPart{}, &model.RolePermission{}} {
		if err := a.DB.Where("station_id = ?", id).Delete(m).Error; err != nil {
			return err
		}
	}
	a.DB.Where("station_id = ?", id).Delete(&model.TwoRule{})
	a.DB.Where("station_id = ? AND result = ''", id).Delete(&model.TwoAsk{}) // what was done stays written
	if err := a.DB.Delete(&st).Error; err != nil {
		return err
	}
	a.dropEngine(id) // who was hearing it may have woken it up again while its row was still there: a new station with its name would not be heard
	a.letters.forget()
	if a.Settings().MainStationID == id {
		_ = a.UpdateSettings(func(s *Settings) error { s.MainStationID, s.MainHome = 0, false; return nil })
	}
	a.discardLocal(a.Path("stations", strconv.FormatUint(uint64(id), 10)))
	a.discardLocal(a.Path("submissions", utoa(id)))
	a.discardLocal(a.Path("branding", "pictures", strconv.FormatUint(uint64(id), 10)))
	for _, k := range brandKinds {
		a.discardLocal(a.BrandPath(&st, k))
	}
	for _, sid := range []uint{st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID} {
		var used int64
		a.DB.Model(&model.Station{}).Where("media_storage_id = ? OR recordings_storage_id = ? OR podcasts_storage_id = ?", sid, sid, sid).Count(&used)
		var l model.StorageLocation
		if used > 0 || !files || a.DB.First(&l, sid).Error != nil {
			continue
		}
		a.DB.Where("storage_id = ?", sid).Delete(&model.Media{})
		a.DB.Where("storage_id = ?", sid).Delete(&model.UnprocessableMedia{})
		a.DB.Delete(&l)
		if l.Adapter == "local" && strings.HasPrefix(filepath.Clean(l.Path), filepath.Clean(a.Cfg.DataDir)+string(filepath.Separator)) {
			os.RemoveAll(l.Path)
		}
	}
	return nil
}

// CloneStation copies a station: only the chosen parts, and never the music.
func (a *App) CloneStation(src uint, name, short string, parts map[string]bool) (*model.Station, error) {
	var o model.Station
	if err := a.DB.First(&o, src).Error; err != nil {
		return nil, err
	}
	n := o
	n.Name, n.ShortName = name, cmp.Or(short, Slug(name))
	n.RecordingsStorageID, n.PodcastsStorageID = 0, 0
	n.Alexa = model.Alexa{}                                                          // a skill belongs to one station
	n.Found.Sent, n.Found.Waves, n.Found.Tell, n.Found.Cars = nil, nil, false, false // the answers stay, and each one is listed on its own
	n.Status = model.StatusPage{}
	n.FallbackPath = ""
	n.Meanwhile = model.Meanwhile{Words: o.Meanwhile.Words}
	n.Swap, n.YearShown = nil, 0
	n.PlanB = model.PlanB{}       // its playlist and its recordings are of the other library
	n.AirLog = model.AirLog{}     // it takes room on the disk: the other station chooses for itself
	n.Access.Invite.MediaID = nil // a recording of the other library
	n.Words, n.Consent.Since = model.WordsHunt{}, nil
	n.Privacy.On, n.Privacy.Read = false, nil // the words stay, and somebody reads them before they are public
	if n.Consent.On {                         // the questions are the same, the answers belong to who gave them to the other station
		n.Consent.Since = new(time.Now())
	}
	n.Submit.On = false // a page that takes files from everybody: somebody opens it on purpose
	n.Archive.On = false
	if !parts["media"] {
		n.MediaStorageID = 0
	}
	if err := a.CreateStation(&n); err != nil {
		return nil, err
	}
	a.copyBranding(&o, &n)
	if to := a.Path("stations", utoa(n.ID), "courtesy-"+Token(8)+".mp3"); o.FallbackPath != "" && copyFile(o.FallbackPath, to) {
		n.FallbackPath = to
		a.DB.Model(&n).Update("fallback_path", to)
	}
	err := a.DB.Transaction(func(tx *gorm.DB) error {
		c := copier{db: tx, from: o.ID, to: n.ID}
		c.posterLook()
		playlists := map[uint]uint{} // the original and its copy
		if parts["mounts"] {
			c.mounts()
		}
		if parts["playlists"] {
			playlists = c.playlists(parts["media"])
			copyRows(&c, func(s *model.Season) { // its clocks and its DJs stay there: somebody looks at it before it is ready
				s.ID, s.StationID, s.IsEnabled, s.Told = 0, c.to, false, ""
				for i := range s.Playlists {
					s.Playlists[i].PlaylistID = playlists[s.Playlists[i].PlaylistID]
				}
				s.Clocks, s.DJs = []model.SeasonClock{}, []model.SeasonDJ{}
			})
		}
		n.NextVote.PlaylistID = playlists[o.NextVote.PlaylistID] // without the copy of that playlist, from all the others
		n.Submit.Playlist = playlists[o.Submit.Playlist]
		c.check(tx.Model(&n).Select("NextVote", "Submit").Updates(&n))
		if parts["media"] {
			copyRows(&c, func(p *model.Pad) { p.ID, p.StationID = 0, c.to })
			copyRows(&c, func(b *model.Bed) { b.ID, b.StationID = 0, c.to })
		}
		if parts["streamers"] {
			c.streamers()
		}
		if parts["webhooks"] {
			copyRows(&c, func(w *model.Webhook) {
				w.ID, w.StationID, w.LastSent, w.LastError = 0, c.to, nil, ""
				w.IsEnabled = false // copied turned off: it avoids double announcements
			})
		}
		return c.err
	})
	if err != nil { // half a copy is of no use
		_ = a.DeleteStation(n.ID, true)
		return nil, err
	}
	if parts["mounts"] {
		a.copyIntros(o.ID, n.ID)
	}
	a.Engine(n.ID).Reload()
	return &n, nil
}

// copier copies the parts of a station. After an error it does nothing more, and err says which one.
type copier struct {
	db       *gorm.DB
	from, to uint
	err      error
}

func (c *copier) check(r *gorm.DB) {
	if c.err == nil {
		c.err = r.Error
	}
}

// copyRows copies what belongs to the station, after change has made it a thing of the new one.
func copyRows[T any](c *copier, change func(*T), with ...string) {
	q := c.db.Where("station_id = ?", c.from).Order("id")
	for _, w := range with {
		q = q.Preload(w)
	}
	var rows []T
	c.check(q.Find(&rows))
	for i := range rows {
		change(&rows[i])
		if c.err == nil {
			c.check(c.db.Create(&rows[i]))
		}
	}
}

func (c *copier) mounts() {
	c.check(c.db.Where("station_id = ?", c.to).Delete(&model.Mount{}))
	c.check(c.db.Where("station_id = ?", c.to).Delete(&model.HlsStream{}))
	copyRows(c, func(m *model.Mount) { m.ID, m.StationID, m.IntroPath = 0, c.to, "" })
	copyRows(c, func(h *model.HlsStream) { h.ID, h.StationID = 0, c.to })
}

func (c *copier) streamers() {
	copyRows(c, func(s *model.Streamer) {
		s.ID, s.StationID, s.ArtAt = 0, c.to, 0
		s.Schedule = slices.DeleteFunc(s.Schedule, func(it model.ScheduleItem) bool { return it.EventID != nil }) // its night is of the other station
		for i := range s.Schedule {
			s.Schedule[i].ID, s.Schedule[i].StreamerID = 0, nil
		}
	}, "Schedule")
}

// playlists copies the playlists, with their tracks when the music is the same. It tells which copy each one has.
func (c *copier) playlists(tracks bool) map[uint]uint {
	c.check(c.db.Where("station_id = ?", c.to).Delete(&model.Playlist{}))
	var ps []model.Playlist
	c.check(c.db.Preload("Schedule").Preload("Folders").Where("station_id = ?", c.from).Order("id").Find(&ps))
	copies := map[uint]uint{}
	for i := range ps {
		p := &ps[i]
		old := p.ID
		p.ID, p.StationID, p.QueueResetAt, p.SeasonOn = 0, c.to, time.Time{}, nil
		for i := range p.Schedule {
			p.Schedule[i].ID, p.Schedule[i].PlaylistID = 0, nil
		}
		for i := range p.Folders {
			p.Folders[i].ID, p.Folders[i].PlaylistID = 0, 0
		}
		if c.err != nil {
			return copies
		}
		c.check(c.db.Create(p))
		copies[old] = p.ID
		if tracks {
			c.check(c.db.Exec(`INSERT INTO playlist_media (playlist_id, media_id, position, shuffle_pos, pending, from_folder, from_rules)
				SELECT ?, media_id, position, shuffle_pos, true, from_folder, from_rules FROM playlist_media WHERE playlist_id = ?`, p.ID, old))
		}
	}
	for i := range ps { // lineups must point to the copies, not to the originals
		if g := &ps[i]; g.Source == model.SourceGroup {
			for j := range g.Members {
				g.Members[j].PlaylistID = copies[g.Members[j].PlaylistID]
			}
			c.check(c.db.Model(g).Select("Members").Updates(g))
		}
	}
	return copies
}
