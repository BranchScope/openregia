package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// YouTube. The station makes a project of its own at Google, and lets it use the channel by writing a short code on a page of Google: this
// way it works on every installation, wherever its address is, and OpenRegia never sees a password.

var (
	googleAuth    = cmp.Or(os.Getenv("GOOGLE_AUTH"), "https://oauth2.googleapis.com/")
	youtubeUpload = cmp.Or(os.Getenv("YOUTUBE_UPLOAD"), "https://www.googleapis.com/upload/youtube/v3/")
	googleClient  = regexp.MustCompile(`^[A-Za-z0-9._-]{10,200}$`)
)

const (
	youtubeScope = "https://www.googleapis.com/auth/youtube"
	youtubePiece = 8 << 20 // a multiple of 256 KB, as they want
	googleCodes  = 20      // that wait to be written, in the whole installation
)

// accessKey opens YouTube for an hour.
type accessKey struct {
	key   string
	until time.Time
}

// googleCode is waiting for somebody to write it on the page of Google.
type googleCode struct {
	station, account uint
	client, secret   string
	device           string
	until, next      time.Time
	every            time.Duration
}

// GoogleCode is what whoever connects a channel has to write, and where.
type GoogleCode struct {
	Key   string `json:"key"`
	Code  string `json:"code"`
	URL   string `json:"url"`
	Every int    `json:"every"` // seconds between one question and the next
	For   int    `json:"for"`   // seconds it lasts
}

type googleNo struct {
	Error string `json:"error"`
	About string `json:"error_description"`
}

func (a *App) askGoogle(ctx context.Context, where string, in url.Values, out any) (*answer, string, error) {
	n, err := call(ctx, a.patient, http.MethodPost, googleAuth+where, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, strings.NewReader(in.Encode()), 0)
	if err != nil {
		return nil, "", later{i18n.Err("name_does_not_answer", "name", "Google")}
	}
	if n.Code >= 300 {
		var r googleNo
		_ = json.Unmarshal(n.Body, &r)
		err := i18n.Err("name_answered", "name", "Google", "text", Clip(OneLine(cmp.Or(r.About, r.Error, http.StatusText(n.Code))), 300))
		if n.Code >= 500 {
			err = later{err}
		}
		return n, r.Error, err
	}
	return n, "", json.Unmarshal(n.Body, out)
}

// LinkGoogle begins to connect a channel. With an account, it is connected again.
func (a *App) LinkGoogle(ctx context.Context, station, account uint, client, secret string) (*GoogleCode, error) {
	client, secret = strings.TrimSpace(client), strings.TrimSpace(secret)
	if !googleClient.MatchString(client) || secret == "" || len(secret) > 200 {
		return nil, i18n.Err("write_the_id_and_the_secret_of_google")
	}
	var r struct {
		Device string `json:"device_code"`
		Code   string `json:"user_code"`
		URL    string `json:"verification_url"`
		For    int    `json:"expires_in"`
		Every  int    `json:"interval"`
	}
	_, why, err := a.askGoogle(ctx, "device/code", url.Values{"client_id": {client}, "scope": {youtubeScope}}, &r)
	switch {
	case why == "invalid_client":
		return nil, i18n.Err("google_does_not_know_this_client")
	case err != nil:
		return nil, onlyText(err)
	case r.Device == "" || r.Code == "" || !strings.HasPrefix(r.URL, "https://"):
		return nil, i18n.Err("name_does_not_answer", "name", "Google")
	}
	g := &googleCode{station: station, account: account, client: client, secret: secret, device: r.Device, every: time.Duration(max(r.Every, 1)) * time.Second, until: time.Now().Add(time.Duration(min(max(r.For, 60), 3600)) * time.Second)}
	g.next = time.Now().Add(g.every)
	o := &a.outgoing
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.codes == nil {
		o.codes = map[string]*googleCode{}
	}
	for k, x := range o.codes {
		if time.Now().After(x.until) || x.station == station {
			delete(o.codes, k)
		}
	}
	if len(o.codes) >= googleCodes {
		return nil, i18n.Err("try_again_in_a_few_minutes")
	}
	key := Token(24)
	o.codes[key] = g
	return &GoogleCode{key, r.Code, r.URL, int(g.every / time.Second), int(time.Until(g.until) / time.Second)}, nil
}

