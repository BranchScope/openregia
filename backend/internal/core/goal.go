package core

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/gifts"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/vault"
	"openregia/internal/video"
)

// What the station needs money for, and thanks to who gives it. One goal at a time. No money passes from here.

const (
	thanksShown = 12 * time.Second
	goalEvery   = 5 * time.Minute // for who wants it in the video only now and then
	goalFor     = 25 * time.Second
	thanksMost  = 20 // waiting to be shown: the others are only on the page
)

type goals struct {
	mu     sync.Mutex
	read   bool
	goal   *model.Goal
	names  []string
	thanks []Thanks
	bar    *video.Goal
}

// Thanks is said to one person.
type Thanks struct {
	Name     string `json:"name"`
	Amount   int64  `json:"amount"` // 0: it is not said
	Currency string `json:"currency"`
	from     time.Time
	title    string
}

// PublicGoal is what the listeners see.
type PublicGoal struct {
	ID       uint     `json:"id"`
	Title    string   `json:"title"`
	Target   int64    `json:"target"`
	Got      int64    `json:"got"`
	Currency string   `json:"currency"`
	Link     string   `json:"link"`
	Names    []string `json:"names"` // the last ones who gave
}

// CountGoals fills in how much was collected.
func (a *App) CountGoals(list []*model.Goal) {
	ids := []uint{0}
	for _, g := range list {
		ids = append(ids, g.ID)
	}
	var ns []struct {
		GoalID           uint
		Sum, All, Others int64
	}
	a.DB.Raw(`SELECT goal_id, coalesce(sum(counts), 0) AS sum, count(*) AS "all", count(*) FILTER (WHERE counts = 0) AS others FROM gifts WHERE goal_id IN ? GROUP BY 1`, ids).Scan(&ns)
	for _, g := range list {
		g.Got = g.Before
		for _, n := range ns {
			if n.GoalID == g.ID {
				g.Got, g.Gifts, g.Others = g.Before+n.Sum, n.All, n.Others
			}
		}
	}
}

// Goal is the one that is on now. nil: none.
func (e *Engine) Goal() (*model.Goal, []string) {
	z := &e.goals
	z.mu.Lock()
	defer z.mu.Unlock()
	if !z.read {
		var g model.Goal
		r := e.app.DB.Where("station_id = ? AND is_enabled", e.id).Order("id DESC").Limit(1).Find(&g)
		if r.Error != nil {
			return nil, nil
		}
		z.read, z.goal, z.names = true, nil, []string{}
		if r.RowsAffected > 0 {
			e.app.CountGoals([]*model.Goal{&g})
			z.goal = &g
			if g.Thanks {
				e.app.DB.Model(&model.Gift{}).Where("goal_id = ? AND shown AND name <> ''", g.ID).Order("id DESC").Limit(12).Pluck("name", &z.names)
			}
		}
	}
	return z.goal, z.names
}

// PublicGoal is nil when the page does not show it.
func (e *Engine) PublicGoal() *PublicGoal {
	g, names := e.Goal()
	if g == nil || !g.Page {
		return nil
	}
	return &PublicGoal{g.ID, g.Title, g.Target, g.Got, g.Currency, g.Link, names}
}

// GoalChanged tells everybody.
func (e *Engine) GoalChanged() {
	e.goals.mu.Lock()
	e.goals.read = false
	e.goals.mu.Unlock()
	e.app.Bus.Publish(e.id, "goal", e.PublicGoal(), true)
	e.app.Bus.Publish(e.id, "gifts", nil, false)
	e.RefreshVideo()
}

