package core

import (
	"cmp"
	"fmt"
	"math"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

// Selling the ad breaks: how many there are in the next four weeks, how many are free and what they cost. Ads play one at a time,
// with music in between, so a break is the place of one ad.

const (
	salesDays  = 28
	salesWeeks = 8 // of listeners, to say how many are there at some hours
	salesLeast = 7 // days: with fewer, an average says too little
	quoteMost  = 366
)

// AdRoom is what can be sold.
type AdRoom struct {
	From  string       `json:"from"`
	To    string       `json:"to"`
	Bands []AdBandRoom `json:"bands"`
	Days  []AdDay      `json:"days"`
}

type AdBandRoom struct {
	model.AdBand
	AdCell
	People float64 `json:"people"` // listening at those hours, on average
	Based  int     `json:"based"`  // days it comes from
}

type AdDay struct {
	Day   string    `json:"day"`
	Cells []*AdCell `json:"cells"` // one for each band, or null when the band is not on that day
}

// AdCell counts breaks.
type AdCell struct {
	All   int `json:"all"`
	Taken int `json:"taken"`
	Asked int `json:"asked"` // in quotes that are waiting for an answer
	Other int `json:"other"` // lost: a live show or another station is on air
	Free  int `json:"free"`
}

// AdSales is how the station sells, or what it begins with.
func (a *App) AdSales(station uint) *model.AdSales {
	s := model.AdSales{StationID: station, PerHour: 4, Currency: "EUR", Valid: 30, Bands: []model.AdBand{}}
	a.DB.Where("station_id = ?", station).Limit(1).Find(&s)
	return &s
}

func checkMoney(currency string, tax int) error {
	if len(currency) != 3 || strings.ToUpper(currency) != currency {
		return i18n.Err("choose_a_currency")
	}
	if tax < 0 || tax > 10000 {
		return i18n.Err("the_tax_goes_from_0_to_100")
	}
	return nil
}

func checkBand(b *model.AdBand) error {
	if b.Days == nil {
		b.Days = []int{}
	}
	slices.Sort(b.Days)
	b.Days = slices.Compact(b.Days)
	if b.From < 0 || b.To > 24 || b.From >= b.To || slices.ContainsFunc(b.Days, func(d int) bool { return d < 1 || d > 7 }) {
		return i18n.Err("the_hours_of_a_price_are_not_right")
	}
	if b.Price < 0 || b.Price > 1e9 {
		return i18n.Err("write_an_amount")
	}
	return nil
}

func bandDay(b model.AdBand, day int) bool { return len(b.Days) == 0 || slices.Contains(b.Days, day) }

// SaveAdSales checks the prices and keeps them.
func (e *Engine) SaveAdSales(s *model.AdSales) error {
	if s.PerHour < 1 || s.PerHour > 12 {
		return i18n.Err("choose_from_1_to_12_ads_an_hour")
	}
	if err := checkMoney(s.Currency, s.Tax); err != nil {
		return err
	}
	if s.Valid < 1 || s.Valid > quoteMost {
		return i18n.Err("choose_from_1_to_366_days")
	}
	if len(s.Bands) > 24 {
		return i18n.Err("too_many_prices")
	}
	for i := range s.Bands {
		b := &s.Bands[i]
		if err := checkBand(b); err != nil {
			return err
		}
		for _, o := range s.Bands[:i] {
			for d := 1; d <= 7; d++ {
				if b.From < o.To && o.From < b.To && bandDay(*b, d) && bandDay(o, d) {
					return i18n.Err("two_prices_at_the_same_time")
				}
			}
		}
	}
	slices.SortStableFunc(s.Bands, func(a, b model.AdBand) int {
		return cmp.Or(a.From-b.From, slices.Compare(a.Days, b.Days))
	})
	if s.Mail = strings.TrimSpace(s.Mail); s.Mail != "" {
		at, err := mail.ParseAddress(s.Mail)
		if err != nil {
			return i18n.Err("invalid_email_address_address", "address", s.Mail)
		}
		s.Mail = at.Address
	}
	s.PerThousand = max(s.PerThousand, 0)
	s.Issuer, s.Terms, s.TaxName = Clip(strings.TrimSpace(s.Issuer), 600), Clip(strings.TrimSpace(s.Terms), 3000), Clip(strings.TrimSpace(Clean(s.TaxName)), 20)
	return e.app.DB.Save(s).Error
}

// adStep is how far apart the ads of a sponsor are. They are all out some minutes before the end: the track on air then may be long.
func adStep(o schedule.Occurrence, n int) time.Duration {
	all := o.End.Sub(o.Start)
	return (all - min(lastTrack, all/4)) / time.Duration(n)
}

type adHour struct{ room, other, taken, asked int }

// adHours counts the breaks of every hour from a midnight on. busy tells whether an instant belongs to a live show or to another
// station: nothing is played by itself then.
func adHours(from time.Time, days, perHour int, taken, asked []model.Campaign, busy func(time.Time) bool) [][24]adHour {
	out := make([][24]adHour, days)
	const parts = 12 // of an hour
	for d := range out {
		for h := range 24 {
			free := 0
			for p := range parts {
				if t := time.Date(from.Year(), from.Month(), from.Day()+d, h, p*60/parts, 0, 0, from.Location()); !busy(t) {
					free++
				}
			}
			x := &out[d][h]
			x.room = (perHour*free + parts/2) / parts
			x.other = perHour - x.room
		}
	}
	slot := func(t time.Time) *adHour {
		t = t.In(from.Location())
		d := int(math.Round(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).Sub(from).Hours() / 24))
		if d < 0 || d >= days {
			return nil
		}
		return &out[d][t.Hour()]
	}
	for i, l := range [][]model.Campaign{taken, asked} {
		for _, c := range l {
			for d := -1; d < days; d++ { // the night of the day before too
				o, ok := hours(c.StartTime, c.EndTime, c.Days, c.StartDate, c.EndDate, from.AddDate(0, 0, d).Add(12*time.Hour))
				if !ok {
					continue
				}
				n := max(c.PerDay, 1)
				step := adStep(o, n)
				for k := range n {
					t := o.Start.Add(step*time.Duration(k) + step/2)
					x := slot(t)
					for ; x != nil && x.room == 0; x = slot(t) { // it waits until the live show is over
						if t = t.Add(time.Hour); !t.Before(o.End) {
							x = nil
							break
						}
					}
					switch {
					case x == nil:
					case i == 0:
						x.taken++
					default:
						x.asked++
					}
				}
			}
		}
	}
	return out
}

