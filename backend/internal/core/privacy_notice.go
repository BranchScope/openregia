package core

import (
	"cmp"
	"database/sql"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The privacy notice of a station is written from what is turned on: each part says when it is needed and with which words. What only
// the station knows is asked in the panel. A new thing that is turned on adds its part by itself, and the station is told.

type noticeNow struct {
	a    *App
	st   *model.Station
	s    *Settings
	lang string
	in   struct{ Quizzes, Events, Phone, Lives, Gifts, Bots, Podcasts, Supporters, Letter, Artists, Venue bool }
}

type noticePart struct {
	ID    string
	Title string
	On    func(n *noticeNow) bool   // nil: always
	Say   func(n *noticeNow) string // a paragraph on each line
}

func texts(ids ...string) func(*noticeNow) string {
	return func(n *noticeNow) string {
		l := make([]string, len(ids))
		for i, id := range ids {
			l[i] = n.t(id)
		}
		return strings.Join(l, "\n")
	}
}

// base are the parts that are there whatever is turned on: nobody has to be told about them.
var noticeBase = []string{"who", "server", "basis", "device", "team", "rights"}

var noticeParts = []noticePart{
	{"who", i18n.Key("notice_who_title"), nil, func(n *noticeNow) string {
		p := n.st.Privacy
		out := n.t("notice_who") + "\n" + n.t("notice_who_write")
		if p.Officer != "" {
			out += "\n" + n.t("notice_officer")
		}
		return out
	}},
	{"server", i18n.Key("notice_server_title"), nil, texts(i18n.Key("notice_server"))},
	{"basis", i18n.Key("notice_basis_title"), nil, texts(i18n.Key("notice_basis"))},
	{"listening", i18n.Key("notice_listening_title"), nil, func(n *noticeNow) string {
		kept := "\n" + n.kept(n.s.ListenerDays)
		switch n.s.AnalyticsLevel {
		case "none":
			return n.t("notice_listening_none")
		case "anonymous":
			return n.t("notice_listening_anonymous") + kept
		}
		return n.t("notice_listening_full") + "\n" + n.t("notice_listening_why") + kept
	}},
	{"podcasts", i18n.Key("notice_podcasts_title"), func(n *noticeNow) bool { return n.in.Podcasts }, func(n *noticeNow) string {
		days := n.s.ListenerDays
		if n.s.AnalyticsLevel == "none" { // as in tendPlays
			days = 1
		}
		return n.t("notice_podcasts") + "\n" + n.kept(days)
	}},
	{"ads", i18n.Key("notice_ads_title"), func(n *noticeNow) bool { return n.st.LocalAds }, texts(i18n.Key("notice_ads"))},
	{"requests", i18n.Key("notice_requests_title"), func(n *noticeNow) bool { return n.st.EnableRequests }, func(n *noticeNow) string {
		out := n.t("notice_requests")
		if n.st.Dedications {
			out += "\n" + n.t("notice_dedications")
		}
		return out
	}},
	{"votes", i18n.Key("notice_votes_title"), func(n *noticeNow) bool { return n.st.EnableVotes || n.st.Audition.Enabled }, texts(i18n.Key("notice_votes"))},
	{"messages", i18n.Key("notice_messages_title"), func(n *noticeNow) bool { return n.st.EnableMessages || n.st.EnableVoiceMessages }, func(n *noticeNow) string {
		out := n.t("notice_messages")
		if n.st.EnableVoiceMessages {
			out += "\n" + n.t("notice_voices")
			if n.st.TranscribeMessages {
				out += " " + n.t("notice_written_down")
			}
		}
		return out
	}},
	{"hearts", i18n.Key("notice_hearts_title"), func(n *noticeNow) bool { return n.st.EnableHearts }, texts(i18n.Key("notice_hearts"), i18n.Key("notice_hearts_year"))},
	{"alerts", i18n.Key("notice_alerts_title"), func(n *noticeNow) bool { return n.st.EnablePublicPage }, texts(i18n.Key("notice_alerts"))},
	{"room", i18n.Key("notice_room_title"), func(n *noticeNow) bool { return n.st.Room.Enabled }, func(n *noticeNow) string {
		return n.t("notice_room") + "\n" + n.t("notice_kept", "time", i18n.Plural(n.lang, float64(n.st.Room.Keep), "n_hours", "n", n.st.Room.Keep))
	}},
	{"quizzes", i18n.Key("notice_quizzes_title"), func(n *noticeNow) bool { return n.in.Quizzes }, texts(i18n.Key("notice_quizzes"))},
	{"venue", i18n.Key("notice_venue_title"), func(n *noticeNow) bool { return n.in.Venue || n.a.Engine(n.st.ID).Venue() != nil }, texts(i18n.Key("notice_venue"))},
	{"events", i18n.Key("notice_events_title"), func(n *noticeNow) bool { return n.in.Events }, texts(i18n.Key("notice_events"))},
	{"guests", i18n.Key("notice_guests_title"), func(n *noticeNow) bool { return n.st.EnableStreamers }, func(n *noticeNow) string {
		out := n.t("notice_guests")
		if n.st.Broadcast.RecordStreams {
			out += "\n" + n.t("notice_recorded") + " " + n.kept(n.st.Broadcast.RecordingsKeepDays)
		}
		if n.st.Consent.On {
			out += "\n" + n.t("notice_consent")
		}
		if u := n.a.StunServer(); u != "" {
			_, host, _ := strings.Cut(u, ":")
			host, _, _ = strings.Cut(strings.TrimPrefix(host, "//"), ":")
			out += "\n" + n.t("notice_stun", "server", host)
		}
		return out
	}},
	{"archive", i18n.Key("notice_archive_title"), func(n *noticeNow) bool { return n.st.Archive.On }, func(n *noticeNow) string {
		return n.t("notice_archive") + "\n" + n.t("notice_archive_asks", "n", int(askKept.Hours()/24))
	}},
	{"artists", i18n.Key("notice_artists_title"), func(n *noticeNow) bool { return n.st.Submit.On || n.in.Artists }, texts(i18n.Key("notice_artists"))},
	{"phone", i18n.Key("notice_phone_title"), func(n *noticeNow) bool { return n.in.Phone }, texts(i18n.Key("notice_phone"))},
	{"comments", i18n.Key("notice_comments_title"), func(n *noticeNow) bool { return n.in.Lives }, texts(i18n.Key("notice_comments"))},
	{"gifts", i18n.Key("notice_gifts_title"), func(n *noticeNow) bool { return n.in.Gifts }, texts(i18n.Key("notice_gifts"))},
	{"supporters", i18n.Key("notice_supporters_title"), func(n *noticeNow) bool { return n.in.Supporters }, texts(i18n.Key("notice_supporters"))},
	{"letter", i18n.Key("notice_letter_title"), func(n *noticeNow) bool { return n.in.Letter }, texts(i18n.Key("notice_letter"))},
	{"alexa", i18n.Key("notice_alexa_title"), func(n *noticeNow) bool { return n.st.Alexa.Enabled }, texts(i18n.Key("notice_alexa"))},
	{"bots", i18n.Key("notice_bots_title"), func(n *noticeNow) bool { return n.in.Bots }, texts(i18n.Key("notice_bots"))},
	{"airlog", i18n.Key("notice_airlog_title"), func(n *noticeNow) bool { return n.st.AirLog.On }, func(n *noticeNow) string {
		return n.t("notice_airlog") + " " + n.kept(n.st.AirLog.Days)
	}},
	{"code", i18n.Key("notice_code_title"), func(n *noticeNow) bool { return n.st.Branding.PublicJS != "" }, func(n *noticeNow) string { return n.hole("code", n.st.Privacy.Code) }},
	{"device", i18n.Key("notice_device_title"), nil, func(n *noticeNow) string {
		out := n.t("notice_device")
		if n.st.Branding.PublicJS == "" { // otherwise only the station knows
			out += " " + n.t("notice_no_ads")
		}
		return out + " " + n.t("notice_device_delete")
	}},
	{"team", i18n.Key("notice_team_title"), nil, texts(i18n.Key("notice_team"))},
	{"backups", i18n.Key("notice_backups_title"), func(n *noticeNow) bool { return n.s.BackupEnabled || n.s.BackupContinuous }, texts(i18n.Key("notice_backups"))},
	{"rights", i18n.Key("notice_rights_title"), nil, texts(i18n.Key("notice_rights"), i18n.Key("notice_rights_find"), i18n.Key("notice_rights_authority"))},
}

// t translates a text of the notice with what the station wrote in it.
func (n *noticeNow) t(id string, more ...any) string {
	p := n.st.Privacy
	who := n.hole("who", p.Who)
	if p.Address != "" {
		who += ", " + p.Address
	}
	return i18n.T(n.lang, id, append([]any{"station", n.st.Name, "who", who, "email", n.hole("email", p.Email), "officer", p.Officer, "server", n.hole("server", p.Server)}, more...)...)
}

// hole marks what is missing: the panel shows it, and the notice cannot be opened to everybody until there is none.
func (n *noticeNow) hole(id, v string) string {
	if v = strings.TrimSpace(v); v == "" {
		return "⟦" + id + "⟧"
	}
	return v
}

var holes = regexp.MustCompile(`⟦(\w+)⟧`)

func (n *noticeNow) kept(days int) string {
	if days <= 0 {
		return n.t("notice_kept_forever")
	}
	return n.t("notice_kept", "time", i18n.Plural(n.lang, float64(days), "n_days", "n", days))
}

// NoticePart is a part as it is read.
type NoticePart struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Text  []string `json:"text"`
	New   bool     `json:"new"` // turned on after the station read the notice
}

