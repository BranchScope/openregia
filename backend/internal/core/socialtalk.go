package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// How the three places are spoken to. Written from their public documentation, and tried against servers that pretend to be them.

// answer is what came back.
type answer struct {
	Code   int
	Header http.Header
	Body   []byte
}

// call asks a place something. The address may have a key in it: it never gets into an error, and so never into the log.
func call(ctx context.Context, client *http.Client, method, to string, hdr map[string]string, body io.Reader, length int64) (*answer, error) {
	req, err := http.NewRequestWithContext(ctx, method, to, body)
	if err != nil {
		return nil, i18n.Err("invalid_address")
	}
	if length > 0 {
		req.ContentLength = length
	}
	req.Header.Set("User-Agent", "OpenRegia/"+Version)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return &answer{res.StatusCode, res.Header, b}, err
}

// says is an answer that is not a yes, in the words of who gave it.
func says(kind string, n *answer, text string) error {
	err := i18n.Err("name_answered", "name", PlatformNames[kind], "text", cmp.Or(Clip(OneLine(text), 300), strconv.Itoa(n.Code)+" "+http.StatusText(n.Code)))
	if n.Code == http.StatusTooManyRequests || n.Code >= 500 || n.Code == http.StatusRequestTimeout {
		return later{err}
	}
	return err
}

// silent is when nobody answers.
func silent(kind string) error {
	return later{i18n.Err("name_does_not_answer", "name", PlatformNames[kind])}
}

// parcel is a file on its way: it goes slowly, says how far it is, and knows whether all of it has left.
type parcel struct {
	from  io.Reader
	total int64
	done  int64
	began time.Time
	ctx   context.Context
	say   func(float64)
	whole atomic.Bool
}

func (p *parcel) Read(b []byte) (int, error) {
	if p.began.IsZero() {
		p.began = time.Now()
	}
	n, err := p.from.Read(b[:min(len(b), 64<<10)])
	p.done += int64(n)
	if p.done >= p.total {
		p.whole.Store(true)
	}
	if p.say != nil {
		p.say(float64(p.done) / float64(max(p.total, 1)))
	}
	if wait := time.Duration(float64(p.done)/uploadPace*float64(time.Second)) - time.Since(p.began); wait > 0 && !p.whole.Load() {
		select {
		case <-time.After(wait):
		case <-p.ctx.Done():
			return n, p.ctx.Err()
		}
	}
	return n, err
}

// formFile is a file in a form.
type formFile struct {
	field, name, mime string
	data              []byte
	file              string // or here
}

// parcelOf writes a form with its files. The largest one stays on the disk until it leaves.
func parcelOf(ctx context.Context, fields map[string]string, pieces []formFile, say func(float64)) (p *parcel, kind string, done func(), err error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return nil, "", nil, err
		}
	}
	var readers []io.Reader
	var open []*os.File
	var total int64
	done = func() {
		for _, f := range open {
			f.Close()
		}
	}
	for _, x := range pieces {
		if x.data == nil && x.file == "" {
			continue
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", mimeName(x.field, x.name))
		h.Set("Content-Type", x.mime)
		in, err := w.CreatePart(h)
		if err != nil {
			done()
			return nil, "", nil, err
		}
		if x.file == "" {
			_, _ = in.Write(x.data)
			continue
		}
		f, err := os.Open(x.file)
		if err != nil {
			done()
			return nil, "", nil, err
		}
		open = append(open, f)
		fi, err := f.Stat()
		if err != nil {
			done()
			return nil, "", nil, err
		}
		readers = append(readers, bytes.NewReader(bytes.Clone(b.Bytes())), io.LimitReader(f, fi.Size()))
		total += int64(b.Len()) + fi.Size()
		b.Reset()
	}
	_ = w.Close()
	total += int64(b.Len())
	readers = append(readers, &b)
	return &parcel{from: io.MultiReader(readers...), total: total, ctx: ctx, say: say}, w.FormDataContentType(), done, nil
}

func mimeName(field, name string) string {
	name = strings.NewReplacer("\\", "", `"`, "", "\r", "", "\n", "").Replace(name)
	return fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, cmp.Or(name, "file"))
}

// ---------------------------------------------------------------- Telegram

