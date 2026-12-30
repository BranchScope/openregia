package core

import (
	"image"
	"image/color"
	_ "image/jpeg" // covers
	_ "image/png"
	"log/slog"
	"net/url"
	"os"
	"slices"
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
	NewKey  bool   `json:"new_key"`           // the key changes at every live
	Top     string `json:"top,omitempty"`     // the best quality it takes, 1080 when empty
	Max     int    `json:"max,omitempty"`     // kbps, picture only
	Sound   int    `json:"sound,omitempty"`   // kbps, 160 when empty
	Seconds bool   `json:"seconds,omitempty"` // it cuts the video in seconds: see video.Quality
}

var VideoPlatforms = []VideoPlatform{
	{Type: "youtube", Name: "YouTube", Address: "rtmps://a.rtmps.youtube.com:443/live2", Shape: "horizontal", Quality: "1080", Top: "1440", Sound: 320, Link: "https://studio.youtube.com/channel/UC/livestreaming",
		Help: []any{i18n.Note("open_youtube_studio_and_choose_create"), i18n.Note("in_the_stream_settings_copy_the_key")}},
	{Type: "twitch", Name: "Twitch", Address: "rtmps://ingest.global-contribute.live-video.net:443/app", Shape: "horizontal", Quality: "720", Max: 6000, Link: "https://dashboard.twitch.tv/settings/stream",
		Help: []any{i18n.Note("open_the_twitch_dashboard_settings_stream"), i18n.Note("copy_the_main_stream_key")}},
	{Type: "instagram", Name: "Instagram", Shape: "vertical", Quality: "720", Max: 4000, NewKey: true, Link: "https://www.instagram.com/",
		Help: []any{i18n.Note("from_a_computer_open_instagram_and_choose_live"), i18n.Note("copy_the_address_and_the_key_from_instagram"), i18n.Note("when_the_preview_appears_press_go_live_there")}},
	{Type: "facebook", Name: "Facebook", Address: "rtmps://live-api-s.facebook.com:443/rtmp", Shape: "horizontal", Quality: "720", Max: 4000, Link: "https://www.facebook.com/live/producer",
		Help: []any{i18n.Note("open_facebook_live_producer_streaming_software"), i18n.Note("turn_on_the_persistent_key_and_copy_it")}},
	{Type: "telegram", Name: "Telegram", Shape: "horizontal", Quality: "1080", Sound: 256, Seconds: true, Link: "https://telegram.org/blog/live-streams-forwarding-next-channel",
		Help: []any{i18n.Note("in_your_channel_or_group_start_a_live_stream"), i18n.Note("choose_stream_with_and_copy_address_and_key")}},
	{Type: "kick", Name: "Kick", Shape: "horizontal", Quality: "720", Max: 6000, Link: "https://dashboard.kick.com/channel/stream",
		Help: []any{i18n.Note("open_the_kick_dashboard_and_copy_both")}},
	{Type: "tiktok", Name: "TikTok", Shape: "vertical", Quality: "720", Max: 4000, NewKey: true, Link: "https://www.tiktok.com/",
		Help: []any{i18n.Note("tiktok_gives_a_key_only_to_some_accounts")}},
	{Type: "custom", Name: "RTMP", Shape: "horizontal", Quality: "720", Top: "1440", Sound: 256, Help: []any{i18n.Note("any_service_that_gives_you_an_rtmp_address")}},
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
	ID    string `json:"id"`    // lines of the picture
	Video int    `json:"video"` // kbps
	Light int    `json:"light"` // kbps, where every second counts: on Telegram and on the public page. 0: not there
	Audio int    `json:"audio"`
	W, H  int    `json:"-"`
}

var VideoQualities = []VideoQuality{
	{"1440", 10000, 0, 320, 2560, 1440}, {"1080", 6000, 3200, 256, 1920, 1080}, {"720", 3500, 2600, 256, 1280, 720}, {"480", 1500, 1400, 192, 854, 480}, {"360", 800, 800, 128, 640, 360},
}

func findQuality(id string) *VideoQuality {
	for i := range VideoQualities {
		if VideoQualities[i].ID == id {
			return &VideoQualities[i]
		}
	}
	return nil
}

// LightQuality tells whether a quality can be used on the public page and in the calls.
func LightQuality(id string) bool { q := findQuality(id); return q != nil && q.Light > 0 }

// lightQuality is the same for Telegram, for the public page and for the calls, so one encoder serves them all.
func lightQuality(id, shape string) video.Quality {
	if !LightQuality(id) {
		id = "720"
	}
	q := findQuality(id)
	return video.Quality{Size: q.size(shape), Video: q.Light, Audio: q.Audio, Seconds: true}
}

func (q *VideoQuality) size(shape string) video.Size {
	if shape == "vertical" {
		return video.Size{W: q.H, H: q.W}
	}
	return video.Size{W: q.W, H: q.H}
}

// takes tells whether the platform accepts this quality.
func (p *VideoPlatform) takes(id string) bool {
	q, top := findQuality(id), findQuality(first(p.Top, "1080"))
	return q != nil && q.H <= top.H
}

// quality is what to send to the platform.
func (p *VideoPlatform) quality(id, shape string) video.Quality {
	if !p.takes(id) {
		id = p.Quality
	}
	if p.Seconds {
		return lightQuality(id, shape)
	}
	q, sound := findQuality(id), p.Sound
	if sound == 0 {
		sound = 160
	}
	out := video.Quality{Size: q.size(shape), Video: q.Video, Audio: min(q.Audio, sound)}
	if p.Max > 0 {
		out.Video = min(out.Video, p.Max)
	}
	return out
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
	if !p.takes(v.Quality) {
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
		out = append(out, video.Output{ID: strconv.Itoa(int(l.ID)), Quality: p.quality(l.Quality, l.Shape), URL: u, Secret: l.Key})
	}
	q, calls := e.botsVideo()
	if page := st.Video.Page && st.EnablePublicPage; page || calls {
		if page {
			q = st.Video.PageQuality
		}
		out = append(out, video.Output{ID: pageVideo, Quality: lightQuality(q, "horizontal"), Dir: e.VideoDir()})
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

// soundRank orders the addresses of a station by how good they are as a source. AAC says more with fewer bits. The
// Ogg family comes last: it starts a new stream at every track, which would leave a hole in the sound.
func soundRank(format string, bitrate int) int {
	switch format {
	case "mp3":
		return bitrate * 10
	case "aac":
		return bitrate * 13
	case "aacplus":
		return bitrate * 11
	}
	return -1
}

// videoSound takes the audio from the best address of the station.
func (e *Engine) videoSound() (<-chan []byte, string, func(), bool) {
	st := e.Station()
	var ms []model.Mount
	e.app.DB.Where("station_id = ?", e.id).Order("is_default DESC, bitrate DESC, id").Find(&ms)
	slices.SortStableFunc(ms, func(a, b model.Mount) int { return soundRank(b.Format, b.Bitrate) - soundRank(a.Format, a.Bitrate) })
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