// PrivacyNotice is the privacy notice of a station as it is now.
type PrivacyNotice struct {
	Lang    string       `json:"lang"`
	Title   string       `json:"title"`
	Intro   string       `json:"intro"`
	Parts   []NoticePart `json:"parts"`
	Missing []string     `json:"missing"` // what the station still has to write
	At      time.Time    `json:"at"`
}

func (a *App) noticeOf(st *model.Station, lang string) *noticeNow {
	n := &noticeNow{a: a, st: st, s: a.Settings(), lang: cmp.Or(i18n.Match(lang), a.NoticeLang(st))}
	a.DB.Raw(`SELECT EXISTS (SELECT 1 FROM quizzes WHERE station_id = @id AND (closed_at IS NULL OR closed_at > now() - interval '30 days')) AS quizzes,
		EXISTS (SELECT 1 FROM events WHERE station_id = @id AND is_enabled AND counted AND ends_at > now()) AS events, EXISTS (SELECT 1 FROM phone_lines WHERE station_id = @id AND is_enabled) AS phone,
		EXISTS (SELECT 1 FROM live_videos WHERE station_id = @id AND is_enabled) AS lives, EXISTS (SELECT 1 FROM gift_doors WHERE station_id = @id) OR EXISTS (SELECT 1 FROM gifts WHERE station_id = @id) AS gifts,
		EXISTS (SELECT 1 FROM venue_nights WHERE station_id = @id AND ended_at > now() - interval '90 days') AS venue,
		EXISTS (SELECT 1 FROM bot_accounts WHERE station_id = @id AND is_enabled) AS bots,
		EXISTS (SELECT 1 FROM podcasts WHERE station_id = @id AND is_enabled) AS podcasts, EXISTS (SELECT 1 FROM supporters WHERE station_id = @id) AS supporters, EXISTS (SELECT 1 FROM submissions WHERE station_id = @id) AS artists,
		EXISTS (SELECT 1 FROM bulletin_plans WHERE station_id = @id AND is_enabled) OR EXISTS (SELECT 1 FROM bulletin_readers WHERE station_id = @id) AS letter`, sql.Named("id", st.ID)).Scan(&n.in)
	return n
}

