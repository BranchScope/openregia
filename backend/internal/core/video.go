package core

import (
	"cmp"
	"image"
	"image/color"
	_ "image/jpeg" // covers
	_ "image/png"
	"log/slog"
	"math"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"openregia/internal/flv"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
	"openregia/internal/vault"
	"openregia/internal/video"
)

// VideoPlatform is a service that receives live video. All of them speak RTMP: an address and a secret key.
type VideoPlatform struct {
	Type      string            `json:"type"`
	Name      string            `json:"name"`
	Address   string            `json:"address"` // empty: the platform gives a different one to everybody
	Shape     string            `json:"shape"`   // the one people expect there
	Quality   string            `json:"quality"` // the one to start with
	Qualities []PlatformQuality `json:"qualities"`
	Help      []any             `json:"help"` // where to find the key, step by step
	Link      string            `json:"link"`
	NewKey    bool              `json:"new_key"`           // the key changes at every live
	Seconds   bool              `json:"seconds,omitempty"` // it cuts the video in seconds: see video.Quality
	Steady    bool              `json:"steady,omitempty"`  // it wants the same weight all the time
	Rate      int               `json:"rate,omitempty"`    // of the sound, 48000 when empty
	Wide      bool              `json:"wide,omitempty"`    // a vertical video would arrive stretched
	Counts    string            `json:"counts,omitempty"`  // what it wants to tell how many people watch: account (of Telegram), app (id and secret), key. Empty: it does not tell
	Keys      string            `json:"keys,omitempty"`    // where to get them
	Codecs    []string          `json:"codecs,omitempty"`  // besides H.264: only where the platform writes that it takes them
}

// PlatformQuality is a quality that a platform takes, with the most it accepts for that size.
type PlatformQuality struct {
	ID    string `json:"id"`    // lines of the picture, one of VideoQualities
	Video int    `json:"video"` // kbps, at 30 pictures a second
	Audio int    `json:"audio"`
	Quick int    `json:"quick,omitempty"` // kbps, at 50 and 60. 0: it does not say that it takes them
}

