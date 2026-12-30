package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// How many people follow the station on the other platforms. RTMP only carries the video away, it never says who is
// watching: each platform has to be asked, once a minute, and some of them do not tell anybody.

type viewers struct {
	mu     sync.Mutex
	now    map[string]Viewers // "live 3", "call 5"
	tokens map[string]appToken
	lives  map[string]string // YouTube: the video that is live, for each live and what is written as its channel
	lists  map[string]string
}

// Viewers is what a platform answered last.
type Viewers struct {
	Station  uint
	Platform string
	Name     string
	N        int
	Err      error
	At       time.Time
}

type appToken struct {
	value   string
	expires time.Time
}

var (
	errNoKeys  = i18n.Err("add_the_keys_to_count_the_viewers")
	errNotLive = i18n.Err("the_channel_is_not_live")
	errHidden  = i18n.Err("youtube_shows_no_public_live")
	errPrivate = i18n.Err("youtube_does_not_show_this_video")
	errSilent  = i18n.Err("this_platform_does_not_say_how_many")
	errAccount = i18n.Err("link_a_telegram_account_to_count")
	errKeys    = i18n.Err("the_platform_refused_the_keys")
	errChannel = i18n.Err("the_channel_does_not_exist")
)

const sampleSpan = 5 * time.Minute