// active are the parts there are now. What a table of people.go holds and no part tells gets a part of its own.
func (n *noticeNow) active() []noticePart {
	l := slices.DeleteFunc(slices.Clone(noticeParts), func(p noticePart) bool { return p.On != nil && !p.On(n) })
	for i := range people {
		x := &people[i]
		if x.Told != "" {
			continue
		}
		of, some := cmp.Or(x.Of, "t.station_id = @station"), false
		n.a.DB.Raw("SELECT EXISTS (SELECT 1 FROM "+quoteName(x.Table)+" t WHERE "+of+")", map[string]any{"station": n.st.ID, "all": false}).Scan(&some)
		if some {
			l = slices.Insert(l, len(l)-1, noticePart{"table_" + x.Table, x.What, nil, texts(i18n.Key("notice_other"))})
		}
	}
	return l
}

// told are the parts that somebody of the station has to read when they appear.
func told(l []noticePart) []string {
	out := []string{}
	for _, p := range l {
		if !slices.Contains(noticeBase, p.ID) {
			out = append(out, p.ID)
		}
	}
	return out
}

// PrivacyNotice writes it. lang: of who reads, or empty for the one of the station.
func (a *App) PrivacyNotice(st *model.Station, lang string) *PrivacyNotice {
	n := a.noticeOf(st, lang)
	out := &PrivacyNotice{Lang: n.lang, Title: n.t("notice_title"), Intro: n.t("notice_intro"), Parts: []NoticePart{}, Missing: []string{}}
	for _, p := range n.active() {
		x := NoticePart{p.ID, i18n.T(n.lang, p.Title), strings.Split(p.Say(n), "\n"), st.Privacy.On && !slices.Contains(noticeBase, p.ID) && !slices.Contains(st.Privacy.Read, p.ID)}
		for _, t := range x.Text {
			for _, m := range holes.FindAllStringSubmatch(t, -1) {
				if !slices.Contains(out.Missing, m[1]) {
					out.Missing = append(out.Missing, m[1])
				}
			}
		}
		out.Parts = append(out.Parts, x)
	}
	if st.Privacy.More != "" {
		out.Parts = append(out.Parts, NoticePart{"more", n.t("notice_more_title"), strings.Split(st.Privacy.More, "\n"), false})
	}
	out.At = time.Now()
	if st.Privacy.At != nil {
		out.At = *st.Privacy.At
	}
	return out
}

