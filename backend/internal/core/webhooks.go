package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
	"openregia/internal/vault"
)

type WebhookField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"` // text, password, textarea, url
	Required bool   `json:"required"`
	Default  string `json:"default"`
	Help     string `json:"help"`
}

type WebhookType struct {
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Fields      []WebhookField `json:"fields"`
	Triggers    []string       `json:"triggers"` // empty = all
	send        func(a *App, c map[string]string, trigger string, np *NowPlaying, t func(string) string) error
}

var Triggers = [][2]string{
	{"song_changed", i18n.Note("the_track_on_air_changes")},
	{"song_changed_live", i18n.Note("the_track_changes_during_a_live")},
	{"listener_gained", i18n.Note("a_listener_connects")},
	{"listener_lost", i18n.Note("a_listener_leaves")},
	{"live_connect", i18n.Note("a_dj_goes_live")},
	{"live_disconnect", i18n.Note("a_dj_ends_the_live_show")},
	{"station_online", i18n.Note("the_station_goes_on_air")},
	{"station_offline", i18n.Note("the_station_stops")},
	{"silence", i18n.Note("long_silence_on_air")},
	{"silence_end", i18n.Note("audio_is_back_after_a_silence")},
	{"request", i18n.Note("a_track_request_arrives")},
	{"message", i18n.Note("a_message_for_the_studio_arrives")},
	{"show_soon", i18n.Note("a_show_is_about_to_start")},
	{"few_listeners", i18n.Note("far_fewer_people_than_usual_listen")},
}

var defaultMsg = i18n.Note("now_playing_on_station_name_now")

func msgField(def string) WebhookField {
	return WebhookField{Key: "message", Label: i18n.Note("message_text_to_send"), Type: "textarea", Required: true, Default: def, Help: i18n.Note("you_can_use_now_title_now")}
}

func postJSON(a *App, u string, body any, hdr map[string]string) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return a.do("POST", u, "application/json", bytes.NewReader(b), hdr, nil)
}

// arrived is an error after which the other side may have what was sent all the same: a second attempt could make two of it.
type arrived struct{ error }

func (e arrived) Unwrap() error { return e.error }

// stay refuses an address that only sends to its twin, almost always from http to https: a message that follows it arrives empty. The
// services that take the message and then show another page are fine.
func stay(r *http.Request, via []*http.Request) error {
	same := func(u *url.URL) string {
		return strings.ToLower(strings.TrimPrefix(u.Hostname(), "www.")) + strings.TrimRight(u.Path, "/")
	}
	if first := via[0]; first.Method != r.Method && same(first.URL) == same(r.URL) {
		return i18n.Err("the_address_has_moved_to", "address", r.URL.Scheme+"://"+r.URL.Host)
	}
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	return nil
}

func (a *App) do(method, u, ct string, body io.Reader, hdr map[string]string, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), hookWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return i18n.Err("invalid_address")
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	req.Header.Set("User-Agent", "OpenRegia/"+Version)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	var gone atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) { gone.Store(i.Err == nil) }}))
	far := *a.far
	far.CheckRedirect = stay
	res, err := far.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) { // the address may contain secret keys: keep it out of the logs
			err = ue.Err
		}
		if gone.Load() && errors.Is(err, context.DeadlineExceeded) {
			return arrived{err}
		}
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20)) // everything about a song that the whole world knows takes more than one
	if res.StatusCode >= 300 {
		msg := Clip(OneLine(string(b)), 200)
		return i18n.Err("the_service_answered_with_status_code", "code", res.StatusCode, "text", msg)
	}
	if out != nil {
		if err != nil {
			return err
		}
		return json.Unmarshal(b, out)
	}
	return nil
}

func artist(np *NowPlaying) (artist, title string) {
	if np.Now != nil {
		return np.Now.Artist, np.Now.Title
	}
	return "", ""
}