// quotedAds are the ads of some quotes, as sponsors of one that does not exist yet.
func quotedAds(l []model.Quote) (out []model.Campaign) {
	for _, q := range l {
		for _, x := range q.Lines {
			if x.Text == "" {
				out = append(out, lineCampaign(&q, x))
			}
		}
	}
	return out
}

func lineCampaign(q *model.Quote, x model.QuoteLine) model.Campaign {
	return model.Campaign{StationID: q.StationID, Name: q.Customer, StartDate: q.Start, EndDate: q.End, Days: x.Days, StartTime: x.From * 100, EndTime: x.To % 24 * 100, PerDay: x.PerDay, Spots: []uint{}, Versions: []model.CampaignVersion{}}
}

// AdRoom looks at the four weeks that begin tomorrow.
func (e *Engine) AdRoom(s *model.AdSales) (*AdRoom, error) {
	db, now := e.app.DB, time.Now().In(e.Loc())
	from := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
	to := from.AddDate(0, 0, salesDays)
	var ads []model.Campaign
	if err := db.Where("station_id = ? AND is_enabled", e.id).Find(&ads).Error; err != nil {
		return nil, err
	}
	var yes, sent []model.Quote
	if err := db.Where("station_id = ? AND state = 'yes' AND (sponsors IS NULL OR sponsors IN ('null', '[]'))", e.id).Find(&yes).Error; err != nil {
		return nil, err
	}
	if err := db.Where("station_id = ? AND state = 'sent' AND until >= ?", e.id, now.Format("2006-01-02")).Find(&sent).Error; err != nil {
		return nil, err
	}
	var pls []*model.Playlist
	if err := db.Preload("Schedule").Where("station_id = ? AND is_enabled AND source = ?", e.id, model.SourceRemote).Find(&pls).Error; err != nil {
		return nil, err
	}
	r := &rehearsal{e: e, p: &planner{loc: e.Loc()}, pls: pls, blocks: e.blocks(e.Seasons(), from, to), out: &Rehearsal{From: from, To: to}}
	all := adHours(from, salesDays, s.PerHour, append(ads, quotedAds(yes)...), quotedAds(sent), r.busy)
	out := &AdRoom{From: from.Format("2006-01-02"), To: to.AddDate(0, 0, -1).Format("2006-01-02"), Bands: []AdBandRoom{}, Days: []AdDay{}}
	crowd, err := e.adCrowd()
	if err != nil {
		return nil, err
	}
	for _, b := range s.Bands {
		x := AdBandRoom{AdBand: b}
		x.People, x.Based = crowd(b)
		out.Bands = append(out.Bands, x)
	}
	for d := range all {
		day := from.AddDate(0, 0, d)
		x := AdDay{Day: day.Format("2006-01-02")}
		for i := range out.Bands {
			b := &out.Bands[i]
			if !bandDay(b.AdBand, schedule.Weekday(day)) {
				x.Cells = append(x.Cells, nil)
				continue
			}
			c := &AdCell{}
			for _, h := range all[d][b.From:b.To] {
				c.All += h.room + h.other
				c.Other += h.other
				c.Taken += h.taken
				c.Asked += h.asked
				c.Free += max(h.room-h.taken, 0)
			}
			b.All += c.All
			b.Other += c.Other
			b.Taken += c.Taken
			b.Asked += c.Asked
			b.Free += c.Free
			x.Cells = append(x.Cells, c)
		}
		out.Days = append(out.Days, x)
	}
	return out, nil
}

