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
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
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
	{"song_changed", i18n.Note("The track on air changes")},
	{"song_changed_live", i18n.Note("The track changes during a live show")},
	{"listener_gained", i18n.Note("A listener connects")},
	{"listener_lost", i18n.Note("A listener leaves")},
	{"live_connect", i18n.Note("A DJ goes live")},
	{"live_disconnect", i18n.Note("A DJ ends the live show")},
	{"station_online", i18n.Note("The station goes on air")},
	{"station_offline", i18n.Note("The station stops")},
	{"silence", i18n.Note("Long silence on air")},
	{"silence_end", i18n.Note("Audio is back after a silence")},
	{"request", i18n.Note("A track request arrives")},
	{"message", i18n.Note("A message for the studio arrives")},
}

var defaultMsg = i18n.Note("Now playing on {{station.name}}: {{now.text}}")

func msgField(def string) WebhookField {
	return WebhookField{Key: "message", Label: i18n.Note("Message|text to send"), Type: "textarea", Required: true, Default: def, Help: i18n.Note("You can use {{now.title}}, {{now.artist}}, {{station.name}}, {{live.streamer}}, {{listeners.total}}, {{event}}")}
}

func postJSON(a *App, u string, body any, hdr map[string]string) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return a.do("POST", u, "application/json", bytes.NewReader(b), hdr, nil)
}

