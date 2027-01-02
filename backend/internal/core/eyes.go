package core

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/eye"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// Who listens from outside: see internal/eye. Here is what a computer needs to do it for a station of ours, and how this server does
// it for the radio of somebody else. Without any, nothing of this runs.

type eyes struct {
	mu  sync.Mutex
	on  map[uint]bool // those this server looks with
	try map[uint]bool // the computers that have to send a message, to see whether it arrives
}

// NewEyeKey gives an eye a new key. The first program that comes in with it is the only one.
func NewEyeKey(x *model.Eye) {
	x.Key, x.OwnHash = Token(24), ""
	x.KeyHash = HashToken(x.Key)
}

// EyeBy finds an eye by its key.
func (a *App) EyeBy(key string) (*model.Eye, bool) {
	var x model.Eye
	if len(key) < 20 || a.DB.Where("key_hash = ? AND address = ''", HashToken(key)).First(&x).Error != nil || vault.Locked(x.Key) {
		return nil, false
	}
	return &x, true
}

// eyeMeans is how an eye writes to people.
func (a *App) eyeMeans(x *model.Eye) *eye.Means {
	m := &eye.Means{Lang: a.Settings().Locale}
	if b := a.TelegramBot(); x.Telegram && b.Token != "" {
		m.API, m.Token = telegramAPI, b.Token
		for _, c := range a.chatsOf(x.StationID, "broadcast") {
			m.Chats = append(m.Chats, eye.Chat{ID: c.ChatID, Lang: c.lang})
		}
	}
	if s := a.mailServer(); len(x.Emails) > 0 && a.MailReady() && !vault.Locked(s.Password) {
		m.Mail, m.To = &s, x.Emails
	}
	return m
}

// EyeReaches tells whether an eye has somebody to write to.
func (a *App) EyeReaches(x *model.Eye) bool {
	m := a.eyeMeans(x)
	return len(m.Chats) > 0 || m.Mail != nil
}

var (
	eyeTexts    = i18n.Keys("eye_gone", "eye_cert", "eye_stream", "eye_still", "eye_quiet", "eye_page", "eye_began", "eye_back", "eye_ends", "eye_try", "eye_lost", "eye_missed")
	eyeProgram  = i18n.Keys("eye_ready", "eye_keep_open", "eye_no_means", "eye_not_sent", "eye_on_another")
	eyeComputer = []string{"pc_lost", "pc_off", "pc_at_login", "pc_at_login_yes", "pc_at_login_no"} // the words it has in common with who makes the videos
)

// eyeTarget is where the listeners of a station go. An MP3 if there is one: its silence can be recognized without other programs.
func (e *Engine) eyeTarget() (t eye.Target) {
	st := e.Station()
	best := -1
	for _, m := range e.Mounts() {
		if m.OnlySupporters {
			continue
		}
		n := 0
		for i, good := range []bool{m.IsDefault, m.Format == "mp3", m.IsVisible} {
			if good {
				n |= 1 << i
			}
		}
		if n > best {
			best, t.Stream = n, cmp.Or(m.CustomURL, e.app.URL("/listen/"+st.ShortName+"/"+m.Name))
		}
	}
	if st.EnablePublicPage {
		t.Page = e.app.URL("/" + st.ShortName)
	}
	return t
}

// EyeOrder writes down what an eye says of itself and tells it what to do.
func (a *App) EyeOrder(x *model.Eye, r *eye.Report) (*eye.Order, error) {
	e, now := a.Engine(x.StationID), time.Now()
	st := e.Station()
	x.SeenAt, x.System, x.Deaf, x.Error = &now, Clip(OneLine(r.System), 40), r.Deaf, Clip(Clean(r.Error), 300)
	if x.Until = nil; !r.Until.IsZero() {
		x.Until = &r.Until
	}
	x.State = eye.State{What: Clip(r.What, 10), Code: r.Code, From: r.From, Told: Clip(r.Told, 10)}
	if r.Looked {
		x.State.Last = now
	}
	if err := a.DB.Select("seen_at", "system", "state", "until", "deaf", "error", "own_hash").Save(x).Error; err != nil {
		return nil, err
	}
	o := &eye.Order{Station: st.Name, Target: e.eyeTarget(), Minutes: x.Minutes, Off: !x.IsEnabled, Update: r.Version != Version, Rest: !st.IsEnabled || !e.Status().Wanted && !e.leaving()}
	a.eyes.mu.Lock()
	o.Try = a.eyes.try[x.ID]
	delete(a.eyes.try, x.ID)
	a.eyes.mu.Unlock()
	m, words := a.eyeMeans(x), map[string]map[string]string{}
	for _, c := range append(m.Chats, eye.Chat{Lang: m.Lang}) {
		if words[c.Lang] == nil {
			words[c.Lang] = map[string]string{}
			for _, k := range eyeTexts {
				words[c.Lang][k] = i18n.T(c.Lang, k)
			}
		}
	}
	for _, k := range slices.Concat(eyeProgram, eyeComputer) {
		words[m.Lang][k] = a.T(k)
	}
	b, err := json.Marshal([]any{m, words})
	if err != nil {
		return nil, err
	}
	if o.Mark = HashToken(string(b))[:20]; o.Mark != r.Mark {
		o.Means, o.Words = m, words
	}
	return o, nil
}