// The numbers come from what each platform publishes (the links are next to them). Where it says nothing, from what it
// told OBS; where not even that, they stay on the safe side.
var VideoPlatforms = []VideoPlatform{
	// https://support.google.com/youtube/answer/2853702
	{Type: "youtube", Name: "YouTube", Address: "rtmps://a.rtmps.youtube.com:443/live2", Shape: "horizontal", Quality: "1080", Rate: 44100, Codecs: []string{flv.HEVC, flv.AV1}, Counts: "key", Keys: "https://console.cloud.google.com/apis/library/youtube.googleapis.com", Link: "https://studio.youtube.com/channel/UC/livestreaming",
		Qualities: []PlatformQuality{{"2160", 42000, 320, 50000}, {"1440", 21000, 320, 34000}, {"1080", 14000, 320, 17000}, {"720", 8000, 320, 8000}, {"480", 4000, 320, 0}, {"360", 4000, 320, 0}},
		Help:      []any{i18n.Note("open_youtube_studio_and_choose_create"), i18n.Note("in_the_stream_settings_copy_the_key")}},
	// https://github.com/obsproject/obs-studio/blob/master/plugins/rtmp-services/data/services.json
	{Type: "twitch", Name: "Twitch", Address: "rtmps://ingest.global-contribute.live-video.net:443/app", Shape: "horizontal", Quality: "720", Steady: true, Counts: "app", Keys: "https://dev.twitch.tv/console/apps/create", Link: "https://dashboard.twitch.tv/settings/stream",
		Qualities: []PlatformQuality{{"1080", 6000, 320, 6000}, {"720", 4500, 320, 6000}, {"480", 2500, 192, 0}, {"360", 1200, 128, 0}},
		Help:      []any{i18n.Note("open_the_twitch_dashboard_settings_stream"), i18n.Note("copy_the_main_stream_key")}},
	// https://about.instagram.com/blog/tips-and-tricks/instagram-live-producer/
	{Type: "instagram", Name: "Instagram", Shape: "vertical", Quality: "720", Steady: true, Rate: 44100, NewKey: true, Link: "https://www.instagram.com/",
		Qualities: []PlatformQuality{{"1080", 6000, 256, 0}, {"720", 6000, 256, 6000}, {"480", 3000, 256, 0}, {"360", 2250, 256, 0}},
		Help:      []any{i18n.Note("from_a_computer_open_instagram_and_choose_live"), i18n.Note("copy_the_address_and_the_key_from_instagram"), i18n.Note("when_the_preview_appears_press_go_live_there")}},
	// https://developers.facebook.com/docs/live-video-api/reference
	{Type: "facebook", Name: "Facebook", Address: "rtmps://live-api-s.facebook.com:443/rtmp", Shape: "horizontal", Quality: "720", Steady: true, Link: "https://www.facebook.com/live/producer",
		Qualities: []PlatformQuality{{"1080", 6000, 256, 9000}, {"720", 4000, 256, 6000}, {"480", 2000, 256, 3000}, {"360", 1000, 192, 1500}},
		Help:      []any{i18n.Note("open_facebook_live_producer_streaming_software"), i18n.Note("turn_on_the_persistent_key_and_copy_it")}},
	// Whatever it receives, Telegram shows a live at 1280x720: a bigger picture only gets blurred on its servers. Its
	// apps read 512 KB of every second, so picture and sound together stay under 4194 kbps.
	{Type: "telegram", Name: "Telegram", Shape: "horizontal", Quality: "720", Seconds: true, Wide: true, Counts: "account", Link: "https://telegram.org/blog/live-streams-forwarding-next-channel",
		Qualities: []PlatformQuality{{"720", 3700, 320, 0}, {"480", 2000, 320, 0}, {"360", 1000, 192, 0}},
		Help:      []any{i18n.Note("in_your_channel_or_group_start_a_live_stream"), i18n.Note("choose_stream_with_and_copy_address_and_key")}},
	// https://help.kick.com/en/articles/7066931-how-to-stream-on-kick-com
	{Type: "kick", Name: "Kick", Shape: "horizontal", Quality: "720", Steady: true, Counts: "app", Keys: "https://kick.com/settings/developer", Link: "https://dashboard.kick.com/channel/stream",
		Qualities: []PlatformQuality{{"1080", 8000, 256, 8000}, {"720", 6000, 256, 8000}, {"480", 3000, 192, 0}, {"360", 1500, 128, 0}},
		Help:      []any{i18n.Note("open_the_kick_dashboard_and_copy_both")}},
	{Type: "tiktok", Name: "TikTok", Shape: "vertical", Quality: "720", NewKey: true, Link: "https://www.tiktok.com/",
		Qualities: []PlatformQuality{{"1080", 4000, 256, 0}, {"720", 4000, 256, 0}, {"480", 2000, 192, 0}, {"360", 1000, 128, 0}},
		Help:      []any{i18n.Note("tiktok_gives_a_key_only_to_some_accounts")}},
	{Type: "custom", Name: "RTMP", Shape: "horizontal", Quality: "720", Codecs: []string{flv.HEVC, flv.AV1},
		Qualities: []PlatformQuality{{"2160", 25000, 320, 35000}, {"1440", 12000, 320, 18000}, {"1080", 6000, 320, 9000}, {"720", 4000, 256, 6000}, {"480", 2000, 192, 3000}, {"360", 1000, 128, 1500}},
		Help:      []any{i18n.Note("any_service_that_gives_you_an_rtmp_address")}},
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
	Light int    `json:"light"` // kbps, where the video goes straight to whoever watches: in the calls and on the public page
	Audio int    `json:"audio"`
	W, H  int    `json:"-"`
}

var VideoQualities = []VideoQuality{
	{"2160", 20000, 9000, 320, 3840, 2160}, {"1440", 10000, 6000, 320, 2560, 1440}, {"1080", 6000, 4000, 320, 1920, 1080}, {"720", 3500, 3000, 256, 1280, 720}, {"480", 1500, 1400, 192, 854, 480}, {"360", 800, 800, 128, 640, 360},
}

