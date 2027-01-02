package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/mail"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/stream"
	"openregia/internal/vault"
)

// Who gives something to the station receives an address of their own. There they hear music in the place of the ads, the way the ads
// for each area do it, or a quality that the others don't have. The gifts arrive as told in goal.go: no money passes from here.

const (
	codeLong    = 12
	codeLetters = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // none that looks like another
	passMark    = "pass-"
	passRecent  = 10 * time.Minute // for who changes room, or network
	crowdAgain  = 24 * time.Hour
	refLeast    = 10 // a shorter number could be guessed
)

type support struct {
	plan kept[*model.SupportPlan]
	list kept[map[string]*model.Supporter] // by code
	seen atomic.Int64                      // the last time somebody used an address, in seconds
	give sync.Mutex                        // one gift at a time: two of the same person make one address

	mu    sync.Mutex // the music in the place of the last ad
	media uint
	at    float64
	till  time.Time
}

// Pass is what somebody may do with a code.
type Pass struct {
	ID   uint
	Good bool // otherwise it is over, and the address plays what everybody hears
}

// ownPass opens the same doors to OpenRegia itself, when it checks how the streams sound.
var ownPass = sync.OnceValue(func() string { return Token(18) })

// SupportPlan is what this station gives.
func (e *Engine) SupportPlan() *model.SupportPlan {
	return e.support.plan.get(time.Hour, func() (*model.SupportPlan, error) {
		p := model.SupportPlan{StationID: e.id, Least: 500, Currency: "EUR", Days: 31, NoAds: true, Places: 3}
		if slices.Contains([]string{"", "en"}, e.app.Settings().Locale) {
			p.Currency = "USD"
		}
		return &p, e.app.DB.Where("station_id = ?", e.id).Limit(1).Find(&p).Error
	})
}

// SupportChanged forgets what is known of the addresses.
func (e *Engine) SupportChanged() {
	e.support.plan.forget()
	e.support.list.forget()
	e.app.Bus.Publish(e.id, "supporters", nil, false)
}

// CleanCode takes a code as people write it.
func CleanCode(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(codeLetters, r) {
			return r
		}
		return -1
	}, strings.ToUpper(s))
	if len(s) != codeLong {
		return ""
	}
	return s
}

// SpacedCode is a code as people read it.
func SpacedCode(s string) string {
	if len(s) != codeLong {
		return s
	}
	return s[:4] + "-" + s[4:8] + "-" + s[8:]
}

func newCode() string {
	b := make([]byte, codeLong)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = codeLetters[int(b[i])%len(codeLetters)] // 32 of them: each is as likely as the others
	}
	return string(b)
}

// SupporterOf finds who a code belongs to. nil: nobody, or the station took it back.
func (e *Engine) SupporterOf(code string) *model.Supporter {
	if code = CleanCode(code); code == "" || !e.SupportPlan().IsEnabled {
		return nil
	}
	s := e.support.list.get(time.Minute, func() (map[string]*model.Supporter, error) {
		var l []*model.Supporter
		err := e.app.DB.Where("station_id = ? AND NOT is_off", e.id).Find(&l).Error
		out := make(map[string]*model.Supporter, len(l))
		for _, x := range l {
			if !vault.Locked(x.Code) {
				out[x.Code] = x
			}
		}
		return out, err
	})[code]
	return s
}

// Lasts tells whether an address still gives something more.
func Lasts(s *model.Supporter) bool { return s.Until == nil || time.Now().Before(*s.Until) }

// pass reads a code. nil: it opens nothing.
func (e *Engine) pass(code string) *Pass {
	if code == "" {
		return nil
	}
	if code == ownPass() {
		return &Pass{Good: true}
	}
	if s := e.SupporterOf(code); s != nil {
		return &Pass{s.ID, Lasts(s)}
	}
	return nil
}

// mark is how the listeners of a pass are told apart from the others. Empty: they are like the others.
func (p *Pass) mark() string {
	if p == nil || !p.Good || p.ID == 0 {
		return ""
	}
	return passMark + utoa(p.ID)
}