// sampleViewers asks every platform where the station is on air, and keeps the answers for the statistics.
func (a *App) sampleViewers() {
	span := time.Now().UTC().Truncate(sampleSpan)
	fresh := map[string]Viewers{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, id := range a.stationIDs() {
		e := a.Engine(id)
		if !e.Running() {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			total, any := 0, false
			seen := func(kind string, ref uint, name string, v Viewers) {
				v.Station, v.Name, v.At = id, name, time.Now()
				mu.Lock()
				fresh[fmt.Sprint(kind, " ", ref)] = v
				mu.Unlock()
				if v.Err != nil {
					return
				}
				total, any = total+v.N, true
				a.addSample(model.ViewerSample{StationID: id, Kind: kind, RefID: ref, Moment: span, Platform: v.Platform, Name: name, Max: v.N, Avg: float64(v.N)})
			}
			var lives []model.LiveVideo
			a.DB.Where("station_id = ? AND is_enabled", id).Order("id").Find(&lives)
			states, _ := e.VideoStates()
			for _, l := range lives {
				if s, ok := states[strconv.Itoa(int(l.ID))]; ok && s.Status == video.OnAir {
					n, err := a.countLive(&l)
					seen("live", l.ID, l.Name, Viewers{Platform: l.Platform, N: n, Err: err})
				}
			}
			var calls []model.BotCall
			a.DB.Where("station_id = ? AND is_enabled", id).Order("id").Find(&calls)
			for _, c := range calls {
				if kind, n, ok := a.countCall(&c); ok {
					seen("call", c.ID, c.Title, Viewers{Platform: kind, N: n})
				}
			}
			if any { // everybody together, for the peak: the busiest moment of each place is not the same for all
				c, _ := a.Hub.Count(id)
				a.addSample(model.ViewerSample{StationID: id, Kind: "all", Moment: span, Max: total + c.Total, Avg: float64(total + c.Total)})
			}
		}()
	}
	wg.Wait()
	a.viewers.mu.Lock()
	a.viewers.now = fresh
	a.viewers.mu.Unlock()
}

func (a *App) addSample(s model.ViewerSample) {
	err := a.DB.Exec(`INSERT INTO viewer_samples (station_id, kind, ref_id, moment, platform, name, max, avg, samples) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)
		ON CONFLICT (station_id, kind, ref_id, moment) DO UPDATE SET max = GREATEST(viewer_samples.max, excluded.max), name = excluded.name,
		avg = (viewer_samples.avg * viewer_samples.samples + excluded.avg) / (viewer_samples.samples + 1), samples = viewer_samples.samples + 1`,
		s.StationID, s.Kind, s.RefID, s.Moment, s.Platform, s.Name, s.Max, s.Avg).Error
	if err != nil {
		slog.Warn("viewers not saved", "station", s.StationID, "error", err)
	}
}

// Watching tells how many people follow a live ("live") or a call ("call") right now, or why it is not known.
func (a *App) Watching(kind string, ref uint) (n *int, err error) {
	a.viewers.mu.Lock()
	defer a.viewers.mu.Unlock()
	v, ok := a.viewers.now[fmt.Sprint(kind, " ", ref)]
	if !ok || time.Since(v.At) > 3*time.Minute {
		return nil, nil
	}
	if v.Err != nil {
		return nil, v.Err
	}
	return &v.N, nil
}

// Away is where the station is on air right now, besides its own addresses.
type Away struct {
	Kind, Platform, Name string
	N                    *int
	Err                  error
}

func (a *App) Elsewhere(station uint) []Away {
	a.viewers.mu.Lock()
	defer a.viewers.mu.Unlock()
	out := []Away{}
	for k, v := range a.viewers.now {
		if v.Station != station || time.Since(v.At) > 3*time.Minute {
			continue
		}
		p := Away{Kind: strings.Fields(k)[0], Platform: v.Platform, Name: v.Name, Err: v.Err}
		if v.Err == nil {
			p.N = &v.N
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(x, y Away) int { return strings.Compare(x.Platform+x.Name, y.Platform+y.Name) })
	return out
}

// countCall asks the bots how many people are in a call, without counting them.
func (a *App) countCall(c *model.BotCall) (platform string, n int, ok bool) {
	var b model.BotAccount
	if a.DB.Select("id", "kind").First(&b, c.AccountID).Error != nil {
		return "", 0, false
	}
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	r := a.bots.states[c.AccountID]
	if r == nil || time.Since(a.bots.seen) > 15*time.Second {
		return "", 0, false
	}
	x := r.Calls[strconv.Itoa(int(c.ID))]
	if x.Status != "on_air" || x.People == nil {
		return "", 0, false
	}
	return b.Kind, *x.People, true
}

func (a *App) countLive(l *model.LiveVideo) (int, error) {
	switch l.Platform {
	case "telegram":
		return a.countTelegram(l)
	case "twitch":
		return a.countTwitch(l)
	case "youtube":
		return a.countYouTube(l)
	case "kick":
		return a.countKick(l)
	}
	return 0, errSilent
}

// ------------------------------------------------ Telegram

var telegramKey = regexp.MustCompile(`^(\d{5,16}):`)

// telegramChat is where a live goes: the key that Telegram gives begins with the number of the channel.
func telegramChat(l *model.LiveVideo) string {
	if m := telegramKey.FindStringSubmatch(l.Key); m != nil {
		return "-100" + m[1]
	}
	return ""
}

// watched lists the Telegram chats whose lives an account has to count.
func (a *App) telegramLives(station uint) []string {
	var lives []model.LiveVideo
	a.DB.Where("station_id = ? AND platform = 'telegram' AND is_enabled", station).Order("id").Find(&lives)
	out := []string{}
	for i := range lives {
		if c := telegramChat(&lives[i]); c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) countTelegram(l *model.LiveVideo) (int, error) {
	chat := telegramChat(l)
	if chat == "" {
		return 0, errSilent
	}
	var bs []model.BotAccount
	a.DB.Select("id").Where("station_id = ? AND kind = 'telegram' AND is_enabled AND session <> ''", l.StationID).Find(&bs)
	a.bots.mu.Lock()
	defer a.bots.mu.Unlock()
	if len(bs) == 0 || time.Since(a.bots.seen) > 15*time.Second {
		return 0, errAccount
	}
	for _, b := range bs {
		if r := a.bots.states[b.ID]; r != nil {
			if n, ok := r.Watching[chat]; ok && n >= 0 {
				return n, nil
			} else if ok {
				return 0, errNotLive
			}
		}
	}
	return 0, i18n.Err("the_account_is_not_in_the_group")
}

// ------------------------------------------------ the platforms with an API

// ask reads JSON from a platform. Keys travel in the headers, never in the address.
func (a *App) ask(method, u string, hdr map[string]string, form url.Values, out any) (int, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
	defer cancel()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return 0, i18n.Err("invalid_address")
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("User-Agent", "OpenRegia/"+Version)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := a.HTTP.Do(req)
	if err != nil {
		return 0, i18n.Err("the_platform_does_not_answer")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 400:
		return res.StatusCode, errKeys
	case err != nil || res.StatusCode >= 300 || json.Unmarshal(b, out) != nil:
		return res.StatusCode, i18n.Err("the_platform_does_not_answer")
	}
	return res.StatusCode, nil
}

// asApp makes a request with the token that a platform gives to an application, asking for a new one when needed.
func (a *App) asApp(l *model.LiveVideo, tokens, u string, out any) error {
	if l.Channel == "" || l.AppID == "" || l.AppSecret == "" {
		return errNoKeys
	}
	id := l.Platform + " " + l.AppID + " " + l.AppSecret
	for again := false; ; again = true {
		a.viewers.mu.Lock()
		tok := a.viewers.tokens[id]
		a.viewers.mu.Unlock()
		if again || time.Now().After(tok.expires) {
			var r struct {
				Token   string `json:"access_token"`
				Expires int    `json:"expires_in"`
			}
			if _, err := a.ask("POST", tokens, nil, url.Values{"grant_type": {"client_credentials"}, "client_id": {l.AppID}, "client_secret": {l.AppSecret}}, &r); err != nil {
				return err
			}
			if r.Token == "" {
				return errKeys
			}
			tok = appToken{r.Token, time.Now().Add(time.Duration(max(r.Expires-120, 60)) * time.Second)}
			a.viewers.mu.Lock()
			if a.viewers.tokens == nil {
				a.viewers.tokens = map[string]appToken{}
			}
			a.viewers.tokens[id] = tok
			a.viewers.mu.Unlock()
		}
		code, err := a.ask("GET", u, map[string]string{"Authorization": "Bearer " + tok.value, "Client-Id": l.AppID}, nil, out)
		if code != 401 || again {
			return err
		}
	}
}

func (a *App) countTwitch(l *model.LiveVideo) (int, error) {
	var r struct {
		Data []struct {
			Viewers int `json:"viewer_count"`
		} `json:"data"`
	}
	if err := a.asApp(l, "https://id.twitch.tv/oauth2/token", "https://api.twitch.tv/helix/streams?user_login="+url.QueryEscape(l.Channel), &r); err != nil {
		return 0, err
	}
	if len(r.Data) == 0 {
		return 0, errNotLive
	}
	return r.Data[0].Viewers, nil
}

func (a *App) countKick(l *model.LiveVideo) (int, error) {
	var r struct {
		Data []struct {
			Stream struct {
				Live    bool `json:"is_live"`
				Viewers int  `json:"viewer_count"`
			} `json:"stream"`
		} `json:"data"`
	}
	if err := a.asApp(l, "https://id.kick.com/oauth/token", "https://api.kick.com/public/v1/channels?slug="+url.QueryEscape(l.Channel), &r); err != nil {
		return 0, err
	}
	if len(r.Data) == 0 {
		return 0, errChannel
	}
	if !r.Data[0].Stream.Live {
		return 0, errNotLive
	}
	return r.Data[0].Stream.Viewers, nil
}

type youtubeVideo struct {
	ID   string `json:"id"`
	Live *struct {
		Start   string `json:"actualStartTime"`
		End     string `json:"actualEndTime"`
		Viewers string `json:"concurrentViewers"` // missing with nobody watching, or when the owner hides it
	} `json:"liveStreamingDetails"`
}

func (v *youtubeVideo) onAir() bool { return v.Live != nil && v.Live.Start != "" && v.Live.End == "" }

var (
	videoID   = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	channelID = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
)

func youtubeKey(l *model.LiveVideo) string { return strconv.Itoa(int(l.ID)) + " " + l.Channel }

// countYouTube looks for the live among the latest videos of the channel, then follows that video: one or two requests
// a minute, out of the ten thousand a day that YouTube gives for free.
func (a *App) countYouTube(l *model.LiveVideo) (int, error) {
	if l.Channel == "" || l.AppSecret == "" {
		return 0, errNoKeys
	}
	hdr := map[string]string{"X-Goog-Api-Key": l.AppSecret}
	there := false // YouTube shows at least one of them: a private video is as good as missing
	look := func(ids string) (*youtubeVideo, error) {
		var r struct{ Items []youtubeVideo }
		if _, err := a.ask("GET", youtubeAPI+"videos?part=liveStreamingDetails&id="+url.QueryEscape(ids), hdr, nil, &r); err != nil {
			return nil, err
		}
		there = len(r.Items) > 0
		for i := range r.Items {
			if r.Items[i].onAir() {
				return &r.Items[i], nil
			}
		}
		return nil, nil
	}
	count := func(v *youtubeVideo) (int, error) {
		n, _ := strconv.Atoi(v.Live.Viewers)
		return n, nil
	}
	a.viewers.mu.Lock()
	if a.viewers.lives == nil {
		a.viewers.lives, a.viewers.lists = map[string]string{}, map[string]string{}
	}
	key := youtubeKey(l)
	known, list := a.viewers.lives[key], a.viewers.lists[l.Channel]
	a.viewers.mu.Unlock()
	maybe := videoID.MatchString(l.Channel) // the name of a channel can look like the one of a video
	if maybe && known == "" {
		known = l.Channel
	}
	if known != "" {
		if v, err := look(known); err != nil {
			return 0, err
		} else if v != nil {
			return count(v)
		}
	}
	if list == "" {
		id := l.Channel
		if !channelID.MatchString(id) {
			var r struct{ Items []struct{ ID string } }
			if _, err := a.ask("GET", youtubeAPI+"channels?part=id&forHandle="+url.QueryEscape(id), hdr, nil, &r); err != nil {
				return 0, err
			}
			if len(r.Items) == 0 && maybe {
				if !there {
					return 0, errPrivate
				}
				return 0, errNotLive
			}
			if len(r.Items) == 0 || !channelID.MatchString(r.Items[0].ID) {
				return 0, errChannel
			}
			id = r.Items[0].ID
		}
		list = "UU" + id[2:] // the uploads of a channel, where its lives are too
	}
	var r struct {
		Items []struct {
			Details struct {
				ID string `json:"videoId"`
			} `json:"contentDetails"`
		}
	}
	if code, err := a.ask("GET", youtubeAPI+"playlistItems?part=contentDetails&maxResults=15&playlistId="+list, hdr, nil, &r); code == 404 {
		return 0, errHidden // nothing published yet
	} else if err != nil {
		return 0, err
	}
	ids := []string{}
	for _, x := range r.Items {
		ids = append(ids, x.Details.ID)
	}
	var v *youtubeVideo
	if len(ids) > 0 {
		var err error
		if v, err = look(strings.Join(ids, ",")); err != nil {
			return 0, err
		}
	}
	a.viewers.mu.Lock()
	a.viewers.lists[l.Channel] = list
	delete(a.viewers.lives, key)
	if v != nil {
		a.viewers.lives[key] = v.ID
	}
	a.viewers.mu.Unlock()
	if v == nil {
		return 0, errHidden
	}
	return count(v)
}

// cleanChannel accepts the name of a channel or its address, the way people copy it from the browser.
func cleanChannel(platform, s string) string {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err == nil && u.Host == "" && strings.Contains(s, "/") {
		u, err = url.Parse("https://" + s)
	}
	if err == nil && u.Host != "" {
		if v := u.Query().Get("v"); platform == "youtube" && v != "" {
			return v
		}
		parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
		if len(parts) == 0 {
			return ""
		}
		s = parts[0]
		if platform == "youtube" && len(parts) > 1 && slices.Contains([]string{"channel", "live", "c", "user", "shorts", "video", "embed"}, s) {
			s = parts[1]
		}
	}
	if platform != "youtube" {
		return strings.ToLower(strings.TrimPrefix(s, "@"))
	}
	if s != "" && !channelID.MatchString(s) && !videoID.MatchString(s) && !strings.HasPrefix(s, "@") {
		s = "@" + s
	}
	return s
}