// GoogleLinked tells whether the code has been written. Nil: not yet.
func (a *App) GoogleLinked(ctx context.Context, station uint, key string) (*model.SocialAccount, error) {
	o := &a.outgoing
	o.mu.Lock()
	g := o.codes[key]
	if g == nil || g.station != station || time.Now().After(g.until) {
		delete(o.codes, key)
		o.mu.Unlock()
		return nil, i18n.Err("this_code_is_over_ask_for_another")
	}
	if time.Now().Before(g.next) {
		o.mu.Unlock()
		return nil, nil
	}
	g.next = time.Now().Add(g.every)
	o.mu.Unlock()
	var r struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		For     int    `json:"expires_in"`
	}
	_, why, err := a.askGoogle(ctx, "token", url.Values{"client_id": {g.client}, "client_secret": {g.secret}, "device_code": {g.device}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}, &r)
	switch why {
	case "authorization_pending":
		return nil, nil
	case "slow_down":
		o.mu.Lock()
		g.every += 5 * time.Second
		g.next = time.Now().Add(g.every)
		o.mu.Unlock()
		return nil, nil
	}
	if _, wait := err.(later); wait {
		return nil, nil
	}
	o.mu.Lock()
	delete(o.codes, key) // whatever the answer, it is the last one
	o.mu.Unlock()
	switch {
	case why == "access_denied":
		return nil, i18n.Err("you_said_no_on_the_page_of_google")
	case why == "invalid_client":
		return nil, i18n.Err("google_does_not_know_this_client")
	case err != nil:
		return nil, err
	case r.Refresh == "":
		return nil, i18n.Err("name_does_not_answer", "name", "Google")
	}
	c := &model.SocialAccount{StationID: station, Kind: "youtube", Visibility: "public", CreatedAt: time.Now()}
	if g.account > 0 {
		if c, err = a.SocialAccount(station, g.account); err != nil || c.Kind != "youtube" {
			return nil, i18n.Err("this_account_is_not_there_any_more")
		}
	}
	was := c.Place
	c.ClientID, c.Secret, c.Token = g.client, g.secret, r.Refresh
	if err := a.readChannel(ctx, c, r.Access); err != nil {
		return nil, onlyText(err)
	}
	if was != "" && was != c.Place { // another channel is another account: what was written for the first one must not go there
		return nil, i18n.Err("this_is_another_channel", "name", c.Name)
	}
	c.Error = ""
	return c, a.SaveSocial(c)
}

func (a *App) readChannel(ctx context.Context, c *model.SocialAccount, access string) error {
	n, err := call(ctx, a.patient, http.MethodGet, youtubeAPI+"channels?part=snippet&mine=true", map[string]string{"Authorization": "Bearer " + access}, nil, 0)
	if err != nil {
		return silent("youtube")
	}
	if n.Code >= 300 {
		return youtubeNo(n)
	}
	var r struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if json.Unmarshal(n.Body, &r) != nil || len(r.Items) == 0 {
		return i18n.Err("this_google_account_has_no_channel")
	}
	c.Place, c.Name = r.Items[0].ID, short(OneLine(r.Items[0].Snippet.Title), 100)
	c.Link = "https://www.youtube.com/channel/" + url.PathEscape(c.Place)
	c.Limits = model.SocialLimits{Text: 5000}
	return nil
}

