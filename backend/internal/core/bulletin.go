package core

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/letter"
	"openregia/internal/model"
	"openregia/internal/schedule"
	"openregia/internal/vault"
)

// The weekly letter. It is written a day before it leaves, so that somebody can correct it. Only who confirmed from a message gets
// it, one mail at a time. Each mail is written down before it goes: after a restart nobody gets it twice, and at most one misses it.

const (
	bulletinEarly = 24 * time.Hour // before it leaves, it can be read and corrected
	bulletinLate  = 48 * time.Hour // later than this it is old news
	bulletinWait  = 7 * 24 * time.Hour
	bulletinAgain = 3  // messages to confirm, at most
	bulletinTries = 4  // for one letter
	bulletinAside = 12 // failures one after the other: three letters
	bulletinRow   = 5  // when so many are refused one after the other, it is not about them
)

// BulletinParts is what can be in a letter, in its order.
var BulletinParts = []string{"events", "episodes", "shows", "chart"}

// BulletinPlan is how the letter is set up.
func (a *App) BulletinPlan(station uint) *model.BulletinPlan {
	p := model.BulletinPlan{StationID: station, Day: 5, Hour: 10, Parts: slices.Clone(BulletinParts), Pace: 20}
	a.DB.Where("station_id = ?", station).Limit(1).Find(&p)
	return &p
}

// BulletinOn tells whether people can ask for the letter. Without an address of its own and a mail server nobody could confirm.
func (a *App) BulletinOn(station uint) bool {
	return a.MailReady() && a.Settings().BaseURL != "" && slices.ContainsFunc(a.bulletinPlans(), func(p model.BulletinPlan) bool { return p.StationID == station })
}

func (a *App) bulletinPlans() []model.BulletinPlan {
	return a.letters.get(time.Hour, func() (l []model.BulletinPlan, err error) {
		return l, a.DB.Where("is_enabled").Order("station_id").Find(&l).Error
	})
}

// SaveBulletin keeps how the letter is set up. A letter that is waiting moves to the new day.
func (e *Engine) SaveBulletin(p *model.BulletinPlan) error {
	if p.Day < 1 || p.Day > 7 || p.Hour < 0 || p.Hour > 23 {
		return i18n.Err("this_time_is_not_valid")
	}
	if p.Pace < 1 || p.Pace > 300 {
		return i18n.Err("choose_from_1_to_300_emails_a_minute")
	}
	p.Parts = slices.DeleteFunc(slices.Clone(BulletinParts), func(x string) bool { return !slices.Contains(p.Parts, x) })
	p.Words = Clip(strings.TrimSpace(p.Words), 2000)
	if p.IsEnabled {
		if !e.app.MailReady() {
			return i18n.Err("first_set_up_the_email_server")
		}
		if e.app.Settings().BaseURL == "" {
			return i18n.Err("first_write_the_public_address")
		}
	}
	defer e.app.letters.forget()
	if err := e.app.DB.Save(p).Error; err != nil {
		return err
	}
	due := bulletinDue(time.Now().In(e.Loc()), p)
	q := e.app.DB.Where("station_id = ? AND state IN ('draft', 'ready')", e.id)
	if !p.IsEnabled {
		if err := e.app.DB.Model(&model.BulletinIssue{}).Where("station_id = ? AND state = 'sending'", e.id).Update("state", "stopped").Error; err != nil {
			return err
		}
		if err := e.app.DB.Where("station_id = ? AND state = 'waiting'", e.id).Delete(&model.BulletinReader{}).Error; err != nil { // nobody would forget them later
			return err
		}
		return q.Delete(&model.BulletinIssue{}).Error
	}
	return q.Where("day <> ?", due.Format("2006-01-02")).Delete(&model.BulletinIssue{}).Error
}

// bulletinDue is when the next letter leaves, or the one that should have left a little while ago.
func bulletinDue(now time.Time, p *model.BulletinPlan) time.Time {
	for d := -2; ; d++ {
		t := time.Date(now.Year(), now.Month(), now.Day()+d, p.Hour, 0, 0, 0, now.Location())
		if schedule.Weekday(t) == p.Day && now.Before(t.Add(bulletinLate)) {
			return t
		}
	}
}