func findQuality(id string) *VideoQuality {
	for i := range VideoQualities {
		if VideoQualities[i].ID == id {
			return &VideoQualities[i]
		}
	}
	return nil
}

// PageQuality tells whether a quality can be used on the public page. More than 1080p would weigh too much, once
// for every person who watches.
func PageQuality(id string) bool { q := findQuality(id); return q != nil && q.H <= 1080 }

// lightQuality is for what goes straight to whoever watches: the public page and the calls.
func lightQuality(id string, frames int) video.Quality {
	q := findQuality(id)
	if q == nil {
		q = findQuality("720")
	}
	x := video.Quality{Size: q.size("horizontal"), Video: q.Light, Audio: q.Audio, Seconds: true, Frames: frames}
	if frames > 0 {
		x.Video += x.Video / 4
	}
	return x
}

func (q *VideoQuality) size(shape string) video.Size {
	if shape == "vertical" {
		return video.Size{W: q.H, H: q.W}
	}
	return video.Size{W: q.W, H: q.H}
}

// takes gives the quality with this name, or nothing if the platform does not accept it.
func (p *VideoPlatform) takes(id string) *PlatformQuality {
	for i := range p.Qualities {
		if p.Qualities[i].ID == id {
			return &p.Qualities[i]
		}
	}
	return nil
}

// quality is what to send to the platform. frames is 0 for the usual 30 pictures a second.
func (p *VideoPlatform) quality(id, shape string, frames int) video.Quality {
	q := p.takes(id)
	if q == nil {
		q = p.takes(p.Quality)
	}
	if p.Wide {
		shape = "horizontal"
	}
	x := video.Quality{Size: findQuality(q.ID).size(shape), Video: q.Video, Audio: q.Audio, Seconds: p.Seconds, Steady: p.Steady, Rate: p.Rate}
	if frames > 0 && q.Quick > 0 {
		x.Video, x.Frames = q.Quick, frames
	}
	return x
}

// inCodec is the same video in a newer codec. Half the weight looks almost the same, and stays between the least and the best that
// YouTube writes for them. When no computer makes it H.264 goes out with this weight too: a line that carries one carries the other.
func inCodec(q video.Quality, codec string) video.Quality {
	if q.Codec = codec; codec != "" {
		q.Video /= 2
	}
	return q
}

// SharedVideo is the one video that several platforms get, encoded once: the largest size that all of them take, no larger than
// the smallest that was chosen, with the weight of the strictest.
type SharedVideo struct {
	Quality string `json:"quality"`
	Shape   string `json:"shape"`
	Codec   string `json:"codec"`
	Video   int    `json:"video"` // kbps
	Audio   int    `json:"audio"`
	Lives   []uint `json:"lives"`
	Frames  string `json:"frames"`
	encoded video.Quality
	quick   video.Quality // with more pictures, if all of them take them and want them
}

// joins tells whether a live gets the shared video. Telegram stays apart unless it is asked: it takes so little that the
// others would lose too much.
func joins(l *model.LiveVideo, p *VideoPlatform) bool {
	return l.Together == "yes" || l.Together == "" && !p.Seconds
}

