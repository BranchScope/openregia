package core

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/model"
)

// When an old tape was recorded: the name of its file says it, or somebody in it ("it is Sunday, the third of May"), or what the program
// that copied it wrote in the file, which is often the day of the copy. These are proposals: a person decides.

const firstYear = 1920

// calendar is how a language says a date. The accents are gone: see bare.
type calendar struct {
	months, week []string       // of a word, its beginning is enough: from the third letter
	days         map[string]int // how the days of the month are said
	today        []string       // what comes before the day it is
	join         []string       // what can be between the day, the month and the year
}

func dayWords(from int, words string) map[string]int {
	out := map[string]int{}
	for i, w := range strings.Split(words, ",") {
		for _, x := range strings.Split(w, "/") {
			out[x] = from + i
		}
	}
	return out
}

var calendars = map[string]calendar{
	"en": {strings.Fields("january february march april may june july august september october november december"), strings.Fields("sunday monday tuesday wednesday thursday friday saturday"),
		dayWords(1, "first/one,second/two,third/three,fourth/four,fifth/five,sixth/six,seventh/seven,eighth/eight,ninth/nine,tenth/ten,eleventh/eleven,twelfth/twelve,thirteenth/thirteen,fourteenth/fourteen,fifteenth/fifteen,sixteenth/sixteen,seventeenth/seventeen,eighteenth/eighteen,nineteenth/nineteen,twentieth/twenty,twenty first/twenty one,twenty second/twenty two,twenty third/twenty three,twenty fourth/twenty four,twenty fifth/twenty five,twenty sixth/twenty six,twenty seventh/twenty seven,twenty eighth/twenty eight,twenty ninth/twenty nine,thirtieth/thirty,thirty first/thirty one"),
		[]string{"today is", "it is", "it s", "today", "this is"}, strings.Fields("the of in")},
	"it": {strings.Fields("gennaio febbraio marzo aprile maggio giugno luglio agosto settembre ottobre novembre dicembre"), strings.Fields("domenica lunedi martedi mercoledi giovedi venerdi sabato"),
		dayWords(1, "primo/uno,due,tre,quattro,cinque,sei,sette,otto,nove,dieci,undici,dodici,tredici,quattordici,quindici,sedici,diciassette,diciotto,diciannove,venti,ventuno,ventidue,ventitre,ventiquattro,venticinque,ventisei,ventisette,ventotto,ventinove,trenta,trentuno"),
		[]string{"oggi e", "e", "oggi", "siamo a", "siamo al"}, strings.Fields("il di del dell l")},
	"es": {strings.Fields("enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre"), strings.Fields("domingo lunes martes miercoles jueves viernes sabado"),
		dayWords(1, "primero/uno,dos,tres,cuatro,cinco,seis,siete,ocho,nueve,diez,once,doce,trece,catorce,quince,dieciseis,diecisiete,dieciocho,diecinueve,veinte,veintiuno,veintidos,veintitres,veinticuatro,veinticinco,veintiseis,veintisiete,veintiocho,veintinueve,treinta,treinta y uno"),
		[]string{"hoy es", "es", "hoy", "estamos a"}, strings.Fields("el de del")},
	"fr": {strings.Fields("janvier fevrier mars avril mai juin juillet aout septembre octobre novembre decembre"), strings.Fields("dimanche lundi mardi mercredi jeudi vendredi samedi"),
		dayWords(1, "premier/1er,deux,trois,quatre,cinq,six,sept,huit,neuf,dix,onze,douze,treize,quatorze,quinze,seize,dix sept,dix huit,dix neuf,vingt,vingt et un,vingt deux,vingt trois,vingt quatre,vingt cinq,vingt six,vingt sept,vingt huit,vingt neuf,trente,trente et un"),
		[]string{"nous sommes", "aujourd hui", "c est", "on est"}, strings.Fields("le de l an en")},
	"de": {strings.Fields("januar februar marz april mai juni juli august september oktober november dezember"), strings.Fields("sonntag montag dienstag mittwoch donnerstag freitag samstag"),
		dayWords(1, "erste/ersten,zweite/zweiten,dritte/dritten,vierte/vierten,funfte/funften,sechste/sechsten,siebte/siebten,achte/achten,neunte/neunten,zehnte/zehnten,elfte/elften,zwolfte/zwolften,dreizehnte/dreizehnten,vierzehnte/vierzehnten,funfzehnte/funfzehnten,sechzehnte/sechzehnten,siebzehnte/siebzehnten,achtzehnte/achtzehnten,neunzehnte/neunzehnten,zwanzigste/zwanzigsten,einundzwanzigste/einundzwanzigsten,zweiundzwanzigste/zweiundzwanzigsten,dreiundzwanzigste/dreiundzwanzigsten,vierundzwanzigste/vierundzwanzigsten,funfundzwanzigste/funfundzwanzigsten,sechsundzwanzigste/sechsundzwanzigsten,siebenundzwanzigste/siebenundzwanzigsten,achtundzwanzigste/achtundzwanzigsten,neunundzwanzigste/neunundzwanzigsten,dreissigste/dreissigsten,einunddreissigste/einunddreissigsten"),
		[]string{"heute ist", "es ist", "heute", "wir haben"}, strings.Fields("der den dem im")},
	"pt": {strings.Fields("janeiro fevereiro marco abril maio junho julho agosto setembro outubro novembro dezembro"), strings.Fields("domingo segunda terca quarta quinta sexta sabado"),
		dayWords(1, "primeiro/um,dois,tres,quatro,cinco,seis,sete,oito,nove,dez,onze,doze,treze,catorze/quatorze,quinze,dezesseis/dezasseis,dezessete/dezassete,dezoito,dezenove/dezanove,vinte,vinte e um,vinte e dois,vinte e tres,vinte e quatro,vinte e cinco,vinte e seis,vinte e sete,vinte e oito,vinte e nove,trinta,trinta e um"),
		[]string{"hoje e", "e", "hoje", "estamos a"}, strings.Fields("o de do feira")},
}

