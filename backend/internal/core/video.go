package core

import (
	"image"
	"image/color"
	_ "image/jpeg" // covers
	_ "image/png"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// VideoPlatform is a service that receives live video. All of them speak RTMP: an address and a secret key.
type VideoPlatform struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Address string `json:"address"` // empty: the platform gives a different one to everybody
	Shape   string `json:"shape"`   // the one people expect there
	Quality string `json:"quality"`
	Help    []any  `json:"help"` // where to find the key, step by step
	Link    string `json:"link"`
	NewKey  bool   `json:"new_key"` // the key changes at every live
	Max     int    `json:"-"`       // kbps
}

var VideoPlatforms = []VideoPlatform{
	{Type: "youtube", Name: "YouTube", Address: "rtmps://a.rtmps.youtube.com:443/live2", Shape: "horizontal", Quality: "1080", Link: "https://studio.youtube.com/channel/UC/livestreaming",
		Help: []any{i18n.Note("open_youtube_studio_and_choose_create"), i18n.Note("in_the_stream_settings_copy_the_key")}},
	{Type: "twitch", Name: "Twitch", Address: "rtmps://ingest.global-contribute.live-video.net:443/app", Shape: "horizontal", Quality: "720", Max: 6000, Link: "https://dashboard.twitch.tv/settings/stream",
		Help: []any{i18n.Note("open_the_twitch_dashboard_settings_stream"), i18n.Note("copy_the_main_stream_key")}},
	{Type: "instagram", Name: "Instagram", Shape: "vertical", Quality: "720", Max: 4000, NewKey: true, Link: "https://www.instagram.com/",
		Help: []any{i18n.Note("from_a_computer_open_instagram_and_choose_live"), i18n.Note("copy_the_address_and_the_key_from_instagram"), i18n.Note("when_the_preview_appears_press_go_live_there")}},
	{Type: "facebook", Name: "Facebook", Address: "rtmps://live-api-s.facebook.com:443/rtmp", Shape: "horizontal", Quality: "720", Max: 4000, Link: "https://www.facebook.com/live/producer",
		Help: []any{i18n.Note("open_facebook_live_producer_streaming_software"), i18n.Note("turn_on_the_persistent_key_and_copy_it")}},
	{Type: "telegram", Name: "Telegram", Shape: "horizontal", Quality: "720", Max: 4000, Link: "https://telegram.org/blog/live-streams-forwarding-next-channel",
		Help: []any{i18n.Note("in_your_channel_or_group_start_a_live_stream"), i18n.Note("choose_stream_with_and_copy_address_and_key")}},
	{Type: "kick", Name: "Kick", Shape: "horizontal", Quality: "720", Max: 6000, Link: "https://dashboard.kick.com/channel/stream",
		Help: []any{i18n.Note("open_the_kick_dashboard_and_copy_both")}},
	{Type: "tiktok", Name: "TikTok", Shape: "vertical", Quality: "720", Max: 4000, NewKey: true, Link: "https://www.tiktok.com/",
		Help: []any{i18n.Note("tiktok_gives_a_key_only_to_some_accounts")}},
	{Type: "custom", Name: "RTMP", Shape: "horizontal", Quality: "720", Help: []any{i18n.Note("any_service_that_gives_you_an_rtmp_address")}},
}

func videoPlatform(t string) *VideoPlatform {
	for i := range VideoPlatforms {
		if VideoPlatforms[i].Type == t {
			return &VideoPlatforms[i]
		}
	}
	return nil
}

// VideoQuality is a resolution people can choose.
type VideoQuality struct {
	ID    string `json:"id"` // lines of the picture
	Video int    `json:"video"`
	Audio int    `json:"audio"`
	W, H  int    `json:"-"`
}

var VideoQualities = []VideoQuality{
	{"1080", 4500, 160, 1920, 1080}, {"720", 2500, 160, 1280, 720}, {"480", 1200, 128, 854, 480}, {"360", 700, 96, 640, 360},
}

func videoQuality(id, shape string, most int) video.Quality {
	q := VideoQualities[1]
	for _, x := range VideoQualities {
		if x.ID == id {
			q = x
		}
	}
	if most > 0 {
		q.Video = min(q.Video, most)
	}
	if shape == "vertical" {
		q.W, q.H = q.H, q.W
	}
	return video.Quality{Size: video.Size{W: q.W, H: q.H}, Video: q.Video, Audio: q.Audio}
}