// NextBulletin is when the next letter leaves.
func (e *Engine) NextBulletin(p *model.BulletinPlan) time.Time {
	now := time.Now().In(e.Loc())
	due := bulletinDue(now, p)
	if !due.After(now) {
		due = due.AddDate(0, 0, 7)
	}
	return due
}

// writeBulletin puts together what is new: what happened in the last week, and what comes in the next one.
func (e *Engine) writeBulletin(p *model.BulletinPlan, due time.Time) (*model.BulletinIssue, error) {
	db, st, lang := e.app.DB, e.Station(), cmp.Or(e.app.Settings().Locale, "en")
	word := func(id string, args ...any) string { return i18n.T(lang, id, args...) }
	b := &model.BulletinIssue{StationID: e.id, Day: due.Format("2006-01-02"), DueAt: due, State: "draft", Words: p.Words, Title: word("the_week_of_station", "station", st.Name), Parts: []model.BulletinPart{}, CreatedAt: time.Now()}
	home := "/" + st.ShortName
	when := func(t time.Time) string {
		t = t.In(e.Loc())
		return word("day_at_time", "day", word(weekNames[schedule.Weekday(t)-1])+" "+word(dayNames[t.Month()-1], "day", t.Day()), "time", t.Format("15:04"))
	}
	add := func(x model.BulletinPart) {
		if len(x.Items) > 0 {
			b.Parts = append(b.Parts, x)
		}
	}
	for _, k := range p.Parts {
		switch k {
		case "events":
			var l []model.Event
			if err := db.Where("station_id = ? AND is_enabled AND NOT canceled AND starts_at >= ? AND starts_at < ?", e.id, due, due.AddDate(0, 0, 21)).Order("starts_at, id").Limit(8).Find(&l).Error; err != nil {
				return nil, err
			}
			x := model.BulletinPart{Kind: k, Title: word("bulletin_events"), Link: home, Open: word("go_to_the_page")}
			for _, v := range l {
				x.Items = append(x.Items, model.BulletinItem{Title: v.Title, Text: strings.Join(slices.DeleteFunc([]string{when(v.StartsAt), v.Place}, func(s string) bool { return s == "" }), ", "), Link: home + "/event/" + utoa(v.ID)})
			}
			add(x)
		case "episodes":
			var l []model.Episode
			if err := db.Preload("Podcast").Where(`podcast_id IN (SELECT id FROM podcasts WHERE station_id = ? AND is_enabled) AND coalesce(publish_at, created_at) > ? AND coalesce(publish_at, created_at) <= ?`, e.id, due.AddDate(0, 0, -7), due).
				Order("coalesce(publish_at, created_at) DESC, id DESC").Limit(10).Find(&l).Error; err != nil {
				return nil, err
			}
			x := model.BulletinPart{Kind: k, Title: word("bulletin_episodes")}
			for _, v := range l {
				x.Items = append(x.Items, model.BulletinItem{Title: v.Title, Text: v.Podcast.Title, Link: home + "/podcast/" + utoa(v.PodcastID)})
			}
			add(x)
		case "shows":
			var l []model.Show
			if err := db.Where("station_id = ? AND is_enabled", e.id).Order("id").Find(&l).Error; err != nil {
				return nil, err
			}
			type coming struct {
				at   time.Time
				item model.BulletinItem
			}
			var next []coming
			for i := range l {
				if s := schedule.Between(e.app.ShowTimes(&l[i]), due, due.AddDate(0, 0, 7)); len(s) > 0 {
					text := when(s[0].Start)
					if len(s) > 1 {
						text += ", " + i18n.Plural(lang, float64(len(s)-1), "and_n_more_times", "n", len(s)-1)
					}
					next = append(next, coming{s[0].Start, model.BulletinItem{Title: l[i].Name, Text: text, Link: home + "/show/" + utoa(l[i].ID)}})
				}
			}
			slices.SortStableFunc(next, func(a, b coming) int { return a.at.Compare(b.at) })
			x := model.BulletinPart{Kind: k, Title: word("bulletin_shows"), Link: home + "/schedule", Open: word("the_whole_schedule")}
			for _, n := range next[:min(len(next), 10)] {
				x.Items = append(x.Items, n.item)
			}
			add(x)
		case "chart":
			w := e.LastChart()
			if !st.Chart.Enabled || w == nil || w.MadeAt.Before(due.AddDate(0, 0, -8)) {
				continue
			}
			x := model.BulletinPart{Kind: k, Title: word("bulletin_chart"), Link: home, Open: word("the_whole_chart")}
			for _, r := range w.Rows[:min(len(w.Rows), 10)] {
				was := word("new_this_week")
				if r.Was > 0 {
					was = word("it_was_at_number", "n", r.Was)
				}
				x.Items = append(x.Items, model.BulletinItem{Title: fmt.Sprintf("%d. %s", r.Place, r.Title), Text: strings.TrimPrefix(r.Artist+", "+was, ", ")})
			}
			add(x)
		}
	}
	return b, nil
}

