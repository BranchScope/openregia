package core

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The guests of a live show say what may be done with the recording, before they come in. What they answered is written down with
// the text they read, and nobody here can turn a no into a yes: only the guest, by answering again.

// consentUses are the questions there can be, with the text of each one.
var consentUses = []struct{ id, text string }{{"replay", i18n.Key("use_replay")}, {"podcast", i18n.Key("use_podcast")}, {"clips", i18n.Key("use_clips")}}

// Terms are what a guest reads.
type Terms struct {
	Lang string `json:"lang"`
	Text string `json:"text"`
	Live string `json:"live"`
	Uses []Use  `json:"uses"`
	Read string `json:"read"` // the mark of all this: an answer is good only for the text it was given to
}

type Use struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// UsualTerms is the text of who did not write their own.
func UsualTerms(lang, station string) string { return i18n.T(lang, "guest_terms", "station", station) }

// ConsentTerms are in the language of the guest. What the station wrote only in other languages stays there, except for English: it
// is better to understand the usual text than not to understand the right one.
func ConsentTerms(st *model.Station, lang string) *Terms {
	t := &Terms{Lang: lang, Live: i18n.T(lang, "use_live"), Uses: []Use{}}
	for _, s := range []string{st.Consent.Texts[lang], st.Consent.Texts["en"], UsualTerms(lang, st.Name)} {
		if t.Text = strings.TrimSpace(strings.ReplaceAll(s, "{station}", st.Name)); t.Text != "" {
			break
		}
	}
	for _, u := range consentUses {
		if slices.Contains(st.Consent.Uses, u.id) {
			t.Uses = append(t.Uses, Use{u.id, i18n.T(lang, u.text)})
		}
	}
	t.Read = HashToken(lang + "\n" + t.Whole())[:24]
	return t
}

// Whole is the text that is kept next to the answer.
func (t *Terms) Whole() string {
	s := t.Text + "\n\n• " + t.Live
	for _, u := range t.Uses {
		s += "\n• " + u.Text
	}
	return s
}

// GuestAnswer is what a guest sends. Code is that of an earlier answer, if their browser has one.
type GuestAnswer struct {
	Lang    string          `json:"lang"`
	Read    string          `json:"read"`
	Answers map[string]bool `json:"answers"`
	Code    string          `json:"code"`
}

// agreed gives the questions and the yeses of an answer. Every question needs one.
func (t *Terms) agreed(in map[string]bool) (asked, yes []string, err error) {
	asked, yes = []string{}, []string{}
	for _, u := range t.Uses {
		v, ok := in[u.ID]
		if !ok {
			return nil, nil, i18n.Err("answer_every_question")
		}
		asked = append(asked, u.ID)
		if v {
			yes = append(yes, u.ID)
		}
	}
	return asked, yes, nil
}

// Agree writes down what a guest answered on their page. The same answer given again is not written twice. code opens their own page.
func (a *App) Agree(st *model.Station, name string, in *GuestAnswer) (g *model.GuestConsent, code string, fresh bool, err error) {
	if in == nil {
		return nil, "", false, i18n.Err("first_read_and_answer")
	}
	lang := i18n.Match(in.Lang)
	t := ConsentTerms(st, lang)
	if lang == "" || in.Read != t.Read {
		return nil, "", false, i18n.Err("the_text_has_changed_read_it_again")
	}
	asked, yes, err := t.agreed(in.Answers)
	if err != nil {
		return nil, "", false, err
	}
	if g, err := a.ConsentByCode(st.ID, in.Code); err == nil && g.Name == name && g.Text == t.Whole() && g.Lang == lang && slices.Equal(g.Agreed, yes) && len(g.Withdrawn) == 0 {
		return g, in.Code, false, nil
	}
	now := time.Now()
	code = Token(18)
	g = &model.GuestConsent{StationID: st.ID, CreatedAt: now, AnsweredAt: &now, Name: name, Way: "page", Lang: lang, Text: t.Whole(), Asked: asked, Agreed: yes, Withdrawn: map[string]time.Time{}, Sessions: []uint{}, Code: HashToken(code)}
	return g, code, true, a.DB.Create(g).Error
}

// ConsentByCode finds the answer of who has the code.
func (a *App) ConsentByCode(station uint, code string) (*model.GuestConsent, error) {
	var g model.GuestConsent
	if code == "" {
		return nil, i18n.Err("this_page_is_no_longer_valid")
	}
	if a.DB.Where("station_id = ? AND code = ?", station, HashToken(code)).Limit(1).Find(&g); g.ID == 0 {
		return nil, i18n.Err("this_page_is_no_longer_valid")
	}
	return &g, nil
}

