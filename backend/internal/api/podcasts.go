package api

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/audio"
	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/storage"
)

func (c *Ctx) podcast() (*model.Podcast, error) {
	return own[model.Podcast](c)
}

func episodeArt(c *Ctx, e *model.Episode) string {
	return c.App.Path("art", "episode", itoa(e.ID)+".jpg")
}
func podcastArt(c *Ctx, p *model.Podcast) string {
	return c.App.Path("art", "podcast", itoa(p.ID)+".jpg")
}

func (c *Ctx) dropEpisode(p *model.Podcast, e *model.Episode) {
	if e.MediaPath != "" { // the file in the music library stays where it is
		if d, err := c.App.Driver(p.StorageID); err == nil {
			_ = c.App.Discard(p.StorageID, d, e.MediaPath)
		}
	}
	c.App.DiscardLocal(episodeArt(c, e))
	c.App.ForgetWords(e)
	c.DB.Delete(e)
	c.App.CountPodcasts(p.StorageID)
}

func (s *Server) podcastRoutes() {
	register(s, podcasts)

	const base = station + "/podcasts/{id}"
	on := func(method, sub, summary string, fn func(*Ctx, *model.Podcast) error) {
		perm := "podcasts"
		if method == "GET" && !strings.HasPrefix(sub, "/episodes/") {
			perm = "view"
		}
		s.handle(method, base+sub, "station:"+perm, summary, func(c *Ctx) error {
			p, err := c.podcast()
			if err != nil {
				return err
			}
			return fn(c, p)
		})
	}

	on("POST", "/art", "upload_the_cover", uploadPodcastArt)
	on("GET", "/episodes", "episodes", listEpisodes)
	on("GET", "/episodes/{episode}/audio", "listen_to_an_episode", hearEpisode)
	on("GET", "/episodes/{episode}/transcript", "what_is_said_in_an_episode", episodeTranscript)
	on("GET", "/episodes/{episode}/draft", "chapters_title_and_description_from_the_words", draftEpisode)
	on("POST", "/episodes", "create_an_episode", createEpisode)
	on("POST", "/episodes/from-media", "create_episodes_from_tracks", episodesFromMedia)
	on("PUT", "/episodes/{episode}", "edit_an_episode", editEpisode)
	on("DELETE", "/episodes/{episode}", "delete_an_episode", deleteEpisode)
	on("POST", "/episodes/{episode}/art", "episode_cover", uploadEpisodeArt)
	on("POST", "/episodes/{episode}/audio", "upload_the_audio_in_parts", uploadEpisodeAudio)
	on("POST", "/episodes/{episode}/transcript", "write_down_what_is_said_in_an_episode", writeEpisodeTranscript)
}

var podcasts = resource[model.Podcast]{
	path: "podcasts", perm: "podcasts", class: "podcast", name: func(p *model.Podcast) string { return p.Title },
	defaults: func(c *Ctx, p *model.Podcast) {
		p.IsEnabled, p.Source, p.Language, p.GUID, p.CreatedAt, p.StorageID = true, "manual", c.Lang(), newUUID(), time.Now(), c.Station.PodcastsStorageID
		p.Author = c.Station.Name
	},
	check: func(c *Ctx, _, p *model.Podcast) error {
		if strings.TrimSpace(p.Title) == "" {
			return bad("give_the_podcast_a_title")
		}
		if p.Email != "" && !strings.Contains(p.Email, "@") {
			return bad("invalid_email_address")
		}
		if p.Link != "" {
			if err := validURL(p.Link); err != nil {
				return err
			}
		}
		if !oneOf(p.Source, "manual", "playlist") {
			return bad("invalid_source_for_the_episodes")
		}
		if p.Source == "playlist" {
			if p.PlaylistID == nil {
				return bad("choose_the_playlist_the_episodes_come")
			}
			if _, err := c.playlist(*p.PlaylistID); err != nil {
				return bad("choose_the_playlist_the_episodes_come")
			}
		} else {
			p.PlaylistID = nil
		}
		return nil
	},
	parting: func(c *Ctx, p *model.Podcast) error { c.App.ForgetPodcastWords(p.ID); return nil },
	after: func(c *Ctx, old, p *model.Podcast) {
		if p == nil {
			c.App.DiscardLocal(podcastArt(c, old))
			if d, err := c.App.Driver(old.StorageID); err == nil {
				_ = c.App.Discard(old.StorageID, d, "podcast-"+itoa(old.ID))
			}
			c.App.CountPodcasts(old.StorageID)
		} else if p.Source == "playlist" {
			c.App.SyncPodcast(p)
		}
	},
	show: func(c *Ctx, l []*model.Podcast) {
		for _, p := range l {
			c.DB.Model(&model.Episode{}).Where("podcast_id = ?", p.ID).Count(&p.Episodes)
		}
	},
}

