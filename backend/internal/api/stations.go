package api

import (
	"bytes"
	"cmp"
	"io"
	"regexp"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
)

func stationView(c *Ctx, st *model.Station) *model.Station {
	e := c.App.Engine(st.ID)
	st.IsRunning, st.NeedsRestart, st.AsksGuests = e.Running(), e.NeedsRestart(), st.Consent.Since != nil
	if core.CanStation(c.User, st.ID, "profile") {
		st.PrivacyNews = c.App.NoticeNews(st)
	}
	if st.Submit.On && core.CanStation(c.User, st.ID, "media") {
		st.Artists = c.App.WaitingSubmissions(st.ID)
	}
	if b := &st.Broadcast; !core.CanStation(c.User, st.ID, "profile") { // the code can have passwords in it
		b.StereoToolKey, b.CustomTop, b.CustomBeforeFade, b.CustomBeforeLive, b.CustomBeforeOutput, b.CustomBottom = "", "", "", "", "", ""
	}
	return st
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// brandFiles are the images of a station, with their largest size.
var brandFiles = map[string]int{"default_art": 1200, "background": 2400, "logo": 600}

func (c *Ctx) brandPath(kind string) string {
	return c.App.BrandPath(c.Station, kind)
}

func checkRecommend(st *model.Station) error {
	r := &st.Recommend
	if !oneOf(r.Place, "", "bottom", "top") || !oneOf(r.Style, "", "cards", "list", "banner") {
		return bad("invalid_layout_of_the_recommended_stations")
	}
	seen := map[uint]bool{st.ID: true}
	keep := []model.Recommended{}
	for _, x := range r.Stations {
		if x.StationID == 0 || seen[x.StationID] {
			continue
		}
		seen[x.StationID] = true
		if !oneOf(x.When, "", "always", "on_air", "live") {
			return bad("invalid_layout_of_the_recommended_stations")
		}
		if err := checkSchedule(x.Slots); err != nil {
			return err
		}
		keep = append(keep, x)
	}
	r.Stations = keep
	return nil
}

// checkStation keeps the settings of a station within what works. What runs as code, on the server or in the browser of
// whoever listens, is only for administrators: for everyone else it stays as it was.
func checkStation(c *Ctx, old, st *model.Station) error {
	if !core.IsSuper(c.User) {
		o, n := old.Broadcast, &st.Broadcast
		n.CustomTop, n.CustomBeforeFade, n.CustomBeforeLive, n.CustomBeforeOutput, n.CustomBottom = o.CustomTop, o.CustomBeforeFade, o.CustomBeforeLive, o.CustomBeforeOutput, o.CustomBottom
		n.StereoToolLibrary, n.StereoToolPreset, n.StereoToolKey = o.StereoToolLibrary, o.StereoToolPreset, o.StereoToolKey
		st.Branding.PublicJS = old.Branding.PublicJS
	}
	st.Name = core.OneLine(st.Name)
	st.Branding.DefaultArt, st.Branding.Background, st.Branding.Logo = old.Branding.DefaultArt, old.Branding.Background, old.Branding.Logo // these change with the files
	if st.Branding.Accent != "" && !hexColor.MatchString(st.Branding.Accent) {
		return bad("the_color_must")
	}
	if err := checkRecommend(st); err != nil {
		return err
	}
	if err := checkThemes(&st.Branding); err != nil {
		return err
	}
	br := &st.Broadcast
	if !oneOf(br.CrossfadeType, "none", "normal", "smart") || !oneOf(br.Processing, "none", "soft", "radio", "voice", "ear", "stereotool") || !oneOf(br.HLSSound, "", "plain", "ear") {
		return bad("invalid_audio_setting")
	}
	if br.SampleRate != int(stream.HighRate) {
		br.SampleRate = 0
	}
	br.Ear.Kept()
	br.HLSEar.Kept()
	br.CrossfadeSeconds, br.QueueLength = clamp(br.CrossfadeSeconds, 0, 15), int(clamp(float64(br.QueueLength), 1, 25))
	br.DJBuffer, br.ListenBuffer, br.LoudnessTarget = clamp(br.DJBuffer, 0.5, 30), clamp(br.ListenBuffer, 0.5, stream.MaxBurst), clamp(br.LoudnessTarget, -30, -8)
	br.HLSSegment, br.HLSSegments = clamp(br.HLSSegment, 2, 10), int(clamp(float64(br.HLSSegments), 3, 20))
	if br.CleanRecordings != "copy" && br.CleanRecordings != "use" {
		br.CleanRecordings = ""
	}
	br.SleepMinutes = min(max(br.SleepMinutes, 0), 24*60)
	if br.AfterLive != "next" {
		br.AfterLive = ""
	}
	if err := core.CheckSites(&st.Access); err != nil {
		return &Error{400, err, ""}
	}
	if br.CuePoints != "music" {
		br.CuePoints = ""
	}
	br.SilenceSeconds, br.DJTimeout = clamp(br.SilenceSeconds, 0, 600), int(clamp(float64(br.DJTimeout), 5, 300))
	if br.SafetySeconds = min(br.SafetySeconds, core.MostSafety); !(br.SafetySeconds > 0) {
		br.SafetySeconds = 0
	} else {
		br.SafetySeconds = core.Lateness(st, 0)
	}
	if br.SafetyJingle > 0 && c.DB.Where("storage_id = ?", st.MediaStorageID).First(&model.Media{}, br.SafetyJingle).Error != nil {
		br.SafetyJingle = 0
	}
	st.BackMinutes = int(clamp(float64(st.BackMinutes), 0, 60))
	st.HistoryItems = int(clamp(float64(st.HistoryItems), 0, 50))
	return nil
}

const station = "/api/stations/{station}"

func (s *Server) stationRoutes() {
	s.handle("GET", "/api/stations", "user", "stations_you_can_access", listStations)
	s.handle("POST", "/api/stations", "global:stations", "create_a_station", createStation)
	s.handle("POST", station+"/clone", "global:stations", "duplicate_a_station", cloneStation)
	s.handle("GET", station+"/sites", "station:profile", "other_sites_and_the_invitation", otherSites)
	s.handle("DELETE", station, "global:stations", "delete_a_station", deleteStation)
	s.handle("GET", station, "station:view", "station_profile", func(c *Ctx) error { return c.JSON(stationView(c, c.Station)) })
	s.handle("PUT", station, "station:profile", "edit_the_station", editStation)
	s.handle("POST", station+"/branding/{kind}", "station:profile", "upload_a_logo_background_or_default", uploadBrandImage)
	s.handle("DELETE", station+"/branding/{kind}", "station:profile", "remove_an_image", removeBrandImage)
	s.handle("POST", station+"/pictures", "station:profile", "upload_a_picture_for_a_theme", uploadPicture)
	s.handle("GET", station+"/calendar", "station:view", "schedule_for_a_range_of_dates", stationCalendar)
}

func listStations(c *Ctx) error {
	var sts []model.Station
	c.DB.Order("name").Find(&sts)
	out := []any{}
	for i := range sts {
		if !core.CanStation(c.User, sts[i].ID, "view") {
			continue
		}
		e := c.App.Engine(sts[i].ID)
		np := e.NowPlaying()
		m := toMap(stationView(c, &sts[i]))
		m["nowplaying"] = np
		out = append(out, m)
	}
	return c.JSON(out)
}

func createStation(c *Ctx) error {
	st := &model.Station{IsEnabled: true, EnablePublicPage: true, EnableStreamers: true, EnableHLS: true, RequestDelay: 0, RequestThreshold: 15, HistoryItems: 5, DisconnectBan: 60, Broadcast: model.DefaultBroadcast(), Branding: model.Branding{Accent: "#e4572e"}}
	b, err := readBody(c)
	if err != nil {
		return err
	}
	if err := patch(st, b); err != nil {
		return err
	}
	if strings.TrimSpace(st.Name) == "" {
		return bad("give_the_station_a_name")
	}
	if err := checkStation(c, &model.Station{}, st); err != nil {
		return err
	}
	st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID = checkStore(c, st.MediaStorageID, model.StoreMedia), 0, 0
	if err := c.App.CreateStation(st); err != nil {
		return err
	}
	c.Audit("create", "station", st.ID, st.Name, nil)
	_ = c.App.Engine(st.ID).Start()
	return c.JSON(st)
}

func cloneStation(c *Ctx) error {
	st := c.Station
	var in struct {
		Name  string
		Short string          `json:"short_name"`
		Parts map[string]bool `json:"parts"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return bad("give_the_new_station_a_name")
	}
	n, err := c.App.CloneStation(st.ID, in.Name, in.Short, in.Parts)
	if err != nil {
		return err
	}
	c.Audit("create", "station", n.ID, i18n.Note("name_copy_of_original", "name", n.Name, "original", st.Name), nil)
	return c.JSON(n)
}

func deleteStation(c *Ctx) error {
	st := c.Station
	if c.Q("confirm") != st.ShortName {
		return bad("to_confirm_type_the_stations_short")
	}
	what := i18n.Note("delete_the_station_name", "name", st.Name)
	if c.Q("files") == "1" {
		what = i18n.Note("delete_the_station_name_and_its_files", "name", st.Name)
	}
	if err := c.two("station", st.ID, what); err != nil {
		return err
	}
	if err := c.App.DeleteStation(st.ID, c.Q("files") == "1"); err != nil {
		return err
	}
	c.Audit("delete", "station", st.ID, st.Name, nil)
	return c.OK()
}

// checkProfile is for who writes the settings of a station, in the page or in a file.
func checkProfile(c *Ctx, old, st *model.Station) error {
	admin := core.CanGlobal(c.User, "stations")
	if !admin { // whoever manages only the profile cannot move the station
		st.IsEnabled, st.ShortName, st.MaxListeners = old.IsEnabled, old.ShortName, old.MaxListeners
		st.MediaStorageID, st.RecordingsStorageID, st.PodcastsStorageID = old.MediaStorageID, old.RecordingsStorageID, old.PodcastsStorageID
	}
	if strings.TrimSpace(st.Name) == "" {
		return bad("the_name_cant_be_empty")
	}
	if err := core.ValidShortName(st.ShortName); err != nil {
		return err
	}
	if _, err := time.LoadLocation(st.Timezone); err != nil {
		return bad("unknown_time_zone")
	}
	if err := checkStation(c, old, st); err != nil {
		return err
	}
	if err := core.CheckHost(&st.Host); err != nil {
		return &Error{400, err, ""}
	}
	core.CheckChart(&st.Chart, old.Chart)
	st.Pronunciations = core.CheckPronunciations(st.Pronunciations)
	if core.CheckNextVote(&st.NextVote); st.NextVote.PlaylistID > 0 && c.DB.Where("station_id = ?", st.ID).First(&model.Playlist{}, st.NextVote.PlaylistID).Error != nil {
		st.NextVote.PlaylistID = 0
	}
	core.CheckMeanwhile(&st.Meanwhile)
	if m := &st.Meanwhile; m.PlaylistID > 0 && c.DB.Where("station_id = ?", st.ID).First(&model.Playlist{}, m.PlaylistID).Error != nil || m.MediaID > 0 && c.DB.Where("storage_id = ?", st.MediaStorageID).First(&model.Media{}, m.MediaID).Error != nil {
		m.Play, m.PlaylistID, m.MediaID = "", 0, 0
	}
	if admin && st.MediaStorageID != old.MediaStorageID && checkStore(c, st.MediaStorageID, model.StoreMedia) == 0 {
		return bad("invalid_music_storage")
	}
	return nil
}

func editStation(c *Ctx) error {
	b, err := readBody(c)
	if err != nil {
		return err
	}
	old := *c.Station
	before := toMap(c.Station)
	st := c.Station
	if err := patch(st, b); err != nil {
		return err
	}
	if err := checkProfile(c, &old, st); err != nil {
		return err
	}
	if err := c.DB.Save(st).Error; err != nil {
		return err
	}
	if old.ShortName != st.ShortName {
		c.App.RenameBranding(&old, st)
	}
	c.Audit("update", "station", st.ID, st.Name, diff(before, toMap(st)))
	e := c.App.Engine(st.ID)
	e.Reload()
	if old.Timezone != st.Timezone {
		c.App.MoveEventSlots(st.ID)
	}
	if old.IsEnabled && !st.IsEnabled {
		go e.StopProc()
	} else if !old.IsEnabled && st.IsEnabled {
		_ = e.Start()
	}
	e.MarkDirty()
	if st.Host.Enabled && (!old.Host.Enabled || old.Host.Voice != st.Host.Voice) {
		go e.WakeHost()
	}
	if st.Access.OnlySites {
		go e.MakeInvite()
	}
	return c.JSON(stationView(c, st))
}

// otherSites is for the page where the station decides who may have it in their pages.
func otherSites(c *Ctx) error {
	e := c.App.Engine(c.Station.ID)
	ready, err := e.InviteState()
	wrong := ""
	if err != nil {
		wrong = i18n.Error(c.Lang(), err)
	}
	return c.JSON(map[string]any{"own": e.OwnSites(), "turned": e.TurnedAway(), "ready": ready, "wrong": wrong, "text": e.InviteText()})
}

func uploadBrandImage(c *Ctx) error {
	k := c.R.PathValue("kind")
	size, ok := brandFiles[k]
	if !ok {
		return errNotFound
	}
	from := io.Reader(c.R.Body)
	if k == "logo" { // larger than the pages need, for the directories that ask for it: see core.Logo
		b, err := io.ReadAll(io.LimitReader(c.R.Body, 25<<20))
		if err != nil {
			return err
		}
		if err := c.App.SaveImage(bytes.NewReader(b), c.brandPath("logo_large"), 1600); err != nil {
			return err
		}
		from = bytes.NewReader(b)
	}
	if err := c.App.SaveImage(from, c.brandPath(k), size); err != nil {
		return err
	}
	return c.setBrand(k, itoa(uint(time.Now().Unix())))
}

func removeBrandImage(c *Ctx) error {
	k := c.R.PathValue("kind")
	if _, ok := brandFiles[k]; !ok {
		return errNotFound
	}
	c.App.DiscardLocal(c.brandPath(k))
	if k == "logo" {
		c.App.DiscardLocal(c.brandPath("logo_large"))
	}
	return c.setBrand(k, "")
}

func uploadPicture(c *Ctx) error {
	id := core.Token(8)
	if err := c.App.SaveImage(c.R.Body, c.App.PicturePath(c.Station.ID, id), 1600); err != nil {
		return err
	}
	c.App.CleanPictures(c.Station)
	return c.JSON(map[string]string{"id": id})
}

func stationCalendar(c *Ctx) error {
	from, to := c.Range(7)
	if to.Sub(from) > 45*24*time.Hour {
		to = from.AddDate(0, 0, 45)
	}
	return c.JSON(calendar(c, from, to, true))
}

type calItem struct {
	Kind     string     `json:"kind"` // playlist, streamer, shared, event, break
	ID       uint       `json:"id"`
	ItemID   uint       `json:"item_id"`
	Title    string     `json:"title"`
	Color    string     `json:"color"`
	Start    time.Time  `json:"start"`
	End      time.Time  `json:"end"`
	Point    bool       `json:"point"`
	Enabled  bool       `json:"enabled"`
	LoopOnce bool       `json:"loop_once"`
	Show     uint       `json:"show,omitempty"`   // the show with a page of its own
	Season   uint       `json:"season,omitempty"` // the special period that gives it these times
	Back     *time.Time `json:"back,omitempty"`   // of a show on a break: when it starts again
}

func calendar(c *Ctx, from, to time.Time, all bool) []calItem {
	out := []calItem{}
	var pls []*model.Playlist
	q := c.DB.Preload("Schedule").Where("station_id = ?", c.Station.ID)
	if !all { // the public sees only real shows, not jingles and technical interruptions
		q = q.Where("NOT is_jingle AND type = 'default'")
	}
	q.Find(&pls)
	e := c.App.Engine(c.Station.ID)
	e.Wear(pls)
	for _, p := range pls {
		for _, s := range core.PlaylistSlots(p, from, to) {
			if s.On || all {
				out = append(out, calItem{"playlist", p.ID, s.Item.ID, p.Name, p.Color, s.Start, s.End, s.Point, s.On, s.Item.LoopOnce, 0, s.By, nil})
			}
		}
	}
	var djs []model.Streamer
	c.DB.Preload("Schedule").Where("station_id = ? AND is_active", c.Station.ID).Find(&djs)
	turns := c.App.Turns(c.Station.ID, 0, from, to)
	for _, d := range djs {
		for _, s := range core.DJSlots(&d, e.Seasons(), from, to) {
			if s.Item.EventID != nil { // it is there as an event
				continue
			}
			who, id := cmp.Or(d.DisplayName, d.Username), d.ID
			for _, t := range turns { // somebody else may have taken it
				if t.For == who && t.Start.Equal(s.Start) && t.End.Equal(s.End) {
					who, id = t.Name, t.DJ
				}
			}
			out = append(out, calItem{"streamer", id, s.Item.ID, who, "", s.Start, s.End, s.Point, true, false, 0, 0, nil})
		}
	}
	for _, b := range e.BreakSlots(from, to) {
		out = append(out, calItem{Kind: "break", ID: b.Show, Title: b.Name, Start: b.Start, End: b.End, Back: b.Back})
	}
	return append(append(out, takenItems(c, from, to)...), eventItems(c, from, to, all)...)
}

func (c *Ctx) setBrand(kind, v string) error {
	st := c.Station
	switch kind {
	case "default_art":
		st.Branding.DefaultArt = v
	case "background":
		st.Branding.Background = v
	case "logo":
		st.Branding.Logo = v
	}
	if err := c.DB.Model(st).Select("Branding").Updates(st).Error; err != nil {
		return err
	}
	c.newPicture("station", st.ID, st.Name, v != "")
	c.App.Engine(st.ID).Reload()
	return c.JSON(st.Branding)
}

func checkStore(c *Ctx, id uint, typ string) uint {
	var l model.StorageLocation
	if id != 0 && c.DB.Where("type = ?", typ).Where("NOT EXISTS (SELECT 1 FROM storage_locations o WHERE o.mirror_id = storage_locations.id OR o.move_to = storage_locations.id)").First(&l, id).Error == nil {
		return id
	}
	return 0
}