// Unasked is somebody who is in the show and has not answered yet: who calls on the phone has no page to read.
func (a *App) Unasked(st *model.Station, name string) (*model.GuestConsent, error) {
	g := &model.GuestConsent{StationID: st.ID, CreatedAt: time.Now(), Name: name, Way: "phone", Asked: slices.Clone(st.Consent.Uses), Agreed: []string{}, Withdrawn: map[string]time.Time{}, Sessions: []uint{}}
	return g, a.DB.Create(g).Error
}

// SaidAloud writes down the answer that somebody gave by voice, to the questions there are now.
func SaidAloud(st *model.Station, g *model.GuestConsent, lang string, in map[string]bool) (err error) {
	if g.AnsweredAt != nil {
		return i18n.Err("they_have_already_answered")
	}
	t := ConsentTerms(st, lang)
	if g.Asked, g.Agreed, err = t.agreed(in); err != nil {
		return err
	}
	g.AnsweredAt, g.Lang, g.Text = new(time.Now()), lang, t.Whole()
	return nil
}

// Withdraw takes back a yes, or all of them. What they had answered stays written.
func (a *App) Withdraw(g *model.GuestConsent, use string) (gone []string, err error) {
	if g.Withdrawn == nil {
		g.Withdrawn = map[string]time.Time{}
	}
	for _, u := range g.Agreed {
		if _, was := g.Withdrawn[u]; !was && (use == "" || u == use) {
			g.Withdrawn[u] = time.Now()
			gone = append(gone, u)
		}
	}
	if gone == nil {
		return nil, i18n.Err("there_is_nothing_to_withdraw")
	}
	return gone, a.DB.Model(g).Select("Withdrawn").Updates(g).Error
}

// WasThere adds a live show to those of some guests.
func (a *App) WasThere(guests []uint, session uint) {
	defer caught("consent")
	a.DB.Exec(`UPDATE guest_consents SET sessions = sessions || to_jsonb(?::bigint) WHERE id IN ? AND NOT sessions @> to_jsonb(?::bigint)`, session, guests, session)
}

// Said is what matters of an answer, next to a recording.
type Said struct {
	ID      uint     `json:"id"`
	Name    string   `json:"name"`
	No      []string `json:"no"`      // what they do not want, or not any more
	Waiting bool     `json:"waiting"` // nobody has written an answer
}

func SaidBy(g *model.GuestConsent) Said {
	s := Said{ID: g.ID, Name: g.Name, No: []string{}, Waiting: g.AnsweredAt == nil}
	for _, u := range g.Asked {
		if _, gone := g.Withdrawn[u]; !s.Waiting && (gone || !slices.Contains(g.Agreed, u)) {
			s.No = append(s.No, u)
		}
	}
	return s
}

// GuestsIn gives the guests of some live shows.
func (a *App) GuestsIn(station uint, sessions []uint) map[uint][]Said {
	out := map[uint][]Said{}
	var l []model.GuestConsent
	a.DB.Omit("Text").Where("station_id = ? AND EXISTS (SELECT 1 FROM jsonb_array_elements(sessions) x WHERE x::bigint IN ?)", station, sessions).Order("id").Find(&l)
	for i := range l {
		for _, id := range l[i].Sessions {
			if slices.Contains(sessions, id) {
				out[id] = append(out[id], SaidBy(&l[i]))
			}
		}
	}
	return out
}

// Against counts the guests of a live show who do not want one of the uses of its recording, or have not been asked.
func (a *App) Against(station, session uint, use string) (n int) {
	if a.Engine(station).Station().Consent.Since == nil {
		return 0
	}
	for _, s := range a.GuestsIn(station, []uint{session})[session] {
		if s.Waiting || slices.Contains(s.No, use) {
			n++
		}
	}
	return n
}

// CheckConsent keeps what can be asked, and when it was first turned on.
func CheckConsent(st *model.Station, in model.Consent) (model.Consent, error) {
	c := model.Consent{On: in.On, Uses: []string{}, Texts: map[string]string{}, Since: st.Consent.Since}
	for _, u := range consentUses {
		if slices.Contains(in.Uses, u.id) {
			c.Uses = append(c.Uses, u.id)
		}
	}
	for lang, s := range in.Texts {
		if s = strings.TrimSpace(s); s == "" || !slices.Contains(i18n.Languages(), lang) {
			continue
		}
		if utf8.RuneCountInString(s) > 5000 {
			return c, i18n.Err("the_text_is_too_long")
		}
		c.Texts[lang] = s
	}
	if c.On && c.Since == nil {
		c.Since = new(time.Now())
	}
	return c, nil
}

// SaveConsent changes what the guests are asked. Those who are already in stay, with what they answered.
func (a *App) SaveConsent(st *model.Station, in model.Consent) error {
	c, err := CheckConsent(st, in)
	if err != nil {
		return err
	}
	if err := a.DB.Model(&model.Station{ID: st.ID}).Select("Consent").Updates(&model.Station{Consent: c}).Error; err != nil {
		return err
	}
	a.Engine(st.ID).Reload()
	return nil
}