// passMount is what a personal address plays.
func (e *Engine) passMount(p *Pass) *model.Mount {
	if p.Good {
		for _, m := range e.Mounts() {
			if m.OnlySupporters {
				return &m
			}
		}
	}
	return e.Mount("")
}

// SupportURL is the address of somebody.
func (e *Engine) SupportURL(s *model.Supporter) string {
	return e.app.URL("/listen/" + e.st.Load().ShortName + "/" + s.Code)
}

// Ways are the streams somebody can choose from on the page.
func (e *Engine) Ways() []MountView {
	out := []MountView{}
	for _, m := range e.Mounts() {
		if m.OnlySupporters {
			st := e.st.Load()
			out = append(out, MountView{m.ID, cmp.Or(m.DisplayName, m.Name), e.app.URL("/listen/" + st.ShortName + "/" + m.Name), m.Format, m.Bitrate, false, 0, "mount"})
		}
	}
	return out
}

// passUsed is called when somebody begins to listen with a code. An address that plays in many places at once was given around.
func (e *Engine) passUsed(c *stream.Client) {
	id, err := strconv.ParseUint(strings.TrimPrefix(c.Pass, passMark), 10, 64)
	if c.Pass == "" || err != nil {
		return
	}
	now := time.Now()
	e.support.seen.Store(now.Unix())
	places := map[string]bool{NetOf(c.IP): true}
	for _, x := range e.app.Hub.Clients(e.id) {
		if x.Pass == c.Pass {
			places[NetOf(x.IP)] = true
		}
	}
	n, most := len(places), e.SupportPlan().Places
	e.app.DB.Exec(`UPDATE supporters SET seen_at = ?, most = GREATEST(most, ?) WHERE id = ? AND station_id = ?`, now, n, id, e.id)
	if most <= 0 || n <= most {
		return
	}
	r := e.app.DB.Exec(`UPDATE supporters SET crowd_at = ? WHERE id = ? AND station_id = ? AND (crowd_at IS NULL OR crowd_at < ?)`, now, id, e.id, now.Add(-crowdAgain))
	if r.Error != nil || r.RowsAffected == 0 {
		return
	}
	s, err := first[model.Supporter](e.app, uint(id))
	if err != nil {
		return
	}
	e.app.Bus.Publish(e.id, "supporters", nil, false)
	e.app.Tell(e.id, "profile", func(lang string) string {
		return "👥 " + e.Station().Name + ": " + i18n.T(lang, "an_address_plays_in_many_places", "name", cmp.Or(s.Name, SpacedCode(s.Code)), "n", n)
	})
}

// supported tells whether somebody who hears no ads is listening, or was a moment ago.
func (e *Engine) supported() bool {
	p := e.SupportPlan()
	return p.IsEnabled && p.NoAds && (time.Since(time.Unix(e.support.seen.Load(), 0)) < passRecent ||
		slices.ContainsFunc(e.app.Hub.Clients(e.id), func(c *stream.Client) bool { return c.Pass != "" }))
}

// instead prepares some music as long as an ad, for who hears none. The piece of the last ad goes on, if it was a moment ago.
func (e *Engine) instead(ctx context.Context, long int64) (*model.Media, map[string][][]byte, error) {
	s, need := &e.support, e.hz().Sec(long)+1
	s.mu.Lock()
	defer s.mu.Unlock()
	m := (*model.Media)(nil)
	if s.media > 0 && time.Since(s.till) < passRecent {
		if x, err := first[model.Media](e.app, s.media); err == nil {
			if _, out := cues(x, e.Station().Broadcast); out-s.at >= need {
				m = x
			}
		}
	}
	if m == nil {
		var x model.Media
		q := e.app.DB.Where(`storage_id = ? AND length >= ? AND id IN (SELECT pm.media_id FROM playlist_media pm JOIN playlists p ON p.id = pm.playlist_id
			WHERE p.station_id = ? AND CASE WHEN ? > 0 THEN p.id = ? ELSE coalesce(p.season_on, p.is_enabled) AND NOT p.is_jingle AND p.source = 'songs' END)`, e.st.Load().MediaStorageID, need+2, e.id, e.SupportPlan().PlaylistID, e.SupportPlan().PlaylistID)
		if err := q.Order("random()").First(&x).Error; err != nil {
			return nil, nil, errors.New("there is no track to play in its place")
		}
		in, _ := cues(&x, e.Station().Broadcast)
		m, s.media, s.at = &x, x.ID, in
	}
	from := s.at
	out, err := e.versionSounds(ctx, m.ID, long, from, e.localQualities())
	if err != nil {
		s.media = 0
		return nil, nil, err
	}
	s.at, s.till = from+e.hz().Sec(long), time.Now()
	return m, out, nil
}