// saidDay is a date in some words. What is not there is 0.
type saidDay struct {
	year, month, day int
	week             int  // from 1, Sunday
	today            bool // it is said to be the day it is
	from, to         int  // the words
}

func (d saidDay) String() string {
	switch {
	case d.year > 0 && d.month > 0 && d.day > 0:
		return fmt.Sprintf("%04d-%02d-%02d", d.year, d.month, d.day)
	case d.year > 0 && d.month > 0:
		return fmt.Sprintf("%04d-%02d", d.year, d.month)
	case d.year > 0:
		return strconv.Itoa(d.year)
	}
	return fmt.Sprintf("%02d-%02d", d.month, d.day)
}

// real tells whether the calendar has it and it is not still to come.
func (d saidDay) real(now time.Time) bool {
	if d.year > 0 && (d.year < firstYear || d.year > now.Year()) || d.month > 12 || d.day > 31 {
		return false
	}
	if d.day == 0 || d.month == 0 {
		return d.day == 0
	}
	y := cmp.Or(d.year, 2000) // a leap year
	t := time.Date(y, time.Month(d.month), d.day, 12, 0, 0, 0, time.UTC)
	return t.Day() == d.day && (d.year == 0 || t.Before(now.AddDate(0, 0, 1)))
}

// years are those when that day was that day of the week.
func (d saidDay) years(now time.Time) (out []int) {
	for y := max(firstYear, 1950); y <= now.Year(); y++ {
		if t := time.Date(y, time.Month(d.month), d.day, 12, 0, 0, 0, time.UTC); int(t.Weekday()) == d.week-1 && t.Day() == d.day && !t.After(now) {
			out = append(out, y)
		}
	}
	return out
}

// fullYear makes 1987 of 87.
func fullYear(y int, now time.Time) int {
	if y >= 100 {
		return y
	}
	if y+2000 <= now.Year() {
		return y + 2000
	}
	return y + 1900
}

func numberIn(s string) (n int, rest string) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i > 4 {
		return -1, s
	}
	n, _ = strconv.Atoi(s[:i])
	return n, s[i:]
}

