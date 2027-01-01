package core

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/letter"
	"openregia/internal/model"
	"openregia/internal/paper"
	"openregia/internal/video"
)

// A quote on paper: who sells, who buys, what, when and how much.

var weekNames = i18n.Keys("monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday")

// daysText writes the days of a week, the ones in a row together.
func daysText(lang string, days []int) string {
	if len(days) == 0 || len(days) == 7 {
		return i18n.T(lang, "every_day")
	}
	name := func(d int) string { return strings.ToLower(i18n.T(lang, weekNames[d-1])) }
	if lang == "en" || lang == "de" {
		name = func(d int) string { return i18n.T(lang, weekNames[d-1]) }
	}
	var out []string
	for i := 0; i < len(days); {
		j := i
		for j+1 < len(days) && days[j+1] == days[j]+1 {
			j++
		}
		if j-i >= 2 {
			out = append(out, name(days[i])+" – "+name(days[j]))
		} else {
			for _, d := range days[i : j+1] {
				out = append(out, name(d))
			}
		}
		i = j + 1
	}
	s := strings.Join(out, ", ")
	r := []rune(s)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

func percentText(n int, lang string) string {
	s := strconv.FormatFloat(float64(n)/100, 'f', -1, 64)
	if i18n.DecimalComma(lang) {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s + "%"
}

// QuoteLang is the language of a quote.
func (e *Engine) QuoteLang(q *model.Quote) string {
	return i18n.Match(cmp.Or(q.Locale, e.app.Settings().Locale, "en"))
}

// QuotePDF draws a quote, ready to send.
func (e *Engine) QuotePDF(q *model.Quote) []byte {
	const left, right, foot = 50.0, paper.Width - 50, paper.Height - 60
	st, lang := e.Station(), e.QuoteLang(q)
	word := func(id string, args ...any) string { return i18n.T(lang, id, args...) }
	day := func(s string) string {
		t, _ := quoteDate(s)
		return letterDay(lang, t)
	}
	cash := func(n int64) string { return Money(n, q.Currency, lang) }
	title := word("quote_number", "number", q.Number)
	d := paper.New(title+" – "+st.Name, video.FontFiles(false), video.FontFiles(true))
	ink, soft, rule := color.Gray{25}, color.Gray{95}, color.Gray{210}
	accent := hexToColor(st.Branding.Accent)
	d.Box(0, 0, paper.Width, 8, accent)
	y := 48.0
	if f, err := os.Open(e.app.BrandPath(&st, "logo")); err == nil && st.Branding.Logo != "" {
		if img, _, err := image.Decode(f); err == nil {
			d.Picture(img, left, y-8, 150, 52)
		}
		f.Close()
	} else {
		d.Text(left, y+16, 16, true, ink, st.Name)
	}
	ends := func(x, y, size float64, heavy bool, c color.Color, s string) {
		d.Text(x-d.Long(s, size, heavy), y, size, heavy, c, s)
	}
	ends(right, y+10, 20, true, ink, title)
	ends(right, y+28, 10, false, soft, day(q.Day))
	ends(right, y+42, 10, false, soft, word("good_until_day", "day", day(q.Until)))
	y += 80
	block := func(x, room float64, head, text string) float64 {
		d.Text(x, y, 9, false, soft, head)
		at := y + 16
		for i, l := range d.Wrap(text, 10.5, room, true) {
			d.Text(x, at, 10.5, i == 0, ink, l)
			at += 14
		}
		return at
	}
	half := (right - left - 30) / 2
	a := block(left, half, word("quote_from"), cmp.Or(q.Issuer, st.Name))
	b := block(left+half+30, half, word("quote_to"), strings.TrimSpace(q.Customer+"\n"+q.Address))
	y = max(a, b) + 20
	d.Text(left, y, 13, true, ink, word("ads_on_station", "station", st.Name))
	y += 16
	d.Text(left, y, 10.5, false, ink, word("from_day_to_day", "from", day(q.Start), "to", day(q.End)))
	y += 26
	// The columns: what, how many, each, in all.
	many, each, sum := right-165, right-80, right
	next := func(need float64) {
		if y+need > foot {
			d.Page()
			y = 60
		}
	}
	d.Text(left, y, 9, false, soft, word("quote_what"))
	ends(many, y, 9, false, soft, word("quote_how_many"))
	ends(each, y, 9, false, soft, word("quote_each"))
	ends(sum, y, 9, false, soft, word("quote_sum"))
	y += 6
	d.Box(left, y, right-left, .7, ink)
	y += 16
	for _, x := range q.Lines {
		what, more := x.Text, []string{}
		if what == "" {
			what = fmt.Sprintf("%s, %d:00 – %d:00", daysText(lang, x.Days), x.From, x.To)
			more = append(more, i18n.Plural(lang, float64(x.PerDay), "n_ads_a_day", "n", x.PerDay))
			if q.People && x.People >= 1 {
				n := math.Round(x.People)
				more = append(more, i18n.Plural(lang, n, "n_people_listening_on_average", "n", n))
			}
		}
		room := many - left - 60
		l := d.Wrap(what, 10.5, room, true)
		small := []string{}
		for _, s := range more {
			small = append(small, d.Wrap(s, 9, room, false)...)
		}
		next(float64(len(l))*14 + float64(len(small))*12 + 10)
		ends(many, y, 10.5, false, ink, strconv.Itoa(x.Count))
		ends(each, y, 10.5, false, ink, cash(x.Price))
		ends(sum, y, 10.5, false, ink, cash(int64(x.Count)*x.Price))
		for _, s := range l {
			d.Text(left, y, 10.5, true, ink, s)
			y += 14
		}
		for _, s := range small {
			d.Text(left, y-1, 9, false, soft, s)
			y += 12
		}
		y += 3
		d.Box(left, y-8, right-left, .5, rule)
		y += 8
	}
	s := SumQuote(q)
	next(90)
	y += 4
	row := func(label, n string, heavy bool) {
		size := 10.5
		if heavy {
			size = 14
			y += 6
		}
		d.Text(each-130, y, size, heavy, ink, label)
		ends(sum, y, size, heavy, ink, n)
		y += 17
	}
	if s.Discount > 0 || s.Tax > 0 {
		row(word("quote_subtotal"), cash(s.Lines), false)
	}
	if s.Discount > 0 {
		row(word("discount_of", "n", percentText(q.Discount*100, lang)), "−"+cash(s.Discount), false)
	}
	if s.Tax > 0 {
		row(strings.TrimSpace(cmp.Or(q.TaxName, word("quote_tax"))+" "+percentText(q.Tax, lang)), cash(s.Tax), false)
	}
	row(word("quote_total"), cash(s.Total), true)
	y += 8
	text := func(head, body string) {
		if body == "" {
			return
		}
		next(40)
		d.Text(left, y, 10.5, true, ink, head)
		y += 15
		for _, l := range d.Wrap(body, 9.5, right-left, false) {
			next(13)
			d.Text(left, y, 9.5, false, ink, l)
			y += 13
		}
		y += 10
	}
	notes := q.Notes
	if q.People && slices.ContainsFunc(q.Lines, func(x model.QuoteLine) bool { return x.People >= 1 }) {
		notes = strings.TrimSpace(notes + "\n" + word("how_the_people_of_a_quote_are_counted"))
	}
	text(word("quote_notes"), notes)
	text(word("quote_terms"), q.Terms)
	next(60)
	y = max(y+30, min(y+60, foot-20))
	d.Box(left, y, 170, .6, soft)
	d.Box(left+200, y, 220, .6, soft)
	d.Text(left, y+12, 9, false, soft, word("quote_date"))
	d.Text(left+200, y+12, 9, false, soft, word("quote_signature"))
	return d.Bytes()
}

// MailQuote sends a quote to its customer, and from then on it stays as it is.
func (e *Engine) MailQuote(q *model.Quote, words string) error {
	if q.Email == "" {
		return i18n.Err("write_the_email_of_the_customer")
	}
	st, lang, s := e.Station(), e.QuoteLang(q), e.app.AdSales(e.id)
	title := i18n.T(lang, "quote_number", "number", q.Number) + ", " + st.Name
	words = Clip(strings.TrimSpace(words), 3000)
	if words == "" {
		words = i18n.T(lang, "here_is_our_quote", "station", st.Name)
	}
	x := letter.Extra{Files: []letter.File{{Name: QuoteFile(q, lang), Type: "application/pdf", Data: e.QuotePDF(q)}}}
	if s.Mail != "" {
		x.Headers = append(x.Headers, [2]string{"Reply-To", "<" + s.Mail + ">"})
	}
	if err := e.app.SendPage([]string{q.Email}, title, words+"\n", "", x); err != nil {
		return err
	}
	now := time.Now()
	q.State, q.SentAt = "sent", &now
	return e.app.DB.Model(q).Select("State", "SentAt").Updates(q).Error
}

// QuoteFile is the name of the file of a quote.
func QuoteFile(q *model.Quote, lang string) string {
	return i18n.T(lang, "quote_number", "number", q.Number) + ".pdf"
}