var WebhookTypes = []WebhookType{
	{Type: "generic", Name: i18n.Note("generic_webhook"), Description: i18n.Note("sends_whats_on_air_in_json"),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("address"), Type: "url", Required: true}, {Key: "username", Label: i18n.Note("user_optional"), Type: "text"}, {Key: "password", Label: i18n.Note("password_optional"), Type: "password"}},
		send: func(a *App, c map[string]string, tr string, np *NowPlaying, _ func(string) string) error {
			h := map[string]string{}
			if c["username"] != "" {
				h["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(c["username"]+":"+c["password"]))
			}
			return postJSON(a, c["url"], map[string]any{"event": tr, "data": np}, h)
		}},
	{Type: "email", Name: "Email", Description: i18n.Note("notifies_one_or_more_people"),
		Fields: []WebhookField{{Key: "to", Label: i18n.Note("recipients_separated_by_commas"), Type: "text", Required: true}, {Key: "subject", Label: i18n.Note("subject"), Type: "text", Required: true, Default: "{{station.name}}: {{event}}"}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return a.SendMail(strings.Split(c["to"], ","), t(c["subject"]), t(c["message"]))
		}},
	{Type: "telegram", Name: "Telegram", Description: i18n.Note("posts_in_a_telegram_chat_group"),
		Fields: []WebhookField{{Key: "token", Label: i18n.Note("bot_token"), Type: "password", Required: true, Help: i18n.Note("botfather_creates_it")}, {Key: "chat_id", Label: i18n.Note("chat_id_or_channel"), Type: "text", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, t func(string) string) error {
			if pic := np.picture(); pic != nil {
				b, ct, err := form("photo", pic, map[string]string{"chat_id": c["chat_id"], "caption": short(t(c["message"]), 1024)})
				if err != nil {
					return err
				}
				return a.do("POST", telegramAPI+"/bot"+c["token"]+"/sendPhoto", ct, b, nil, nil)
			}
			return postJSON(a, telegramAPI+"/bot"+c["token"]+"/sendMessage", map[string]any{"chat_id": c["chat_id"], "text": t(c["message"])}, nil)
		}},
	{Type: "discord", Name: "Discord", Description: i18n.Note("posts_in_a_discord_channel"),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("webhook_address"), Type: "url", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, t func(string) string) error {
			body := map[string]any{"content": t(c["message"]), "allowed_mentions": map[string]any{"parse": []string{}}}
			if pic := np.picture(); pic != nil {
				b, ct, err := form("files[0]", pic, map[string]string{"payload_json": toJSON(body)})
				if err != nil {
					return err
				}
				return a.do("POST", c["url"], ct, b, nil, nil)
			}
			if np.Now != nil && strings.HasPrefix(np.Now.Art, "https://") {
				body["embeds"] = []any{map[string]any{"title": np.Now.Title, "description": np.Now.Artist, "url": np.PublicURL, "thumbnail": map[string]string{"url": np.Now.Art}}}
			}
			return postJSON(a, c["url"], body, nil)
		}},
	{Type: "slack", Name: "Slack", Description: i18n.Note("posts_in_a_slack_channel"),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("webhook_address"), Type: "url", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, t func(string) string) error {
			body := map[string]any{"text": t(c["message"])}
			if np.Show != nil && strings.HasPrefix(np.Show.Poster, "https://") {
				body["attachments"] = []any{map[string]string{"image_url": np.Show.Poster, "fallback": np.Show.Name}}
			}
			return postJSON(a, c["url"], body, nil)
		}},
	{Type: "ntfy", Name: "ntfy", Description: i18n.Note("a_notification_on_your_phone_useful"),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("topic_address"), Type: "url", Required: true, Default: "https://ntfy.sh/"}, {Key: "token", Label: i18n.Note("token_optional"), Type: "password"}, msgField("{{station.name}}: {{event}}")},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			h := map[string]string{}
			if c["token"] != "" {
				h["Authorization"] = "Bearer " + c["token"]
			}
			return a.do("POST", c["url"], "text/plain; charset=utf-8", strings.NewReader(t(c["message"])), h, nil)
		}},
	{Type: "groupme", Name: "GroupMe", Description: i18n.Note("posts_in_a_groupme_group"),
		Fields: []WebhookField{{Key: "bot_id", Label: i18n.Note("bot_id"), Type: "text", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, "https://api.groupme.com/v3/bots/post", map[string]string{"bot_id": c["bot_id"], "text": t(c["message"])}, nil)
		}},
	{Type: "mastodon", Name: "Mastodon", Description: i18n.Note("publishes_a_post_from_your_account"),
		Fields: []WebhookField{{Key: "instance", Label: i18n.Note("instance_address"), Type: "url", Required: true, Default: "https://mastodon.social"}, {Key: "token", Label: i18n.Note("access_token"), Type: "password", Required: true}, {Key: "visibility", Label: i18n.Note("visibility_public_unlisted_private"), Type: "text", Default: "unlisted"}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, t func(string) string) error {
			base, h := strings.TrimRight(c["instance"], "/"), map[string]string{"Authorization": "Bearer " + c["token"]}
			post := map[string]any{"status": t(c["message"]), "visibility": c["visibility"]}
			if pic := np.picture(); pic != nil {
				var up struct {
					ID string `json:"id"`
				}
				b, ct, err := form("file", pic, map[string]string{"description": np.Show.Text()})
				if err != nil {
					return err
				}
				if err := a.do("POST", base+"/api/v2/media", ct, b, h, &up); err != nil {
					return err
				}
				post["media_ids"] = []string{up.ID}
			}
			return postJSON(a, base+"/api/v1/statuses", post, h)
		}},
	{Type: "bluesky", Name: "Bluesky", Description: i18n.Note("publishes_a_post_from_your_account"),
		Fields: []WebhookField{{Key: "handle", Label: i18n.Note("username"), Type: "text", Required: true}, {Key: "app_password", Label: i18n.Note("app_password"), Type: "password", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, t func(string) string) error {
			var s struct {
				Token string `json:"accessJwt"`
				DID   string `json:"did"`
			}
			b, _ := json.Marshal(map[string]string{"identifier": strings.TrimPrefix(c["handle"], "@"), "password": c["app_password"]})
			if err := a.do("POST", "https://bsky.social/xrpc/com.atproto.server.createSession", "application/json", bytes.NewReader(b), nil, &s); err != nil {
				return err
			}
			h := map[string]string{"Authorization": "Bearer " + s.Token}
			post := map[string]any{"$type": "app.bsky.feed.post", "text": short(t(c["message"]), 300), "createdAt": time.Now().UTC().Format(time.RFC3339)}
			if pic := np.picture(); pic != nil {
				var up struct {
					Blob json.RawMessage `json:"blob"`
				}
				if err := a.do("POST", "https://bsky.social/xrpc/com.atproto.repo.uploadBlob", "image/jpeg", bytes.NewReader(pic), h, &up); err != nil {
					return err
				}
				post["embed"] = map[string]any{"$type": "app.bsky.embed.images", "images": []any{map[string]any{"alt": np.Show.Text(), "image": up.Blob}}}
			}
			return postJSON(a, "https://bsky.social/xrpc/com.atproto.repo.createRecord", map[string]any{"repo": s.DID, "collection": "app.bsky.feed.post", "record": post}, h)
		}},
	{Type: "tunein", Name: "TuneIn", Description: i18n.Note("tells_tunein_whats_on_air"), Triggers: []string{"song_changed"},
		Fields: []WebhookField{{Key: "station_id", Label: i18n.Note("station_id"), Type: "text", Required: true}, {Key: "partner_id", Label: "Partner ID", Type: "text", Required: true}, {Key: "partner_key", Label: "Partner Key", Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			ar, ti := artist(np)
			q := url.Values{"partnerId": {c["partner_id"]}, "partnerKey": {c["partner_key"]}, "id": {c["station_id"]}, "title": {ti}, "artist": {ar}}
			return a.do("GET", "https://air.radiotime.com/Playing.ashx?"+q.Encode(), "", nil, nil, nil)
		}},
	{Type: "radiode", Name: "radio.de", Description: i18n.Note("tells_radio_de_and_radio"), Triggers: []string{"song_changed"},
		Fields: []WebhookField{{Key: "broadcast", Label: i18n.Note("station_name_on_radio_de"), Type: "text", Required: true}, {Key: "api_key", Label: i18n.Note("api_key"), Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			ar, ti := artist(np)
			q := url.Values{"broadcast": {c["broadcast"]}, "apikey": {c["api_key"]}, "title": {ti}, "artist": {ar}}
			return a.do("GET", "https://api.radio.de/info/v2/pushmetadata/playingsong?"+q.Encode(), "", nil, nil, nil)
		}},
	{Type: "ga4", Name: "Google Analytics 4", Description: i18n.Note("every_minute_sends_the_number_of_connected"), Triggers: []string{"periodic"},
		Fields: []WebhookField{{Key: "measurement_id", Label: i18n.Note("measurement_id_g"), Type: "text", Required: true}, {Key: "api_secret", Label: "API secret", Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			u := "https://www.google-analytics.com/mp/collect?" + url.Values{"measurement_id": {c["measurement_id"]}, "api_secret": {c["api_secret"]}}.Encode()
			return several(a.Hub.Clients(np.Station.ID), func(l *stream.Client) error { // no IP address is transmitted
				id := HashToken(l.Hash + a.Settings().Secret)[:20]
				return postJSON(a, u, map[string]any{"client_id": id, "events": []any{map[string]any{"name": "listening", "params": map[string]any{"station": np.Station.ShortName, "engagement_time_msec": 60000, "session_id": id}}}}, nil)
			})
		}},
	{Type: "matomo", Name: "Matomo", Description: i18n.Note("every_minute_sends_the_number"), Triggers: []string{"periodic"},
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("matomo_address"), Type: "url", Required: true}, {Key: "site_id", Label: i18n.Note("site_id"), Type: "text", Required: true}, {Key: "token", Label: i18n.Note("token_optional"), Type: "password"}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			reqs := []string{}
			for _, l := range a.Hub.Clients(np.Station.ID) {
				reqs = append(reqs, "?"+url.Values{"idsite": {c["site_id"]}, "rec": {"1"}, "_id": {HashToken(l.Hash + a.Settings().Secret)[:16]}, "action_name": {"Listening / " + np.Station.Name}, "url": {a.URL("/listen/" + l.Mount)}, "ua": {l.UserAgent}, "ping": {"1"}}.Encode())
			}
			for some := range slices.Chunk(reqs, 200) { // it writes them down one by one, and would not answer in time
				body := map[string]any{"requests": some}
				if c["token"] != "" {
					body["token_auth"] = c["token"]
				}
				if err := postJSON(a, strings.TrimRight(c["url"], "/")+"/matomo.php", body, nil); err != nil {
					return err
				}
			}
			return nil
		}},
}

// several sends one thing for each listener, a few at a time, and stops at the first that goes wrong.
func several[T any](list []T, send func(T) error) error {
	var next atomic.Int64
	var failed atomic.Bool
	var wg sync.WaitGroup
	out := make(chan error, 10)
	for range cap(out) {
		wg.Go(func() {
			for !failed.Load() {
				i := int(next.Add(1)) - 1
				if i >= len(list) {
					return
				}
				if err := send(list[i]); err != nil {
					failed.Store(true)
					out <- err
					return
				}
			}
		})
	}
	wg.Wait()
	close(out)
	return <-out
}

// short cuts a text at the length a service takes.
func short(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func webhookType(t string) *WebhookType {
	for i := range WebhookTypes {
		if WebhookTypes[i].Type == t {
			return &WebhookTypes[i]
		}
	}
	return nil
}

// placeholder accepts spaces too: {{ now.title }} is the same as {{now.title}}.
var placeholder = regexp.MustCompile(`\{\{\s*([\w.]+)\s*\}\}`)

// Render replaces the placeholders {{…}} with the data on air.
func Render(lang, tpl, trigger string, np *NowPlaying) string {
	ar, ti := artist(np)
	ev := trigger
	for _, t := range Triggers {
		if t[0] == trigger {
			ev = i18n.Show(lang, t[1])
		}
	}
	album, text, playlist, next := "", "", "", ""
	if np.Now != nil {
		album, text, playlist = np.Now.Album, np.Now.Text, np.Now.Playlist
	}
	if np.Next != nil {
		next = np.Next.Text
	}
	var show, at, hosts, page string
	if s := np.Show; s != nil {
		show, at, hosts, page = s.Name, s.When, strings.Join(s.Hosts, ", "), s.URL
	}
	return strings.NewReplacer("{{show.name}}", show, "{{show.time}}", at, "{{show.hosts}}", hosts, "{{show.url}}", page, "{{now.title}}", ti, "{{now.artist}}", ar, "{{now.album}}", album, "{{now.text}}", text, "{{now.playlist}}", playlist, "{{next.text}}", next,
		"{{station.name}}", np.Station.Name, "{{station.url}}", np.PublicURL, "{{listen_url}}", np.ListenURL, "{{live.streamer}}", np.Live.Streamer,
		"{{listeners.total}}", strconv.Itoa(np.Listeners.Total), "{{listeners.unique}}", strconv.Itoa(np.Listeners.Unique), "{{event}}", ev).Replace(placeholder.ReplaceAllString(tpl, "{{$1}}"))
}

// Fire notifies every integration interested in an event.
func (a *App) Fire(station uint, trigger string, np *NowPlaying) {
	defer caught("webhooks")
	a.automate(station, trigger, np, nil)
	hooks := lastOf(a, station, func(e *Engine) *kept[[]model.Webhook] { return &e.webhooks }, func() (l []model.Webhook, err error) {
		return l, a.DB.Where("station_id = ? AND is_enabled", station).Find(&l).Error
	})
	for _, h := range hooks {
		t := webhookType(h.Type)
		if t == nil || vault.LockedMap(h.Config) {
			continue
		}
		if len(t.Triggers) > 0 {
			if !slices.Contains(t.Triggers, trigger) {
				continue
			}
		} else if !slices.Contains(h.Triggers, trigger) {
			continue
		}
		if np == nil {
			np = a.Engine(station).NowPlaying()
		}
		before, said := a.order.take(storyOf(h.ID, trigger))
		go func() {
			defer caught("webhooks")
			defer said()
			<-before
			done, ok := a.hooks.turn(h.ID, trigger == "periodic")
			if !ok {
				slog.Warn("an integration does not keep up: something was not sent", "name", h.Name, "type", h.Type, "event", trigger)
				return
			}
			defer done()
			if err := a.sendHook(&h, t, trigger, np); err != nil {
				slog.Warn("integration failed", "name", h.Name, "type", h.Type, "err", err)
			}
		}()
	}
}

func (a *App) sendHook(h *model.Webhook, t *WebhookType, trigger string, np *NowPlaying) error {
	for _, f := range t.Fields {
		if f.Required && h.Config[f.Key] == "" {
			return i18n.Err("the_field_name_is_missing", "name", f.Label)
		}
	}
	err := a.deliver(h, t, trigger, np)
	up := map[string]any{"last_error": ""}
	if err != nil {
		up["last_error"] = Explain(err)
	} else {
		up["last_sent"] = time.Now()
	}
	a.DB.Model(&model.Webhook{}).Where("id = ?", h.ID).Updates(up)
	return err
}

// stories are the events that only make sense one after the other: who hears that the station is off after it came back thinks that it is off.
var stories = map[string]string{"station_online": "air", "station_offline": "air", "live_connect": "live", "live_disconnect": "live", "silence": "silence", "silence_end": "silence",
	"song_changed": "song", "song_changed_live": "song"}

func storyOf(hook uint, trigger string) string {
	if s := stories[trigger]; s != "" {
		return utoa(hook) + " " + s
	}
	return ""
}

// inOrder lets things out in the order they came in, those with the same name.
type inOrder struct {
	mu   sync.Mutex
	last map[string]chan struct{}
}

// take gives a place: wait ends when it is its turn, and whoever comes next waits for done. Without a name there is nobody to wait for.
func (o *inOrder) take(name string) (wait <-chan struct{}, done func()) {
	nobody, mine := make(chan struct{}), make(chan struct{})
	close(nobody)
	if name == "" {
		return nobody, func() {}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	before := o.last[name]
	if before == nil {
		before = nobody
	}
	if o.last == nil {
		o.last = map[string]chan struct{}{}
	}
	o.last[name] = mine
	return before, func() {
		close(mine)
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.last[name] == mine {
			delete(o.last, name)
		}
	}
}

// hookTurns keep what each integration has to say from piling up. A service that answers slowly, when a thousand listeners come
// together, would have a thousand connections.
type hookTurns struct {
	mu sync.Mutex
	by map[uint]*hookTurn
}

type hookTurn struct {
	places  chan bool
	waiting int
}

var (
	hookWait  = 15 * time.Second // for an answer
	hookPause = 3 * time.Second  // between one attempt and the other
)

const (
	hooksTogether = 8
	hooksWaiting  = 2000
)

// turn waits for a place. What is sent every minute does not wait: if the last time is not over yet, the next one will do.
func (q *hookTurns) turn(hook uint, regular bool) (done func(), ok bool) {
	q.mu.Lock()
	t := q.by[hook]
	if t == nil {
		if q.by == nil {
			q.by = map[uint]*hookTurn{}
		}
		t = &hookTurn{places: make(chan bool, hooksTogether)}
		q.by[hook] = t
	}
	if regular && t.waiting > 0 || t.waiting >= hooksWaiting {
		q.mu.Unlock()
		return nil, false
	}
	t.waiting++
	q.mu.Unlock()
	t.places <- true
	return func() {
		<-t.places
		q.mu.Lock()
		defer q.mu.Unlock()
		if t.waiting--; t.waiting == 0 {
			delete(q.by, hook)
		}
	}, true
}

func (a *App) deliver(h *model.Webhook, t *WebhookType, trigger string, np *NowPlaying) (err error) {
	for i := range 2 { // a second attempt covers momentary outages
		if err = t.send(a, h.Config, trigger, np, func(s string) string {
			if np.Show != nil && s == h.Config["message"] && !strings.Contains(s, "{{show.") { // the text is about the music: here it would say nothing
				return np.Show.Text()
			}
			return Render(a.Settings().Locale, s, trigger, np)
		}); err == nil || trigger == "periodic" || errors.As(err, new(arrived)) {
			break
		}
		if i == 0 {
			time.Sleep(hookPause)
		}
	}
	return err
}

func (a *App) TestWebhook(h *model.Webhook) error {
	t := webhookType(h.Type)
	if t == nil {
		return i18n.Err("unknown_type_of_integration")
	}
	tr := "song_changed"
	if len(h.Triggers) > 0 {
		tr = h.Triggers[0]
	}
	np := *a.Engine(h.StationID).NowPlaying()
	if tr == "show_soon" {
		var sh model.Show
		if a.DB.Where("station_id = ?", h.StationID).Order("id").First(&sh).Error != nil {
			return i18n.Err("first_add_a_show")
		}
		at, ok := a.nextStart(&sh, time.Now().In(a.Engine(h.StationID).Loc()))
		if !ok {
			at = time.Now()
		}
		s, err := a.showSoon(&sh, at)
		if err != nil {
			return err
		}
		np.Show = s
	}
	return a.sendHook(h, t, tr, &np)
}