// CheckLiveVideo puts the data of a live video in order.
func CheckLiveVideo(v *model.LiveVideo) error {
	p := videoPlatform(v.Platform)
	if p == nil {
		return i18n.Err("unknown_platform")
	}
	v.Key, v.Address = strings.TrimSpace(v.Key), strings.TrimRight(strings.TrimSpace(v.Address), "/")
	if p.Address != "" {
		v.Address = ""
	} else if u, err := url.Parse(v.Address); err != nil || u.Scheme != "rtmp" && u.Scheme != "rtmps" || u.Host == "" {
		return i18n.Err("the_address_must_start_with_rtmp")
	}
	if v.Key == "" && v.Platform != "custom" {
		return i18n.Err("paste_the_key_of_the_live")
	}
	if strings.ContainsAny(v.Key+v.Address, " \t\r\n\"'<>") {
		return i18n.Err("the_key_contains_characters_that_cannot_be_there")
	}
	if v.Shape != "vertical" {
		v.Shape = "horizontal"
	}
	ok := false
	for _, q := range VideoQualities {
		ok = ok || q.ID == v.Quality
	}
	if !ok {
		v.Quality = p.Quality
	}
	if v.Name = strings.TrimSpace(v.Name); v.Name == "" {
		v.Name = p.Name
	}
	return nil
}

const pageVideo = "page" // the output people watch on the public page

func (e *Engine) VideoDir() string { return e.dir("video") }

func (e *Engine) videoOutputs() []video.Output {
	st := e.Station()
	var lives []model.LiveVideo
	e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&lives)
	out := []video.Output{}
	for _, l := range lives {
		p := videoPlatform(l.Platform)
		if p == nil {
			continue
		}
		u := first(p.Address, l.Address)
		if l.Key != "" {
			u += "/" + l.Key
		}
		out = append(out, video.Output{ID: strconv.Itoa(int(l.ID)), Quality: videoQuality(l.Quality, l.Shape, p.Max), URL: u, Secret: l.Key})
	}
	q, calls := e.botsVideo()
	if page := st.Video.Page && st.EnablePublicPage; page || calls {
		if page {
			q = st.Video.PageQuality
		}
		out = append(out, video.Output{ID: pageVideo, Quality: videoQuality(q, "horizontal", 0), Dir: e.VideoDir()})
	}
	return out
}

// SyncVideo starts and stops the video according to the settings and to the station.
func (e *Engine) SyncVideo() {
	e.vmu.Lock()
	defer e.vmu.Unlock()
	var want []video.Output
	if e.Running() || !e.videoOff.IsZero() && time.Since(e.videoOff) < 2*time.Minute { // a restart does not end the live
		want = e.videoOutputs()
	}
	if e.Running() {
		e.videoOff = time.Now()
	}
	if len(want) > 0 && e.video.Load() == nil {
		e.video.Store(&video.Engine{Listen: e.videoSound, Log: slog.With("station", e.id)})
		e.RefreshVideo()
	}
	if v := e.video.Load(); v != nil {
		v.Set(want)
	}
}

func (e *Engine) stopVideo() {
	e.vmu.Lock()
	defer e.vmu.Unlock()
	if v := e.video.Load(); v != nil {
		v.Set(nil)
	}
}

// videoSound takes the audio from the main address of the station, exactly what listeners get.
func (e *Engine) videoSound() (<-chan []byte, string, func(), bool) {
	st := e.Station()
	var ms []model.Mount
	e.app.DB.Where("station_id = ?", e.id).Order("is_default DESC, bitrate DESC, id").Find(&ms)
	for _, m := range ms {
		x := e.app.Hub.Mount(st.ShortName + "/" + m.Name)
		if x == nil || !x.Online() {
			continue
		}
		ch, stop := x.Tap()
		format := "mp3"
		switch m.Format {
		case "aac", "aacplus":
			format = "aac"
		case "ogg", "opus", "flac":
			format = "ogg"
		}
		return ch, format, stop, true
	}
	return nil, "", nil, false
}

func openImage(p string) image.Image {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	m, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	return m
}

func hexToColor(s string) color.RGBA {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil || len(s) != 7 {
		n = 0xe4572e
	}
	return color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 255}
}

// BrandPath is where the logo, the background and the default cover of a station are.
func (a *App) BrandPath(st *model.Station, kind string) string {
	ext := ".jpg"
	if kind == "logo" {
		ext = ".png"
	}
	return a.Path("branding", Slug(st.ShortName)+"-"+strconv.Itoa(int(st.ID))+"-"+kind+ext)
}

