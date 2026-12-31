package core

import (
	"regexp"
	"slices"
	"strings"

	"gorm.io/gorm"

	"openregia/internal/model"
)

// Who plays a track is kept twice: as people read it, "Mina feat. Adriano Celentano", and as single artists, so that
// charts, searches and the distance between two tracks of the same artist recognize each of them. The guests are often
// written in the title only: "Acqua (feat. Mina, Celentano)".

var (
	between = regexp.MustCompile(`\s*[;\x00]\s*|\s+/\s+`) // always two artists. AC/DC has no spaces
	comma   = regexp.MustCompile(`\s*,\s*`)
	and     = regexp.MustCompile(`\s+(?:&|\+|/|(?i:and)|x|e|y|et|und)\s+`)

	guest = regexp.MustCompile(`(?i)(^|\s|[(\[])\s*(feat|ft|featuring)(\.\s*|\s+)`)
	along = regexp.MustCompile(`([(\[])(?:with|con)\s+(\p{Lu})`) // "(with Mina)", but not "(With You)" nor "(con te)"
	notNo = regexp.MustCompile(`^(?i:of|to|for|in|the)\b`)
	notMe = regexp.MustCompile(`^(?:I|Me|You|Us|Te|Voi|Noi)\b`)
	count = regexp.MustCompile(`(?i)(?:\d|\b(?:one|two|three|four|five|six|seven|eight|nine|ten))$`) // Six Ft. Under
	over  = regexp.MustCompile(`\s+[(\[]|\s+[-–—|]\s+|\s+//`)                                        // where the names are over: "ft. Mina - Radio Edit"

	// Names that have a separator inside. An "and" may be written "&" too.
	whole = regexp.MustCompile(`(?i)\b(?:` + strings.NewReplacer(" & ", " (?:&|and|e|y) ", "|", `\b|`, ".", `\.`).Replace(
		`Tyler, The Creator|Earth, Wind & Fire|Crosby, Stills, Nash & Young|Crosby, Stills & Nash|Emerson, Lake & Palmer|`+
			`Emerson, Lake & Powell|Peter, Paul & Mary|Blood, Sweat & Tears|Black Country, New Road|Dave Dee, Dozy, Beaky, Mick & Tich|`+
			`Simon & Garfunkel|Hall & Oates|Above & Beyond|Chase & Status|Iron & Wine|Years & Years|Sam & Dave|Sonny & Cher|`+
			`Brooks & Dunn|Big & Rich|Matt & Kim|Tegan & Sara|Belle & Sebastian|Angus & Julia Stone|Ike & Tina Turner|Aly & Fila|`+
			`Dan + Shay|Wisin & Yandel|Zion & Lennox|Chino & Nacho|Dan & Shay|Ricchi & Poveri|Paola & Chiara|Benji & Fede|Luca & Paolo`) + `)\b`)
	// What makes one name with what comes before: Sammy Davis, Jr. or Beatles, The, and after an "and", Kool & The Gang.
	tail  = regexp.MustCompile(`(?i)^(?:(?:jr|sr)\b\.?|(?:ii|iii|iv|the)\s*(?:$|[,;&)\]]))`)
	group = regexp.MustCompile(`(?i)^(?:the|his|her|le|la|gli|i|las|los|il|sons|friends|co|company|orchestra)\b`)
	alone = regexp.MustCompile(`(?i)^the (?:weeknd|chainsmokers|kid laroi|game|notorious|script|killers|roots|kolors)\b`)
)

// cut splits where the separator divides two names, and leaves alone those that have one inside.
func cut(s string, by *regexp.Regexp, one func(rest string) bool) []string {
	out, from, names := []string{}, 0, whole.FindAllStringIndex(s, -1)
	for _, m := range by.FindAllStringIndex(s, -1) {
		inside := slices.ContainsFunc(names, func(n []int) bool { return m[0] >= n[0] && m[1] <= n[1] })
		if !inside && !one(s[m[1]:]) {
			out, from = append(out, s[from:m[0]]), m[1]
		}
	}
	return append(out, s[from:])
}

func digit(s string) bool { return s != "" && s[0] >= '0' && s[0] <= '9' }

// atCommas splits "Mina, Celentano". 10,000 Maniacs are one.
func atCommas(s string) []string {
	return cut(s, comma, func(rest string) bool {
		return tail.MatchString(rest) || digit(rest) && strings.HasSuffix(s[:len(s)-len(rest)], ",")
	})
}