// songPart cuts some samples out of a track, with soft ends.
func songPart(ctx context.Context, file string, from float64, long int64, hz stream.Hz) ([]byte, error) {
	sec := hz.Sec(long)
	n := func(f float64) string { return strconv.FormatFloat(f, 'f', 3, 64) }
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-ss", n(from), "-t", n(sec), "-i", file, "-vn", "-map", "0:a:0",
		"-af", "aresample="+hz.String()+",afade=t=in:d=0.4,afade=t=out:st="+n(max(sec-1.2, 0))+":d=1.1", "-f", "s16le", "-ar", hz.String(), "-ac", "2", "pipe:1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	if b = b[:len(b)/4*4]; len(b) < hz.Num()*4/2 {
		return nil, errors.New("there is no sound in the track")
	}
	return b, nil
}

// ---------------------------------------------------------------- who gave

// CheckSupporter puts in order what somebody wrote about a person.
func CheckSupporter(s *model.Supporter) error {
	s.Name = Clip(OneLine(s.Name), 60)
	if s.Email = strings.TrimSpace(s.Email); s.Email != "" {
		at, err := mail.ParseAddress(s.Email)
		if err != nil {
			return i18n.Err("invalid_email_address_address", "address", s.Email)
		}
		s.Email = at.Address
	}
	return nil
}

// reward gives an address to who gave enough, or makes the one they have last longer.
func (e *Engine) reward(g *model.Gift, email string) {
	p := e.SupportPlan()
	if !p.IsEnabled || g.Amount < p.Least || g.Currency != p.Currency {
		return
	}
	e.support.give.Lock()
	defer e.support.give.Unlock()
	db := e.app.DB
	s := model.Supporter{StationID: e.id, Name: g.Name, Email: email}
	if CheckSupporter(&s) != nil { // an address that does not work is like none
		s.Email = ""
	}
	if s.Email != "" {
		db.Where("station_id = ? AND lower(email) = lower(?)", e.id, s.Email).Order("id").Limit(1).Find(&s)
	}
	from := time.Now()
	if s.Until != nil && s.Until.After(from) {
		from = *s.Until
	}
	if s.ID == 0 || s.Until != nil {
		s.Until = new(from.AddDate(0, 0, max(p.Days, 1)))
	}
	s.Name = cmp.Or(s.Name, g.Name)
	if err := e.SaveSupporter(&s, false); err != nil {
		slog.Error("who gave something did not get an address", "station", e.id, "err", err)
		return
	}
	g.SupporterID = s.ID
	db.Model(g).Update("supporter_id", s.ID)
	e.MailSupporter(&s)
}

// SaveSupporter writes somebody down. renew: with a new address, and the one before stops working.
func (e *Engine) SaveSupporter(s *model.Supporter, renew bool) error {
	old := s.Hash
	if s.Code == "" || renew || vault.Locked(s.Code) {
		s.Code = newCode()
		s.Hash, s.CrowdAt, s.Most, s.MailedAt, s.MailError = HashToken(s.Code), nil, 0, nil, ""
	}
	if err := e.app.DB.Save(s).Error; err != nil {
		return err
	}
	e.SupportChanged()
	if old != "" && old != s.Hash || s.IsOff {
		e.dropPass(s.ID)
	}
	return nil
}