// SharedVideos are the videos that more than one live gets, one for each shape and codec. They count also the lives that are off:
// turning one on must not change, and so interrupt, the others.
func SharedVideos(lives []model.LiveVideo) []*SharedVideo {
	var out []*SharedVideo
	for _, x := range []*SharedVideo{{Shape: "horizontal"}, {Shape: "vertical"}, {Shape: "horizontal", Codec: flv.HEVC}, {Shape: "vertical", Codec: flv.HEVC}, {Shape: "horizontal", Codec: flv.AV1}, {Shape: "vertical", Codec: flv.AV1}} {
		shape := x.Shape
		x.Frames = automatic
		var ps []*VideoPlatform
		most := 0
		for _, l := range lives {
			p := videoPlatform(l.Platform)
			if p == nil || !joins(&l, p) || (l.Shape == "vertical" && !p.Wide) != (shape == "vertical") {
				continue
			}
			if UsualQuality(&l); l.Codec != x.Codec {
				continue
			}
			if h := findQuality(l.Quality).H; most == 0 || h < most {
				most = h
			}
			ps, x.Lives = append(ps, p), append(x.Lives, l.ID)
			x.Frames = fewest(x.Frames, l.Frames)
		}
		if len(ps) < 2 {
			continue
		}
		for _, q := range VideoQualities { // from the largest
			if q.H > most || slices.ContainsFunc(ps, func(p *VideoPlatform) bool { return p.takes(q.ID) == nil }) {
				continue
			}
			x.Quality = q.ID
			x.encoded = inCodec(strictest(ps, q.ID, shape, 0), x.Codec)
			if slices.ContainsFunc(ps, func(p *VideoPlatform) bool { return p.takes(q.ID).Quick == 0 }) {
				x.Frames = ""
			}
			x.Video, x.Audio = x.encoded.Video, x.encoded.Audio
			if x.Frames != "" {
				x.quick = inCodec(strictest(ps, q.ID, shape, quickest), x.Codec)
				x.Video = x.quick.Video
			}
			out = append(out, x)
			break
		}
	}
	return out
}

// strictest is a video that all of those platforms take.
func strictest(ps []*VideoPlatform, id, shape string, frames int) video.Quality {
	x := ps[0].quality(id, shape, frames)
	for _, p := range ps[1:] {
		o := p.quality(id, shape, frames)
		x.Video, x.Audio = min(x.Video, o.Video), min(x.Audio, o.Audio)
		x.Seconds, x.Steady = x.Seconds || o.Seconds, x.Steady || o.Steady
		x.Rate = max(x.Rate, o.Rate) // where one wants a rate, the others take it too
	}
	return x
}

// fewest is the choice that asks for less, between two.
func fewest(a, b string) string {
	for _, x := range []string{"", "50", "60"} {
		if a == x || b == x {
			return x
		}
	}
	return automatic
}

// UsualQuality puts right what the platform no longer takes.
func UsualQuality(v *model.LiveVideo) {
	p := videoPlatform(v.Platform)
	if p == nil {
		return
	}
	if p.takes(v.Quality) == nil {
		v.Quality = p.Quality
	}
	if v.Frames = CleanFrames(v.Frames); p.takes(v.Quality).Quick == 0 {
		v.Frames = ""
	}
	if !slices.Contains(p.Codecs, v.Codec) {
		v.Codec = ""
	}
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
	v.Channel, v.AppID, v.AppSecret = cleanChannel(p.Type, v.Channel), strings.TrimSpace(v.AppID), strings.TrimSpace(v.AppSecret)
	switch p.Counts {
	case "app":
	case "key":
		v.AppID = ""
	default:
		v.Channel, v.AppID, v.AppSecret = "", "", ""
	}
	if strings.ContainsAny(v.Channel+v.AppID+v.AppSecret, " \t\r\n\"'<>/") {
		return i18n.Err("the_key_contains_characters_that_cannot_be_there")
	}
	if v.Together != "yes" && v.Together != "no" {
		v.Together = ""
	}
	if v.Shape != "vertical" || p.Wide {
		v.Shape = "horizontal"
	}
	UsualQuality(v)
	if v.Name = strings.TrimSpace(v.Name); v.Name == "" {
		v.Name = p.Name
	}
	return nil
}

const (
	pageVideo  = "page"  // the output people watch on the public page
	callsVideo = "calls" // the one of the calls
)

