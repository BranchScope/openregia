package core

import (
	"cmp"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The chapters of an episode, proposed from its words. There is no model that understands them: a chapter begins where the words
// change, all the more after a pause or a song, and takes its name from the words that are said there more than anywhere else. It is a
// first draft for a person to put right.

const (
	chapterStem  = 6    // letters: what comes after them is mostly the ending
	chapterCost  = 0.85 // how much better the words have to fit for one more chapter: with more, the chapters are fewer
	chaptersMost = 40
)

// Draft is what is proposed for an episode.
type Draft struct {
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Chapters    []model.Chapter `json:"chapters"`
}

// emptyWords say nothing of a subject, by language. Only those of four letters or more: the shorter ones never count.
var emptyWords = func() map[string]map[string]bool {
	m := map[string]map[string]bool{}
	for l, words := range map[string]string{
		"en": `about actually after again also always another anyone anything anyway april around august away back basically because been before being
best better between both call called calls came come comes coming could days december didn doesn doing done down each enough even
evening ever every everybody everyone everything everywhere february find finds first found friday from give goes going gonna good
goodbye great hand have having hello here hers himself hour hours idea into itself january july june just keep kind know last least less
like likes listen listeners listening literally little long look looking lots made make makes many march maybe mean means might minute
minutes monday month months more morning most much must myself need never next nice night nothing november october often okay once ones
only open other others ours over people person play played playing plays please probably quite rather ready really right said same
saturday saying says second seem seems seen september several shall should since some somebody someone something sometimes soon start
started still stories story stuff such sunday sure take talk talking tell than thank thanks that their them then there these they thing
things think this those though three through thursday time times today together told tomorrow tonight took true tuesday turn turned
under until upon used very want wanted wants ways wednesday week weeks welcome well went were what whatever when where wherever which
while whole whom whose will with within without word words would write wrote yeah year years yesterday your yours yourself`,
		"it": `abbia abbiamo adesso agli agosto alcune alcuni alla alle allo allora almeno altra altre altri altro anche ancora andare anni anno appena
aprile arriva arrivare arrivato ascolta ascoltare ascoltate ascoltatori ascolto assolutamente avendo avere avete aveva avevano avuto
bella bello bene benvenuti buona buonasera buongiorno capito casa caso cento cerca certo chiama chiamano ciao cinquanta cinque cioe come
comunque cosa cose cosi credere credo dalla dalle dallo davvero degli della delle dello dentro detto deve devi devo dice dicembre
diciamo dico dicono dieci dire domani domenica dopo dove dovrebbe dunque ecco entro erano esatto esempio essere fanno fare fatto
febbraio finche fine fino forse fosse fuori gennaio gente giorni giorno giovedi gira giugno giusto grande grazie hanno ieri infatti
inizio insieme insomma invece loro luglio lunedi magari maggio mano martedi marzo mattina meglio meno mentre mercoledi mese mesi mettere
mezzo minuti minuto modo molta molte molti molto nella nelle nello nessun nessuno niente nostra nostre nostri nostro notte nove novembre
nulla oggi ogni oltre oppure ore ormai otto ottobre ovviamente parlare parliamo parola parole parte pensare penso perche percio pero
persone piace poche pochi poco possiamo posso possono potrebbe praticamente prima primo probabilmente proprio puoi qualche qualcosa
qualcuno quale quali quando quanto quaranta quarto quasi quattro quella quelle quelli quello questa queste questi questo quindi sabato
salve sanno sapete sara saranno scritto scrive secondo sempre sentire sentite sento senza sera serve servono sette settembre settimana
settimane siamo siete solo sono soprattutto sotto spesso stamattina stanno stare stasera stata state stati stato stessa stesso storia
sulla sulle sullo tanta tante tanti tanto trasmissione trenta troppo trovare trovato tutta tutte tutti tutto ultima ultimo vado vanno
vede vedere vediamo venerdi venire venti venuto veramente verso viene vogliamo voglio volta volte vostra vostro vuole`,
		"es": `abril ademas agosto ahora algo alguien alguna algunas alguno algunos antes aquel aqui aunque bien buenas bueno buenos cada casi como
cosas cuando cuanto decir dentro desde despues dice dicen diciembre dijo domingo donde durante ella ellas ellos enero entonces entre
eran esta estaba estamos estan estar estas este esto estos estoy febrero gracias hace hacen hacer hacia hasta hola igual jueves julio
junio luego lunes martes marzo mayo mejor menos mientras miercoles misma mismo momento mucha muchas mucho muchos nada nadie nosotros
noviembre nuestra nuestro nueva nuevo nunca octubre otra otras otro otros para parece pero poder porque puede pueden pues quien quiere
sabado sabe sabemos segun septiembre sera sido siempre sigue sino sobre somos tambien tampoco tanto tenemos tener tiene tienen todas
todavia todo todos tres usted vamos veces verdad viernes vosotros`,
		"fr": `ainsi alors aout apres assez aujourd aussi autre autres avant avec avez avoir avons avril beaucoup bien bonjour cela celle celui ceux
chaque chose choses comme comment contre dans decembre deja depuis derriere deux devant dimanche dire disait dois donc elle elles encore
enfin entre etaient etait etes etre faire fait fallait faut fevrier fois font janvier jeudi juillet juin juste leur leurs lors lundi
maintenant mais mardi mars meme memes merci mercredi mieux moins moment notre nous novembre octobre parce parle parler parmi pendant
personne petit petite peut peuvent peux plus plusieurs plutot pour pourquoi pouvoir premier presque puis quand quel quelle quelque
quelques quoi rien samedi sans septembre sera seulement soit sommes sont sous souvent sujet tous tout toute toutes tres trop vendredi
vers veut voici voila voir votre vous vraiment`,
		"de": `aber alle allem allen aller alles also andere anderen april auch august bald beim bereits besser bist dabei dafur damit danach dann
darauf darum dass deine denn dezember dienstag donnerstag dort durch eben eigentlich eine einem einen einer eines einfach einmal etwa
etwas euch eure februar freitag ganz genau gerade gesagt gibt gleich gute guten haben habt hallo hast hatte hatten heute hier ihnen ihre
ihrem ihren immer januar jede jeder jedes jetzt juli juni kann kannst kein keine konnen konnte leute mache machen macht marz mehr mein
meine mich mittwoch montag morgen muss mussen nach naturlich nicht nichts noch november oder ohne oktober samstag schon sehr sein seine
seit selbst september sich sind sogar sollte sondern sonntag uber unser unsere unter viel viele vielen vielleicht waren warum weil
weiter welche wenn werden wieder will wird wirklich wollen worden wurde wurden zeit zwar zwischen`,
		"pt": `abril agora agosto ainda algum alguma alguns antes apenas aquela aquele aqui assim bastante cada coisa coisas comigo depois desde deste
dezembro dizer dois domingo eles embora entao entre essa esse esta estamos estao estar este estou fazem fazer fevereiro foram gente hoje
isso isto janeiro julho junho junto lado maio maior mais marco melhor menos mesma mesmo muita muitas muito muitos nada nenhum nessa
nesse nossa nosso novembro nunca obrigado onde ontem outra outras outro outros outubro para pela pelo pode podem pois porque posso pouca
pouco quais qual qualquer quando quanto quarta quase quem quer quinta sabado sabe segunda sempre sendo sera seria setembro sexta sobre
tambem tanto temos tenho terca tinha toda todas todo todos tudo vamos vezes voce voces`,
	} {
		m[l] = map[string]bool{}
		for w := range strings.FieldsSeq(words) {
			m[l][w] = true
		}
	}
	return m
}()

// term is how a word counts: without accents and ending. Empty when it says nothing.
func term(w string, empty map[string]bool) string {
	if n := utf8.RuneCountInString(w); n < 4 || empty[w] {
		return ""
	} else if n > chapterStem {
		w = string([]rune(w)[:chapterStem])
	}
	if strings.IndexFunc(w, unicode.IsLetter) < 0 {
		return ""
	}
	return w
}

// talk is a sentence, as the search for the chapters sees it.
type talk struct {
	from, to float64
	text     string
	words    []string // as they were said
	terms    []string // of each word: empty for those that say nothing
	pairs    []string // where words have no spaces between them: they tell where the subject changes, but are no name for it
	rest     float64  // seconds without words before it, songs included
}

var apostrophes = strings.NewReplacer("'", "' ", "’", "’ ")

func talks(t *Transcript) (out []talk) {
	end, empty := 0., emptyWords[t.Language]
	for _, p := range t.Phrases {
		if p.Music && len(out) > 0 { // what is sung is not a subject
			continue
		}
		x := talk{from: p.From, to: p.To, text: p.Text, rest: p.From - end}
		end = p.To
		before := ""
		// "l'aglio" is two words: a name can begin with the second.
		for w := range strings.FieldsSeq(apostrophes.Replace(p.Text)) {
			for b := range strings.FieldsSeq(string(bare(nil, w))) {
				if r, _ := utf8.DecodeRuneInString(b); ideogram(r) { // two characters next to each other are the nearest thing to a word
					if before != "" {
						x.pairs = append(x.pairs, before+b)
					}
					before = b
					continue
				}
				x.words, x.terms, before = append(x.words, w), append(x.terms, term(b, empty)), ""
			}
		}
		out = append(out, x)
	}
	return out
}

// borders finds where the subject changes, as the first sentence of each chapter. Of all the ways to divide the talk it takes the one
// in which the words of each piece are the easiest to foresee from the others of the same piece (Utiyama and Isahara, 2001), with a
// price for each piece that is lower after a pause.
func borders(l []talk, cost float64) []int {
	n := len(l)
	ids, sents, all := map[string]int{}, make([][]int, n), 0
	seen := map[string]int{}
	for i := range l {
		for _, w := range slices.Concat(l[i].terms, l[i].pairs) {
			if w != "" {
				seen[w]++
			}
		}
	}
	for i := range l {
		for _, w := range slices.Concat(l[i].terms, l[i].pairs) {
			if w == "" || seen[w] < 2 { // a word said once ties nothing together
				continue
			}
			if _, ok := ids[w]; !ok {
				ids[w] = len(ids)
			}
			sents[i] = append(sents[i], ids[w])
			all++
		}
	}
	if all == 0 {
		return []int{0}
	}
	short := min(max(l[n-1].to/40, 20), 90) // seconds: in an hour, no chapter of less than a minute and a half
	k, price := float64(len(ids)), math.Log(float64(all))*cost
	best, from := make([]float64, n+1), make([]int, n+1)
	count := make([]int, len(ids))
	for i := 1; i <= n; i++ {
		best[i] = math.Inf(1)
	}
	for i := range n {
		if math.IsInf(best[i], 1) {
			continue
		}
		clear(count)
		size, sum := 0., 0.
		open := price
		if i > 0 {
			open -= price * min(l[i].rest/12, .5)
		}
		for j := i; j < n; j++ {
			for _, w := range sents[j] {
				c := float64(count[w])
				sum += (c+1)*math.Log(c+2) - c*math.Log(c+1)
				count[w]++
				size++
			}
			until := l[n-1].to
			if j+1 < n {
				until = l[j+1].from
			}
			if until-l[i].from < short && !(i == 0 && j == n-1) {
				continue
			}
			if c := best[i] + open + size*math.Log(size+k) - sum; c < best[j+1] {
				best[j+1], from[j+1] = c, i
			}
		}
	}
	var out []int
	for i := n; i > 0; i = from[i] {
		out = append(out, from[i])
	}
	slices.Reverse(out)
	for len(out) > chaptersMost { // the weakest go: those with the shortest pause
		i := 1
		for j := 2; j < len(out); j++ {
			if l[out[j]].rest < l[out[i]].rest {
				i = j
			}
		}
		out = slices.Delete(out, i, i+1)
	}
	return out
}

// naming knows how often each word is said in each chapter, and in how many of them.
type naming struct {
	in    []map[string]int
	where map[string]int
}

func names(l []talk, cuts []int) *naming {
	x := &naming{where: map[string]int{}}
	for c, a := range cuts {
		m := map[string]int{}
		for _, s := range l[a:after(cuts, c, len(l))] {
			for _, w := range s.terms {
				if w != "" {
					m[w]++
				}
			}
		}
		for w := range m {
			x.where[w]++
		}
		x.in = append(x.in, m)
	}
	return x
}

func after(cuts []int, c, n int) int {
	if c+1 < len(cuts) {
		return cuts[c+1]
	}
	return n
}

// weight is how much a word belongs to a chapter.
func (x *naming) weight(c int, w string) float64 {
	n := x.in[c][w]
	if n == 0 {
		return 0
	}
	return math.Log(1+float64(n)) * math.Log(1+float64(len(x.in))/float64(x.where[w]))
}

// name is made of the words said together that belong to the chapter most of all: at most two groups of them.
func (x *naming) name(l []talk, c int) []string {
	type group struct {
		text  string
		terms []string
		score float64
		n     int
	}
	found := map[string]*group{}
	for _, s := range l {
		for i := range s.terms {
			if s.terms[i] == "" {
				continue
			}
			sum, g, held := 0., []string{}, 0
			for j := i; j < len(s.terms) && j < i+4; j++ {
				if w := s.terms[j]; w == "" {
					if held++; held > 1 { // "garden of roses", not "garden and then the roses"
						break
					}
					continue
				} else if sum += x.weight(c, w); slices.Contains(g, w) {
					break
				} else {
					g, held = append(g, w), 0
				}
				key := strings.Join(g, " ")
				f := found[key]
				if f == nil {
					f = &group{text: strings.TrimFunc(strings.NewReplacer("' ", "'", "’ ", "’").Replace(strings.Join(s.words[i:j+1], " ")), sign), terms: slices.Clone(g)}
					found[key] = f
				}
				f.n++
				f.score = sum / math.Sqrt(float64(len(g))) * math.Log(1+float64(f.n))
				if strings.ContainsAny(s.words[j][len(s.words[j])-1:], ".,;:!?") { // the next word is of another thing
					break
				}
			}
		}
	}
	list := make([]*group, 0, len(found))
	for _, f := range found {
		list = append(list, f)
	}
	slices.SortFunc(list, func(a, b *group) int { return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.text, b.text)) })
	var out []string
	var used []string
	for _, f := range list {
		if len(out) == 2 || len(out) == 1 && f.score < list[0].score/2 {
			break
		}
		if slices.ContainsFunc(f.terms, func(w string) bool { return slices.Contains(used, w) }) {
			continue
		}
		out, used = append(out, f.text), append(used, f.terms...)
	}
	return out
}

