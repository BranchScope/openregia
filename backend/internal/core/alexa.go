package core

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Alexa: "Alexa, open Radio Example". Whoever runs the station publishes a skill with their own account at Amazon, and Amazon
// asks this server what to do. Every question is signed: what is not from Amazon, or is for the skill of somebody else, gets
// no answer. The rules are those of Amazon: https://developer.amazon.com/docs/alexa/custom-skills/host-a-custom-skill-as-a-web-service.html

const (
	alexaLate  = 150 * time.Second // how old a question can be
	alexaCert  = "echo-api.amazon.com"
	alexaTries = 3 // streams that did not start, before giving up
)

type alexa struct {
	mu    sync.Mutex
	fetch sync.Mutex         // one certificate at a time: who comes meanwhile finds it ready
	certs map[string]*signer // by address
	calls map[uint]AlexaCall // the last one of each station
	draw  sync.Mutex
	pics  map[string][]byte // what the devices with a screen show
}

// signer is the certificate Amazon signs with, or why it is not good.
type signer struct {
	key   *rsa.PublicKey
	err   error
	until time.Time
}

// AlexaCall is the last time that Amazon called, or that somebody called in its place.
type AlexaCall struct {
	Good    *time.Time `json:"good"`
	Refused *time.Time `json:"refused"`
	Reason  string     `json:"reason"`
	Skill   string     `json:"skill"` // of a call really from Amazon, but with the id of another skill
}

var (
	errAlexaCert  = i18n.Err("alexa_certificate_from_elsewhere")
	errAlexaSign  = i18n.Err("alexa_signature_wrong")
	errAlexaLate  = i18n.Err("alexa_too_old")
	errAlexaSkill = i18n.Err("alexa_for_another_skill")
)

// alexaCertURL checks where a request says that its certificate is.
func alexaCertURL(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Hostname(), "s3.amazonaws.com") || u.Port() != "" && u.Port() != "443" || u.User != nil || u.RawQuery != "" {
		return "", errAlexaCert
	}
	p := path.Clean("/" + u.Path)
	if !strings.HasPrefix(p, "/echo.api/") {
		return "", errAlexaCert
	}
	return (&url.URL{Scheme: "https", Host: "s3.amazonaws.com", Path: p}).String(), nil
}

// alexaKey takes the key out of a chain of certificates, the one that signs first.
func alexaKey(chain []byte, roots *x509.CertPool, now time.Time) (*rsa.PublicKey, time.Time, error) {
	var first *x509.Certificate
	between := x509.NewCertPool()
	for b, rest := pem.Decode(chain); b != nil; b, rest = pem.Decode(rest) {
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, now, err
		}
		if first == nil {
			first = c
		} else {
			between.AddCert(c)
		}
	}
	if first == nil {
		return nil, now, errors.New("there is no certificate")
	}
	if _, err := first.Verify(x509.VerifyOptions{DNSName: alexaCert, Roots: roots, Intermediates: between, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		return nil, now, err
	}
	k, ok := first.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, now, errors.New("the key is not RSA")
	}
	return k, first.NotAfter, nil
}

// alexaSigner gives the key behind an address, which is fetched once a day. may tells whether whoever asks can make the server
// fetch a new one.
func (a *App) alexaSigner(ctx context.Context, at string, may func() bool) (*rsa.PublicKey, error) {
	at, err := alexaCertURL(at)
	if err != nil {
		return nil, err
	}
	x := &a.alexa
	known := func() *signer {
		x.mu.Lock()
		defer x.mu.Unlock()
		if s := x.certs[at]; s != nil && time.Now().Before(s.until) {
			return s
		}
		return nil
	}
	if s := known(); s != nil {
		return s.key, s.err
	}
	x.fetch.Lock()
	defer x.fetch.Unlock()
	ctx = context.WithoutCancel(ctx) // who hangs up halfway must not leave an error to the others
	if s := known(); s != nil {
		return s.key, s.err
	}
	if !may() {
		return nil, errors.New("too many different ones, wait a minute")
	}
	from, roots := at, (*x509.CertPool)(nil) // nil: the ones of the system
	if a.Cfg.AlexaCerts != "" {
		from = strings.TrimRight(a.Cfg.AlexaCerts, "/") + strings.TrimPrefix(at, "https://s3.amazonaws.com")
		b, err := a.fetchSmall(ctx, strings.TrimRight(a.Cfg.AlexaCerts, "/")+"/root.pem")
		if err != nil {
			return nil, err
		}
		roots = x509.NewCertPool()
		roots.AppendCertsFromPEM(b)
	}
	s := &signer{until: time.Now().Add(time.Minute)}
	b, err := a.fetchSmall(ctx, from)
	if err == nil {
		var end time.Time
		if s.key, end, err = alexaKey(b, roots, time.Now()); err == nil {
			s.until = earliest(end, time.Now().Add(24*time.Hour))
		}
	}
	s.err = err
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.certs == nil || len(x.certs) > 20 { // Amazon has one or two
		x.certs = map[string]*signer{}
	}
	x.certs[at] = s
	return s.key, s.err
}