// BulletinAgain writes a letter that is waiting from scratch.
func (e *Engine) BulletinAgain(b *model.BulletinIssue) error {
	n, err := e.writeBulletin(e.app.BulletinPlan(e.id), b.DueAt.In(e.Loc()))
	if err != nil {
		return err
	}
	if len(n.Parts) == 0 {
		return i18n.Err("nothing_new_for_the_letter")
	}
	n.ID = b.ID
	*b = *n
	return e.app.DB.Save(b).Error
}

// BulletinNow writes the next letter before its time.
func (e *Engine) BulletinNow() (*model.BulletinIssue, error) {
	p := e.app.BulletinPlan(e.id)
	if !p.IsEnabled {
		return nil, i18n.Err("first_turn_on_the_letter")
	}
	due := e.NextBulletin(p)
	b := &model.BulletinIssue{}
	if err := e.app.DB.Where("station_id = ? AND day = ?", e.id, due.Format("2006-01-02")).Limit(1).Find(b).Error; err != nil {
		return nil, err
	}
	if b.ID != 0 && b.State != "skipped" {
		return b, nil
	}
	b.DueAt = due
	return b, e.BulletinAgain(b)
}

// Bulletins writes the letters that are near, and begins to send those whose time has come. Every minute.
func (a *App) Bulletins() {
	plans := a.bulletinPlans()
	for i := range plans {
		p := &plans[i]
		e := a.Engine(p.StationID)
		if !e.st.Load().IsEnabled {
			continue
		}
		if err := e.tendBulletin(p, time.Now().In(e.Loc())); err != nil {
			slog.Error("the weekly letter", "station", e.id, "err", err)
		}
		if e.mailing.TryLock() { // a long list takes hours: the other stations do not wait for it
			go func() {
				defer e.mailing.Unlock()
				e.sendBulletin(p)
			}()
		}
	}
}

func (e *Engine) tendBulletin(p *model.BulletinPlan, now time.Time) error {
	db, due := e.app.DB, bulletinDue(now, p)
	var b model.BulletinIssue
	if err := db.Where("station_id = ? AND day = ?", e.id, due.Format("2006-01-02")).Limit(1).Find(&b).Error; err != nil {
		return err
	}
	early := due.Add(-bulletinEarly)
	if b.ID == 0 || b.State == "draft" && !b.Edited && b.CreatedAt.Before(early) { // one asked for days before has not the last news
		if now.Before(early) || now.After(due) { // nobody could read it before it leaves
			return nil
		}
		x, err := e.writeBulletin(p, due)
		if err != nil {
			return err
		}
		if len(x.Parts) == 0 { // an empty letter is worse than none
			x.State = "skipped"
		}
		x.ID = b.ID
		if err := db.Save(x).Error; err != nil || x.State == "skipped" {
			return err
		}
		// What was never answered is old now.
		if err := db.Model(&model.BulletinIssue{}).Where("station_id = ? AND id <> ? AND state IN ('draft', 'ready')", e.id, x.ID).Update("state", "skipped").Error; err != nil {
			return err
		}
		e.app.Bus.Publish(e.id, "bulletin", map[string]bool{}, false)
		page := e.app.URL("/station/" + e.Station().UUID + "/letter")
		e.app.Tell(e.id, "profile", func(lang string) string {
			id := i18n.Key("the_letter_waits_for_your_yes")
			if p.Auto {
				id = i18n.Key("the_letter_leaves_by_itself")
			}
			return "✉️ " + i18n.T(lang, id, "day", letterDay(lang, due), "time", due.Format("15:04")) + "\n\n" + page
		})
		return nil
	}
	if !now.Before(due) && (b.State == "ready" || b.State == "draft" && p.Auto) {
		return e.StartBulletin(&b)
	}
	return nil
}