// CheckGoal puts a goal in order.
func CheckGoal(g *model.Goal) error {
	g.Title, g.Link = Clip(OneLine(g.Title), 80), strings.TrimSpace(g.Link)
	g.Currency = strings.ToUpper(strings.TrimSpace(g.Currency))
	switch {
	case g.Title == "":
		return i18n.Err("write_what_you_need_the_money_for")
	case len(g.Currency) != 3 || strings.Trim(g.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "":
		return i18n.Err("choose_a_currency")
	case g.Target < 0 || g.Before < 0 || g.Target > 1e12 || g.Before > 1e12:
		return i18n.Err("write_an_amount")
	}
	if g.Link != "" {
		if u, err := url.Parse(g.Link); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
			return i18n.Err("invalid_address")
		}
	}
	if g.Video != "always" && g.Video != "sometimes" {
		g.Video = ""
	}
	return nil
}

// AddGift writes down a gift for the goal that is on, and says thanks. false: it was already there. show decides about the
// name, when somebody of the station writes it.
func (a *App) AddGift(station uint, service string, in gifts.Gift, show *bool) (bool, error) {
	e := a.Engine(station)
	goal, _ := e.Goal()
	g := model.Gift{StationID: station, Service: service, Ref: Clip(in.Ref, 200), Receipt: Clip(in.Receipt, 200), Name: Clip(OneLine(in.Name), 40), Text: Clip(strings.TrimSpace(in.Text), 500), Amount: in.Amount, Currency: in.Currency, CreatedAt: time.Now()}
	if g.Ref == "" {
		g.Ref = Token(12)
	}
	if goal != nil {
		g.GoalID, g.Shown = goal.ID, goal.Thanks && !goal.Ask
		if g.Currency == goal.Currency {
			g.Counts = g.Amount
		}
	}
	if show != nil {
		g.Shown = *show
	}
	r := a.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&g)
	if r.Error != nil || r.RowsAffected == 0 {
		return false, r.Error
	}
	e.reward(&g, in.Email)
	e.GoalChanged()
	if g.Shown {
		e.sayThanks(goal, &g)
	}
	return true, nil
}

// ShowGift lets everybody read a name that was waiting, and says thanks.
func (e *Engine) ShowGift(g *model.Gift) error {
	if err := e.app.DB.Model(g).Update("shown", true).Error; err != nil {
		return err
	}
	e.GoalChanged()
	if goal, _ := e.Goal(); goal != nil && goal.ID == g.GoalID {
		e.sayThanks(goal, g)
	}
	return nil
}

// TryThanks shows how it looks.
func (e *Engine) TryThanks(g *model.Goal, name string) {
	e.sayThanks(g, &model.Gift{Name: name, Amount: 500, Currency: g.Currency})
}

func (e *Engine) sayThanks(goal *model.Goal, g *model.Gift) {
	t := Thanks{Name: g.Name, Currency: g.Currency, from: time.Now(), title: goal.Title}
	if goal.Amounts {
		t.Amount = g.Amount
	}
	z := &e.goals
	z.mu.Lock()
	z.thanks = slices.DeleteFunc(z.thanks, func(x Thanks) bool { return time.Since(x.from) > thanksShown })
	if n := len(z.thanks); n > thanksMost {
		z.mu.Unlock()
		return
	} else if n > 0 {
		t.from = z.thanks[n-1].from.Add(thanksShown)
	}
	z.thanks = append(z.thanks, t)
	z.mu.Unlock()
	time.AfterFunc(time.Until(t.from), func() {
		if goal.Page {
			e.app.Bus.Publish(e.id, "thanks", t, true)
		}
		e.RefreshVideo()
		time.AfterFunc(thanksShown, e.RefreshVideo)
	})
}

// thanksCard is who to thank right now, in the video.
func (e *Engine) thanksCard(now time.Time) *video.Comment {
	z := &e.goals
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.goal == nil || z.goal.Video == "" {
		return nil
	}
	for _, t := range z.thanks {
		if now.Before(t.from) || !now.Before(t.from.Add(thanksShown)) {
			continue
		}
		how, args := "thank_you_name", []any{"name", t.Name}
		if t.Name == "" {
			how, args = "thank_you_to_who_gave", nil
		}
		if t.Amount > 0 {
			how, args = how+"_amount", append(args, "amount", Money(t.Amount, t.Currency, e.app.Settings().Locale))
		}
		return &video.Comment{Author: t.title, Text: e.app.T(how, args...)}
	}
	return nil
}

