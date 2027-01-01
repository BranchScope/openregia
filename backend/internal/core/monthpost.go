package core

import (
	"bytes"
	"cmp"
	"errors"
	"html/template"
	"log/slog"
	"maps"
	"math"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// On the first morning of the month the page of the one that ended goes to who asked for it, and to the sponsors. Every
// destination is written down before anything leaves: it arrives once, also when the server was off at that moment or the mail
// did not work for a while.

const (
	monthAt    = 8  // in the morning, where the station is
	monthTries = 12 // about two days
)

// monthDue tells which month was the last to end, and when its page leaves.
func monthDue(now time.Time) (month string, due time.Time) {
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return first.AddDate(0, -1, 0).Format(monthForm), time.Date(now.Year(), now.Month(), 1, monthAt, 0, 0, 0, now.Location())
}

// retryAt is when to try again something that did not leave: after ten minutes, then later and later, up to five hours.
func retryAt(x *model.MonthSent) time.Time {
	if x.TriedAt == nil {
		return time.Time{}
	}
	return x.TriedAt.Add(10 * time.Minute << min(max(x.Tries-1, 0), 5))
}

func (a *App) MonthPost(station uint) *model.MonthPost {
	p := model.MonthPost{StationID: station, Mails: []string{}}
	a.DB.Where("station_id = ?", station).Limit(1).Find(&p)
	return &p
}

// SaveMonthPost changes who receives the page. A month that had to leave before it was turned on does not leave now.
func (e *Engine) SaveMonthPost(db *gorm.DB, in *model.MonthPost) error {
	mails := []string{}
	for _, m := range in.Mails {
		if m = strings.TrimSpace(m); m == "" {
			continue
		}
		at, err := mail.ParseAddress(m)
		if err != nil {
			return i18n.Err("invalid_email_address_address", "address", m)
		}
		if !slices.ContainsFunc(mails, func(x string) bool { return strings.EqualFold(x, at.Address) }) {
			mails = append(mails, at.Address)
		}
	}
	if len(mails) > 20 {
		return i18n.Err("too_many_addresses")
	}
	p := e.app.MonthPost(e.id)
	if in.Enabled && !p.Enabled {
		now := time.Now().In(e.Loc())
		if month, due := monthDue(now); !now.Before(due) {
			p.Last = month
		}
	}
	p.Enabled, p.Mails, p.Telegram, p.Locale = in.Enabled, mails, in.Telegram, in.Locale
	if p.Enabled && p.Key == "" {
		p.Key = Token(18)
		p.Hash = HashToken(p.Key)
	}
	defer e.app.monthly.forget()
	return db.Save(p).Error
}

// MonthLink makes a new private link to the months of a station, and the one before stops working. on false: no link at all.
func (a *App) MonthLink(station uint, on bool) error {
	p := a.MonthPost(station)
	if p.Key, p.Hash = "", ""; on {
		p.Key = Token(18)
		p.Hash = HashToken(p.Key)
	}
	return a.DB.Save(p).Error
}

func (a *App) MonthSponsor(c *model.Campaign) *model.MonthSponsor {
	s := model.MonthSponsor{CampaignID: c.ID, StationID: c.StationID}
	a.DB.Where("campaign_id = ?", c.ID).Limit(1).Find(&s)
	return &s
}

// SponsorMails chooses where the page of each sponsor goes. "": nowhere.
func (e *Engine) SponsorMails(db *gorm.DB, to map[uint]string) error {
	for id, mails := range to {
		if to[id] = ""; strings.TrimSpace(mails) != "" {
			at, err := mail.ParseAddress(strings.TrimSpace(mails))
			if err != nil {
				return i18n.Err("invalid_email_address_address", "address", mails)
			}
			to[id] = at.Address
		}
	}
	var l []model.Campaign
	if err := e.app.DB.Where("station_id = ? AND id IN ?", e.id, append(slices.Collect(maps.Keys(to)), 0)).Find(&l).Error; err != nil {
		return err
	}
	for i := range l {
		s := e.app.MonthSponsor(&l[i])
		if s.Mail == to[l[i].ID] {
			continue
		}
		s.Mail = to[l[i].ID]
		if err := db.Omit("Campaign").Save(s).Error; err != nil {
			return err
		}
	}
	return nil
}

// SponsorLink is MonthLink for a sponsor.
func (a *App) SponsorLink(c *model.Campaign, on bool) error {
	s := a.MonthSponsor(c)
	if s.Key, s.Hash = "", ""; on {
		s.Key = Token(18)
		s.Hash = HashToken(s.Key)
	}
	return a.DB.Omit("Campaign").Save(s).Error
}

// MonthKey finds who a private link is for: a sponsor, or the station when there is none.
func (a *App) MonthKey(station uint, key string) (c *model.Campaign, ok bool) {
	if key == "" {
		return nil, false
	}
	h := HashToken(key)
	var s model.MonthSponsor
	if a.DB.Preload("Campaign").Where("station_id = ? AND hash = ?", station, h).Limit(1).Find(&s).RowsAffected > 0 && s.Campaign != nil {
		return s.Campaign, true
	}
	return nil, a.DB.Where("station_id = ? AND hash = ?", station, h).Limit(1).Find(&model.MonthPost{}).RowsAffected > 0
}

// MonthURL is the address of a page with its key, or "" when there is no key.
func (e *Engine) MonthURL(key, month, lang string) string {
	if key == "" {
		return ""
	}
	u := e.app.URL("/" + e.st.Load().ShortName + "/month/" + key)
	if month != "" {
		u += "?m=" + month + "&lang=" + lang
	}
	return u
}

// PostMonths sends what has to leave. Every five minutes, and a minute after the start.
func (a *App) PostMonths() {
	defer caught("monthpost")
	a.posting.Lock()
	defer a.posting.Unlock()
	posts := a.monthly.get(time.Hour, func() (l []model.MonthPost, err error) {
		return l, a.DB.Where("enabled OR station_id IN (SELECT station_id FROM month_sents WHERE sent_at IS NULL AND tries < ?)", monthTries).Order("station_id").Find(&l).Error
	})
	for i := range posts {
		p := &posts[i]
		e := a.Engine(p.StationID)
		if !e.st.Load().IsEnabled {
			continue
		}
		now := time.Now().In(e.Loc())
		if month, due := monthDue(now); p.Enabled && p.Last != month && !now.Before(due) {
			if err := e.planMonth(month, false); err != nil {
				slog.Error("the month was not prepared", "station", e.id, "err", err)
				continue
			}
			p.Last = month
		}
		var l []model.MonthSent
		a.DB.Where("station_id = ? AND sent_at IS NULL AND tries < ?", e.id, monthTries).Order("id").Find(&l)
		for j := range l {
			if time.Now().After(retryAt(&l[j])) && a.ctx.Err() == nil {
				e.deliverMonth(&l[j])
			}
		}
	}
}

// SendMonth sends a month that is over again, or for the first time, to everybody.
func (e *Engine) SendMonth(month string) error {
	if _, _, over, err := monthSpan(month, time.Now().In(e.Loc())); err != nil {
		return err
	} else if !over {
		return i18n.Err("this_month_is_not_over")
	}
	if err := e.planMonth(month, true); err != nil {
		return err
	}
	e.app.monthly.forget()
	go e.app.PostMonths()
	return nil
}

// planMonth writes down who has to receive a month. again: also who already has it.
func (e *Engine) planMonth(month string, again bool) error {
	a, p := e.app, e.app.MonthPost(e.id)
	m, err := e.Month(month)
	if err != nil {
		return err
	}
	var l []model.MonthSent
	add := func(campaign uint, dest string) {
		l = append(l, model.MonthSent{StationID: e.id, Month: month, CampaignID: campaign, Dest: dest})
	}
	if m.Heard.Seconds > 0 || len(m.Tracks) > 0 { // a station that was off all the time has nothing to tell
		for _, to := range p.Mails {
			add(0, to)
		}
		if p.Telegram && a.TelegramBot().Token != "" {
			for _, c := range a.chatsOf(e.id, "reports") {
				add(0, "telegram "+strconv.Itoa(int(c.ID)))
			}
		}
		var sponsors []model.MonthSponsor
		if err := a.DB.Preload("Campaign").Where("station_id = ? AND mail <> ''", e.id).Order("campaign_id").Find(&sponsors).Error; err != nil {
			return err
		}
		for _, s := range sponsors {
			if s.Campaign != nil && slices.Contains(e.SponsorMonths(s.CampaignID), month) {
				if s.Key == "" {
					if err := a.SponsorLink(s.Campaign, true); err != nil {
						return err
					}
				}
				add(s.CampaignID, s.Mail)
			}
		}
	}
	if again && len(l) == 0 {
		return i18n.Err("nobody_to_send_the_month_to")
	}
	return a.DB.Transaction(func(tx *gorm.DB) error {
		if len(l) > 0 {
			twice := clause.OnConflict{DoNothing: true}
			if again {
				twice = clause.OnConflict{Columns: []clause.Column{{Name: "station_id"}, {Name: "month"}, {Name: "campaign_id"}, {Name: "dest"}}, DoUpdates: clause.AssignmentColumns([]string{"sent_at", "tries", "tried_at", "error"})}
			}
			if err := tx.Clauses(twice).Create(&l).Error; err != nil {
				return err
			}
		}
		if last, _ := monthDue(time.Now().In(e.Loc())); month != last { // an old one, sent by hand
			return nil
		}
		return tx.Model(&model.MonthPost{}).Where("station_id = ?", e.id).Update("last", month).Error
	})
}

// deliverMonth sends a page to one destination. It is marked as sent before it leaves: if the server stops in between,
// better once less than twice.
func (e *Engine) deliverMonth(x *model.MonthSent) {
	db, now := e.app.DB, time.Now()
	r := db.Model(&model.MonthSent{}).Where("id = ? AND sent_at IS NULL", x.ID).Updates(map[string]any{"sent_at": now, "tried_at": now, "tries": x.Tries + 1, "error": ""})
	if r.Error != nil || r.RowsAffected == 0 {
		return
	}
	err := e.writeMonth(x)
	switch {
	case err == nil:
		return
	case errors.Is(err, errNoPage), errors.Is(err, ErrTelegramGone): // whoever it was for is not there any more
		db.Delete(x)
		return
	}
	slog.Warn("the month did not leave", "station", e.id, "month", x.Month, "err", err)
	db.Model(&model.MonthSent{}).Where("id = ?", x.ID).Updates(map[string]any{"sent_at": nil, "error": i18n.Pack(err)})
}

var errNoPage = errors.New("nothing to send")

func (e *Engine) writeMonth(x *model.MonthSent) error {
	a, p := e.app, e.app.MonthPost(e.id)
	lang := cmp.Or(p.Locale, a.Settings().Locale)
	if id, ok := strings.CutPrefix(x.Dest, "telegram "); ok {
		n, _ := strconv.Atoi(id)
		chats := a.chatsOf(e.id, "reports")
		i := slices.IndexFunc(chats, func(c chat) bool { return c.ID == uint(n) })
		if i < 0 {
			return errNoPage
		}
		m, err := e.Month(x.Month)
		if err != nil {
			return err
		}
		c := chats[i]
		title, lines := e.monthWords(c.lang, m)
		text := "📅 " + title + "\n\n" + strings.Join(lines, "\n")
		if u := e.MonthURL(p.Key, x.Month, c.lang); strings.HasPrefix(u, "http") {
			text += "\n\n" + u
		}
		return a.writeTo(&c, text)
	}
	if x.CampaignID == 0 {
		m, err := e.Month(x.Month)
		if err != nil {
			return err
		}
		title, lines := e.monthWords(lang, m)
		return e.mailMonth(x.Dest, lang, title, lines, i18n.T(lang, "open_the_page_of_the_month"), e.MonthURL(p.Key, x.Month, lang), i18n.T(lang, "why_this_mail", "station", e.st.Load().Name))
	}
	var s model.MonthSponsor
	if a.DB.Preload("Campaign").Where("campaign_id = ? AND station_id = ?", x.CampaignID, e.id).Limit(1).Find(&s).RowsAffected == 0 || s.Campaign == nil || s.Mail != x.Dest {
		return errNoPage
	}
	m, err := e.SponsorMonth(s.Campaign, x.Month)
	if err != nil {
		return err
	}
	title, lines := e.sponsorWords(lang, m)
	return e.mailMonth(x.Dest, lang, title, lines, i18n.T(lang, "open_the_report"), e.MonthURL(s.Key, x.Month, lang), i18n.T(lang, "why_this_mail_sponsor", "station", e.st.Load().Name))
}

// ---------------------------------------------------------------- the words

var monthNames = i18n.Keys("january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december")

// The days too: many languages write the name of a month in another way next to a day.
var dayNames = i18n.Keys("day_in_january", "day_in_february", "day_in_march", "day_in_april", "day_in_may", "day_in_june", "day_in_july", "day_in_august", "day_in_september", "day_in_october", "day_in_november", "day_in_december")

// monthName writes "December 2026". With a day, "December 13".
func monthName(lang, month string, day int) string {
	t, err := time.Parse(monthForm, month)
	if err != nil {
		return month
	}
	if day > 0 {
		return i18n.T(lang, dayNames[t.Month()-1], "day", day)
	}
	return i18n.T(lang, "month_and_year", "month", i18n.T(lang, monthNames[t.Month()-1]), "year", t.Year())
}

// amount writes how many, with the plural of the language.
func amount(id, lang string, n float64) string {
	shown := math.Round(n)
	if n < 10 {
		shown = math.Round(n*10) / 10 // what figure writes
	}
	return i18n.Plural(lang, shown, id, "n", figure(lang, n))
}

// figure writes a number the way a language does: 12,345 or 12.345, and 1.5 or 1,5 below ten.
func figure(lang string, n float64) string {
	comma := i18n.DecimalComma(lang)
	if n < 10 && math.Round(n*10) != math.Round(n)*10 {
		s := strconv.FormatFloat(n, 'f', 1, 64)
		if comma {
			s = strings.Replace(s, ".", ",", 1)
		}
		return s
	}
	s := strconv.FormatFloat(math.Round(n), 'f', 0, 64)
	mark := ","
	if comma {
		mark = "."
	}
	for i := len(s) - 3; i > 0 && len(s) > 4; i -= 3 {
		s = s[:i] + mark + s[i:]
	}
	return s
}

// monthWords tells a month in a few lines, for a message.
func (e *Engine) monthWords(lang string, m *Month) (title string, lines []string) {
	note := func(id string, args ...any) { lines = append(lines, i18n.T(lang, id, args...)) }
	title = i18n.T(lang, "month_of_station", "month", monthName(lang, m.Month, 0), "station", e.st.Load().Name)
	lines = append(lines, amount("month_hours_listened", lang, m.Heard.Seconds/3600))
	if b := m.Before; b != nil {
		switch p := math.Round(b.Change * 100); {
		case p > 0:
			note("month_more_than", "n", figure(lang, p), "month", monthName(lang, b.Month, 0))
		case p < 0:
			note("month_less_than", "n", figure(lang, -p), "month", monthName(lang, b.Month, 0))
		default:
			note("month_same_as", "month", monthName(lang, b.Month, 0))
		}
	}
	switch {
	case m.Heard.People == 0:
	case m.Level == "full":
		lines = append(lines, amount("month_people", lang, float64(m.Heard.People)))
	default:
		lines = append(lines, amount("month_people_a_day", lang, float64(m.Heard.People)))
	}
	if m.Peak > 0 && m.PeakAt != nil {
		note("month_peak", "n", figure(lang, float64(m.Peak)), "day", monthName(lang, m.Month, m.PeakAt.In(e.Loc()).Day()))
	}
	if len(m.Shows) > 0 {
		note("month_first_show", "name", m.Shows[0].Name)
	}
	if len(m.Tracks) > 0 {
		note("month_first_track", "title", m.Tracks[0].Title, "artist", cmp.Or(m.Tracks[0].Artist, "?"))
	}
	if n := len(m.Tips); n > 0 {
		note("month_has_advice")
	}
	return title, lines
}

func (e *Engine) sponsorWords(lang string, m *SponsorMonth) (title string, lines []string) {
	title = i18n.T(lang, "month_of_sponsor", "name", m.Name, "month", monthName(lang, m.Month, 0), "station", e.st.Load().Name)
	lines = append(lines, amount("sponsor_plays", lang, float64(m.Plays)))
	if m.Contacts > 0 {
		lines = append(lines, amount("sponsor_contacts", lang, float64(m.Contacts)))
	}
	if m.People > 0 {
		lines = append(lines, amount("sponsor_people", lang, float64(m.People)))
	}
	return title, lines
}

// Colors written in the page, because programs for the mail ignore everything else.
var monthMail = template.Must(template.New("").Parse(`<!DOCTYPE html><html lang="{{.Lang}}"><body style="margin:0;background:#f4f2ee;padding:24px 12px;font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;color:#1d1b18">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;background:#ffffff;border-radius:12px"><tr><td style="padding:28px">
{{if .Logo}}<img src="{{.Logo}}" alt="" height="56" style="height:56px;width:auto;border-radius:8px;display:block;margin:0 0 16px">{{end}}<h1 style="font-size:20px;line-height:1.3;margin:0 0 16px">{{.Title}}</h1>
{{range $i, $l := .Lines}}<p style="margin:0 0 8px;font-size:{{if $i}}15px{{else}}22px;font-weight:700{{end}};line-height:1.45">{{$l}}</p>
{{end}}{{if .Link}}<p style="margin:24px 0 0"><a href="{{.Link}}" style="display:inline-block;background:#1d1b18;color:#ffffff;text-decoration:none;font-weight:600;padding:12px 20px;border-radius:8px">{{.Open}}</a></p>{{end}}
</td></tr></table><p style="max-width:520px;margin:16px auto 0;font-size:12px;line-height:1.5;color:#6a655d">{{.Why}}</p></td></tr></table></body></html>`))

func (e *Engine) mailMonth(to, lang, title string, lines []string, open, link, why string) error {
	if !strings.HasPrefix(link, "http") { // OpenRegia does not know its own address yet
		link = ""
	}
	st := e.Station()
	d := map[string]any{"Lang": lang, "Title": title, "Lines": lines, "Open": open, "Link": link, "Why": why, "Logo": ""}
	if v := st.Branding.Logo; v != "" && link != "" {
		d["Logo"] = e.app.URL("/api/public/" + st.ShortName + "/branding/logo?v=" + v)
	}
	var page bytes.Buffer
	if err := monthMail.Execute(&page, d); err != nil {
		return err
	}
	text := title + "\n\n" + strings.Join(lines, "\n")
	if link != "" {
		text += "\n\n" + open + ":\n" + link
	}
	return e.app.SendPage([]string{to}, title, text+"\n\n"+why+"\n", page.String())
}