func findEpisode(c *Ctx, p *model.Podcast) (*model.Episode, error) {
	var e model.Episode
	return &e, c.DB.Where("podcast_id = ?", p.ID).First(&e, c.ID("episode")).Error
}

func uploadPodcastArt(c *Ctx, p *model.Podcast) error {
	if err := c.App.SaveImage(c.R.Body, podcastArt(c, p), 3000); err != nil {
		return err
	}
	c.DB.Model(p).Update("art_at", time.Now().Unix())
	c.newPicture("podcast", p.ID, p.Title, true)
	return c.OK()
}

func listEpisodes(c *Ctx, p *model.Podcast) error {
	out := []model.Episode{}
	c.DB.Where("podcast_id = ?", p.ID).Order("coalesce(publish_at, created_at) DESC, id DESC").Find(&out)
	c.App.FreshSound(out)
	for i := range out {
		out[i].IsPublished = core.Published(&out[i])
	}
	return c.JSON(out)
}

func saveEpisode(c *Ctx, e *model.Episode) error {
	b, err := readBody(c)
	if err != nil {
		return err
	}
	old := *e
	old.Chapters = slices.Clone(e.Chapters)
	if err := patch(e, b); err != nil {
		return err
	}
	if !slices.Equal(e.Chapters, old.Chapters) {
		if err := core.SetChapters(&old, e.Chapters); err != nil {
			return err
		}
	}
	e.MediaPath, e.MediaName, e.Mime, e.Size, e.Length, e.MediaID, e.PodcastID, e.ArtAt = old.MediaPath, old.MediaName, old.Mime, old.Size, old.Length, old.MediaID, old.PodcastID, old.ArtAt
	if strings.TrimSpace(e.Title) == "" {
		return bad("give_the_episode_a_title")
	}
	q := c.DB
	if e.ID != 0 { // its sound or its cover can be arriving right now
		q = q.Omit("MediaPath", "MediaName", "Mime", "Size", "Length", "MediaID", "ArtAt", "RecordingID", "Cuts")
	}
	if err := q.Save(e).Error; err != nil {
		return err
	}
	op := "edit"
	if old.ID == 0 {
		op = "create"
	}
	c.Audit(op, "episode", e.ID, e.Title, nil)
	e.IsPublished = core.Published(e)
	return c.JSON(e)
}

func createEpisode(c *Ctx, p *model.Podcast) error {
	return saveEpisode(c, &model.Episode{PodcastID: p.ID, GUID: newUUID(), CreatedAt: time.Now()})
}

func episodesFromMedia(c *Ctx, p *model.Podcast) error {
	var in struct{ IDs []uint }
	if err := c.Bind(&in); err != nil {
		return err
	}
	var ms []model.Media
	c.DB.Where("storage_id = ? AND id IN ?", c.Station.MediaStorageID, in.IDs).Find(&ms)
	for i := range ms {
		e := c.App.EpisodeFromMedia(p, &ms[i])
		c.DB.Create(e)
		c.Audit("create", "episode", e.ID, e.Title, nil)
	}
	return c.JSON(map[string]int{"added": len(ms)})
}

func editEpisode(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	return saveEpisode(c, e)
}

func deleteEpisode(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	c.dropEpisode(p, e)
	c.Audit("delete", "episode", e.ID, e.Title, nil)
	return c.OK()
}

func uploadEpisodeArt(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	if err := c.App.SaveImage(c.R.Body, episodeArt(c, e), 3000); err != nil {
		return err
	}
	c.DB.Model(e).Update("art_at", time.Now().Unix())
	c.newPicture("episode", e.ID, e.Title, true)
	return c.OK()
}