func (a *App) fetchSmall(ctx context.Context, u string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second) // Amazon waits for eight
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := a.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the certificate: %s", res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 64<<10))
}

func alexaSigned(key *rsa.PublicKey, body []byte, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || len(sig) == 0 {
		return errAlexaSign
	}
	sum := sha256.Sum256(body)
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return errAlexaSign
	}
	return nil
}

type alexaApp struct {
	Application struct {
		ID string `json:"applicationId"`
	} `json:"application"`
}

// alexaAsk is what we read of a question.
type alexaAsk struct {
	Session *alexaApp `json:"session"`
	Context struct {
		System      alexaApp `json:"System"`
		AudioPlayer struct {
			Token string `json:"token"`
		} `json:"AudioPlayer"`
	} `json:"context"`
	Request struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Locale    string    `json:"locale"`
		Token     string    `json:"token"`
		Intent    struct {
			Name string `json:"name"`
		} `json:"intent"`
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"request"`
}

func (q *alexaAsk) skill() string {
	if id := q.Context.System.Application.ID; id != "" || q.Session == nil {
		return id
	}
	return q.Session.Application.ID
}

// AskAlexa answers a question of Amazon. An error means that it did not come from there, or is not for this station.
func (e *Engine) AskAlexa(ctx context.Context, h http.Header, body []byte, may func() bool) (any, error) {
	a, st := e.app, e.st.Load()
	refuse := func(err error, skill string) (any, error) {
		if h.Get("SignatureCertChainUrl") == "" { // our own check, or somebody who wanders around: not worth a warning
			return nil, err
		}
		a.noteAlexa(e.id, func(c *AlexaCall) { c.Refused, c.Reason, c.Skill = Ptr(time.Now()), i18n.Pack(err), skill })
		return nil, err
	}
	key, err := a.alexaSigner(ctx, h.Get("SignatureCertChainUrl"), may)
	if err != nil {
		if err != errAlexaCert && err != errAlexaSign {
			err = i18n.Err("alexa_certificate_not_good", "error", err.Error())
		}
		return refuse(err, "")
	}
	if err := alexaSigned(key, body, h.Get("Signature-256")); err != nil {
		return refuse(err, "")
	}
	var q alexaAsk
	if err := json.Unmarshal(body, &q); err != nil {
		return refuse(err, "")
	}
	if late := time.Since(q.Request.Timestamp); late.Abs() > alexaLate {
		return refuse(errAlexaLate, "")
	}
	if id := q.skill(); id == "" || id != st.Alexa.SkillID {
		return refuse(errAlexaSkill, Clip(Clean(id), 120))
	}
	a.noteAlexa(e.id, func(c *AlexaCall) { *c = AlexaCall{Good: Ptr(time.Now())} })
	return e.answerAlexa(&q), nil
}

func (a *App) noteAlexa(station uint, f func(*AlexaCall)) {
	a.alexa.mu.Lock()
	defer a.alexa.mu.Unlock()
	if a.alexa.calls == nil {
		a.alexa.calls = map[uint]AlexaCall{}
	}
	c := a.alexa.calls[station]
	f(&c)
	a.alexa.calls[station] = c
}

func (a *App) LastAlexa(station uint) AlexaCall {
	a.alexa.mu.Lock()
	defer a.alexa.mu.Unlock()
	return a.alexa.calls[station]
}

// ---------------------------------------------------------------- what it answers

type obj = map[string]any

func alexaReply(r obj) obj { return obj{"version": "1.0", "response": r} }

func alexaSays(text string) obj {
	return obj{"outputSpeech": obj{"type": "PlainText", "text": text}, "shouldEndSession": true}
}

var alexaStop = []obj{{"type": "AudioPlayer.Stop"}}

func (e *Engine) answerAlexa(q *alexaAsk) obj {
	st := e.st.Load()
	lang := cmp.Or(i18n.Match(q.Request.Locale), "en")
	note := func(id string, args ...any) obj { return alexaReply(alexaSays(i18n.T(lang, id, args...))) }
	play := func(words string) obj {
		u := e.AlexaStream()
		if u == "" || !e.Running() {
			return note("alexa_off_air", "station", st.Name)
		}
		r := obj{"shouldEndSession": true}
		if words != "" {
			r = alexaSays(words)
		}
		r["directives"] = []obj{e.alexaPlay(u, "REPLACE_ALL", 0, "")}
		return alexaReply(r)
	}
	stop, silence := alexaReply(obj{"directives": alexaStop, "shouldEndSession": true}), alexaReply(obj{})
	switch q.Request.Type {
	case "LaunchRequest":
		return play(i18n.T(lang, "alexa_here_is", "station", st.Name))
	case "IntentRequest":
		switch q.Request.Intent.Name {
		case "PlayRadioIntent", "AMAZON.ResumeIntent", "AMAZON.StartOverIntent":
			return play("")
		case "AMAZON.PauseIntent", "AMAZON.StopIntent", "AMAZON.CancelIntent":
			return stop
		case "WhatsPlayingIntent":
			return alexaReply(alexaSays(e.alexaNow(lang)))
		case "AMAZON.NextIntent", "AMAZON.PreviousIntent", "AMAZON.RepeatIntent", "AMAZON.ShuffleOnIntent", "AMAZON.ShuffleOffIntent", "AMAZON.LoopOnIntent", "AMAZON.LoopOffIntent":
			return note("alexa_it_is_live")
		case "AMAZON.NavigateHomeIntent":
			return silence
		}
		help := alexaSays(i18n.T(lang, "alexa_help", "station", st.Name))
		help["shouldEndSession"], help["reprompt"] = false, obj{"outputSpeech": help["outputSpeech"]}
		return alexaReply(help)
	case "PlaybackController.PlayCommandIssued": // the buttons, on the device or on its screen: no voice allowed here
		if u := e.AlexaStream(); u != "" && e.Running() {
			return alexaReply(obj{"directives": []obj{e.alexaPlay(u, "REPLACE_ALL", 0, "")}})
		}
	case "PlaybackController.PauseCommandIssued":
		return alexaReply(obj{"directives": alexaStop})
	case "AudioPlayer.PlaybackNearlyFinished": // a live ends only when the connection does: the next thing to play is the same
		if u := e.AlexaStream(); u != "" && e.Running() {
			return alexaReply(obj{"directives": []obj{e.alexaPlay(u, "ENQUEUE", 0, q.Request.Token)}})
		}
	case "AudioPlayer.PlaybackFailed":
		slog.Warn("Alexa cannot play the station", "station", e.id, "type", Clip(Clean(q.Request.Error.Type), 80), "reason", Clip(Clean(q.Request.Error.Message), 200))
		n := 0
		if _, err := fmt.Sscanf(q.Request.Token, "live-%d-", &n); err == nil && n+1 < alexaTries {
			if u := e.AlexaStream(); u != "" && e.Running() {
				return alexaReply(obj{"directives": []obj{e.alexaPlay(u, "REPLACE_ALL", n+1, "")}})
			}
		}
	case "System.ExceptionEncountered":
		slog.Warn("Alexa did not understand an answer", "station", e.id, "type", Clip(Clean(q.Request.Error.Type), 80), "reason", Clip(Clean(q.Request.Error.Message), 200))
	}
	return silence
}

// alexaPlay starts the stream. The names on the screens stay as they are until somebody starts again: Alexa has no way to
// change them during a live, so the track is not there.
func (e *Engine) alexaPlay(u, how string, try int, after string) obj {
	st := e.st.Load()
	stream := obj{"url": u, "token": fmt.Sprintf("live-%d-%d", try, time.Now().UnixMilli()), "offsetInMilliseconds": 0}
	if after != "" {
		stream["expectedPreviousToken"] = after
	}
	pic := func(name string) obj {
		return obj{"sources": []obj{{"url": e.app.URL("/api/public/" + st.ShortName + "/alexa/" + name + "?v=" + alexaLook(st))}}}
	}
	return obj{"type": "AudioPlayer.Play", "playBehavior": how, "audioItem": obj{"stream": stream,
		"metadata": obj{"title": st.Name, "subtitle": cmp.Or(st.Branding.Tagline, Clip(OneLine(st.Description), 100), st.Genre, st.Name), "art": pic("icon.png"), "backgroundImage": pic("background.png")}}}
}

func (e *Engine) alexaNow(lang string) string {
	np := e.NowPlaying()
	switch {
	case np.Online && np.Live.Active:
		return i18n.T(lang, "alexa_who_is_live", "name", np.Live.Streamer, "station", np.Station.Name)
	case np.Now == nil || np.Now.Title == "":
		return i18n.T(lang, "alexa_who_knows", "station", np.Station.Name)
	case np.Now.Artist == "":
		return i18n.T(lang, "alexa_title_on_air", "title", np.Now.Title)
	}
	return i18n.T(lang, "alexa_on_air", "title", np.Now.Title, "artist", np.Now.Artist)
}

// AlexaStream is what an Echo can play: MP3 first, then AAC, up to 384 kbps, then HLS. It wants HTTPS on the usual port.
func (e *Engine) AlexaStream() string {
	st, best, kind := e.st.Load(), "", math.MaxInt
	for _, m := range e.Mounts() {
		k := map[string]int{"mp3": 1, "aac": 2, "aacplus": 2}[m.Format]
		if k == 0 || k >= kind || !m.IsVisible || m.Bitrate > 384 {
			continue
		}
		if u := cmp.Or(m.CustomURL, e.app.URL("/listen/"+st.ShortName+"/"+url.PathEscape(m.Name))+"?on=alexa"); AlexaCanOpen(u) {
			best, kind = u, k
		}
	}
	if best == "" && st.EnableHLS {
		if u := e.app.URL("/hls/" + st.ShortName + "/live.m3u8"); AlexaCanOpen(u) {
			return u
		}
	}
	return best
}

// AlexaCanOpen: Amazon only accepts HTTPS, on the usual port.
func AlexaCanOpen(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && (u.Port() == "" || u.Port() == "443")
}

// AlexaURL is where Amazon has to send its questions.
func (e *Engine) AlexaURL() string {
	return e.app.URL("/api/public/" + e.st.Load().ShortName + "/alexa")
}

// TryAlexa calls this server from outside, like Amazon would: an unsigned question has to be refused, and by us.
func (e *Engine) TryAlexa(ctx context.Context) error {
	u := e.AlexaURL()
	switch {
	case !AlexaCanOpen(u):
		return i18n.Err("alexa_needs_a_domain_with_https")
	case !e.st.Load().Alexa.Enabled:
		return i18n.Err("alexa_turn_it_on_first")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader([]byte("{}")))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := e.app.HTTP.Do(req) // it wants a certificate that everybody trusts, like Amazon
	if err != nil {
		return i18n.Err("alexa_cannot_reach_it", "error", Explain(err))
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	if res.Header.Get("X-OpenRegia") != e.app.Who() || res.StatusCode != http.StatusBadRequest {
		return i18n.Err("alexa_somebody_else_answers", "address", u)
	}
	return nil
}

// SaveAlexa changes the skill of a station.
func (e *Engine) SaveAlexa(db *gorm.DB, in model.Alexa) error {
	in.SkillID, in.Name = strings.TrimSpace(in.SkillID), strings.Join(strings.Fields(strings.ToLower(in.Name)), " ")
	if in.SkillID != "" && !alexaID.MatchString(in.SkillID) {
		return i18n.Err("alexa_wrong_skill_id")
	}
	if in.Enabled && in.SkillID == "" {
		return i18n.Err("alexa_first_the_skill_id")
	}
	if len(alexaLocales[in.Locale]) == 0 {
		return i18n.Err("alexa_does_not_speak_this_language")
	}
	if in.Name != "" {
		if err := AlexaName(in.Name, in.Locale); err != nil {
			return err
		}
	}
	if err := db.Model(&model.Station{ID: e.id}).Select("Alexa").Updates(&model.Station{Alexa: in}).Error; err != nil {
		return err
	}
	e.Reload()
	return nil
}
