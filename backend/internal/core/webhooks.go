package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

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
	Triggers    []string       `json:"triggers"` // vuoto = tutti
	send        func(a *App, c map[string]string, trigger string, np *NowPlaying, t func(string) string) error
}

var Triggers = [][2]string{
	{"song_changed", "Cambia il brano in onda"},
	{"song_changed_live", "Cambia il brano durante una diretta"},
	{"listener_gained", "Si collega un ascoltatore"},
	{"listener_lost", "Un ascoltatore se ne va"},
	{"live_connect", "Un DJ va in diretta"},
	{"live_disconnect", "Un DJ termina la diretta"},
	{"station_online", "La stazione va in onda"},
	{"station_offline", "La stazione si ferma"},
	{"silence", "Silenzio prolungato in onda"},
	{"silence_end", "L'audio torna dopo un silenzio"},
	{"request", "Arriva una richiesta musicale"},
	{"message", "Arriva un messaggio per lo studio"},
}

const defaultMsg = "Ora in onda su {{station.name}}: {{now.text}}"

func msgField(def string) WebhookField {
	return WebhookField{Key: "message", Label: "Messaggio", Type: "textarea", Required: true, Default: def, Help: "Puoi usare {{now.title}}, {{now.artist}}, {{station.name}}, {{live.streamer}}, {{listeners.total}}, {{event}}"}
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
		return errors.New("indirizzo non valido")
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
		if errors.As(err, &ue) { // l'indirizzo può contenere chiavi segrete: non va nei log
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
		return fmt.Errorf("il servizio ha risposto %d: %s", res.StatusCode, msg)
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
	{Type: "generic", Name: "Webhook generico", Description: "Invia i dati in onda in formato JSON a un indirizzo a scelta.",
		Fields: []WebhookField{{Key: "url", Label: "Indirizzo", Type: "url", Required: true}, {Key: "username", Label: "Utente (facoltativo)", Type: "text"}, {Key: "password", Label: "Password (facoltativa)", Type: "password"}},
		send: func(a *App, c map[string]string, tr string, np *NowPlaying, _ func(string) string) error {
			h := map[string]string{}
			if c["username"] != "" {
				h["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(c["username"]+":"+c["password"]))
			}
			return postJSON(a, c["url"], map[string]any{"event": tr, "data": np}, h)
		}},
	{Type: "email", Name: "Email", Description: "Avvisa una o più persone via email.",
		Fields: []WebhookField{{Key: "to", Label: "Destinatari (separati da virgola)", Type: "text", Required: true}, {Key: "subject", Label: "Oggetto", Type: "text", Required: true, Default: "{{station.name}}: {{event}}"}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return a.SendMail(strings.Split(c["to"], ","), t(c["subject"]), t(c["message"]))
		}},
	{Type: "telegram", Name: "Telegram", Description: "Pubblica in una chat, un gruppo o un canale Telegram.",
		Fields: []WebhookField{{Key: "token", Label: "Token del bot", Type: "password", Required: true, Help: "Lo crea @BotFather"}, {Key: "chat_id", Label: "ID della chat o @canale", Type: "text", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, "https://api.telegram.org/bot"+c["token"]+"/sendMessage", map[string]any{"chat_id": c["chat_id"], "text": t(c["message"])}, nil)
		}},
	{Type: "discord", Name: "Discord", Description: "Pubblica in un canale Discord.",
		Fields: []WebhookField{{Key: "url", Label: "Indirizzo del webhook", Type: "url", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, t func(string) string) error {
			body := map[string]any{"content": t(c["message"]), "allowed_mentions": map[string]any{"parse": []string{}}}
			if np.Now != nil && strings.HasPrefix(np.Now.Art, "https://") {
				body["embeds"] = []any{map[string]any{"title": np.Now.Title, "description": np.Now.Artist, "url": np.PublicURL, "thumbnail": map[string]string{"url": np.Now.Art}}}
			}
			return postJSON(a, c["url"], body, nil)
		}},
	{Type: "slack", Name: "Slack", Description: "Pubblica in un canale Slack.",
		Fields: []WebhookField{{Key: "url", Label: "Indirizzo del webhook", Type: "url", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, c["url"], map[string]string{"text": t(c["message"])}, nil)
		}},
	{Type: "ntfy", Name: "ntfy", Description: "Notifica sul telefono, utile per gli allarmi di silenzio.",
		Fields: []WebhookField{{Key: "url", Label: "Indirizzo dell'argomento", Type: "url", Required: true, Default: "https://ntfy.sh/"}, {Key: "token", Label: "Token (facoltativo)", Type: "password"}, msgField("{{station.name}}: {{event}}")},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			h := map[string]string{}
			if c["token"] != "" {
				h["Authorization"] = "Bearer " + c["token"]
			}
			return a.do("POST", c["url"], "text/plain; charset=utf-8", strings.NewReader(t(c["message"])), h, nil)
		}},
	{Type: "groupme", Name: "GroupMe", Description: "Pubblica in un gruppo GroupMe.",
		Fields: []WebhookField{{Key: "bot_id", Label: "ID del bot", Type: "text", Required: true}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, "https://api.groupme.com/v3/bots/post", map[string]string{"bot_id": c["bot_id"], "text": t(c["message"])}, nil)
		}},
	{Type: "mastodon", Name: "Mastodon", Description: "Pubblica un post dal tuo account.",
		Fields: []WebhookField{{Key: "instance", Label: "Indirizzo dell'istanza", Type: "url", Required: true, Default: "https://mastodon.uno"}, {Key: "token", Label: "Token di accesso", Type: "password", Required: true}, {Key: "visibility", Label: "Visibilità (public, unlisted, private)", Type: "text", Default: "unlisted"}, msgField(defaultMsg)},
		send: func(a *App, c map[string]string, _ string, _ *NowPlaying, t func(string) string) error {
			return postJSON(a, strings.TrimRight(c["instance"], "/")+"/api/v1/statuses", map[string]string{"status": t(c["message"]), "visibility": c["visibility"]}, map[string]string{"Authorization": "Bearer " + c["token"]})
		}},
	{Type: "bluesky", Name: "Bluesky", Description: "Pubblica un post dal tuo account.",
		Fields: []WebhookField{{Key: "handle", Label: "Nome utente", Type: "text", Required: true}, {Key: "app_password", Label: "Password per le app", Type: "password", Required: true}, msgField(defaultMsg)},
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
	{Type: "tunein", Name: "TuneIn", Description: "Comunica a TuneIn il brano in onda.", Triggers: []string{"song_changed"},
		Fields: []WebhookField{{Key: "station_id", Label: "ID stazione", Type: "text", Required: true}, {Key: "partner_id", Label: "Partner ID", Type: "text", Required: true}, {Key: "partner_key", Label: "Partner Key", Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			ar, ti := artist(np)
			q := url.Values{"partnerId": {c["partner_id"]}, "partnerKey": {c["partner_key"]}, "id": {c["station_id"]}, "title": {ti}, "artist": {ar}}
			return a.do("GET", "https://air.radiotime.com/Playing.ashx?"+q.Encode(), "", nil, nil, nil)
		}},
	{Type: "radiode", Name: "radio.de", Description: "Comunica a radio.de (e radio.it) il brano in onda.", Triggers: []string{"song_changed"},
		Fields: []WebhookField{{Key: "broadcast", Label: "Nome della stazione su radio.de", Type: "text", Required: true}, {Key: "api_key", Label: "Chiave API", Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			ar, ti := artist(np)
			q := url.Values{"broadcast": {c["broadcast"]}, "apikey": {c["api_key"]}, "title": {ti}, "artist": {ar}}
			return a.do("GET", "https://api.radio.de/info/v2/pushmetadata/playingsong?"+q.Encode(), "", nil, nil, nil)
		}},
	{Type: "ga4", Name: "Google Analytics 4", Description: "Invia ogni minuto gli ascoltatori collegati a una proprietà GA4.", Triggers: []string{"periodic"},
		Fields: []WebhookField{{Key: "measurement_id", Label: "ID misurazione (G-…)", Type: "text", Required: true}, {Key: "api_secret", Label: "API secret", Type: "password", Required: true}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			u := "https://www.google-analytics.com/mp/collect?" + url.Values{"measurement_id": {c["measurement_id"]}, "api_secret": {c["api_secret"]}}.Encode()
			for _, l := range a.Hub.Clients(np.Station.ID) { // nessun indirizzo IP viene trasmesso
				id := HashToken(l.Hash + a.Settings().Secret)[:20]
				if err := postJSON(a, u, map[string]any{"client_id": id, "events": []any{map[string]any{"name": "listening", "params": map[string]any{"station": np.Station.ShortName, "engagement_time_msec": 60000, "session_id": id}}}}, nil); err != nil {
					return err
				}
			}
			return nil
		}},
	{Type: "matomo", Name: "Matomo", Description: "Invia ogni minuto gli ascoltatori collegati al tuo Matomo.", Triggers: []string{"periodic"},
		Fields: []WebhookField{{Key: "url", Label: "Indirizzo di Matomo", Type: "url", Required: true}, {Key: "site_id", Label: "ID del sito", Type: "text", Required: true}, {Key: "token", Label: "Token (facoltativo)", Type: "password"}},
		send: func(a *App, c map[string]string, _ string, np *NowPlaying, _ func(string) string) error {
			reqs := []string{}
			for _, l := range a.Hub.Clients(np.Station.ID) {
				reqs = append(reqs, "?"+url.Values{"idsite": {c["site_id"]}, "rec": {"1"}, "_id": {HashToken(l.Hash + a.Settings().Secret)[:16]}, "action_name": {"Ascolto / " + np.Station.Name}, "url": {a.URL("/listen/" + l.Mount)}, "ua": {l.UserAgent}, "ping": {"1"}}.Encode())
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

// placeholder accetta anche gli spazi: {{ now.title }} vale {{now.title}}.
var placeholder = regexp.MustCompile(`\{\{\s*([\w.]+)\s*\}\}`)

// Render sostituisce i segnaposto {{…}} con i dati in onda.
func Render(tpl, trigger string, np *NowPlaying) string {
	ar, ti := artist(np)
	ev := trigger
	for _, t := range Triggers {
		if t[0] == trigger {
			ev = t[1]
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

// Fire avvisa tutte le integrazioni interessate a un evento.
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
				slog.Warn("integrazione non riuscita", "nome", h.Name, "tipo", h.Type, "err", err)
			}
		}()
	}
}

func (a *App) sendHook(h *model.Webhook, t *WebhookType, trigger string, np *NowPlaying) error {
	for _, f := range t.Fields {
		if f.Required && h.Config[f.Key] == "" {
			return fmt.Errorf("manca il campo «%s»", f.Label)
		}
	}
	var err error
	for i := range 2 { // un secondo tentativo copre i disservizi momentanei
		if err = t.send(a, h.Config, trigger, np, func(s string) string { return Render(s, trigger, np) }); err == nil {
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
		return errors.New("tipo sconosciuto")
	}
	tr := "song_changed"
	if len(h.Triggers) > 0 {
		tr = h.Triggers[0]
	}
	return a.sendHook(h, t, tr, a.Engine(h.StationID).NowPlaying())
}