// dropPass sends away who is listening with an address that does not work any more.
func (e *Engine) dropPass(id uint) {
	mark := (&Pass{ID: id, Good: true}).mark()
	for _, c := range e.app.Hub.Clients(e.id) {
		if c.Pass == mark {
			c.Kick()
		}
	}
}

// DropSupporter forgets somebody.
func (e *Engine) DropSupporter(s *model.Supporter) error {
	if err := e.app.DB.Delete(s).Error; err != nil {
		return err
	}
	e.app.DB.Model(&model.Gift{}).Where("supporter_id = ?", s.ID).Update("supporter_id", 0)
	e.SupportChanged()
	e.dropPass(s.ID)
	return nil
}

// FindSupporter looks for who made a payment: only who made it knows its number. The service may tell about it a little later.
func (e *Engine) FindSupporter(ref string) *model.Supporter {
	if ref = strings.TrimSpace(ref); len(ref) < refLeast || len(ref) > 200 || !e.SupportPlan().IsEnabled {
		return nil
	}
	var s model.Supporter
	if e.app.DB.Where("station_id = ? AND NOT is_off AND id IN (SELECT supporter_id FROM gifts WHERE station_id = ? AND (ref = ? OR receipt = ?))", e.id, e.id, ref, ref).Limit(1).Find(&s).RowsAffected == 0 || vault.Locked(s.Code) {
		return nil
	}
	return &s
}

// RemindSupporter writes to somebody their address again. Nobody is told whether they are there.
func (e *Engine) RemindSupporter(email string) {
	var s model.Supporter
	if email = strings.TrimSpace(email); email != "" && e.SupportPlan().IsEnabled && e.app.DB.Where("station_id = ? AND NOT is_off AND lower(email) = lower(?)", e.id, email).Limit(1).Find(&s).RowsAffected > 0 {
		e.MailSupporter(&s)
	}
}

// SupportPage is the page of the station, with the code in the part of the address that browsers keep for themselves.
func (e *Engine) SupportPage(s *model.Supporter) string {
	return e.app.URL("/" + e.st.Load().ShortName + "#code=" + s.Code)
}

// MailSupporter sends the address, when there is somebody to send it to. It returns at once.
func (e *Engine) MailSupporter(s *model.Supporter) {
	a := e.app
	if s.Email == "" || !a.MailReady() || vault.Locked(s.Code) {
		return
	}
	x := *s
	go func() {
		lang, name := a.Settings().Locale, e.Station().Name
		lines := []string{i18n.T(lang, "your_code_is", "code", SpacedCode(x.Code))}
		if x.Until != nil {
			lines = append(lines, i18n.T(lang, "it_is_good_until", "day", letterDay(lang, x.Until.In(e.Loc()))))
		}
		if e.SupportPlan().NoAds {
			lines = append(lines, i18n.T(lang, "you_hear_music_instead_of_ads"))
		}
		if u := e.SupportURL(&x); strings.HasPrefix(u, "http") {
			lines = append(lines, i18n.T(lang, "for_a_radio_or_an_app_use", "address", u))
		}
		lines = append(lines, i18n.T(lang, "it_is_only_yours"))
		err := e.mailMonth(x.Email, lang, i18n.T(lang, "thank_you_from_station", "station", name), lines, i18n.T(lang, "listen_with_your_code"), e.SupportPage(&x), i18n.T(lang, "why_this_mail_supporter", "station", name))
		up := map[string]any{"mailed_at": time.Now(), "mail_error": ""}
		if err != nil {
			slog.Warn("the address of a supporter did not leave", "supporter", x.ID, "err", err)
			up = map[string]any{"mail_error": i18n.Pack(err)}
		}
		a.DB.Model(&model.Supporter{}).Where("id = ? AND hash = ?", x.ID, x.Hash).Updates(up)
		a.Bus.Publish(e.id, "supporters", nil, false)
	}()
}

// letterDay writes "December 13, 2026" the way a language does.
func letterDay(lang string, t time.Time) string {
	return i18n.T(lang, "month_and_year", "month", i18n.T(lang, dayNames[t.Month()-1], "day", t.Day()), "year", t.Year())
}