func sign(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// summary takes the sentence that says most of each of the longest chapters.
func (x *naming) summary(l []talk, cuts []int) string {
	long := func(c int) float64 { return l[after(cuts, c, len(l))-1].to - l[cuts[c]].from }
	order := make([]int, len(cuts))
	for c := range order {
		order[c] = c
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(long(b), long(a)) })
	order = order[:min(3, len(order))]
	slices.Sort(order)
	var out []string
	for _, c := range order {
		best, most := "", 0.
		for _, s := range l[cuts[c]:after(cuts, c, len(l))] {
			n := utf8.RuneCountInString(s.text)
			if n < 40 || n > 240 {
				continue
			}
			sum, seen := 0., map[string]bool{}
			for _, w := range s.terms {
				if w != "" && !seen[w] {
					sum, seen[w] = sum+x.weight(c, w), true
				}
			}
			if sum /= math.Sqrt(float64(len(s.words)) + 5); sum > most {
				best, most = s.text, sum
			}
		}
		if best != "" {
			out = append(out, upperFirst(best))
		}
	}
	return strings.Join(out, " ")
}

// Draft proposes the chapters, a title and a description. many is -1 for fewer chapters and 1 for more. There are none when it is all one
// subject.
func (t *Transcript) Draft(many int) *Draft {
	d := &Draft{Chapters: []model.Chapter{}}
	l := talks(t)
	if len(l) == 0 {
		return d
	}
	cuts := borders(l, chapterCost*math.Pow(1.6, -float64(many)))
	x := names(l, cuts)
	var title []string
	for c, a := range cuts {
		at := 0.
		if c > 0 {
			at = math.Floor(l[a].from) // a moment before the first word
		}
		n := x.name(l[a:after(cuts, c, len(l))], c)
		if len(n) > 0 && len(title) < 3 {
			title = append(title, n[0])
		}
		d.Chapters = append(d.Chapters, model.Chapter{At: at, Title: upperFirst(strings.Join(n, ", "))})
	}
	if len(cuts) < 2 {
		d.Chapters = d.Chapters[:0]
	}
	d.Title, d.Description = upperFirst(strings.Join(title, ", ")), x.summary(l, cuts)
	return d
}