// TryEye sends a message, to see whether it arrives. That of a computer leaves from there, the next time it asks.
func (a *App) TryEye(x *model.Eye) (later bool, err error) {
	if !a.EyeReaches(x) {
		return false, i18n.Err("choose_who_the_eye_writes_to")
	}
	if x.Address == "" {
		a.eyes.mu.Lock()
		defer a.eyes.mu.Unlock()
		if a.eyes.try == nil {
			a.eyes.try = map[uint]bool{}
		}
		a.eyes.try[x.ID] = true
		return true, nil
	}
	ctx, done := context.WithTimeout(a.ctx, time.Minute)
	defer done()
	return false, a.eyeMeans(x).Tell(ctx, a.patient, &eye.News{What: eye.Try}, a.eyeText(x, eye.News{What: eye.Try}))
}

// missEyes writes once of a computer that has not been heard of for a day: it cannot say by itself that somebody turned it off.
func (a *App) missEyes() {
	var l []model.Eye
	now := time.Now()
	a.DB.Where("is_enabled AND address = '' AND seen_at <= ? AND seen_at > ?", now.Add(-24*time.Hour), now.Add(-25*time.Hour)).Find(&l)
	for i := range l {
		x := &l[i]
		ctx, done := context.WithTimeout(a.ctx, time.Minute)
		n := eye.News{What: eye.Missed, From: *x.SeenAt}
		if err := a.eyeMeans(x).Tell(ctx, a.patient, &n, a.eyeText(x, n)); err != nil {
			slog.Warn("nobody could be told that a computer no longer listens to the station", "station", x.StationID, "error", err)
		}
		done()
	}
}

func (a *App) eyeText(x *model.Eye, n eye.News) func(lang string) string {
	loc := a.Engine(x.StationID).Loc()
	return func(lang string) string {
		return n.Text(func(lang, id string) string { return i18n.T(lang, id) }, lang, x.Name, x.Minutes, loc)
	}
}

// ShowEyes adds what each one sees.
func (a *App) ShowEyes(l []*model.Eye) {
	for _, x := range l {
		if x.State.What == "" || x.State.What == eye.Line {
			continue
		}
		code := ""
		if x.State.Code > 0 {
			code = fmt.Sprintf(" (%d)", x.State.Code)
		}
		x.What, x.Told = i18n.Note(eye.Texts[x.State.What], "code", code), x.State.Told != ""
		if !x.State.From.IsZero() {
			x.Since = &x.State.From
		}
	}
}

// EyesChanged starts to look for those that nobody looks for yet.
func (a *App) EyesChanged() {
	a = a.Jobs.app
	var l []uint
	a.DB.Model(&model.Eye{}).Where("is_enabled AND address <> ''").Pluck("id", &l)
	a.eyes.mu.Lock()
	defer a.eyes.mu.Unlock()
	if a.eyes.on == nil {
		a.eyes.on = map[uint]bool{}
	}
	for _, id := range l {
		if !a.eyes.on[id] {
			a.eyes.on[id] = true
			go a.watchRadio(id)
		}
	}
}