// videoOutputs are the places that must get the video now. With vmu held.
func (e *Engine) videoOutputs() []video.Output {
	st := e.Station()
	out := []video.Output{}
	shared := map[uint]video.Quality{}
	used := map[string]int{} // what automatic decided, only for who is still there
	pace := func(id, choice string) int {
		n := e.pace(id, choice)
		if choice == automatic {
			used[id] = n
		}
		return n
	}
	if st.Video.OneVideo {
		for _, x := range SharedVideos(e.allLives()) {
			if !slices.ContainsFunc(e.Lives(), func(l model.LiveVideo) bool { return slices.Contains(x.Lives, l.ID) }) {
				continue
			}
			q := x.encoded
			if n := pace("shared-"+x.Shape+x.Codec, x.Frames); n > 0 {
				q = x.quick
				q.Frames = n
			}
			for _, id := range x.Lives {
				shared[id] = q
			}
		}
	}
	for _, l := range e.Lives() {
		p := videoPlatform(l.Platform)
		if p == nil {
			continue
		}
		u := cmp.Or(testAddress(p.Type), cmp.Or(p.Address, l.Address))
		if l.Key != "" {
			u += "/" + l.Key
		}
		q, ok := shared[l.ID]
		if !ok {
			UsualQuality(&l)
			q = inCodec(p.quality(l.Quality, l.Shape, pace(strconv.Itoa(int(l.ID)), l.Frames)), l.Codec)
		}
		out = append(out, video.Output{ID: strconv.Itoa(int(l.ID)), Station: st.ShortName, Quality: q, URL: u, Secret: l.Key})
	}
	if st.EnablePublicPage && (st.Video.FromServer() || e.whole && e.watched(&st)) {
		q := lightQuality(st.Video.PageQuality, pace(pageVideo, st.Video.PageFrames))
		out = append(out, video.Output{ID: pageVideo, Quality: q, Dir: e.quickVideo("video", q)})
	}
	if f := e.show; f != nil && !f.full {
		out = append(out, video.Output{ID: showVideo, Quality: f.quality, File: f.file})
	}
	if q, frames, calls := e.botsVideo(); calls {
		mine := lightQuality(q, pace(callsVideo, frames))
		same := mine
		mine.Even = true
		for i := range out { // one encoder is enough for the page and the calls
			if out[i].Quality == same {
				out[i].Quality = mine
			}
		}
		out = append(out, video.Output{ID: callsVideo, Quality: mine, Dir: e.quickVideo("calls", mine), Opus: true})
	}
	e.paces.got = used
	return out
}

const livesKept = 30 * time.Second

// Lives are the live videos that are turned on.
func (e *Engine) Lives() []model.LiveVideo {
	return slices.DeleteFunc(slices.Clone(e.allLives()), func(v model.LiveVideo) bool { return !v.IsEnabled })
}

func (e *Engine) allLives() []model.LiveVideo {
	return e.lives.get(livesKept, func() (l []model.LiveVideo, err error) {
		err = e.app.DB.Where("station_id = ?", e.id).Order("id").Find(&l).Error
		return slices.DeleteFunc(l, func(v model.LiveVideo) bool { // without its key it cannot start: the panel says so
			return vault.Locked(v.Key) || vault.Locked(v.AppSecret) || vault.Locked(v.Address)
		}), err
	})
}

// Calls are the calls of Telegram and Discord that are turned on.
func (e *Engine) Calls() []model.BotCall {
	return e.calls.get(livesKept, func() (l []model.BotCall, err error) {
		return l, e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&l).Error
	})
}

// SyncVideo applies a change to the lives, to the calls or to the settings of the video.
func (e *Engine) SyncVideo() {
	e.lives.forget()
	e.calls.forget()
	e.computers.forget()
	e.app.RenewSpares()
	e.syncVideo()
}

