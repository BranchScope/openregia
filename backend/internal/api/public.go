package api

import (
	"fmt"
	"html"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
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

	s.handle("GET", "/api/public/stations", "public", "All stations with what's on air", func(c *Ctx) error {
		c.W.Header().Set("Access-Control-Allow-Origin", "*")
		var sts []model.Station
		c.DB.Where("is_enabled AND enable_public_page").Order("name").Find(&sts)
		out := []any{}
		for _, st := range sts {
			out = append(out, map[string]any{"nowplaying": c.App.Engine(st.ID).NowPlaying(), "branding": publicBranding(&st)})
		}
		return c.JSON(out)
	})

	pub("GET", "", "Station page", false, func(c *Ctx) error {
		st := c.Station
		var pods, od int64
		c.DB.Model(&model.Podcast{}).Where("station_id = ? AND is_enabled", st.ID).Count(&pods)
		if st.EnableOnDemand {
			c.DB.Model(&model.Media{}).Where("storage_id = ? AND "+core.Replayable, st.MediaStorageID, st.ID).Count(&od)
		}
		return c.JSON(map[string]any{"nowplaying": c.App.Engine(st.ID).NowPlaying(), "branding": publicBranding(st), "votes": st.EnableVotes, "messages": st.EnableMessages, "requests": st.EnableRequests,
			"on_demand": od > 0, "on_demand_download": st.EnableOnDemandDownload, "podcasts": pods, "djs": st.EnableStreamers})
	})
	pub("GET", "/nowplaying", "What's on air", true, func(c *Ctx) error {
		return c.JSON(c.App.Engine(c.Station.ID).NowPlaying())
	})
	pub("GET", "/nowplaying.txt", "Title on air as plain text", true, func(c *Ctx) error {
		np := c.App.Engine(c.Station.ID).NowPlaying()
		c.W.Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.W.Header().Set("Cache-Control", "no-store")
		if np.Now != nil {
			fmt.Fprint(c.W, np.Now.Text)
		}
		return nil
	})
	pub("GET", "/events", "What's on air, in real time (SSE)", true, func(c *Ctx) error {
		return s.sse(c, c.Station.ID, true, func(send func(string, any)) { send("nowplaying", c.App.Engine(c.Station.ID).NowPlaying()) })
	})

	// ------------------------------------------------ images
	pub("GET", "/art/{id}", "Cover of a track", true, func(c *Ctx) error {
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
	pub("GET", "/branding/{kind}", "Logo, background or default cover", true, func(c *Ctx) error {
		k := c.R.PathValue("kind")
		if _, ok := brandFiles[k]; ok && serveImage(c, c.brandPath(k)) {
			return nil
		}
		if k == "logo" {
			return defaultArt(c)
		}
		return errNotFound
	})
	pub("GET", "/streamer-art/{id}", "DJ photo", true, func(c *Ctx) error {
		var d model.Streamer
		if c.DB.Where("station_id = ?", c.Station.ID).First(&d, c.ID("id")).Error == nil && serveImage(c, c.App.Path("art", "streamer", itoa(d.ID)+".jpg")) {
			return nil
		}
		return defaultArt(c)
	})
	pub("GET", "/manifest.webmanifest", "Manifest to install the page as an app", true, func(c *Ctx) error {
		st := c.Station
		c.W.Header().Set("Content-Type", "application/manifest+json")
		icon := "/api/public/" + st.ShortName + "/branding/logo?v=" + st.Branding.Logo
		typ := "image/svg+xml"
		if st.Branding.Logo != "" {
			typ = "image/png"
		}
		return c.JSON(map[string]any{"name": st.Name, "short_name": st.Name, "start_url": "/" + st.ShortName, "scope": "/" + st.ShortName, "display": "standalone", "background_color": "#ffffff", "theme_color": first(st.Branding.Accent, "#e4572e"),
			"icons": []any{map[string]string{"src": icon, "sizes": "any", "type": typ, "purpose": "any"}}})
	})

	// ------------------------------------------------ schedule, requests, votes, messages
	pub("GET", "/schedule", "Schedule for the week", false, func(c *Ctx) error {
		now := time.Now().In(c.Loc())
		from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, c.Loc())
		return c.JSON(calendar(c, from, from.AddDate(0, 0, 7), false))
	})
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
	pub("GET", "/requests", "Tracks that can be requested", false, func(c *Ctx) error {
		if !c.Station.EnableRequests {
			return bad("Requests are closed")
		}
		return songs(c, "in_requests")
	})
	pub("POST", "/requests", "Request a track", false, func(c *Ctx) error {
		var in struct{ ID, Name, Message string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		st := c.Station
		if !st.EnableRequests {
			return bad("Requests are closed")
		}
		var m model.Media
		if c.DB.Where("storage_id = ? AND unique_id = ? AND "+fmt.Sprintf(requestable, "in_requests"), st.MediaStorageID, in.ID, st.ID).First(&m).Error != nil {
			return bad("This track can't be requested")
		}
		var n int64
		if c.DB.Model(&model.SongRequest{}).Where("station_id = ? AND played_at IS NULL AND media_id = ?", st.ID, m.ID).Count(&n); n > 0 {
			return bad("This track has already been requested: it will play soon")
		}
		if c.DB.Model(&model.SongRequest{}).Where("station_id = ? AND ip_hash = ? AND (played_at IS NULL OR created_at > ?)", st.ID, c.IPHash(), time.Now().Add(-5*time.Minute)).Count(&n); n > 0 {
			return bad("You already have a pending request: you can make another once it has aired")
		}
		if st.RequestThreshold > 0 {
			c.DB.Model(&model.SongHistory{}).Where("station_id = ? AND song_id = ? AND started_at > ?", st.ID, m.SongID, time.Now().Add(-time.Duration(st.RequestThreshold)*time.Minute)).Count(&n)
			if n > 0 {
				return bad("This track aired recently: try again later")
			}
		}
		if !s.limit.Allow("req:"+c.IP(), 6, time.Hour) {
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
	pub("POST", "/vote", "Vote for the track on air (value: 1, -1, 0)", false, func(c *Ctx) error {
		var in struct {
			SongID string `json:"song_id"`
			Value  int
		}
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !c.Station.EnableVotes {
			return bad("Voting is off")
		}
		if !s.limit.Allow("vote:"+c.IP(), 60, time.Hour) {
			return errSlow
		}
		var h model.SongHistory // only what aired recently can be voted
		if in.SongID == "" || c.DB.Where("station_id = ? AND song_id = ? AND started_at > ?", c.Station.ID, in.SongID, time.Now().Add(-3*time.Hour)).Order("id DESC").First(&h).Error != nil {
			return bad("This track is no longer on air")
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
	pub("POST", "/messages", "Write to the studio", false, func(c *Ctx) error {
		var in struct{ Name, Text string }
		if err := c.Bind(&in); err != nil {
			return err
		}
		if !c.Station.EnableMessages {
			return bad("Messages are off")
		}
		if in.Text = clip(in.Text, 500); in.Text == "" {
			return bad("Write a message")
		}
		if !s.limit.Allow("msg:"+c.IP(), 5, 10*time.Minute) {
			return errSlow
		}
		m := &model.StudioMessage{StationID: c.Station.ID, Name: clip(in.Name, 60), Text: in.Text, IPHash: c.IPHash(), CreatedAt: time.Now()}
		if err := c.DB.Create(m).Error; err != nil {
			return err
		}
		c.App.Bus.Publish(c.Station.ID, "message", m, false)
		return c.OK()
	})

	// ------------------------------------------------ on demand
	pub("GET", "/ondemand", "Tracks to listen to on demand", false, func(c *Ctx) error {
		if !c.Station.EnableOnDemand {
			return errNotFound
		}
		return songs(c, "in_on_demand")
	})
	pub("GET", "/ondemand/{id}/audio", "Audio of an on-demand track", false, func(c *Ctx) error {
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
	pub("GET", "/podcasts", "Podcast", true, func(c *Ctx) error {
		var ps []model.Podcast
		c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).Order("title").Find(&ps)
		out := []podView{}
		for i := range ps {
			out = append(out, view(c, &ps[i]))
		}
		return c.JSON(out)
	})
	pub("GET", "/podcasts/{id}", "Podcast with its episodes", true, func(c *Ctx) error {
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
			eps = append(eps, map[string]any{"id": e.ID, "title": e.Title, "description": e.Description, "date": d, "length": e.Length, "season": e.Season, "number": e.Number, "explicit": e.Explicit, "audio": b + "/audio" + first(ext, ".mp3"), "art": fmt.Sprintf("%s/art.jpg?v=%d", b, e.ArtAt)})
		}
		return c.JSON(map[string]any{"podcast": view(c, p), "episodes": eps})
	})
	pub("GET", "/podcasts/{id}/art.jpg", "Podcast cover", true, func(c *Ctx) error {
		if p, err := pod(c); err == nil && p.ArtAt > 0 && serveImage(c, podcastArt(c, p)) {
			return nil
		}
		return defaultArt(c)
	})
	pub("GET", "/podcasts/{id}/episodes/{episode}/{file}", "Audio or cover of an episode", true, func(c *Ctx) error {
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
		c.W.Header().Set("Content-Type", first(e.Mime, audio.Mime(file)))
		c.W.Header().Set("Cache-Control", "public, max-age=3600")
		return serveFile(c, d, file, name, p.AllowDownload && c.Q("download") == "1")
	})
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
	return map[string]any{"accent": first(b.Accent, "#e4572e"), "logo": img("logo", b.Logo), "background": img("background", b.Background), "tagline": b.Tagline, "contacts": b.Contacts, "privacy": b.Privacy,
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