// watchRadio looks at the radio of somebody else until nobody wants it any more.
func (a *App) watchRadio(id uint) {
	defer caught("eyes")
	l := &eye.Lookout{Client: a.outside(0), Agent: eye.Agent + Version, FFmpeg: "ffmpeg"}
	for {
		var x model.Eye
		err := a.DB.First(&x, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !x.IsEnabled {
			a.eyes.mu.Lock()
			delete(a.eyes.on, id)
			a.eyes.mu.Unlock()
			return
		}
		wait := time.Minute
		if err == nil && !a.Passive() {
			wait = a.lookAt(l, &x)
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (a *App) lookAt(l *eye.Lookout, x *model.Eye) time.Duration {
	m := a.eyeMeans(x)
	l.Here = m.Here
	if x.State.Told == "" && time.Since(x.State.Last) > 5*time.Minute { // it was off: what it saw then does not count
		x.State.Forget()
	}
	s := l.Look(a.ctx, eye.Target{Page: x.Page, Stream: x.Stream})
	if a.ctx.Err() != nil {
		return 0
	}
	if s.What == eye.Stream && x.Page != "" { // perhaps the stream has another name now
		if _, t, err := a.FindRadio(a.ctx, x.Address); err == nil && t.Stream != x.Stream {
			x.Page, x.Stream = t.Page, t.Stream
			s = l.Look(a.ctx, t)
		}
	}
	news := x.State.Add(s, time.Duration(x.Minutes)*time.Minute)
	for _, n := range news {
		slog.Info("seen from outside", "radio", x.Name, "what", n.What)
	}
	x.State.Write(news...)
	tried, err := x.State.Send(a.ctx, m, a.patient, func(n eye.News, lang string) string { return a.eyeText(x, n)(lang) })
	if tried {
		x.Error = ""
		if err != nil {
			x.Error = Clip(Explain(err), 300)
		}
	}
	now := time.Now()
	x.SeenAt, x.Deaf = &now, s.Deaf
	if x.Until = nil; !s.Until.IsZero() {
		x.Until = &s.Until
	}
	a.DB.Select("seen_at", "state", "until", "deaf", "error", "page", "stream").Save(x)
	return x.State.Wait()
}

// FindRadio finds the stream of a radio from the address of its page, when it is made with OpenRegia, or of the stream itself.
func (a *App) FindRadio(ctx context.Context, address string) (name string, t eye.Target, err error) {
	if err := a.CheckAddress(address); err != nil {
		return "", t, err
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return "", t, i18n.Err("invalid_address")
	}
	c := a.outside(20 * time.Second)
	get := func(address string) (*http.Response, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, i18n.Err("invalid_address")
		}
		r.Header.Set("User-Agent", eye.Agent+Version)
		r.Header.Set("Accept-Language", a.Settings().Locale)
		res, err := c.Do(r)
		if err != nil {
			return nil, err
		}
		return res, nil
	}
	res, err := get(address)
	if err != nil {
		return "", t, i18n.Err("this_radio_does_not_answer", "error", Explain(err))
	}
	defer res.Body.Close()
	nothing := i18n.Err("no_radio_at_this_address")
	switch kind, _, _ := strings.Cut(strings.ToLower(res.Header.Get("Content-Type")), ";"); {
	case res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotFound:
		return "", t, i18n.Err("this_radio_does_not_answer", "error", res.Status)
	case kind == "audio/x-mpegurl" || kind == "audio/mpegurl" || kind == "audio/x-scpls":
		lines := bufio.NewScanner(io.LimitReader(res.Body, 64<<10))
		for lines.Scan() {
			s := strings.TrimSpace(lines.Text())
			if _, after, ok := strings.Cut(s, "="); ok && kind == "audio/x-scpls" {
				s = after
			}
			if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
				return u.Hostname(), eye.Target{Stream: s}, a.CheckAddress(s)
			}
		}
		return "", t, nothing
	case strings.HasPrefix(kind, "audio/") || kind == "application/ogg":
		return cmp.Or(Clip(OneLine(res.Header.Get("icy-name")), 60), u.Hostname()), eye.Target{Stream: address}, nil
	}
	var np NowPlaying
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	from := *u
	from.RawQuery, from.Fragment, from.Path, from.RawPath = "", "", "/api/public/"+parts[0]+"/nowplaying", ""
	if parts[0] == "" {
		from.Path = "/api/public/stations"
	}
	res, err = get(from.String())
	if err != nil {
		return "", t, nothing
	}
	defer res.Body.Close()
	d := json.NewDecoder(io.LimitReader(res.Body, 4<<20))
	if parts[0] == "" {
		var l []struct {
			Now *NowPlaying `json:"nowplaying"`
		}
		if d.Decode(&l) != nil || len(l) == 0 || l[0].Now == nil {
			return "", t, nothing
		}
		np = *l[0].Now
	} else if d.Decode(&np) != nil {
		return "", t, nothing
	}
	t.Page, t.Stream = address, np.ListenURL
	for _, m := range np.Mounts {
		if m.Kind == "mount" && m.Format == "mp3" {
			t.Stream = m.URL
			break
		}
	}
	if s, err := u.Parse(t.Stream); err == nil && t.Stream != "" {
		t.Stream = s.String()
		return cmp.Or(Clip(OneLine(np.Station.Name), 60), u.Hostname()), t, a.CheckAddress(t.Stream)
	}
	return "", t, nothing
}