// adCrowd tells how many people are listening at the hours of a band, on average, and how many days that comes from.
func (e *Engine) adCrowd() (func(b model.AdBand) (float64, int), error) {
	var rows []struct {
		Day          string
		Hour, Dow    int
		Sum, Samples float64
	}
	err := e.app.DB.Raw(`SELECT to_char(moment AT TIME ZONE @zone, 'YYYY-MM-DD') AS day, extract(hour FROM moment AT TIME ZONE @zone)::int AS hour, extract(isodow FROM moment AT TIME ZONE @zone)::int AS dow, sum(avg * samples) AS sum, sum(samples) AS samples
		FROM analytics WHERE station_id = @id AND period = 'hour' AND moment >= @from GROUP BY 1, 2, 3`, map[string]any{"id": e.id, "zone": e.st.Load().Timezone, "from": time.Now().AddDate(0, 0, -7*salesWeeks)}).Scan(&rows).Error
	return func(b model.AdBand) (float64, int) {
		var sum, samples float64
		days := map[string]bool{}
		for _, r := range rows {
			if r.Samples > 0 && r.Hour >= b.From && r.Hour < b.To && bandDay(b, r.Dow) {
				sum, samples = sum+r.Sum, samples+r.Samples
				days[r.Day] = true
			}
		}
		if len(days) < salesLeast {
			return 0, len(days)
		}
		return sum / samples, len(days)
	}, err
}

// ---------------------------------------------------------------- quotes

func quoteDate(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return t, i18n.Err("invalid_date")
	}
	return t, nil
}

// SumQuote adds up a quote.
func SumQuote(q *model.Quote) (s model.QuoteSums) {
	for _, x := range q.Lines {
		s.Lines += int64(x.Count) * x.Price
	}
	part := func(n int64, of, in int64) int64 { return (n*of + in/2) / in } // to the nearest cent
	s.Discount = part(s.Lines, int64(q.Discount), 100)
	s.Tax = part(s.Lines-s.Discount, int64(q.Tax), 10000)
	s.Total = s.Lines - s.Discount + s.Tax
	return s
}

