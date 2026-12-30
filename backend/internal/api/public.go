package api

import (
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

func newUUID() string { return uuid.NewString() }

func origin(r *http.Request) string {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

const requestable = `id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id WHERE p.station_id = ? AND p.is_enabled AND NOT p.is_jingle AND p.source = 'songs' AND p.%s)`

func (s *Server) publicRoutes() {
	const base = "/api/public/{station}"
	// open: always available. The others need the public page to be on.
	pub := func(method, sub, summary string, open bool, fn Handler) {
		s.handle(method, base+sub, "public", summary, func(c *Ctx) error {
			st, err := s.station(c.R.PathValue("station"))
			if err != nil {
				return err
			}
			if !open && !st.EnablePublicPage && (c.User == nil || !core.CanStation(c.User, st.ID, "view")) {
				return errNotFound
			}
			c.Station = st
			c.W.Header().Set("Access-Control-Allow-Origin", "*")
			return fn(c)
		})
	}
	s.mux.HandleFunc("OPTIONS /api/public/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-OpenRegia")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(204)
	})

	s.handle("GET", "/api/public/stations", "public", "all_stations_with_whats_on_air", func(c *Ctx) error {
		c.W.Header().Set("Access-Control-Allow-Origin", "*")
		var sts []model.Station
		c.DB.Where("is_enabled AND enable_public_page").Order(clause.OrderBy{Expression: clause.Expr{SQL: "id = ? DESC, name", Vars: []any{c.App.Settings().MainStationID}}}).Find(&sts) // the main station comes first
		out := []any{}
		for _, st := range sts {
			out = append(out, map[string]any{"nowplaying": c.App.Engine(st.ID).NowPlaying(), "branding": publicBranding(&st)})
		}
		return c.JSON(out)
	})

	pub("GET", "", "station_page", false, func(c *Ctx) error {
		st := c.Station
		var pods, od, shows int64
		c.DB.Model(&model.Show{}).Where("station_id = ? AND is_enabled", st.ID).Count(&shows)
		c.DB.Model(&model.Podcast{}).Where("station_id = ? AND is_enabled", st.ID).Count(&pods)
		if st.EnableOnDemand {
			c.DB.Model(&model.Media{}).Where("storage_id = ? AND "+core.Replayable, st.MediaStorageID, st.ID).Count(&od)
		}
		return c.JSON(map[string]any{"standby": c.App.StandbyAddress(), "nowplaying": c.App.Engine(st.ID).NowPlaying(), "branding": publicBranding(st), "theme": publicTheme(&st.Branding), "votes": st.EnableVotes, "messages": st.EnableMessages, "voice_messages": st.EnableMessages && st.EnableVoiceMessages, "next_vote": st.NextVote.Enabled, "requests": st.EnableRequests,
			"on_demand": od > 0, "on_demand_download": st.EnableOnDemandDownload, "podcasts": pods, "shows": shows, "djs": st.EnableStreamers, "recommends": st.Recommend.Enabled || st.Recommend.MainLink})
	})
	pub("GET", "/recommended", "other_stations_suggested_on_the_page", false, func(c *Ctx) error {
		r := c.Station.Recommend
		out := map[string]any{"title": r.Title, "place": cmp.Or(r.Place, "bottom"), "style": cmp.Or(r.Style, "cards"), "show_song": r.ShowSong, "stations": recommended(c), "main": nil}
		if m := c.App.MainStation(); r.MainLink && m != nil && m.ID != c.Station.ID {
			out["main"] = map[string]string{"name": m.Name, "short_name": m.ShortName}
		}
		return c.JSON(out)
	})
	pub("GET", "/nowplaying", "whats_on_air", true, func(c *Ctx) error {
		return c.JSON(c.App.Engine(c.Station.ID).NowPlaying())
	})
	pub("GET", "/nowplaying.txt", "title_on_air_as_plain_text", true, func(c *Ctx) error {
		np := c.App.Engine(c.Station.ID).NowPlaying()
		c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.W.Header().Set("Cache-Control", "no-store")
		if np.Now != nil {
			fmt.Fprint(c.W, np.Now.Text)
		}
		return nil
	})
	pub("GET", "/events", "whats_on_air_in_real_time", true, func(c *Ctx) error {
		return s.sse(c, c.Station.ID, true, func(send func(string, any)) {
			send("nowplaying", c.App.Engine(c.Station.ID).NowPlaying())
			if b := c.App.Engine(c.Station.ID).NextVote(); b != nil {
				send("next-vote", b)
			}
		})
	})

	pub("GET", "/stage", "what_devices_need_to_draw_the_video", false, s.stage)
	pub("GET", "/look", "how_the_live_video_looks", false, func(c *Ctx) error {
		return c.JSON(map[string]any{"look": json.RawMessage(lookOf(c.Station)), "branding": publicBranding(c.Station), "on": c.App.Engine(c.Station.ID).Filming()})
	})
	pub("GET", "/camera", "the_camera_of_the_host", false, s.reel)
	pub("GET", "/heard", "the_moment_a_player_started_from", false, func(c *Ctx) error {
		at, ok := c.App.Hub.Heard(c.Station.ID, c.Q("tag"))
		if !ok {
			return errNotFound
		}
		return c.JSON(map[string]int64{"at": at.UnixMilli()})
	})

	// ------------------------------------------------ images
	pub("GET", "/art/{id}", "cover_of_a_track", true, func(c *Ctx) error {
		if id := strings.TrimSuffix(c.R.PathValue("id"), ".jpg"); id != "default" {
			var m model.Media
			if c.DB.Where("storage_id = ? AND unique_id = ?", c.Station.MediaStorageID, id).First(&m).Error == nil && m.ArtAt > 0 {
				if serveImage(c, c.App.MediaArt(&m)) {
					return nil
				}
			}
		}
		return defaultArt(c)
	})
	pub("GET", "/branding/{kind}", "logo_background_or_default_cover", true, func(c *Ctx) error {
		k := c.R.PathValue("kind")
		if _, ok := brandFiles[k]; ok && serveImage(c, c.brandPath(k)) {
			return nil
		}
		if k == "logo" {
			return defaultArt(c)
		}
		return errNotFound
	})
	pub("GET", "/picture/{id}", "picture_of_a_theme", true, func(c *Ctx) error {
		if id := c.R.PathValue("id"); pictureID.MatchString(id) && serveImage(c, c.App.PicturePath(c.Station.ID, id)) {
			return nil
		}
		return errNotFound
	})
	pub("GET", "/streamer-art/{id}", "dj_photo", true, func(c *Ctx) error {
		var d model.Streamer
		if c.DB.Where("station_id = ?", c.Station.ID).First(&d, c.ID("id")).Error == nil && serveImage(c, c.App.Path("art", "streamer", itoa(d.ID)+".jpg")) {
			return nil
		}
		return defaultArt(c)
	})
	pub("GET", "/manifest.webmanifest", "manifest_to_install_the_page", true, func(c *Ctx) error {
		st := c.Station
		c.W.Header().Set("Content-Type", "application/manifest+json")
		icon := "/api/public/" + st.ShortName + "/branding/logo?v=" + st.Branding.Logo
		typ := "image/svg+xml"
		if st.Branding.Logo != "" {
			typ = "image/png"
		}
		start := "/" + st.ShortName
		if id, err := strconv.Atoi(c.Q("show")); err == nil && id > 0 { // installed from the page of a show, to get its alerts on iPhone
			start += "/show/" + strconv.Itoa(id)
		}
		return c.JSON(map[string]any{"name": st.Name, "short_name": st.Name, "id": "/" + st.ShortName, "start_url": start, "scope": "/" + st.ShortName, "display": "standalone", "background_color": "#ffffff", "theme_color": cmp.Or(st.Branding.Accent, "#e4572e"),
			"icons": []any{map[string]string{"src": icon, "sizes": "any", "type": typ, "purpose": "any"}}})
	})

	// ------------------------------------------------ schedule, requests, votes, messages
	pub("GET", "/schedule", "schedule_for_the_week", false, func(c *Ctx) error {
		now := time.Now().In(c.Loc())
		from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, c.Loc())
		return c.JSON(named(c, calendar(c, from, from.AddDate(0, 0, 7), false)))
	})
	s.publicShows(pub)
	type songView struct {
		ID     string  `json:"id"`
		Title  string  `json:"title"`
		Artist string  `json:"artist"`
		Album  string  `json:"album"`
		Length float64 `json:"length"`
		Art    string  `json:"art"`
	}
	songs := func(c *Ctx, flag string) error {
		q := searchMedia(c.DB.Model(&model.Media{}).Where("storage_id = ? AND "+fmt.Sprintf(requestable, flag), c.Station.MediaStorageID, c.Station.ID), c.Q("q"))
		var total int64
		q.Session(&gorm.Session{}).Count(&total)
		var ms []model.Media
		q.Order("lower(artist), lower(title), id").Limit(c.QInt("limit", 50, 100)).Offset(c.QInt("offset", 0, 1<<30)).Find(&ms)
		out := []songView{}
		for _, m := range ms {
			out = append(out, songView{m.UniqueID, m.Title, m.Artist, m.Album, m.Length, fmt.Sprintf("/api/public/%s/art/%s?v=%d", c.Station.ShortName, m.UniqueID, m.ArtAt)})
		}
		return c.JSON(map[string]any{"total": total, "rows": out})
	}
	pub("GET", "/requests", "tracks_that_can_be_requested", false, func(c *Ctx) error {
		if !c.Station.EnableRequests {
			return bad("requests_are_closed")
		}
		return songs(c, "in_requests")
	})
	pub("POST", "/requests", "request_a_track", false, func(c *Ctx) error {
		var in struct{ ID, Name, Message string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		st := c.Station
		if !st.EnableRequests {
			return bad("requests_are_closed")
		}
		var m model.Media
		if c.DB.Where("storage_id = ? AND unique_id = ? AND "+fmt.Sprintf(requestable, "in_requests"), st.MediaStorageID, in.ID, st.ID).First(&m).Error != nil {
			return bad("this_track_cant_be_requested")
		}
		var n int64
		if c.DB.Model(&model.SongRequest{}).Where("station_id = ? AND played_at IS NULL AND media_id = ?", st.ID, m.ID).Count(&n); n > 0 {
			return bad("this_track_has_already_been_requested")
		}
		if c.DB.Model(&model.SongRequest{}).Where("station_id = ? AND ip_hash = ? AND (played_at IS NULL OR created_at > ?)", st.ID, c.IPHash(), time.Now().Add(-5*time.Minute)).Count(&n); n > 0 {
			return bad("you_already_have_a_pending_request")
		}
		if st.RequestThreshold > 0 {
			c.DB.Model(&model.SongHistory{}).Where("station_id = ? AND song_id = ? AND started_at > ?", st.ID, m.SongID, time.Now().Add(-time.Duration(st.RequestThreshold)*time.Minute)).Count(&n)
			if n > 0 {
				return bad("this_track_aired_recently_try_again")
			}
		}
		if !s.limit.Allow("req:"+c.Net(), 6, time.Hour) {
			return errSlow
		}
		r := &model.SongRequest{StationID: st.ID, MediaID: m.ID, IPHash: c.IPHash(), Name: clip(in.Name, 60), Message: clip(in.Message, 280), CreatedAt: time.Now()}
		if err := c.DB.Create(r).Error; err != nil {
			return err
		}
		e := c.App.Engine(st.ID)
		e.MarkDirty()
		c.App.Bus.Publish(st.ID, "request", nil, false)
		return c.OK()
	})
	pub("POST", "/vote", "vote_for_the_track_on_air_value", false, func(c *Ctx) error {
		var in struct {
			SongID string `json:"song_id"`
			Value  int
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !c.Station.EnableVotes {
			return bad("voting_is_off")
		}
		if !s.limit.Allow("vote:"+c.Net(), 60, time.Hour) {
			return errSlow
		}
		var h model.SongHistory // only what aired recently can be voted
		if in.SongID == "" || c.DB.Where("station_id = ? AND song_id = ? AND started_at > ?", c.Station.ID, in.SongID, time.Now().Add(-3*time.Hour)).Order("id DESC").First(&h).Error != nil {
			return bad("this_track_is_no_longer")
		}
		if in.Value == 0 {
			c.DB.Where("station_id = ? AND song_id = ? AND ip_hash = ?", c.Station.ID, in.SongID, c.IPHash()).Delete(&model.SongVote{})
		} else {
			v := &model.SongVote{StationID: c.Station.ID, SongID: in.SongID, IPHash: c.IPHash(), Value: 1, Title: h.Title, Artist: h.Artist, CreatedAt: time.Now()}
			if in.Value < 0 {
				v.Value = -1
			}
			c.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "station_id"}, {Name: "song_id"}, {Name: "ip_hash"}}, DoUpdates: clause.AssignmentColumns([]string{"value", "created_at"})}).Create(v)
		}
		var sum int
		c.DB.Model(&model.SongVote{}).Where("station_id = ? AND song_id = ?", c.Station.ID, in.SongID).Select("coalesce(sum(value),0)").Scan(&sum)
		return c.JSON(map[string]int{"votes": sum})
	})
	pub("POST", "/messages", "write_to_the_studio", false, func(c *Ctx) error {
		var in struct{ Name, Text string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !c.Station.EnableMessages {
			return bad("messages_are_off")
		}
		if in.Text = clip(in.Text, 500); in.Text == "" {
			return bad("write_a_message")
		}
		if !s.limit.Allow("msg:"+c.Net(), 5, 10*time.Minute) {
			return errSlow
		}
		m := &model.StudioMessage{StationID: c.Station.ID, Name: clip(in.Name, 60), Text: in.Text, IPHash: c.IPHash(), CreatedAt: time.Now()}
		if err := c.DB.Create(m).Error; err != nil {
			return err
		}
		c.App.NewMessage(m)
		return c.OK()
	})

	pub("POST", "/voice-message", "record_a_message_for_the_studio", false, func(c *Ctx) error {
		if !c.Station.EnableVoiceMessages || !c.Station.EnableMessages {
			return bad("voice_messages_are_off")
		}
		if !s.limit.Allow("voice:"+c.Net(), 6, 10*time.Minute) || !s.limit.Allow("voices:"+itoa(c.Station.ID), 60, time.Hour) {
			return errSlow
		}
		var waiting int64 // whoever wants to fill the disk finds it closed
		if c.DB.Model(&model.StudioMessage{}).Where("station_id = ? AND length > 0", c.Station.ID).Count(&waiting); waiting >= 1000 {
			return bad("the_studio_has_too_many_messages_to_listen_to")
		}
		f, err := saveTemp(c, 6<<20)
		if err != nil {
			return err
		}
		defer os.Remove(f)
		m := &model.StudioMessage{StationID: c.Station.ID, Name: clip(c.Q("name"), 60), IPHash: c.IPHash(), CreatedAt: time.Now()}
		if err := c.App.VoiceMessage(c.R.Context(), m, f); err != nil {
			return &Error{400, err, ""}
		}
		c.App.NewMessage(m)
		return c.OK()
	})
	pub("GET", "/next-vote", "the_vote_for_the_next_track", true, func(c *Ctx) error { return c.JSON(c.App.Engine(c.Station.ID).NextVote()) })
	pub("POST", "/next-vote", "vote_for_the_next_track", false, func(c *Ctx) error {
		var in struct {
			ID     string
			Choice int
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if in.ID == "" || !s.limit.Allow("next:"+c.Net(), 60, 10*time.Minute) {
			return errSlow
		}
		b, err := c.App.Engine(c.Station.ID).Vote(in.ID, "page "+c.IPHash(), in.Choice)
		if err != nil {
			return &Error{400, err, ""}
		}
		return c.JSON(b)
	})

	// ------------------------------------------------ on demand
	pub("GET", "/ondemand", "tracks_to_listen_to_on_demand", false, func(c *Ctx) error {
		if !c.Station.EnableOnDemand {
			return errNotFound
		}
		return songs(c, "in_on_demand")
	})
	pub("GET", "/ondemand/{id}/audio", "audio_of_an_on_demand_track", false, func(c *Ctx) error {
		st := c.Station
		dl := c.Q("download") == "1"
		if !st.EnableOnDemand || dl && !st.EnableOnDemandDownload {
			return errNotFound
		}
		var m model.Media
		if err := c.DB.Where("storage_id = ? AND unique_id = ? AND "+core.Replayable, st.MediaStorageID, c.R.PathValue("id"), st.ID).First(&m).Error; err != nil {
			return err
		}
		d, err := c.App.Driver(m.StorageID)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", audio.Mime(m.Path))
		return serveFile(c, d, m.Path, core.SafeName(songLine(&m))+path.Ext(m.Path), dl)
	})

	// ------------------------------------------------ podcasts
	type podView struct {
		ID          uint     `json:"id"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Author      string   `json:"author"`
		Categories  []string `json:"categories"`
		Art         string   `json:"art"`
		Feed        string   `json:"feed"`
		Explicit    bool     `json:"explicit"`
		Episodes    int64    `json:"episodes"`
		Download    bool     `json:"download"`
	}
	view := func(c *Ctx, p *model.Podcast) podView {
		v := podView{p.ID, p.Title, p.Description, p.Author, p.Categories, fmt.Sprintf("/api/public/%s/podcasts/%d/art.jpg?v=%d", c.Station.ShortName, p.ID, p.ArtAt), fmt.Sprintf("/%s/podcast/%d/feed", c.Station.ShortName, p.ID), p.Explicit, 0, p.AllowDownload}
		c.DB.Model(&model.Episode{}).Where("podcast_id = ? AND (publish_at IS NULL OR publish_at <= now()) AND (media_path <> '' OR media_id IS NOT NULL)", p.ID).Count(&v.Episodes)
		return v
	}
	pod := func(c *Ctx) (*model.Podcast, error) {
		var p model.Podcast
		return &p, c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).First(&p, c.ID("id")).Error
	}
	epi := func(c *Ctx) (*model.Podcast, *model.Episode, error) {
		p, err := pod(c)
		if err != nil {
			return nil, nil, err
		}
		var e model.Episode
		if err := c.DB.Where("podcast_id = ?", p.ID).First(&e, c.ID("episode")).Error; err != nil {
			return nil, nil, err
		}
		if !core.Published(&e) && (c.User == nil || !core.CanStation(c.User, c.Station.ID, "podcasts")) {
			return nil, nil, errNotFound
		}
		return p, &e, nil
	}
	pub("GET", "/podcasts", "podcast", true, func(c *Ctx) error {
		var ps []model.Podcast
		c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).Order("title").Find(&ps)
		out := []podView{}
		for i := range ps {
			out = append(out, view(c, &ps[i]))
		}
		return c.JSON(out)
	})
	pub("GET", "/podcasts/{id}", "podcast_with_its_episodes", true, func(c *Ctx) error {
		p, err := pod(c)
		if err != nil {
			return err
		}
		var es []model.Episode
		c.DB.Where("podcast_id = ? AND (publish_at IS NULL OR publish_at <= now()) AND (media_path <> '' OR media_id IS NOT NULL)", p.ID).Order("coalesce(publish_at, created_at) DESC, id DESC").Limit(500).Find(&es)
		eps := []map[string]any{}
		for _, e := range es {
			d := e.CreatedAt
			if e.PublishAt != nil {
				d = *e.PublishAt
			}
			ext := strings.ToLower(path.Ext(e.MediaName))
			b := fmt.Sprintf("/api/public/%s/podcasts/%d/episodes/%d", c.Station.ShortName, p.ID, e.ID)
			eps = append(eps, map[string]any{"id": e.ID, "title": e.Title, "description": e.Description, "date": d, "length": e.Length, "season": e.Season, "number": e.Number, "explicit": e.Explicit, "audio": b + "/audio" + cmp.Or(ext, ".mp3"), "art": fmt.Sprintf("%s/art.jpg?v=%d", b, e.ArtAt)})
		}
		return c.JSON(map[string]any{"podcast": view(c, p), "episodes": eps})
	})
	pub("GET", "/podcasts/{id}/art.jpg", "podcast_cover", true, func(c *Ctx) error {
		if p, err := pod(c); err == nil && p.ArtAt > 0 && serveImage(c, podcastArt(c, p)) {
			return nil
		}
		return defaultArt(c)
	})
	pub("GET", "/podcasts/{id}/episodes/{episode}/{file}", "audio_or_cover_of_an_episode", true, func(c *Ctx) error {
		p, e, err := epi(c)
		if err != nil {
			return err
		}
		if strings.HasPrefix(c.R.PathValue("file"), "art") {
			if e.ArtAt > 0 && serveImage(c, episodeArt(c, e)) || p.ArtAt > 0 && serveImage(c, podcastArt(c, p)) {
				return nil
			}
			return defaultArt(c)
		}
		sid, file, name, ok := c.App.EpisodeFile(p, e)
		if !ok {
			return errNotFound
		}
		d, err := c.App.Driver(sid)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", cmp.Or(e.Mime, audio.Mime(file)))
		c.W.Header().Set("Cache-Control", "public, max-age=3600")
		return serveFile(c, d, file, name, p.AllowDownload && c.Q("download") == "1")
	})
}

// recommended lists the stations to suggest right now: only those with an open page, and only
// at the chosen times, in the time zone of the station that suggests them.
func recommended(c *Ctx) []any {
	out, r := []any{}, c.Station.Recommend
	if !r.Enabled {
		return out
	}
	loc, err := time.LoadLocation(c.Station.Timezone)
	if err != nil {
		loc = time.UTC
	}
	for _, x := range r.Stations {
		st := c.App.PublicStation(x.StationID)
		if st == nil || st.ID == c.Station.ID || (len(x.Slots) > 0 && !schedule.Active(x.Slots, time.Now().In(loc))) {
			continue
		}
		np := c.App.Engine(st.ID).NowPlaying()
		if (x.When == "on_air" && !np.Online) || (x.When == "live" && !np.Live.Active) {
			continue
		}
		out = append(out, map[string]any{"nowplaying": np, "branding": publicBranding(st), "text": x.Text})
	}
	return out
}

func publicBranding(st *model.Station) map[string]any {
	b := st.Branding
	base := "/api/public/" + st.ShortName + "/branding/"
	img := func(kind, v string) string {
		if v == "" {
			return ""
		}
		return base + kind + "?v=" + v
	}
	return map[string]any{"accent": cmp.Or(b.Accent, "#e4572e"), "logo": img("logo", b.Logo), "background": img("background", b.Background), "tagline": b.Tagline, "contacts": b.Contacts, "privacy": b.Privacy,
		"instagram": b.Instagram, "facebook": b.Facebook, "whatsapp": b.Whatsapp, "offline_message": b.OfflineMsg, "css": b.PublicCSS, "js": b.PublicJS}
}

func serveImage(c *Ctx, p string) bool {
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	if c.Q("v") != "" {
		c.W.Header().Set("Cache-Control", "public, max-age=2592000")
	} else {
		c.W.Header().Set("Cache-Control", "public, max-age=60")
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	http.ServeContent(c.W, c.R, p, fi.ModTime(), f)
	return true
}

// defaultArt uses the station's cover, or draws one in its color.
func defaultArt(c *Ctx) error {
	st := c.Station
	if st.Branding.DefaultArt != "" && serveImage(c, c.brandPath("default_art")) {
		return nil
	}
	ini := ""
	for _, w := range strings.Fields(st.Name) {
		if r := []rune(w)[0]; unicode.IsLetter(r) || unicode.IsDigit(r) {
			ini += string(unicode.ToUpper(r))
		}
		if len([]rune(ini)) == 2 {
			break
		}
	}
	col := st.Branding.Accent
	if !hexColor.MatchString(col) {
		col = "#e4572e"
	}
	h := c.W.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	fmt.Fprintf(c.W, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 600"><rect width="600" height="600" fill="%s"/><g fill="none" stroke="#fff" stroke-opacity=".22" stroke-width="26"><circle cx="0" cy="600" r="180"/><circle cx="0" cy="600" r="290"/><circle cx="0" cy="600" r="400"/><circle cx="0" cy="600" r="510"/></g><text x="548" y="236" text-anchor="end" font-family="system-ui,Segoe UI,Helvetica,Arial,sans-serif" font-size="210" font-weight="800" letter-spacing="-8" fill="#fff">%s</text></svg>`, col, html.EscapeString(ini))
	return nil
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