func atAnds(s string) []string {
	return cut(s, and, func(rest string) bool { return group.MatchString(rest) && !alone.MatchString(rest) })
}

// guests splits the names after a "feat.": there, an "&" divides two of them.
func guests(s string) (out []string) {
	for _, p := range between.Split(s, -1) {
		for _, p := range atCommas(p) {
			out = append(out, atAnds(p)...)
		}
	}
	for i, a := range out { // "A, B, and C"
		if l, r, ok := strings.Cut(a, " "); ok && (strings.EqualFold(l, "and") || l == "&") {
			out[i] = r
		}
	}
	return out
}

// SplitArtists finds the single artists in a line. An "&" alone doesn't split it, because it's often part of a name: it
// does at the end of a list, "Mina, Celentano & Battisti".
func SplitArtists(line string) []string {
	out := []string{}
	for _, p := range between.Split(line, -1) {
		main, more := p, ""
		if m := guest.FindStringSubmatchIndex(p); m != nil && m[0] > 0 && strings.TrimSpace(p[m[1]:]) != "" {
			main, more = p[:m[0]], p[m[1]:]
			if open := p[m[2]:m[3]]; open == "(" || open == "[" || strings.HasSuffix(main, "(") || strings.HasSuffix(main, "[") {
				main = strings.TrimRight(main, "([ ")
			}
			if !strings.ContainsAny(more, "([") { // what is left of "(feat. Somebody)"
				more = strings.TrimRight(more, ")] ")
			}
		}
		l := atCommas(main)
		if n := len(l) - 1; n > 0 {
			l = append(l[:n:n], atAnds(l[n])...)
		}
		out = append(out, l...)
		if more != "" {
			for _, m := range guest.Split(more, -1) {
				out = append(out, guests(m)...)
			}
		}
	}
	return cleanArtists(out)
}

// TitleGuests finds the artists that a title names: "(feat. Mina, Celentano)", "ft. Mina - Radio Edit", "(with Mina)".
func TitleGuests(title string) []string {
	out := []string{}
	take := func(from int, open string) {
		s := title[from:]
		if open != "" {
			deep := 1
			if i := strings.IndexFunc(s, func(r rune) bool {
				switch r {
				case '(', '[':
					deep++
				case ')', ']':
					deep--
				}
				return deep == 0
			}); i >= 0 {
				s = s[:i]
			}
		}
		if m := over.FindStringIndex(s); m != nil {
			s = s[:m[0]]
		}
		if m := guest.FindStringIndex(s); m != nil { // the next one is found by itself
			s = s[:m[0]]
		}
		if open == "" && !strings.ContainsAny(s, "([") {
			s = strings.TrimRight(s, ")] ")
		}
		out = append(out, guests(s)...)
	}
	for _, m := range guest.FindAllStringSubmatchIndex(title, -1) {
		before, open, word, dot := strings.TrimSpace(title[:m[2]]), strings.TrimSpace(title[m[2]:m[3]]), title[m[4]:m[5]], strings.Contains(title[m[6]:m[7]], ".")
		if open == "" && (before == "" || !strings.EqualFold(word, "featuring") && (count.MatchString(before) || !dot && strings.EqualFold(word, "feat") && notNo.MatchString(title[m[1]:]))) {
			continue // "Six Ft. Under", "No Small Feat of Mine"
		}
		if open == "" && strings.LastIndexAny(before, "([") > strings.LastIndexAny(before, ")]") { // "(Remix ft. Mina)"
			open = "("
		}
		take(m[1], open)
	}
	for _, m := range along.FindAllStringSubmatchIndex(title, -1) {
		if !notMe.MatchString(title[m[4]:]) {
			take(m[4], title[m[2]:m[3]])
		}
	}
	return cleanArtists(out)
}

func cleanArtists(list []string) []string {
	out := []string{}
	for _, a := range list {
		if a = strings.TrimSpace(a); a != "" && !slices.ContainsFunc(out, func(b string) bool { return strings.EqualFold(a, b) }) {
			out = append(out, a)
		}
	}
	return out
}

// withGuests adds the artists named in the title that are not in the list yet.
func withGuests(list []string, title string) []string {
	for _, g := range TitleGuests(title) {
		if !slices.ContainsFunc(list, func(a string) bool { return hasName(a, g) }) {
			list = append(slices.Clip(list), g)
		}
	}
	return list
}