// checkQuote counts the ads of a quote and looks at whether it holds together.
func checkQuote(q *model.Quote, crowd func(model.AdBand) (float64, int)) error {
	if q.Customer = Clip(strings.TrimSpace(Clean(q.Customer)), 120); q.Customer == "" {
		return i18n.Err("write_the_name_of_the_customer")
	}
	if q.Email = strings.TrimSpace(q.Email); q.Email != "" {
		at, err := mail.ParseAddress(q.Email)
		if err != nil {
			return i18n.Err("invalid_email_address_address", "address", q.Email)
		}
		q.Email = at.Address
	}
	from, err := quoteDate(q.Start)
	if err != nil {
		return err
	}
	to, err := quoteDate(q.End)
	if err != nil {
		return err
	}
	if to.Before(from) {
		return i18n.Err("the_end_of_the_period_comes")
	}
	if to.Sub(from) >= quoteMost*24*time.Hour {
		return i18n.Err("a_quote_is_for_a_year_at_most")
	}
	if _, err := quoteDate(q.Until); err != nil {
		return err
	}
	if err := checkMoney(q.Currency, q.Tax); err != nil {
		return err
	}
	if q.Discount < 0 || q.Discount > 100 {
		return i18n.Err("the_discount_goes_from_0_to_100")
	}
	if len(q.Lines) == 0 || len(q.Lines) > 30 {
		return i18n.Err("choose_at_least_one_price")
	}
	for i := range q.Lines {
		x := &q.Lines[i]
		if x.Text = Clip(strings.TrimSpace(Clean(x.Text)), 200); x.Text != "" {
			x.PerDay, x.People, x.From, x.To, x.Days = 0, 0, 0, 24, []int{}
			if x.Count < 1 || x.Count > 1000 || x.Price < 0 || x.Price > 1e9 {
				return i18n.Err("write_an_amount")
			}
			continue
		}
		if err := checkBand(&x.AdBand); err != nil {
			return err
		}
		if x.PerDay < 1 || x.PerDay > 200 {
			return i18n.Err("choose_from_1_to_200_plays_a_day")
		}
		x.Count = 0
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if bandDay(x.AdBand, schedule.Weekday(d)) {
				x.Count += x.PerDay
			}
		}
		if x.Count == 0 {
			return i18n.Err("no_day_of_the_period_is_one_of_those")
		}
		x.People, _ = crowd(x.AdBand)
	}
	q.Address, q.Notes = Clip(strings.TrimSpace(q.Address), 400), Clip(strings.TrimSpace(q.Notes), 2000)
	if q.Locale != "" {
		q.Locale = i18n.Match(q.Locale)
	}
	return nil
}

// SaveQuote writes a quote that has not left yet. A new one takes the next number of the year: a number is never given twice.
func (e *Engine) SaveQuote(q *model.Quote) error {
	crowd, err := e.adCrowd()
	if err != nil {
		return err
	}
	if err := checkQuote(q, crowd); err != nil {
		return err
	}
	e.quoting.Lock()
	defer e.quoting.Unlock()
	if q.ID == 0 {
		s := e.app.AdSales(e.id)
		s.Last = nextNumber(s.Last, time.Now().In(e.Loc()).Year())
		q.Number = s.Last
		if err := e.app.DB.Save(s).Error; err != nil {
			return err
		}
	}
	q.Sums = SumQuote(q)
	return e.app.DB.Save(q).Error
}

func nextNumber(last string, year int) string {
	n := 0
	if y, x, ok := strings.Cut(last, "-"); ok && y == strconv.Itoa(year) {
		n, _ = strconv.Atoi(x)
	}
	return fmt.Sprintf("%d-%03d", year, n+1)
}

// QuoteSponsors makes the sponsors of a quote that became a yes. They play nothing until they have a recording.
func (e *Engine) QuoteSponsors(q *model.Quote) error {
	e.quoting.Lock()
	defer e.quoting.Unlock()
	if err := e.app.DB.Where("station_id = ?", e.id).First(q, q.ID).Error; err != nil {
		return err
	}
	if q.State != "yes" || len(q.Sponsors) > 0 {
		return i18n.Err("only_a_quote_that_became_a_yes")
	}
	l := quotedAds([]model.Quote{*q})
	if len(l) == 0 {
		return i18n.Err("there_are_no_ads_in_this_quote")
	}
	q.Sponsors = []uint{}
	for i := range l {
		if c := &l[i]; len(l) > 1 {
			c.Name = fmt.Sprintf("%s, %d–%d", c.Name, c.StartTime/100, cmp.Or(c.EndTime/100, 24))
		}
		l[i].IsEnabled, l[i].CreatedAt = true, time.Now()
		if err := e.app.DB.Create(&l[i]).Error; err != nil {
			return err
		}
		q.Sponsors = append(q.Sponsors, l[i].ID)
	}
	e.MarkDirty()
	return e.app.DB.Model(q).Select("Sponsors").Updates(q).Error
}