// StartBulletin begins to send a letter: the first mails leave within a minute.
func (e *Engine) StartBulletin(b *model.BulletinIssue) error {
	r := e.app.DB.Model(b).Where("state IN ('draft', 'ready')").Updates(map[string]any{"state": "sending", "started_at": time.Now()})
	if r.Error == nil && r.RowsAffected == 0 {
		return i18n.Err("this_letter_already_left")
	}
	return r.Error
}

// sendBulletin sends the letter of a station to who has not had it yet, slowly.
func (e *Engine) sendBulletin(p *model.BulletinPlan) {
	a := e.app
	var b model.BulletinIssue
	if a.DB.Where("station_id = ? AND state = 'sending'", e.id).Order("id").Limit(1).Find(&b).Error != nil || b.ID == 0 {
		return
	}
	gap := time.Minute / time.Duration(max(p.Pace, 1))
	left := `station_id = ? AND state = 'on' AND last_issue < ? AND confirmed_at <= ?`
	for a.ctx.Err() == nil && !a.Passive() {
		if time.Since(*b.StartedAt) > bulletinLate {
			r := a.DB.Model(&model.BulletinReader{}).Where(left, e.id, b.ID, b.StartedAt).Update("retry_at", nil)
			a.DB.Model(&b).Updates(map[string]any{"state": "sent", "sent_at": time.Now(), "failed": gorm.Expr("failed + ?", r.RowsAffected)})
			return
		}
		var r model.BulletinReader
		if err := a.DB.Where(left+" AND (retry_at IS NULL OR retry_at <= now())", e.id, b.ID, b.StartedAt).Order("fails, id").Limit(1).Find(&r).Error; err != nil {
			return
		}
		if r.ID == 0 {
			var n int64
			if a.DB.Model(&model.BulletinReader{}).Where(left, e.id, b.ID, b.StartedAt).Count(&n).Error == nil && n == 0 {
				a.DB.Model(&b).Updates(map[string]any{"state": "sent", "sent_at": time.Now(), "error": ""})
				a.Bus.Publish(e.id, "bulletin", map[string]bool{}, false)
			}
			return // the others are for later
		}
		var now model.BulletinIssue // somebody may have stopped it
		if a.DB.Select("state").Where("id = ?", b.ID).Limit(1).Find(&now).Error != nil || now.State != "sending" {
			return
		}
		began := time.Now()
		if !e.sendOne(&b, &r) {
			return
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(gap - time.Since(began)):
		}
	}
}

// sendOne sends a letter to a reader. false: nothing can leave now, and it tries again in a minute, beginning from somebody else.
func (e *Engine) sendOne(b *model.BulletinIssue, r *model.BulletinReader) bool {
	db, before := e.app.DB, r.LastIssue
	if db.Model(r).Update("last_issue", b.ID).Error != nil {
		return false
	}
	err := e.mailBulletin(b, r)
	var no letter.Refused
	if err == nil {
		e.refusals = 0
		r.Fails, r.RetryAt, r.Error = 0, nil, ""
		db.Model(b).Updates(map[string]any{"sent": gorm.Expr("sent + 1"), "error": ""})
		return db.Select("Fails", "RetryAt", "Error").Updates(r).Error == nil
	}
	if errors.As(err, &no) {
		e.refusals++
		err = errors.Unwrap(no)
	}
	if !no.Gone && (errors.Unwrap(no) == nil || e.refusals >= bulletinRow) {
		r.LastIssue, r.RetryAt = before, new(time.Now().Add(10*time.Minute))
		db.Select("LastIssue", "RetryAt").Updates(r)
		db.Model(b).Update("error", i18n.Pack(err))
		return false
	}
	r.Fails++
	r.Error, r.RetryAt = i18n.Pack(err), nil
	switch n := r.Fails % bulletinTries; {
	case no.Gone || r.Fails >= bulletinAside:
		r.State = "aside"
	case n > 0: // many servers say no to who they do not know, and yes a little later
		r.LastIssue, r.RetryAt = before, new(time.Now().Add(15*time.Minute<<(2*(n-1))))
	}
	if r.LastIssue == b.ID {
		db.Model(b).Update("failed", gorm.Expr("failed + 1"))
	}
	return db.Select("State", "Fails", "RetryAt", "Error", "LastIssue").Updates(r).Error == nil
}

// ---------------------------------------------------------------- readers