func uploadEpisodeAudio(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	name := core.SafeName(path.Base(strings.ReplaceAll(c.Q("name"), "\\", "/")))
	if !audio.IsAudio(name) {
		return bad("name_isnt_a_supported_audio_file", "name", name)
	}
	tmp, err := receiveChunk(c)
	if err != nil {
		return err
	}
	if tmp == "" {
		return c.JSON(map[string]any{"done": false})
	}
	defer os.Remove(tmp)
	info, err := audio.Probe(tmp)
	if err != nil {
		return bad("the_file_isnt_valid_audio")
	}
	var l model.StorageLocation
	fi, err := os.Stat(tmp)
	if err != nil {
		return err
	}
	c.App.CountPodcasts(p.StorageID)
	if c.DB.First(&l, p.StorageID).Error == nil && l.QuotaBytes > 0 && l.UsedBytes+fi.Size() > l.QuotaBytes {
		return bad("no_space_left_the_podcast_storage")
	}
	d, err := c.App.Driver(p.StorageID)
	if err != nil {
		return err
	}
	dst := storage.Clean("podcast-" + itoa(p.ID) + "/" + itoa(e.ID) + "-" + strconv.FormatInt(time.Now().Unix(), 36) + strings.ToLower(path.Ext(name)))
	if err := d.Put(dst, tmp); err != nil {
		return err
	}
	old := e.MediaPath
	if info.HasArt && e.ArtAt == 0 && audio.ExtractArt(tmp, episodeArt(c, e), info) == nil {
		e.ArtAt = time.Now().Unix()
		c.DB.Model(e).Update("art_at", e.ArtAt)
	}
	e.MediaPath, e.MediaName, e.Mime, e.Size, e.Length, e.MediaID, e.RecordingID, e.Cuts = dst, name, audio.Mime(name), fi.Size(), info.Duration, nil, nil, nil
	if err := c.App.SaveSound(p, e); err != nil {
		return err
	}
	if old != "" && old != dst {
		_ = c.App.Discard(p.StorageID, d, old)
	}
	c.Audit("edit", "episode", e.ID, e.Title, nil)
	return c.JSON(map[string]any{"done": true, "episode": e})
}