// VideoScene describes what the video of a station shows right now.
func (e *Engine) VideoScene() (video.Look, video.Card, *video.Clip) {
	st, a := e.Station(), e.app
	l := video.Look{Station: st.Name, Tagline: st.Branding.Tagline, Accent: hexToColor(st.Branding.Accent), Bars: !st.Video.Still}
	if u, err := url.Parse(a.Settings().BaseURL); err == nil && u.Host != "" && !strings.HasPrefix(u.Host, "localhost") {
		l.Address = u.Hostname()
		if a.Settings().MainStationID != st.ID {
			l.Address += "/" + st.ShortName
		}
	}
	if st.Branding.Background != "" {
		l.Photo = openImage(a.BrandPath(&st, "background"))
	}
	np := e.NowPlaying()
	if !np.Online || np.Now == nil {
		return l, video.Card{Title: first(st.Branding.OfflineMsg, a.T("well_be_right_back"))}, nil
	}
	c := video.Card{Label: a.T("on_air_now"), Title: np.Now.Title, Artist: np.Now.Artist, Length: np.Now.Duration}
	if np.Now.StartedAt != nil {
		c.Started = *np.Now.StartedAt
	}
	if np.Live.Active {
		c.Label = a.T("live_with_name", "name", np.Live.Streamer)
		if live := e.Live(); live != nil && live.ArtAt > 0 {
			c.Cover = openImage(a.Path("art", "streamer", strconv.Itoa(int(live.StreamerID))+".jpg"))
		}
	} else if np.Next != nil && !st.Video.HideNext {
		c.Next = a.T("next_track_name", "name", np.Next.Text)
	}
	var clip *video.Clip
	if np.Now.MediaID != nil {
		var m model.Media
		if a.DB.First(&m, *np.Now.MediaID).Error == nil {
			if m.ArtAt > 0 && c.Cover == nil {
				c.Cover = openImage(a.MediaArt(&m))
			}
			film := m.HasVideo && !st.Video.NoClips && !np.Live.Active
			if st.Video.Lyrics && !film && !np.Live.Active {
				c.Lyrics = a.lyricsOf(&m, st.Video.LyricsOnline, e.RefreshVideo)
				e.prepareLyrics(np, &st)
			}
			if film || c.Lyrics != nil {
				if d, err := a.Driver(m.StorageID); err == nil {
					if p, err := d.Local(m.Path); err == nil {
						clip = &video.Clip{Path: p, Started: c.Started, Length: c.Length, Sound: !film}
						for _, x := range []*float64{m.CueIn, m.AutoCueIn} {
							if x != nil {
								clip.Start = *x
								break
							}
						}
					}
				}
			}
		}
	}
	if c.Cover == nil && st.Branding.DefaultArt != "" {
		c.Cover = openImage(a.BrandPath(&st, "default_art"))
	}
	return l, c, clip
}

// showVideo updates the picture. The wait makes up for the sound the video keeps in reserve.
func (e *Engine) showVideo(wait time.Duration) {
	v := e.video.Load()
	if v == nil {
		return
	}
	go e.safely(func() {
		l, c, clip := e.VideoScene()
		time.Sleep(wait)
		v.Show(l, c, clip)
	})
}

// VideoStates tells how each live is doing. The key is the id of the live, or "page".
func (e *Engine) VideoStates() (states map[string]video.State, late int64) {
	v := e.video.Load()
	if v == nil {
		return map[string]video.State{}, 0
	}
	return v.States(), v.Late()
}

// ExplainVideo turns the messages of the encoder into something that helps.
func ExplainVideo(s string) error {
	l := strings.ToLower(s)
	has := func(xs ...string) bool {
		for _, x := range xs {
			if strings.Contains(l, x) {
				return true
			}
		}
		return false
	}
	switch {
	case s == "":
		return nil
	case s == "too slow":
		return i18n.Err("the_connection_of_this_server_is_too_slow")
	case has("name or service not known", "failed to resolve", "no address associated"):
		return i18n.Err("the_address_of_the_platform_does_not_exist")
	case has("connection refused", "timed out", "no route", "unreachable"):
		return i18n.Err("the_platform_cannot_be_reached")
	case has("input/output error", "broken pipe", "connection reset", "end of file", "publish", "denied", "unauthorized", "closed", "invalid"):
		return i18n.Err("the_platform_closed_the_connection")
	}
	return i18n.Err("the_live_stopped_error", "error", s[strings.LastIndex(s, "\n")+1:])
}

// RefreshVideo redraws the picture after a change to the settings.
func (e *Engine) RefreshVideo() { e.showVideo(0) }