func (a *App) do(method, u, ct string, body io.Reader, hdr map[string]string, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return i18n.Err("Invalid address")
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	req.Header.Set("User-Agent", "OpenRegia/"+Version)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := a.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) { // the address may contain secret keys: keep it out of the logs
			err = ue.Err
		}
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(b))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return i18n.Err("The service answered with status {code}: {text}", res.StatusCode, msg)
	}
	if out != nil {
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
	{Type: "generic", Name: i18n.Note("Generic webhook"), Description: i18n.Note("Sends what's on air, in JSON format, to an address of your choice."),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("Address"), Type: "url", Required: true}, {Key: "username", Label: i18n.Note("User (optional)"), Type: "text"}, {Key: "password", Label: i18n.Note("Password (optional)"), Type: "password"}},
		send: func(a *App, c map[string]string, tr string, np *NowPlaying, _ func(string) string) error {
			h := map[string]string{}
			if c["username"] != "" {
				h["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(c["username"]+":"+c["password"]))
			}
			return postJSON(a, c["url"], map[string]any{"event": tr, "data": np}, h)
		}},
	{Type: "email", Name: "Email", Description: i18n.Note("Notifies one or more people by email."),
		Fields: []WebhookField{{Key: "to", Label: i18n.Note("Recipients (separated by commas)"), Type: "text", Required: true}, {Key: "subject", Label: i18n.Note("Subject"), Type: "text", Required: true, Default: "{{station.name}}: {{event}}"}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return a.SendMail(strings.Split(c["to"], ","), t(c["subject"]), t(c["message"]))
		}},
	{Type: "telegram", Name: "Telegram", Description: i18n.Note("Posts in a Telegram chat, group or channel."),
		Fields: []WebhookField{{Key: "token", Label: i18n.Note("Bot token"), Type: "password", Required: true, Help: i18n.Note("@BotFather creates it")}, {Key: "chat_id", Label: i18n.Note("Chat ID or @channel"), Type: "text", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, "https://api.telegram.org/bot"+c["token"]+"/sendMessage", map[string]any{"chat_id": c["chat_id"], "text": t(c["message"])}, nil)
		}},
	{Type: "discord", Name: "Discord", Description: i18n.Note("Posts in a Discord channel."),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("Webhook address"), Type: "url", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, t func(string) string) error {
			body := map[string]any{"content": t(c["message"]), "allowed_mentions": map[string]any{"parse": []string{}}}
			if np.Now != nil && strings.HasPrefix(np.Now.Art, "https://") {
				body["embeds"] = []any{map[string]any{"title": np.Now.Title, "description": np.Now.Artist, "url": np.PublicURL, "thumbnail": map[string]string{"url": np.Now.Art}}}
			}
			return postJSON(a, c["url"], body, nil)
		}},
	{Type: "slack", Name: "Slack", Description: i18n.Note("Posts in a Slack channel."),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("Webhook address"), Type: "url", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, c["url"], map[string]string{"text": t(c["message"])}, nil)
		}},
	{Type: "ntfy", Name: "ntfy", Description: i18n.Note("A notification on your phone, useful for silence alerts."),
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("Topic address"), Type: "url", Required: true, Default: "https://ntfy.sh/"}, {Key: "token", Label: i18n.Note("Token (optional)"), Type: "password"}, msgField("{{station.name}}: {{event}}")},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			h := map[string]string{}
			if c["token"] != "" {
				h["Authorization"] = "Bearer " + c["token"]
			}
			return a.do("POST", c["url"], "text/plain; charset=utf-8", strings.NewReader(t(c["message"])), h, nil)
		}},
	{Type: "groupme", Name: "GroupMe", Description: i18n.Note("Posts in a GroupMe group."),
		Fields: []WebhookField{{Key: "bot_id", Label: i18n.Note("Bot ID"), Type: "text", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, "https://api.groupme.com/v3/bots/post", map[string]string{"bot_id": c["bot_id"], "text": t(c["message"])}, nil)
		}},
	{Type: "mastodon", Name: "Mastodon", Description: i18n.Note("Publishes a post from your account."),
		Fields: []WebhookField{{Key: "instance", Label: i18n.Note("Instance address"), Type: "url", Required: true, Default: "https://mastodon.social"}, {Key: "token", Label: i18n.Note("Access token"), Type: "password", Required: true}, {Key: "visibility", Label: i18n.Note("Visibility (public, unlisted, private)"), Type: "text", Default: "unlisted"}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, strings.TrimRight(c["instance"], "/")+"/api/v1/statuses", map[string]string{"status": t(c["message"]), "visibility": c["visibility"]}, map[string]string{"Authorization": "Bearer " + c["token"]})
		}},
	{Type: "bluesky", Name: "Bluesky", Description: i18n.Note("Publishes a post from your account."),
		Fields: []WebhookField{{Key: "handle", Label: i18n.Note("Username"), Type: "text", Required: true}, {Key: "app_password", Label: i18n.Note("App password"), Type: "password", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			var s struct {
				Token string `json:"accessJwt"`
				DID   string `json:"did"`
			}
			b, _ := json.Marshal(map[string]string{"identifier": strings.TrimPrefix(c["handle"], "@"), "password": c["app_password"]})
			if err := a.do("POST", "https://bsky.social/xrpc/com.atproto.server.createSession", "application/json", bytes.NewReader(b), nil, &s); err != nil {
				return err
			}
			msg := []rune(t(c["message"]))
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return postJSON(a, "https://bsky.social/xrpc/com.atproto.repo.createRecord", map[string]any{"repo": s.DID, "collection": "app.bsky.feed.post",
				"record": map[string]any{"$type": "app.bsky.feed.post", "text": string(msg), "createdAt": time.Now().UTC().Format(time.RFC3339)}}, map[string]string{"Authorization": "Bearer " + s.Token})
		}},
	{Type: "tunein", Name: "TuneIn", Description: i18n.Note("Tells TuneIn what's on air."), Triggers: []string{"song_changed"},
		Fields: []WebhookField{{Key: "station_id", Label: i18n.Note("Station ID"), Type: "text", Required: true}, {Key: "partner_id", Label: "Partner ID", Type: "text", Required: true}, {Key: "partner_key", Label: "Partner Key", Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			ar, ti := artist(np)
			q := url.Values{"partnerId": {c["partner_id"]}, "partnerKey": {c["partner_key"]}, "id": {c["station_id"]}, "title": {ti}, "artist": {ar}}
			return a.do("GET", "https://air.radiotime.com/Playing.ashx?"+q.Encode(), "", nil, nil, nil)
		}},
	{Type: "radiode", Name: "radio.de", Description: i18n.Note("Tells radio.de (and radio.it) what's on air."), Triggers: []string{"song_changed"},
		Fields: []WebhookField{{Key: "broadcast", Label: i18n.Note("Station name on radio.de"), Type: "text", Required: true}, {Key: "api_key", Label: i18n.Note("API key"), Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			ar, ti := artist(np)
			q := url.Values{"broadcast": {c["broadcast"]}, "apikey": {c["api_key"]}, "title": {ti}, "artist": {ar}}
			return a.do("GET", "https://api.radio.de/info/v2/pushmetadata/playingsong?"+q.Encode(), "", nil, nil, nil)
		}},
	{Type: "ga4", Name: "Google Analytics 4", Description: i18n.Note("Every minute, sends the number of connected listeners to a GA4 property."), Triggers: []string{"periodic"},
		Fields: []WebhookField{{Key: "measurement_id", Label: i18n.Note("Measurement ID (G-…)"), Type: "text", Required: true}, {Key: "api_secret", Label: "API secret", Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			u := "https://www.google-analytics.com/mp/collect?" + url.Values{"measurement_id": {c["measurement_id"]}, "api_secret": {c["api_secret"]}}.Encode()
			for _, l := range a.Hub.Clients(np.Station.ID) { // no IP address is transmitted
				id := HashToken(l.Hash + a.Settings().Secret)[:20]
				if err := postJSON(a, u, map[string]any{"client_id": id, "events": []any{map[string]any{"name": "listening", "params": map[string]any{"station": np.Station.ShortName, "engagement_time_msec": 60000, "session_id": id}}}}, nil); err != nil {
					return err
				}
			}
			return nil
		}},
	{Type: "matomo", Name: "Matomo", Description: i18n.Note("Every minute, sends the number of connected listeners to your Matomo."), Triggers: []string{"periodic"},
		Fields: []WebhookField{{Key: "url", Label: i18n.Note("Matomo address"), Type: "url", Required: true}, {Key: "site_id", Label: i18n.Note("Site ID"), Type: "text", Required: true}, {Key: "token", Label: i18n.Note("Token (optional)"), Type: "password"}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			reqs := []string{}
			for _, l := range a.Hub.Clients(np.Station.ID) {
				reqs = append(reqs, "?"+url.Values{"idsite": {c["site_id"]}, "rec": {"1"}, "_id": {HashToken(l.Hash + a.Settings().Secret)[:16]}, "action_name": {"Listening / " + np.Station.Name}, "url": {a.URL("/listen/" + l.Mount)}, "ua": {l.UserAgent}, "ping": {"1"}}.Encode())
			}
			if len(reqs) == 0 {
				return nil
			}
			body := map[string]any{"requests": reqs}
			if c["token"] != "" {
				body["token_auth"] = c["token"]
			}
			return postJSON(a, strings.TrimRight(c["url"], "/")+"/matomo.php", body, nil)
		}},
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
	return strings.NewReplacer("{{now.title}}", ti, "{{now.artist}}", ar, "{{now.album}}", album, "{{now.text}}", text, "{{now.playlist}}", playlist, "{{next.text}}", next,
		"{{station.name}}", np.Station.Name, "{{station.url}}", np.PublicURL, "{{listen_url}}", np.ListenURL, "{{live.streamer}}", np.Live.Streamer,
		"{{listeners.total}}", strconv.Itoa(np.Listeners.Total), "{{listeners.unique}}", strconv.Itoa(np.Listeners.Unique), "{{event}}", ev).Replace(placeholder.ReplaceAllString(tpl, "{{$1}}"))
}

// Fire notifies every integration interested in an event.
func (a *App) Fire(station uint, trigger string, np *NowPlaying) {
	var hooks []model.Webhook
	a.DB.Where("station_id = ? AND is_enabled", station).Find(&hooks)
	for _, h := range hooks {
		t := webhookType(h.Type)
		if t == nil {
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
		go func() {
			if err := a.sendHook(&h, t, trigger, np); err != nil {
				slog.Warn("integration failed", "name", h.Name, "type", h.Type, "err", err)
			}
		}()
	}
}

func (a *App) sendHook(h *model.Webhook, t *WebhookType, trigger string, np *NowPlaying) error {
	for _, f := range t.Fields {
		if f.Required && h.Config[f.Key] == "" {
			return i18n.Err("The field “{name}” is missing", f.Label)
		}
	}
	var err error
	for i := range 2 { // a second attempt covers momentary outages
		if err = t.send(a, h.Config, trigger, np, func(s string) string { return Render(a.Settings().Locale, s, trigger, np) }); err == nil {
			break
		}
		if i == 0 {
			time.Sleep(3 * time.Second)
		}
	}
	up := map[string]any{"last_error": ""}
	if err != nil {
		up["last_error"] = Explain(err)
	} else {
		up["last_sent"] = time.Now()
	}
	a.DB.Model(&model.Webhook{}).Where("id = ?", h.ID).Updates(up)
	return err
}

func (a *App) TestWebhook(h *model.Webhook) error {
	t := webhookType(h.Type)
	if t == nil {
		return i18n.Err("Unknown type of integration")
	}
	tr := "song_changed"
	if len(h.Triggers) > 0 {
		tr = h.Triggers[0]
	}
	return a.sendHook(h, t, tr, a.Engine(h.StationID).NowPlaying())
}