// daysSaid finds the dates in some words without accents and signs. In the name of a file the months can be cut: "3 mag 87".
func daysSaid(words []string, l calendar, short bool, now time.Time) (out []saidDay) {
	is := func(w string, list []string) int {
		for i, x := range list {
			if w == x || short && len(w) >= 3 && strings.HasPrefix(x, w) {
				return i + 1
			}
		}
		return 0
	}
	at := func(i int) string {
		if i >= 0 && i < len(words) {
			return words[i]
		}
		return ""
	}
	// day reads the day that begins, or ends, at i.
	day := func(i int, back bool) (n, edge int) {
		for many := 3; many > 0; many-- {
			a, b := i, i+many
			if back {
				a, b = i-many+1, i+1
			}
			if a >= 0 && b <= len(words) {
				if n := l.days[strings.Join(words[a:b], " ")]; n > 0 {
					if back {
						return n, a
					}
					return n, b
				}
			}
		}
		if n, rest := numberIn(at(i)); n > 0 && n <= 31 && slices.Contains([]string{"", "st", "nd", "rd", "th", "er", "o", "a"}, rest) {
			if back {
				return n, i
			}
			return n, i + 1
		}
		return 0, i
	}
	year := func(i int) (int, int) {
		for slices.Contains(l.join, at(i)) {
			i++
		}
		if n, rest := numberIn(at(i)); rest == "" && len(at(i)) == 4 && n >= firstYear && n <= now.Year() {
			return n, i + 1
		} else if rest == "" && len(at(i)) == 2 && n > 31 {
			return fullYear(n, now), i + 1
		}
		if n, k := spokenYear(words, i); n > 0 {
			return n, k
		}
		return 0, i
	}
	for i := range words {
		m := is(words[i], l.months)
		if m == 0 {
			continue
		}
		d := saidDay{month: m, from: i, to: i + 1}
		k := i - 1
		for k > 0 && slices.Contains(l.join, at(k)) {
			k--
		}
		if n, a := day(k, true); n > 0 && k >= 0 { // the third of May
			d.day, d.from = n, a
			if y, b := year(i + 1); y > 0 {
				d.year, d.to = y, b
			}
		} else { // May the third, or only May 1987
			k = i + 1
			for k < len(words) && slices.Contains(l.join, at(k)) {
				k++
			}
			if y, b := year(k); y > 0 {
				d.year, d.to = y, b
			} else if n, b := day(k, false); n > 0 {
				d.day, d.to = n, b
				if y, b := year(b); y > 0 {
					d.year, d.to = y, b
				}
			}
		}
		if d.day == 0 && d.year == 0 { // "may" is a word too
			continue
		}
		a := d.from
		for a > 0 && slices.Contains(l.join, at(a-1)) {
			a--
		}
		if n := is(at(a-1), l.week); n > 0 && !short {
			d.week, d.from, a = n, a-1, a-1
			for a > 0 && slices.Contains(l.join, at(a-1)) {
				a--
			}
		}
		for _, t := range l.today {
			x := strings.Fields(t)
			if a >= len(x) && slices.Equal(words[a-len(x):a], x) {
				d.today, d.from = true, a-len(x)
				break
			}
		}
		if d.real(now) {
			out = append(out, d)
		}
	}
	return out
}

var tens = map[string]int{"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50, "sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90}

var decades = []struct {
	name string
	n    int
}{{"venti", 20}, {"trenta", 30}, {"quaranta", 40}, {"cinquanta", 50}, {"sessanta", 60}, {"settanta", 70}, {"ottanta", 80}, {"novanta", 90}}

// spokenYear reads nineteen eighty-seven and millenovecentottantasette. The other languages write their years in figures.
func spokenYear(w []string, i int) (year, end int) {
	if i < len(w) && w[i] == "nineteen" && i+1 < len(w) {
		if t := tens[w[i+1]]; t > 0 {
			if i+2 < len(w) {
				if u := calendars["en"].days[w[i+2]]; u > 0 && u < 10 {
					return 1900 + t + u, i + 3
				}
			}
			return 1900 + t, i + 2
		}
	}
	for _, hundreds := range []string{"millenovecento", "millenovecent"} { // millenovecentottanta
		if i >= len(w) {
			break
		}
		s, ok := strings.CutPrefix(w[i], hundreds)
		if !ok {
			continue
		}
		for _, d := range decades {
			for _, name := range []string{d.name, d.name[:len(d.name)-1]} { // ottanta, ottantuno
				if u, ok := strings.CutPrefix(s, name); ok {
					if n := calendars["it"].days[u]; n > 0 && n < 10 || u == "" && name == d.name {
						return 1900 + d.n + n, i + 1
					}
				}
			}
		}
	}
	return 0, i
}