// syncVideo starts and stops the video according to the settings and to the station. It runs every few seconds.
func (e *Engine) syncVideo() {
	e.vmu.Lock()
	defer e.vmu.Unlock()
	switch {
	case e.camera != nil:
		e.whole = e.whole || e.wholes.Load() > 0
	case time.Since(e.filmed) > 12*time.Second: // who watches from here is some seconds behind
		e.whole = false
	}
	if f := e.show; f != nil && !f.full {
		if d, err := disk.Usage(e.app.Cfg.DataDir); err == nil && !f.fits(d.Free) {
			f.full = true
			slog.Warn("the video of the show ends here: the disk is almost full", "station", e.id)
		}
	}
	var want []video.Output
	st := e.Station()
	watched := e.onTheAir() && e.watched(&st)
	if e.onTheAir() || !e.videoOff.IsZero() && time.Since(e.videoOff) < 2*time.Minute { // a restart does not end the live
		want = e.videoOutputs()
	}
	if e.onTheAir() {
		e.videoOff = time.Now()
	}
	if len(want) > 0 || watched {
		e.withVideo()
	}
	if v := e.video.Load(); v != nil {
		v.Expect(e.computers.get(livesKept, func() (n int64, err error) {
			return n, e.app.DB.Model(&model.Computer{}).Where("station_id = ? AND is_enabled", e.id).Count(&n).Error
		}) > 0 || e.app.gpu.ready() != nil)
		e.withCard(v, len(want) > 0)
		v.Set(want, watched)
		e.keepUp(v)
	}
	if here := st.Video.OnDevice() && e.pageHere(&st); here != e.pageSent {
		e.pageSent = here
		go e.safely(func() { e.publish() })
	}
}

// withVideo starts what makes the videos, if it is not there yet. With vmu held.
func (e *Engine) withVideo() *video.Engine {
	if e.video.Load() == nil {
		v := &video.Engine{Listen: e.videoSound, Follow: e.masterSound, Count: e.count, Log: slog.With("station", e.id)}
		if c := e.away.Load(); c != nil {
			v.Back = time.Now()
			v.Shelves = c.shelves()
		}
		v.Film(e.camera)
		v.Show(e.VideoScene()) // the first picture is already the right one
		e.video.Store(v)
		e.RefreshVideo()
	}
	return e.video.Load()
}

// NewCamera is ready to receive what a host films.
func (e *Engine) NewCamera(again func()) *video.Camera {
	st := e.Station()
	held := 0.0
	if l := e.Live(); l != nil {
		held = l.Held
	}
	e.vmu.Lock()
	defer e.vmu.Unlock()
	if math.Abs(e.delayHeld-held) > 0.1 {
		e.delay, e.delayHeld = 0, held // the last camera was measured with another reserve
	}
	return video.NewCamera(cmp.Or(e.delay, max(st.Broadcast.DJBuffer, 0.5)+video.UsualDelay+held), again)
}

// Film puts the camera of the host in the video. With nil it takes away the one it had, unless another took its place.
func (e *Engine) Film(c, was *video.Camera) {
	e.vmu.Lock()
	if was != nil {
		if d := was.Delay(); d > 0 {
			e.delay = d
		}
	}
	if c == nil && e.camera != was {
		e.vmu.Unlock()
		return
	}
	if c == nil {
		e.filmed = time.Now()
	}
	e.camera = c
	if v := e.video.Load(); v != nil {
		v.Film(c)
	}
	e.vmu.Unlock()
	e.SyncVideo()
}

// FilmEnds takes the camera away once what it filmed has been on air: the sound takes some seconds to get there, and
// without this a few words would never be seen.
func (e *Engine) FilmEnds(c *video.Camera) {
	c.End()
	for until := time.Now().Add(15 * time.Second); time.Now().Before(until); time.Sleep(100 * time.Millisecond) {
		if c.Left() <= 0 || e.Camera() != c || !e.Running() {
			break
		}
	}
	e.Film(nil, c)
	c.Close()
}

// Filming tells whether somebody receives the video, or can, so whether a camera is of any use.
func (e *Engine) Filming() bool {
	if st := e.Station(); st.Video.Page && st.EnablePublicPage {
		return true
	}
	return e.Encoding()
}

// Encoding tells whether the pictures are being made on this server right now.
func (e *Engine) Encoding() bool {
	v := e.video.Load()
	return v != nil && len(v.Encoders()) > 0
}