// GoalBar is the goal as the video shows it, nil when it does not. The same pointer comes back while nothing changes.
func (e *Engine) GoalBar(now time.Time) *video.Goal {
	g, _ := e.Goal()
	z := &e.goals
	z.mu.Lock()
	defer z.mu.Unlock()
	if g == nil || g.Video == "" || g.Target <= 0 || g.Video == "sometimes" && time.Duration(now.UnixNano())%goalEvery >= goalFor &&
		!slices.ContainsFunc(z.thanks, func(t Thanks) bool { return now.After(t.from) && now.Before(t.from.Add(thanksShown+goalFor)) }) {
		z.bar = nil
		return nil
	}
	l := e.app.Settings().Locale
	b := video.Goal{Title: g.Title, Share: min(float64(g.Got)/float64(g.Target), 1), Sum: Money(g.Got, g.Currency, l) + " / " + Money(g.Target, g.Currency, l), Left: e.app.T("goal_reached")}
	if g.Got < g.Target {
		b.Left = e.app.T("amount_to_go", "amount", Money(g.Target-g.Got, g.Currency, l))
	}
	if z.bar == nil || *z.bar != b {
		z.bar = &b
	}
	return z.bar
}

var moneySigns = map[string]string{"EUR": "€", "USD": "$", "GBP": "£", "JPY": "¥", "CNY": "¥", "BRL": "R$", "UAH": "₴", "RUB": "₽", "TRY": "₺", "PLN": "zł", "INR": "₹", "KRW": "₩", "CHF": "CHF", "RON": "lei"}

// Money writes a sum of cents as people read it in that language.
func Money(cents int64, currency, locale string) string {
	n := strconv.FormatInt(cents/100, 10)
	first := slices.Contains([]string{"en", "ja", "zh", "nl", "pt"}, locale)
	comma, point := ".", ","
	if locale == "en" || locale == "ja" || locale == "zh" || locale == "" {
		comma, point, first = ",", ".", true
	}
	for i := len(n) - 3; i > 0 && len(n) > 4; i -= 3 {
		n = n[:i] + comma + n[i:]
	}
	if c := cents % 100; c != 0 {
		n += point + strconv.FormatInt(100+c, 10)[1:]
	}
	sign := cmp.Or(moneySigns[currency], currency)
	if !first {
		return n + "\u00a0" + sign
	}
	if len(sign) > 2 && sign == strings.ToUpper(sign) && sign[0] < 128 || locale == "nl" || locale == "pt" {
		return sign + "\u00a0" + n
	}
	return sign + n
}

// ---------------------------------------------------------------- where the services knock

// GiftDoor returns it, with a key made the first time and again on request.
func (a *App) GiftDoor(station uint, renew bool) (*model.GiftDoor, error) {
	var d model.GiftDoor
	err := a.DB.Where("station_id = ?", station).First(&d).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil && !renew && d.Key != "" && !vault.Locked(d.Key) {
		return &d, nil
	}
	d.StationID, d.Key = station, Token(18)
	d.KeyHash = HashToken(d.Key)
	return &d, a.DB.Save(&d).Error
}

// Knock lets in what a service says.
func (a *App) Knock(station uint, key string) (*model.GiftDoor, bool) {
	var d model.GiftDoor
	if key == "" || a.DB.Where("station_id = ? AND key_hash = ?", station, HashToken(key)).First(&d).Error != nil {
		return nil, false
	}
	return &d, true
}

// ReadGift understands what a service says. Nothing and no error: it is about something else.
func (a *App) ReadGift(ctx context.Context, service, secret string, h http.Header, body []byte) (*gifts.Gift, error) {
	return gifts.Read(ctx, service, secret, h, body, a.far)
}