// AskBulletin writes to somebody who would like the letter. The answer is the same whoever it is: it does not tell who reads it.
func (e *Engine) AskBulletin(address string) error {
	at, err := mail.ParseAddress(strings.TrimSpace(address))
	if err != nil || len(at.Address) > 200 {
		return i18n.Err("invalid_email_address_address", "address", Clip(address, 100))
	}
	r := model.BulletinReader{StationID: e.id, Email: strings.ToLower(at.Address)}
	db := e.app.DB
	if err := db.Where("station_id = ? AND email = ?", e.id, r.Email).Limit(1).Find(&r).Error; err != nil {
		return err
	}
	if r.State == "on" || r.State == "waiting" && (r.Asked >= bulletinAgain || time.Since(r.AskedAt) < 10*time.Minute) {
		return nil
	}
	if r.State != "waiting" {
		r.Key = Token(18)
		r.Hash, r.State, r.Asked, r.Fails, r.RetryAt, r.Error = HashToken(r.Key), "waiting", 0, 0, nil, ""
	}
	if vault.Locked(r.Key) {
		return i18n.Err("a_key_is_locked")
	}
	r.AskedAt = time.Now()
	r.Asked++
	if err := db.Save(&r).Error; err != nil {
		return err
	}
	go func() {
		if err := e.mailConfirm(&r); err != nil {
			if no, ok := errors.AsType[letter.Refused](err); ok {
				err = errors.Unwrap(no)
			}
			db.Model(&r).Update("error", i18n.Pack(err))
		}
	}()
	return nil
}

// BulletinReader finds who a link belongs to, or nil.
func (e *Engine) BulletinReader(key string) *model.BulletinReader {
	var r model.BulletinReader
	if key == "" || e.app.DB.Where("station_id = ? AND hash = ?", e.id, HashToken(key)).Limit(1).Find(&r).RowsAffected == 0 {
		return nil
	}
	return &r
}

// ConfirmBulletin begins to send the letter to somebody.
func (e *Engine) ConfirmBulletin(r *model.BulletinReader) error {
	if r.State == "on" {
		return nil
	}
	now := time.Now()
	r.State, r.Fails, r.RetryAt, r.Error, r.ConfirmedAt = "on", 0, nil, "", &now
	e.app.Bus.Publish(e.id, "bulletin", map[string]bool{}, false)
	return e.app.DB.Save(r).Error
}

// DropReader forgets somebody: nothing of them is left.
func (e *Engine) DropReader(r *model.BulletinReader) error {
	e.app.Bus.Publish(e.id, "bulletin", map[string]bool{}, false)
	return e.app.DB.Delete(r).Error
}

// tendReaders forgets who never confirmed. Every hour.
func (a *App) tendReaders() {
	if len(a.bulletinPlans()) > 0 {
		a.DB.Where("state = 'waiting' AND asked_at < ?", time.Now().Add(-bulletinWait)).Delete(&model.BulletinReader{})
	}
}

// ---------------------------------------------------------------- the mails

// LetterURL is the page where a reader says yes, and where they stop.
func (e *Engine) LetterURL(r *model.BulletinReader) string {
	return e.app.URL("/" + e.Station().ShortName + "/letter/" + r.Key)
}

func (e *Engine) mailConfirm(r *model.BulletinReader) error {
	lang, name := cmp.Or(e.app.Settings().Locale, "en"), e.Station().Name
	return e.mailMonth(r.Email, lang, i18n.T(lang, "do_you_want_the_letter_of_station", "station", name),
		[]string{i18n.T(lang, "somebody_wrote_this_address", "station", name), i18n.T(lang, "press_to_begin_to_receive_it")},
		i18n.T(lang, "yes_i_want_it"), e.LetterURL(r), i18n.T(lang, "if_it_was_not_you_do_nothing"))
}