// feed serves the RSS at /{station}/podcast/{id}/feed.
func (s *Server) feed(w http.ResponseWriter, r *http.Request, station, id string) {
	st := s.app.StationByName(station)
	n, _ := strconv.ParseUint(id, 10, 32)
	var p model.Podcast
	if st == nil || s.app.DB.Where("station_id = ? AND is_enabled", st.ID).First(&p, n).Error != nil {
		http.NotFound(w, r)
		return
	}
	base := s.app.Settings().BaseURL
	if base == "" {
		base = "http://" + r.Host
		if s.app.Secure(r) {
			base = "https://" + r.Host
		}
	}
	spare := s.app.SpareAddress()
	if spare != "" && s.app.OnSpare(r) { // the app that asks here did not find the first
		base, spare = spare, base
	}
	b, err := s.app.PodcastFeed(st, &p, strings.TrimRight(base, "/"), strings.TrimRight(spare, "/"))
	if err != nil {
		http.Error(w, "feed not available", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("ETag", `"`+core.HashToken(string(b))[:24]+`"`) // podcast apps ask again all day: the same feed is not sent twice
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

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

func viewPodcast(c *Ctx, p *model.Podcast) podView {
	v := podView{p.ID, p.Title, p.Description, p.Author, p.Categories, fmt.Sprintf("/api/public/%s/podcasts/%d/art.jpg?v=%d", c.Station.ShortName, p.ID, p.ArtAt), fmt.Sprintf("/%s/podcast/%d/feed", c.Station.ShortName, p.ID), p.Explicit, 0, p.AllowDownload}
	c.DB.Model(&model.Episode{}).Where("podcast_id = ? AND "+core.PublishedRows, p.ID).Count(&v.Episodes)
	return v
}

func publicPodcast(c *Ctx) (*model.Podcast, error) {
	var p model.Podcast
	return &p, c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).First(&p, c.ID("id")).Error
}

func publicEpisode(c *Ctx) (*model.Podcast, *model.Episode, error) {
	p, err := publicPodcast(c)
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

func publicPodcasts(c *Ctx) error {
	var ps []model.Podcast
	c.DB.Where("station_id = ? AND is_enabled", c.Station.ID).Order("title").Find(&ps)
	out := []podView{}
	for i := range ps {
		out = append(out, viewPodcast(c, &ps[i]))
	}
	return c.JSON(out)
}

func podcastPage(c *Ctx) error {
	p, err := publicPodcast(c)
	if err != nil {
		return err
	}
	var es []model.Episode
	c.DB.Where("podcast_id = ? AND "+core.PublishedRows, p.ID).Order("coalesce(publish_at, created_at) DESC, id DESC").Limit(500).Find(&es)
	c.App.FreshSound(es)
	ids := make([]uint, len(es))
	for i := range es {
		ids[i] = es[i].ID
	}
	guests := c.App.PublicGuests(c.Station.ID, ids)
	eps := []map[string]any{}
	for _, e := range es {
		d := e.CreatedAt
		if e.PublishAt != nil {
			d = *e.PublishAt
		}
		ext := strings.ToLower(path.Ext(e.MediaName))
		b := fmt.Sprintf("/api/public/%s/podcasts/%d/episodes/%d", c.Station.ShortName, p.ID, e.ID)
		eps = append(eps, map[string]any{"id": e.ID, "title": e.Title, "description": e.Description, "date": d, "people": guests[e.ID], "length": e.Length, "season": e.Season, "number": e.Number, "explicit": e.Explicit, "audio": b + "/audio" + cmp.Or(ext, ".mp3"), "art": fmt.Sprintf("%s/art.jpg?v=%d", b, e.ArtAt), "chapters": core.Marks(&e)})
	}
	return c.JSON(map[string]any{"podcast": viewPodcast(c, p), "episodes": eps})
}

func podcastCover(c *Ctx) error {
	if p, err := publicPodcast(c); err == nil && p.ArtAt > 0 && serveImage(c, podcastArt(c, p)) {
		return nil
	}
	return defaultArt(c)
}

func episodeFile(c *Ctx) error {
	p, e, err := publicEpisode(c)
	if err != nil {
		return err
	}
	if strings.HasPrefix(c.R.PathValue("file"), "art") {
		if e.ArtAt > 0 && serveImage(c, episodeArt(c, e)) || p.ArtAt > 0 && serveImage(c, podcastArt(c, p)) {
			return nil
		}
		return defaultArt(c)
	}
	if c.R.PathValue("file") == "chapters.json" {
		return chapterFile(c, e)
	}
	cache := ""
	if core.Published(e) {
		cache = "public, max-age=3600"
	}
	if !core.Published(e) { // somebody of the station is trying it
		return serveEpisode(c, p, e, cache, false)
	}
	return countEpisode(c, p, e, func() error { return serveEpisode(c, p, e, cache, p.AllowDownload && c.Q("download") == "1") })
}

func serveEpisode(c *Ctx, p *model.Podcast, e *model.Episode, cache string, download bool) error {
	sid, file, name, ok := c.App.EpisodeFile(p, e)
	if !ok {
		return errNotFound
	}
	d, err := c.App.Driver(sid)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", cmp.Or(e.Mime, audio.Mime(file)))
	c.W.Header().Set("Cache-Control", cmp.Or(cache, "private, no-cache"))
	if !core.InFile(e, file) {
		return serveFile(c, d, file, name, download)
	}
	i, err := d.Stat(file)
	if err != nil || i.Dir {
		return errNotFound
	}
	f, err := d.Open(file)
	if err != nil {
		return errNotFound
	}
	defer f.Close()
	x, err := core.WithChapters(e, f)
	if err != nil {
		return err
	}
	if download {
		c.W.Header().Set("Content-Disposition", contentDisposition(name))
	}
	h := sha256.New()
	fmt.Fprint(h, file, i.Mtime, e.Length, e.Chapters)
	c.W.Header().Set("ETag", fmt.Sprintf(`"%x"`, h.Sum(nil)[:12])) // other chapters are another file, for who goes on with half a download
	http.ServeContent(c.W, c.R, name, time.Time{}, x)
	return nil
}

// chapterFile is what the apps read next to the sound (the Podcasting 2.0 format).
func chapterFile(c *Ctx, e *model.Episode) error {
	l := core.Marks(e)
	if len(l) == 0 {
		return errNotFound
	}
	out := make([]map[string]any, len(l))
	for i, x := range l {
		out[i] = map[string]any{"startTime": x.At, "title": x.Title}
	}
	c.W.Header().Set("Content-Type", "application/json+chapters")
	c.W.Header().Set("Access-Control-Allow-Origin", "*")
	c.W.Header().Set("Cache-Control", "public, max-age=300")
	return json.NewEncoder(c.W).Encode(map[string]any{"version": "1.2.0", "title": e.Title, "chapters": out})
}

func draftEpisode(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	t, _ := c.App.EpisodeWords(e)
	if t == nil {
		return bad("first_write_down_what_is_said")
	}
	many := map[string]int{"fewer": -1, "more": 1}[c.Q("how_many")]
	return c.JSON(t.Draft(many))
}

func hearEpisode(c *Ctx, p *model.Podcast) error {
	e, err := findEpisode(c, p)
	if err != nil {
		return err
	}
	return serveEpisode(c, p, e, "", false)
}