// hasName tells if a name of the list already has this one inside, as "Mina & Celentano" has Mina.
func hasName(a, g string) bool {
	return strings.EqualFold(a, g) || slices.ContainsFunc(and.Split(a, -1), func(p string) bool { return strings.EqualFold(strings.TrimSpace(p), g) })
}

// CleanCredit tidies up two forms that somebody chose together.
func CleanCredit(m *model.Media) {
	m.Artist, m.Artists = strings.TrimSpace(m.Artist), cleanArtists(m.Artists)
}

// Credit keeps the two forms in step after a change: whoever writes only one of them gets the other. Guests written in
// a new title join the list, unless the list was changed too.
func Credit(old, m *model.Media) {
	CleanCredit(m)
	line, list := m.Artist != old.Artist, !slices.Equal(m.Artists, old.Artists)
	switch {
	case list && (!line || m.Artist == ""):
		m.Artist = strings.Join(m.Artists, ", ")
	case line && !list || len(m.Artists) == 0:
		m.Artists = withGuests(SplitArtists(m.Artist), m.Title)
	}
	if m.Title != old.Title && !list {
		m.Artists = withGuests(m.Artists, m.Title)
	}
}

// creditTags reads who plays from the tags of a file. ARTISTS is the list some programs, like Picard, write next to
// the line people read: when it's there, it counts more than what the line seems to say. The title is the new one.
func creditTags(t map[string]string, title string, m *model.Media) {
	line := firstTag(t, "artist", "album_artist", "albumartist")
	found, same := SplitArtists(line), false
	switch more := cleanArtists(between.Split(t["artists"], -1)); {
	case len(more) > 1 && len(more) >= len(between.Split(line, -1)), len(more) == 1 && more[0] == strings.TrimSpace(line):
		found = more
	}
	if strings.ContainsAny(line, ";\x00") {
		line = strings.Join(cleanArtists(between.Split(line, -1)), ", ")
	}
	if line == m.Artist && len(m.Artists) > 0 && (len(m.Artists) > len(found) || t["artists"] == "" || slices.Equal(m.Artists, found)) {
		found, same = m.Artists, title == m.Title // some files cannot keep the list: the one written here stays
	}
	if !same {
		found = withGuests(found, title)
	}
	m.Artist, m.Artists = line, found
}

// creditsRow remembers that the music was read again after OpenRegia learned to find the guests in the titles.
const creditsRow = "credits_read"

// fillArtists finds the single artists of the music that was there before OpenRegia told them apart, or before it
// looked for them in the titles too.
func (a *App) fillArtists() error {
	if a.DB.Select("key").Limit(1).Find(&model.SettingRow{}, "key = ?", creditsRow).RowsAffected > 0 {
		return nil
	}
	if err := a.DB.Exec(`UPDATE media SET artists = CASE WHEN trim(artist) = '' THEN '[]'::jsonb ELSE jsonb_build_array(trim(artist)) END WHERE artists IS NULL OR jsonb_typeof(artists) <> 'array'`).Error; err != nil {
		return err
	}
	var ms []model.Media
	if err := a.DB.Select("id", "title", "artist", "artists").Where(`artist ~* '[;/,]|\y(feat|ft|featuring)\y' OR title ~* '\y(feat|ft|featuring)\y|[[(](with|con) '`).
		FindInBatches(&ms, 500, func(tx *gorm.DB, _ int) error {
			for _, m := range ms {
				list := m.Artists
				if len(list) < 2 { // nobody chose a list by hand
					list = SplitArtists(m.Artist)
				}
				if list = withGuests(list, m.Title); slices.Equal(list, m.Artists) {
					continue
				}
				if err := a.DB.Model(&model.Media{}).Where("id = ?", m.ID).Select("artists").UpdateColumns(&model.Media{Artists: list}).Error; err != nil {
					return err
				}
			}
			return nil
		}).Error; err != nil {
		return err
	}
	return putRow(a.DB, creditsRow, true)
}

// together finds the tracks played by more than one artist.
func (a *App) together(ids []uint) map[uint][]string {
	out := map[uint][]string{}
	if len(ids) == 0 {
		return out
	}
	var ms []model.Media
	a.DB.Select("id", "artists").Where("id IN ? AND jsonb_array_length(CASE WHEN jsonb_typeof(artists) = 'array' THEN artists ELSE '[]' END) > 1", ids).Find(&ms)
	for _, m := range ms {
		out[m.ID] = m.Artists
	}
	return out
}