var bulletinMail = template.Must(template.New("").Parse(`<!DOCTYPE html><html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>{{.Title}}</title></head><body style="margin:0;background:#f4f2ee;padding:24px 12px;font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;color:#1d1b18">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background:#ffffff;border-radius:12px"><tr><td style="padding:28px">
{{if .Logo}}<img src="{{.Logo}}" alt="" height="56" style="height:56px;width:auto;border-radius:8px;display:block;margin:0 0 16px">{{end}}<h1 style="font-size:24px;line-height:1.25;margin:0 0 16px">{{.Title}}</h1>
{{range .Words}}<p style="margin:0 0 12px;font-size:16px;line-height:1.5">{{.}}</p>
{{end}}{{range .Parts}}<h2 style="font-size:18px;line-height:1.3;margin:28px 0 8px">{{.Title}}</h2>
{{range .Items}}<p style="margin:0 0 10px;font-size:15px;line-height:1.45">{{if .Link}}<a href="{{.Link}}" style="color:#1d1b18;font-weight:600">{{.Title}}</a>{{else}}<strong>{{.Title}}</strong>{{end}}{{if .Text}}<br><span style="color:#5a554e">{{.Text}}</span>{{end}}</p>
{{end}}{{if .Link}}<p style="margin:0;font-size:15px"><a href="{{.Link}}" style="color:#1d1b18">{{.Open}}</a></p>{{end}}
{{end}}<p style="margin:28px 0 0"><a href="{{.Home}}" style="display:inline-block;background:#1d1b18;color:#ffffff;text-decoration:none;font-weight:600;padding:12px 20px;border-radius:8px">{{.Listen}}</a></p>
</td></tr></table><p style="max-width:560px;margin:16px auto 0;font-size:12px;line-height:1.5;color:#6a655d">{{.Why}} <a href="{{.Stop}}" style="color:#6a655d">{{.StopIt}}</a></p></td></tr></table></body></html>`))

// mailBulletin sends a letter to a reader.
func (e *Engine) mailBulletin(b *model.BulletinIssue, r *model.BulletinReader) error {
	if vault.Locked(r.Key) { // without their link they could not stop it
		return i18n.Err("a_key_is_locked")
	}
	a, st, lang := e.app, e.Station(), cmp.Or(e.app.Settings().Locale, "en")
	home, stop := a.URL("/"+st.ShortName), e.LetterURL(r)
	parts := make([]model.BulletinPart, len(b.Parts))
	var text strings.Builder
	text.WriteString(b.Title + "\n")
	if b.Words != "" {
		text.WriteString("\n" + b.Words + "\n")
	}
	full := func(p string) string {
		if p == "" {
			return ""
		}
		return a.URL(p)
	}
	for i, p := range b.Parts {
		p.Link, p.Items = full(p.Link), slices.Clone(p.Items)
		text.WriteString("\n" + p.Title + "\n")
		for j := range p.Items {
			x := &p.Items[j]
			x.Link = full(x.Link)
			text.WriteString("- " + strings.Join(slices.DeleteFunc([]string{x.Title, x.Text, x.Link}, func(s string) bool { return s == "" }), "\n  ") + "\n")
		}
		parts[i] = p
	}
	why, stopIt, listen := i18n.T(lang, "why_this_letter", "station", st.Name), i18n.T(lang, "stop_the_letter"), i18n.T(lang, "listen_to_name", "name", st.Name)
	fmt.Fprintf(&text, "\n%s:\n%s\n\n%s\n%s:\n%s\n", listen, home, why, stopIt, stop)
	d := map[string]any{"Lang": lang, "Title": b.Title, "Words": strings.FieldsFunc(b.Words, func(r rune) bool { return r == '\n' }), "Parts": parts, "Home": home, "Listen": listen, "Why": why, "Stop": stop, "StopIt": stopIt, "Logo": ""}
	if v := st.Branding.Logo; v != "" {
		d["Logo"] = a.URL("/api/public/" + st.ShortName + "/branding/logo?v=" + v)
	}
	var page bytes.Buffer
	if err := bulletinMail.Execute(&page, d); err != nil {
		return err
	}
	x := letter.Extra{Name: st.Name, Headers: [][2]string{{"Precedence", "bulk"}}}
	if out := a.URL("/api/public/" + st.ShortName + "/letter/" + r.Key + "/stop"); r.ID != 0 {
		x.Headers = append(x.Headers, [2]string{"List-Unsubscribe", "<" + out + ">"}, [2]string{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"})
	}
	return a.SendPage([]string{r.Email}, b.Title, text.String(), page.String(), x)
}

// TryBulletin sends a letter to who is looking at it. The link to stop leads nowhere.
func (e *Engine) TryBulletin(b *model.BulletinIssue, to string) error {
	return e.mailBulletin(b, &model.BulletinReader{Email: to, Key: "trial"})
}