// NoticeNews counts the parts that appeared after the station read the notice. It costs nothing to who does not use it.
func (a *App) NoticeNews(st *model.Station) int {
	if !st.Privacy.On {
		return 0
	}
	return len(slices.DeleteFunc(told(a.noticeOf(st, "").active()), func(id string) bool { return slices.Contains(st.Privacy.Read, id) }))
}

// SaveNotice keeps what the station wrote. read: it has read the parts there are now.
func (a *App) SaveNotice(st *model.Station, in model.Privacy, read bool) error {
	was := st.Privacy
	for _, s := range []struct {
		v    *string
		most int
	}{{&in.Who, 200}, {&in.Address, 300}, {&in.Email, 200}, {&in.Officer, 300}, {&in.Server, 300}, {&in.Code, 3000}, {&in.More, 10000}} {
		if *s.v = strings.TrimSpace(*s.v); len([]rune(*s.v)) > s.most {
			return i18n.Err("the_text_is_too_long")
		}
		*s.v = strings.NewReplacer("⟦", "", "⟧", "").Replace(*s.v)
	}
	in.Who, in.Address, in.Email, in.Officer, in.Server = OneLine(in.Who), OneLine(in.Address), OneLine(in.Email), OneLine(in.Officer), OneLine(in.Server)
	if in.Email != "" && (!strings.Contains(in.Email, "@") || strings.ContainsAny(in.Email, " <>,;")) {
		return i18n.Err("write_an_email_address")
	}
	if in.Lang != "" && i18n.Match(in.Lang) == "" {
		in.Lang = ""
	}
	st.Privacy = in
	parts := a.noticeOf(st, "").active()
	if in.Read = was.Read; read || in.On && !was.On {
		in.Read = told(parts)
	}
	if in.On && len(a.PrivacyNotice(st, "").Missing) > 0 {
		st.Privacy = was
		return i18n.Err("first_fill_in_what_is_missing")
	}
	st.Privacy = in
	in.Sum, in.At = a.PrivacyNotice(st, "").sum(), new(time.Now())
	st.Privacy = in
	if err := a.DB.Model(&model.Station{ID: st.ID}).Select("Privacy").Updates(&model.Station{Privacy: in}).Error; err != nil {
		return err
	}
	a.Engine(st.ID).Reload()
	return nil
}

func (n *PrivacyNotice) sum() string {
	s := n.Title + n.Intro
	for _, p := range n.Parts {
		s += p.Title + strings.Join(p.Text, "")
	}
	return HashToken(s)[:16]
}

// tendNotices writes the day on the notices that changed by themselves: something was turned on or off.
func (a *App) tendNotices() {
	for _, e := range a.Engines() {
		st := e.Station()
		if !st.Privacy.On {
			continue
		}
		if now := a.PrivacyNotice(&st, "").sum(); now != st.Privacy.Sum {
			st.Privacy.Sum, st.Privacy.At = now, new(time.Now())
			a.DB.Model(&model.Station{ID: st.ID}).Select("Privacy").Updates(&model.Station{Privacy: st.Privacy})
			e.Reload()
		}
	}
}

// NoticeAddress is where everybody reads the notice. Empty: the station has not opened it.
func (a *App) NoticeAddress(st *model.Station) string {
	if !st.Privacy.On {
		return ""
	}
	return a.URL("/" + url.PathEscape(st.ShortName) + "/privacy")
}

// NoticeLang is the language the station writes to its public in.
func (a *App) NoticeLang(st *model.Station) string {
	return cmp.Or(i18n.Match(st.Privacy.Lang), i18n.Match(a.Settings().Locale), "en")
}