// Marks are the chapters to publish: in order, and not beyond the end of the sound.
func Marks(e *model.Episode) []model.Chapter {
	out := []model.Chapter{}
	for _, c := range e.Chapters {
		if e.Length == 0 || c.At < e.Length {
			out = append(out, c)
		}
	}
	return out
}

func fileMarks(e *model.Episode) (out []audio.Mark) {
	for _, c := range Marks(e) {
		out = append(out, audio.Mark{At: c.At, Title: c.Title})
	}
	return out
}

// InFile tells whether the chapters of an episode are also inside its file: only an MP3 has a place for them that every app reads.
func InFile(e *model.Episode, file string) bool {
	return len(e.Chapters) > 0 && cmp.Or(e.Mime, audio.Mime(file)) == "audio/mpeg"
}

// WithChapters is the sound of an episode with its chapters in it.
func WithChapters(e *model.Episode, f io.ReadSeeker) (io.ReadSeeker, error) {
	return audio.WithChapters(f, fileMarks(e), e.Length)
}

// SetChapters puts them in order, and says what is wrong with them.
func SetChapters(e *model.Episode, l []model.Chapter) error {
	if len(l) > 100 {
		return i18n.Err("too_many_chapters")
	}
	slices.SortStableFunc(l, func(a, b model.Chapter) int { return cmp.Compare(a.At, b.At) })
	for i := range l {
		l[i].Title = strings.Join(strings.Fields(l[i].Title), " ")
		switch c := l[i]; {
		case c.Title == "" || utf8.RuneCountInString(c.Title) > 200:
			return i18n.Err("give_each_chapter_a_title")
		case c.At < 0 || math.IsNaN(c.At) || e.Length > 0 && c.At >= e.Length:
			return i18n.Err("a_chapter_begins_after_the_end")
		case i > 0 && c.At-l[i-1].At < 1:
			return i18n.Err("two_chapters_begin_together")
		}
	}
	e.Chapters = l
	return nil
}

// ChapterList is for the apps that only read the description.
func ChapterList(l []model.Chapter) string {
	var b strings.Builder
	for _, c := range l {
		s := int(c.At)
		if s >= 3600 {
			fmt.Fprintf(&b, "%d:", s/3600)
		}
		fmt.Fprintf(&b, "%02d:%02d %s\n", s/60%60, s%60, c.Title)
	}
	return strings.TrimSpace(b.String())
}

// moveChapters follows the sound when other pieces of the same recording are taken out.
func moveChapters(l []model.Chapter, old, now []audio.Cut) (out []model.Chapter) {
	for _, c := range l {
		at := c.At
		for _, x := range old {
			if at >= x[0] {
				at += x[1] - x[0]
			}
		}
		if c.At, _ = afterCuts(at, now); len(out) == 0 || c.At-out[len(out)-1].At >= 1 {
			out = append(out, c)
		}
	}
	return out
}