var (
	digits8  = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)(\d\d)(\d\d)(?:\D|$)`)
	yearDay  = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)[-._ ](\d\d?)[-._ ](\d\d?)(?:\D|$)`)
	yearOnly = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)[-._ ](\d\d)(?:\D|$)`)
	dayYear  = regexp.MustCompile(`(?:^|\D)(\d\d?)[-._ /](\d\d?)[-._ /]((?:19|20)?\d\d)(?:\D|$)`)
	justYear = regexp.MustCompile(`(?:^|\D)((?:19|20)\d\d)(?:\D|$)`)
)

// daysInName reads the dates in the name of a file, and says what is left of the name.
func daysInName(name string, now time.Time) (out []saidDay, rest string) {
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	cut := func(m []int) string { return name[:m[2]] + " " + name[m[len(m)-1]:] }
	for i, re := range []*regexp.Regexp{digits8, yearDay, dayYear} {
		m := re.FindStringSubmatchIndex(name)
		if m == nil {
			continue
		}
		a, b, c := num(name[m[2]:m[3]]), num(name[m[4]:m[5]]), num(name[m[6]:m[7]])
		l := []saidDay{{year: a, month: b, day: c}}
		if i == 2 { // 3/5 is the third of May, or the fifth of March in America
			c = fullYear(c, now)
			l = []saidDay{{year: c, month: b, day: a}, {year: c, month: a, day: b}}
		}
		for _, d := range l {
			if d.real(now) && d.day > 0 && d.month > 0 && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
		if len(out) > 0 {
			return out, cut(m)
		}
	}
	words := strings.Fields(string(bare(nil, name)))
	for _, lang := range []string{"en", "it", "es", "fr", "de", "pt"} {
		if l := daysSaid(words, calendars[lang], true, now); len(l) > 0 && l[0].year > 0 {
			return l[:1], strings.Join(slices.Concat(words[:l[0].from], words[l[0].to:]), " ")
		}
	}
	for _, re := range []*regexp.Regexp{yearOnly, justYear} {
		if m := re.FindStringSubmatchIndex(name); m != nil {
			d := saidDay{year: num(name[m[2]:m[3]])}
			if len(m) > 4 {
				d.month = num(name[m[4]:m[5]])
			}
			if d.real(now) {
				return []saidDay{d}, cut(m)
			}
		}
	}
	return nil, name
}

// daysOf puts together all that says when a tape is of, the most likely first.
func daysOf(name string, tags map[string]string, t *Transcript, now time.Time) []model.TapeDay {
	type sure struct {
		model.TapeDay
		rank int
	}
	var l []sure
	add := func(rank int, x model.TapeDay) {
		if i := slices.IndexFunc(l, func(y sure) bool { return y.Day == x.Day }); i < 0 {
			l = append(l, sure{x, rank})
		} else if rank < l[i].rank {
			l[i] = sure{x, rank}
		}
	}
	named, _ := daysInName(name, now)
	year := 0
	for _, d := range named {
		year = d.year
		rank := 0
		if d.day == 0 {
			rank = 5
		}
		add(rank, model.TapeDay{Day: d.String(), From: "name", Said: name})
	}
	tagged := tagDay(tags, now)
	if tagged.year > 0 {
		add(6, model.TapeDay{Day: tagged.String(), From: "file", Said: tagged.String()})
	}
	if t != nil {
		for _, p := range t.Phrases {
			words := strings.Fields(string(bare(nil, p.Text)))
			cal, ok := calendars[t.Language]
			if !ok {
				break
			}
			for _, d := range daysSaid(words, cal, false, now) {
				if d.day == 0 {
					continue // "in May 1987" is a story
				}
				x := model.TapeDay{From: "words", Said: p.Text, At: p.From}
				rank := 4
				if d.today {
					rank = 1
				}
				if d.year == 0 && year > 0 { // the name of the file has the year
					d.year, rank = year, rank+1
					if !d.real(now) || d.week > 0 && !slices.Contains(d.years(now), year) {
						continue
					}
				}
				if d.year == 0 {
					rank += 2
					if d.week > 0 {
						x.Years = d.years(now)
					}
				}
				x.Day = d.String()
				add(rank, x)
			}
		}
	}
	slices.SortStableFunc(l, func(x, y sure) int { return x.rank - y.rank })
	out := []model.TapeDay{}
	for _, x := range l[:min(len(l), 8)] {
		out = append(out, x.TapeDay)
	}
	return out
}

func tagDay(tags map[string]string, now time.Time) saidDay {
	for _, k := range []string{"date", "originaldate", "year", "icrd", "creation_time"} {
		if m := regexp.MustCompile(`^(\d{4})(?:-(\d\d))?(?:-(\d\d))?`).FindStringSubmatch(tags[k]); m != nil {
			d := saidDay{}
			d.year, _ = strconv.Atoi(m[1])
			d.month, _ = strconv.Atoi(m[2])
			d.day, _ = strconv.Atoi(m[3])
			if d.real(now) {
				return d
			}
		}
	}
	return saidDay{}
}

// DayTime is when a date of an old tape is, for the lists in order of time: 1987 is its first day.
func DayTime(day string, loc *time.Location) (time.Time, bool) {
	for _, f := range []string{"2006-01-02", "2006-01", "2006"} {
		if t, err := time.ParseInLocation(f, day, loc); err == nil && t.Year() >= firstYear && t.Before(time.Now()) {
			return t.Add(12 * time.Hour), true
		}
	}
	return time.Time{}, false
}