// stopVideo ends the video. The lives stay on air with a card when OpenRegia is about to start again.
func (e *Engine) stopVideo(back bool) {
	e.vmu.Lock()
	defer e.vmu.Unlock()
	if v := e.video.Load(); v != nil && back {
		v.Leave()
		e.withCard(v, false)
	} else if v != nil {
		e.withCard(v, false)
		v.Close()
		e.app.quick.free(e.dir("video"))
		e.app.quick.free(e.dir("calls"))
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

const masterMount = ".master" // the sound of the station before any encoder: see stream.Master

func (e *Engine) master() *stream.Mount {
	st := e.Station()
	if m := e.app.Hub.Mount(st.ShortName + "/" + masterMount); m != nil && m.Online() {
		return m
	}
	return nil
}

// hz is how many samples a second the sound of the station has now. A new choice counts from when the station starts again.
func (e *Engine) hz() stream.Hz {
	st := e.Current()
	if m := e.app.Hub.Mount(st.ShortName + "/" + masterMount); m != nil {
		return m.Hz()
	}
	return stream.Hz(st.Broadcast.Hz())
}

// masterSound is the sound as it leaves the station, with its place in the broadcast.
func (e *Engine) masterSound(from int64) (<-chan stream.Stretch, func(), bool) {
	m := e.master()
	if m == nil {
		return nil, nil, false
	}
	sound, stop := m.Follow(from)
	return sound, stop, true
}

// videoSound is that of its best address, for when the other is not there.
func (e *Engine) videoSound() (<-chan []byte, string, func(), bool) {
	st := e.Station()
	ms := slices.Clone(e.Mounts())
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

// testAddress keeps the tests away from the real platforms: LIVE_ADDRESSES="twitch=rtmp://localhost:1951/live …"
func testAddress(platform string) string {
	for _, x := range strings.Fields(os.Getenv("LIVE_ADDRESSES")) {
		if p, u, ok := strings.Cut(x, "="); ok && p == platform {
			return u
		}
	}
	return ""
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

// address is what people type to find a station.
func (a *App) address(st *model.Station) string {
	u, err := url.Parse(a.Settings().BaseURL)
	if err != nil || u.Host == "" || strings.HasPrefix(u.Host, "localhost") {
		return ""
	}
	if a.Settings().MainStationID == st.ID {
		return u.Hostname()
	}
	return u.Hostname() + "/" + st.ShortName
}

// VideoScene describes what the video of a station shows right now.
func (e *Engine) VideoScene() (video.Look, video.Card, *video.Clip) { return e.sceneOf(e.NowPlaying()) }

func (e *Engine) sceneOf(np *NowPlaying) (video.Look, video.Card, *video.Clip) {
	st, a := e.Station(), e.app
	l := video.Look{Station: st.Name, Tagline: st.Branding.Tagline, Accent: hexToColor(st.Branding.Accent), Bars: !st.Video.Still, Layouts: st.Video.Layouts}
	if st.Branding.Logo != "" && len(l.Layouts) > 0 {
		l.Logo = openImage(a.BrandPath(&st, "logo"))
	}
	if !st.Video.HideAddress {
		l.Address = a.address(&st)
	}
	if st.Branding.Background != "" {
		l.Photo = openImage(a.BrandPath(&st, "background"))
	}
	if !np.Online || np.Now == nil {
		return l, video.Card{Title: cmp.Or(st.Branding.OfflineMsg, a.T("well_be_right_back"))}, nil
	}
	c := video.Card{Label: a.T("on_air_now"), Title: np.Now.Title, Artist: np.Now.Artist, Length: np.Now.Duration}
	if np.Now.StartedAt != nil {
		c.Started = *np.Now.StartedAt
	}
	if np.Live.Active {
		c.Label = a.T("live_with_name", "name", np.Live.Streamer)
		if live := e.Live(); live != nil && live.ArtAt > 0 {
			c.Cover = openImage(a.Path("art", "streamer", utoa(live.StreamerID)+".jpg"))
		}
	} else if np.Next != nil && !st.Video.HideNext && e.Poll() == nil {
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
	c.Comment, c.Poll, c.Goal, c.Match = e.Comment(), e.Poll(), e.GoalBar(time.Now()), e.MatchBar(time.Now())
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
		st := e.Station()
		v.Pause(video.Card{Title: cmp.Or(st.Branding.OfflineMsg, e.app.T("well_be_right_back"))})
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