const (
	telegramFile  = 50_000_000 // what a bot may send
	telegramWords = 1024       // under a picture, a video or a sound
)

type telegramAnswer struct {
	OK          bool            `json:"ok"`
	Code        int             `json:"error_code"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
	Parameters  struct {
		After int   `json:"retry_after"`
		Moved int64 `json:"migrate_to_chat_id"`
	} `json:"parameters"`
}

// telegramNo turns a refusal into what to do about it.
func telegramNo(n *answer, r *telegramAnswer) error {
	err := says("telegram", n, r.Description)
	switch {
	case n.Code == http.StatusUnauthorized || n.Code == http.StatusNotFound:
		return shut{i18n.Err("the_bot_token_is_wrong")}
	case n.Code == http.StatusForbidden:
		return shut{i18n.Err("the_bot_cannot_write_there")}
	case r.Parameters.After > 0:
		return notYet{onlyText(err), time.Now().Add(time.Duration(min(r.Parameters.After, 86400)) * time.Second)}
	}
	return err
}

func (a *App) askTelegram(ctx context.Context, token, method string, in map[string]any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	n, err := call(ctx, a.patient, http.MethodPost, telegramAPI+"/bot"+token+"/"+method, map[string]string{"Content-Type": "application/json"}, bytes.NewReader(b), 0)
	if err != nil {
		return silent("telegram")
	}
	var r telegramAnswer
	_ = json.Unmarshal(n.Body, &r)
	if !r.OK {
		return telegramNo(n, &r)
	}
	return json.Unmarshal(r.Result, out)
}

// telegramPlace understands "@radio", "radio", "https://t.me/radio" and the number of a private channel.
func telegramPlace(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"https://", "http://", "www.", "t.me/", "telegram.me/"} {
		s = strings.TrimPrefix(s, p)
	}
	s, _, _ = strings.Cut(strings.TrimPrefix(s, "@"), "/")
	if _, err := strconv.ParseInt(s, 10, 64); err == nil || s == "" {
		return s
	}
	return "@" + s
}

func (a *App) checkChannel(ctx context.Context, c *model.SocialAccount) error {
	c.Token, c.Place = strings.TrimSpace(c.Token), telegramPlace(c.Place)
	if !botToken.MatchString(c.Token) {
		return i18n.Err("the_bot_token_is_wrong")
	}
	if c.Place == "" {
		return i18n.Err("write_the_name_of_the_channel_of_telegram")
	}
	var me struct {
		ID int64 `json:"id"`
	}
	if err := a.askTelegram(ctx, c.Token, "getMe", nil, &me); err != nil {
		return err
	}
	var chat struct {
		Title    string `json:"title"`
		Username string `json:"username"`
		Type     string `json:"type"`
	}
	if err := a.askTelegram(ctx, c.Token, "getChat", map[string]any{"chat_id": c.Place}, &chat); err != nil {
		var l later
		if errors.As(err, &l) {
			return err
		}
		return i18n.Err("the_bot_does_not_find_this_channel")
	}
	if chat.Type == "private" {
		return i18n.Err("this_is_a_person_not_a_channel")
	}
	var in struct {
		Status string `json:"status"`
		Post   *bool  `json:"can_post_messages"`
	}
	if err := a.askTelegram(ctx, c.Token, "getChatMember", map[string]any{"chat_id": c.Place, "user_id": me.ID}, &in); err != nil {
		return err
	}
	if chat.Type == "channel" && (in.Status != "administrator" && in.Status != "creator" || in.Post != nil && !*in.Post) || in.Status == "left" || in.Status == "kicked" {
		return i18n.Err("the_bot_cannot_write_there")
	}
	c.Name, c.Link = cmp.Or(short(OneLine(chat.Title), 100), c.Place), ""
	if chat.Username != "" {
		c.Link = "https://t.me/" + chat.Username
	}
	c.Limits = model.SocialLimits{Text: telegramWords, Image: 10_000_000, Video: telegramFile}
	return nil
}

// toTelegram sends it. Telegram has no way to recognize something it has already received: if it does not answer, nobody tries again.
func (a *App) toTelegram(ctx context.Context, c *model.SocialAccount, x *model.PostPart, s *Subject, m *material, say func(float64)) (string, error) {
	fields := map[string]string{"chat_id": c.Place, "caption": x.Text}
	method, pieces := "sendPhoto", []formFile{{field: "photo", name: "poster.jpg", mime: "image/jpeg", data: m.picture}}
	secs := strconv.Itoa(int(m.length + 0.5))
	switch x.With {
	case "video":
		method, pieces = "sendVideo", []formFile{{field: "video", name: m.name, mime: m.mime, file: m.file}}
		fields["supports_streaming"], fields["width"], fields["height"], fields["duration"] = "true", strconv.Itoa(m.w), strconv.Itoa(m.h), secs
	case "sound":
		method, pieces = "sendAudio", []formFile{{field: "thumbnail", name: "cover.jpg", mime: "image/jpeg", data: m.picture}, {field: "audio", name: m.name, mime: m.mime, file: m.file}}
		fields["title"], fields["performer"], fields["duration"] = s.Title, s.Line, secs
	}
	p, kind, done, err := parcelOf(ctx, fields, pieces, say)
	if err != nil {
		return "", err
	}
	defer done()
	n, err := call(ctx, a.patient, http.MethodPost, telegramAPI+"/bot"+c.Token+"/"+method, map[string]string{"Content-Type": kind}, p, p.total)
	if err != nil {
		if p.whole.Load() {
			return "", unsure{err}
		}
		return "", silent("telegram")
	}
	var r telegramAnswer
	_ = json.Unmarshal(n.Body, &r)
	if !r.OK {
		if n.Code >= 500 { // a door on the way may have said it, after it had gone through
			return "", unsure{says("telegram", n, r.Description)}
		}
		return "", telegramNo(n, &r)
	}
	var made struct {
		ID   int64 `json:"message_id"`
		Chat struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		} `json:"chat"`
	}
	_ = json.Unmarshal(r.Result, &made)
	switch {
	case made.ID == 0:
		return c.Link, nil
	case made.Chat.Username != "":
		return fmt.Sprintf("https://t.me/%s/%d", made.Chat.Username, made.ID), nil
	}
	if id, ok := strings.CutPrefix(strconv.FormatInt(made.Chat.ID, 10), "-100"); ok {
		return fmt.Sprintf("https://t.me/c/%s/%d", id, made.ID), nil
	}
	return "", nil
}

// ---------------------------------------------------------------- Mastodon

const mastodonAgain = 50 * time.Minute // for an hour a server recognizes a post that it has already received

func (a *App) askMastodon(ctx context.Context, c *model.SocialAccount, method, where string, hdr map[string]string, body io.Reader, length int64, out any) (*answer, error) {
	h := map[string]string{"Authorization": "Bearer " + c.Token}
	for k, v := range hdr {
		h[k] = v
	}
	n, err := call(ctx, a.farOff, method, c.Place+where, h, body, length)
	if err != nil {
		if m := new(i18n.Message); errors.As(err, &m) { // an address where nobody may go
			return nil, m
		}
		return nil, silent("mastodon")
	}
	if n.Code >= 300 {
		var r struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(n.Body, &r)
		if n.Code == http.StatusUnauthorized {
			return n, shut{i18n.Err("name_does_not_accept_this_key", "name", "Mastodon")}
		}
		if t, err := time.Parse(time.RFC3339, n.Header.Get("X-RateLimit-Reset")); err == nil && n.Code == http.StatusTooManyRequests && t.After(time.Now()) {
			return n, notYet{onlyText(says("mastodon", n, r.Error)), t.Add(time.Second)}
		}
		return n, says("mastodon", n, r.Error)
	}
	if out == nil {
		return n, nil
	}
	if json.Unmarshal(n.Body, out) != nil {
		return n, i18n.Err("this_is_not_a_server_of_mastodon")
	}
	return n, nil
}

func (a *App) checkMastodon(ctx context.Context, c *model.SocialAccount) error {
	at, err := webAt(c.Place)
	if err != nil {
		return err
	}
	if c.Place, c.Token = at, strings.TrimSpace(c.Token); c.Token == "" {
		return i18n.Err("name_does_not_accept_this_key", "name", "Mastodon")
	}
	var me struct {
		Acct string `json:"acct"`
		URL  string `json:"url"`
	}
	if _, err := a.askMastodon(ctx, c, http.MethodGet, "/api/v1/accounts/verify_credentials", nil, nil, 0, &me); err != nil {
		return err
	}
	if me.Acct == "" {
		return i18n.Err("this_is_not_a_server_of_mastodon")
	}
	u, _ := url.Parse(at)
	c.Name, c.Link = short("@"+me.Acct+"@"+u.Hostname(), 100), ""
	if strings.HasPrefix(me.URL, "https://") || strings.HasPrefix(me.URL, "http://") {
		c.Link = me.URL
	}
	var i struct {
		Configuration struct {
			Statuses struct {
				Max  int `json:"max_characters"`
				Link int `json:"characters_reserved_per_url"`
			} `json:"statuses"`
			Media struct {
				Image int64 `json:"image_size_limit"`
				Video int64 `json:"video_size_limit"`
			} `json:"media_attachments"`
		} `json:"configuration"`
	}
	_, _ = a.askMastodon(ctx, c, http.MethodGet, "/api/v2/instance", nil, nil, 0, &i) // an old one does not have it: the usual limits
	c.Limits = model.SocialLimits{Text: cmp.Or(max(i.Configuration.Statuses.Max, 0), 500), Link: cmp.Or(i.Configuration.Statuses.Link, 23), Image: cmp.Or(i.Configuration.Media.Image, 16<<20), Video: cmp.Or(i.Configuration.Media.Video, 99<<20)}
	return nil
}

func (a *App) toMastodon(ctx context.Context, c *model.SocialAccount, p *model.Post, x *model.PostPart, s *Subject, m *material, say func(float64), save func(...any)) (string, error) {
	if time.Since(*x.FirstAt) > mastodonAgain && x.Session != "" {
		return "", unsure{errors.New("too late to try again")}
	}
	alt := s.Title
	if s.placard != nil {
		alt = strings.Join(slices.DeleteFunc([]string{s.placard.When, s.placard.Title, s.placard.Line}, func(v string) bool { return v == "" }), ", ")
	}
	pieces := []formFile{{field: "file", name: "poster.jpg", mime: "image/jpeg", data: m.picture}}
	if m.file != "" {
		pieces = []formFile{{field: "file", name: "post" + path.Ext(m.name), mime: m.mime, file: m.file}}
		if m.picture != nil {
			pieces = append([]formFile{{field: "thumbnail", name: "cover.jpg", mime: "image/jpeg", data: m.picture}}, pieces...)
		}
	}
	form, kind, done, err := parcelOf(ctx, map[string]string{"description": short(alt, 1400)}, pieces, say)
	if err != nil {
		return "", err
	}
	defer done()
	var media struct {
		ID string `json:"id"`
	}
	n, err := a.askMastodon(ctx, c, http.MethodPost, "/api/v2/media", map[string]string{"Content-Type": kind}, form, form.total, &media)
	if err != nil {
		return "", err
	}
	for i := 0; n.Code == http.StatusAccepted || n.Code == http.StatusPartialContent; i++ { // it is being prepared
		if i > 200 {
			return "", silent("mastodon")
		}
		select {
		case <-time.After(min(time.Duration(i+1)*time.Second, 5*time.Second)):
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if n, err = a.askMastodon(ctx, c, http.MethodGet, "/api/v1/media/"+url.PathEscape(media.ID), nil, nil, 0, nil); err != nil {
			return "", err
		}
	}
	// the key is the same at every attempt, and another one when a person asks to send it again
	key := HashToken(fmt.Sprint("post", x.ID, p.StationID, x.FirstAt.Unix(), x.Text))[:40]
	b, err := json.Marshal(map[string]any{"status": x.Text, "media_ids": []string{media.ID}, "visibility": x.Visibility, "language": short(strings.SplitN(p.Lang, "-", 2)[0], 3)})
	if err != nil {
		return "", err
	}
	x.Session = key
	save("Session")
	var made struct {
		URL string `json:"url"`
	}
	if _, err = a.askMastodon(ctx, c, http.MethodPost, "/api/v1/statuses", map[string]string{"Content-Type": "application/json", "Idempotency-Key": key}, bytes.NewReader(b), 0, &made); err != nil {
		if l := (later{}); !errors.As(err, &l) { // it was a no: nothing is there
			x.Session = ""
		}
		return "", err
	}
	return made.URL, nil
}