func (a *App) checkYouTube(ctx context.Context, c *model.SocialAccount) error {
	a.forgetKey(c.ID) // the one kept from before says nothing about now
	k, err := a.googleKey(ctx, c)
	if err != nil {
		return err
	}
	return a.readChannel(ctx, c, k)
}

// googleKey gives the key of this hour.
func (a *App) googleKey(ctx context.Context, c *model.SocialAccount) (string, error) {
	o := &a.outgoing
	o.mu.Lock()
	k := o.keys[c.ID]
	o.mu.Unlock()
	if c.ID > 0 && time.Now().Before(k.until) {
		return k.key, nil
	}
	var r struct {
		Access string `json:"access_token"`
		For    int    `json:"expires_in"`
	}
	_, why, err := a.askGoogle(ctx, "token", url.Values{"client_id": {c.ClientID}, "client_secret": {c.Secret}, "refresh_token": {c.Token}, "grant_type": {"refresh_token"}}, &r)
	switch {
	case why == "invalid_grant" || why == "invalid_client" || why == "unauthorized_client":
		return "", shut{i18n.Err("name_does_not_accept_this_key", "name", "YouTube")}
	case err != nil:
		return "", err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.keys == nil {
		o.keys = map[uint]accessKey{}
	}
	o.keys[c.ID] = accessKey{r.Access, time.Now().Add(time.Duration(r.For-120) * time.Second)}
	return r.Access, nil
}

func (a *App) forgetKey(id uint) {
	a.outgoing.mu.Lock()
	defer a.outgoing.mu.Unlock()
	delete(a.outgoing.keys, id)
}

func (a *App) revokeGoogle(token string) {
	defer caught("posts")
	ctx, stop := context.WithTimeout(a.ctx, 20*time.Second)
	defer stop()
	_, _, _ = a.askGoogle(ctx, "revoke", url.Values{"token": {token}}, new(any))
}

// youtubeNo turns a refusal into what to do about it.
func youtubeNo(n *answer) error {
	var r struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.Unmarshal(n.Body, &r)
	why := ""
	if len(r.Error.Errors) > 0 {
		why = r.Error.Errors[0].Reason
	}
	switch why {
	case "quotaExceeded", "dailyLimitExceeded", "uploadLimitExceeded":
		return notYet{i18n.Err("youtube_takes_no_more_today"), time.Now().Add(6 * time.Hour)}
	case "rateLimitExceeded", "userRateLimitExceeded":
		return later{onlyText(says("youtube", n, r.Error.Message))}
	case "youtubeSignupRequired":
		return shut{i18n.Err("this_google_account_has_no_channel")}
	case "accessNotConfigured":
		return shut{i18n.Err("turn_on_the_youtube_data_api")}
	case "insufficientPermissions":
		return shut{i18n.Err("name_does_not_accept_this_key", "name", "YouTube")}
	}
	return says("youtube", n, NoTags(r.Error.Message))
}

type sentVideo struct {
	ID     string `json:"id"`
	Status struct {
		Privacy string `json:"privacyStatus"`
	} `json:"status"`
}

// toYouTube sends a video in pieces. After a line that drops, or a server that is started again, it asks where it had arrived and goes on
// from there: the same video never gets there twice.
func (a *App) toYouTube(ctx context.Context, c *model.SocialAccount, x *model.PostPart, m *material, say func(float64), save func(...any)) (string, error) {
	f, err := os.Open(m.file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	total, at, known := fi.Size(), int64(0), x.Session == ""
	for turns := 0; turns < 8; {
		key, err := a.googleKey(ctx, c)
		if err != nil {
			return "", err
		}
		if x.Session == "" {
			if x.Session, err = a.beginUpload(ctx, c, x, m, key, total); err != nil {
				return "", err
			}
			save("Session")
			at, known = 0, true
		}
		hdr := map[string]string{"Authorization": "Bearer " + key}
		var body io.Reader
		var long int64
		if known {
			long = min(youtubePiece, total-at)
			hdr["Content-Range"] = fmt.Sprintf("bytes %d-%d/%d", at, at+long-1, total)
			from := at
			body = &parcel{from: io.NewSectionReader(f, at, long), total: long, ctx: ctx, say: func(v float64) { say((float64(from) + v*float64(long)) / float64(total)) }}
		} else { // where had it arrived?
			hdr["Content-Range"] = fmt.Sprintf("bytes */%d", total)
			body = http.NoBody
		}
		one, stop := context.WithTimeout(ctx, 20*time.Minute)
		n, err := call(one, a.patient, http.MethodPut, x.Session, hdr, body, long)
		stop()
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		switch {
		case err != nil || n.Code >= 500 || n.Code == http.StatusTooManyRequests:
			turns++
			known = false
			pause := time.Duration(1<<turns) * time.Second
			if n != nil {
				if s, err := strconv.Atoi(n.Header.Get("Retry-After")); err == nil {
					pause = max(pause, min(time.Duration(s)*time.Second, 5*time.Minute))
				}
			}
			select {
			case <-time.After(pause):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		case n.Code == http.StatusPermanentRedirect: // it wants the rest
			next := int64(0)
			if _, v, ok := strings.Cut(n.Header.Get("Range"), "-"); ok {
				last, _ := strconv.ParseInt(v, 10, 64)
				next = last + 1
			}
			if next > at || !known {
				turns = 0
			} else {
				turns++
			}
			at, known = min(next, total), true
			if at == total { // everything is there, and it has not said so yet
				known = false
				turns++
				time.Sleep(time.Second)
			}
		case n.Code == http.StatusOK || n.Code == http.StatusCreated:
			var v sentVideo
			if json.Unmarshal(n.Body, &v) != nil || v.ID == "" {
				return c.Link, nil
			}
			x.Visibility = cmp.Or(v.Status.Privacy, x.Visibility) // a channel may have a rule of its own
			save("Visibility")
			return "https://youtu.be/" + url.PathEscape(v.ID), nil
		case n.Code == http.StatusUnauthorized:
			a.forgetKey(c.ID)
			turns += 3
			known = false
		case n.Code == http.StatusNotFound || n.Code == http.StatusGone: // the place where it was arriving is over: from the start
			x.Session = ""
			save("Session")
			turns += 3
		default:
			x.Session = ""
			return "", youtubeNo(n)
		}
	}
	return "", silent("youtube")
}

// beginUpload tells YouTube what is coming, and gets the address where it goes.
func (a *App) beginUpload(ctx context.Context, c *model.SocialAccount, x *model.PostPart, m *material, key string, total int64) (string, error) {
	in := map[string]any{"snippet": map[string]any{"title": x.Title, "description": x.Text}, "status": map[string]any{"privacyStatus": x.Visibility, "selfDeclaredMadeForKids": false}}
	b, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	n, err := call(ctx, a.patient, http.MethodPost, youtubeUpload+"videos?uploadType=resumable&part=snippet,status",
		map[string]string{"Authorization": "Bearer " + key, "Content-Type": "application/json; charset=UTF-8", "X-Upload-Content-Length": strconv.FormatInt(total, 10), "X-Upload-Content-Type": m.mime}, bytes.NewReader(b), 0)
	if err != nil {
		return "", silent("youtube")
	}
	if n.Code == http.StatusUnauthorized {
		a.forgetKey(c.ID)
		return "", later{i18n.Err("name_does_not_accept_this_key", "name", "YouTube")}
	}
	if n.Code >= 300 {
		return "", youtubeNo(n)
	}
	to, err := url.Parse(n.Header.Get("Location"))
	from, _ := url.Parse(youtubeUpload)
	if err != nil || to.Host == "" || to.Scheme != from.Scheme || to.Host != from.Host && !strings.HasSuffix(to.Hostname(), ".googleapis.com") { // the key goes there with it
		return "", silent("youtube")
	}
	return to.String(), nil
}
