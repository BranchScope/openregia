package core

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/video"
)

// What Amazon wants to publish a skill: who it is, and what people can say to it. The words are here and not among the
// texts of the interface, because each language has rules of its own about them:
// https://developer.amazon.com/docs/alexa/custom-skills/choose-the-invocation-name-for-a-custom-skill.html

var alexaID = regexp.MustCompile(`^amzn1\.ask\.skill\.[0-9a-fA-F-]{36}$`)

// alexaLocales are the countries of each language that Alexa speaks.
var alexaLocales = map[string][]string{
	"de": {"de-DE"}, "en": {"en-US", "en-GB", "en-AU", "en-CA", "en-IN"}, "es": {"es-ES", "es-MX", "es-US"}, "fr": {"fr-FR", "fr-CA"},
	"it": {"it-IT"}, "ja": {"ja-JP"}, "nl": {"nl-NL"}, "pt": {"pt-BR"},
}

// AlexaLanguages are the languages a skill can have.
func AlexaLanguages() []string { return []string{"de", "en", "es", "fr", "it", "ja", "nl", "pt"} }

// AlexaLanguage is the one closest to that of OpenRegia.
func AlexaLanguage(of string) string {
	switch {
	case alexaLocales[of] != nil:
		return of
	case of == "nap" || of == "vec" || strings.HasPrefix(of, "it"):
		return "it"
	}
	return "en"
}

// alexaWords are what people say once the skill is open, or in one breath together with its name.
type alexaWords struct {
	play, song []string
	examples   []string // for the page of the skill. {} is its name
	small      string   // articles and prepositions: a name of two words can have none
	never      string   // what opens a skill, and what Alexa answers to: no name can have them
}

var alexaSpeech = map[string]alexaWords{
	"it": {[]string{"metti la radio", "fai partire la radio", "accendi la radio", "fammi sentire la radio", "fammi sentire la diretta"},
		[]string{"cosa c'è in onda", "che cosa c'è in onda", "che canzone è questa", "che canzone è", "come si chiama questa canzone", "chi canta", "cosa stai suonando", "chi c'è in onda"},
		[]string{"Alexa, apri {}", "Alexa, chiedi a {} cosa c'è in onda", "Alexa, chiedi a {} che canzone è questa"},
		"il lo la i gli le uno una un l' un' a ad di da in con su per tra fra al allo alla ai agli alle del dello della dei degli delle dal dalla nel nella sul sulla mio mia tuo tua nostro nostra",
		"avvia lancia apri apriamo comincia inizia usa gioca accedi chiedi domanda riproduci alexa amazon echo computer applicazione app skill"},
	"en": {[]string{"play the radio", "play the station", "play the live stream", "turn on the radio", "start the radio"},
		[]string{"what is playing", "what's playing", "what is on air", "what song is this", "what is this song", "who is singing", "who is this", "who is on air"},
		[]string{"Alexa, open {}", "Alexa, ask {} what is playing", "Alexa, ask {} what song is this"},
		"the a an for to of about up by at off with in on from",
		"run start play resume use launch ask open tell load begin enable to from in using with about for that by if and whether alexa amazon echo computer skill app"},
	"de": {[]string{"spiel das radio", "mach das radio an", "schalte das radio ein", "spiel den livestream"},
		[]string{"was läuft gerade", "was gerade läuft", "welches lied ist das", "wie heißt dieses lied", "wer singt da", "wer singt"},
		[]string{"Alexa, öffne {}", "Alexa, frage {} was gerade läuft", "Alexa, frage {} wie heißt dieses lied"},
		"der die das dem den ein eine einen einem einer an auf für über in im am bei mit nach von vom zu zum zur aus",
		"öffne starte spiele spiel frage frag dass mit nach ob von und alexa amazon echo computer anwendung app skill"},
	"es": {[]string{"pon la radio", "enciende la radio", "pon la emisora", "quiero escuchar la radio"},
		[]string{"qué está sonando", "qué suena", "qué canción es esta", "cómo se llama esta canción", "quién canta", "quién está en el aire"},
		[]string{"Alexa, abre {}", "Alexa, pregunta a {} qué está sonando", "Alexa, pregunta a {} qué canción es esta"},
		"el la los las un una unos unas para a de del al en con por",
		"correr comenzar iniciar poner jugar usar abrir decir habilitar abre inicia usa pregunta lanza alexa amazon echo computadora ordenador aplicación app skill"},
	"fr": {[]string{"mets la radio", "allume la radio", "lance la radio", "je veux écouter la radio", "mets le direct"},
		[]string{"ce qui passe à l'antenne", "qu'est-ce qui passe", "quelle est cette chanson", "comment s'appelle cette chanson", "qui chante", "qui est à l'antenne"},
		[]string{"Alexa, ouvre {}", "Alexa, demande à {} ce qui passe à l'antenne", "Alexa, demande à {} quelle est cette chanson"},
		"le la les l' un une des du de d' pour sur avec à au aux en dans par",
		"démarre joue ouvre active lance commence utilise demande alexa amazon echo ordinateur appli application app skill"},
	"nl": {[]string{"zet de radio aan", "speel de radio", "ik wil naar de radio luisteren"},
		[]string{"wat er nu speelt", "wat speelt er nu", "welk nummer is dit", "welk nummer dit is", "hoe heet dit nummer", "wie zingt dit"},
		[]string{"Alexa, open {}", "Alexa, vraag {} wat er nu speelt", "Alexa, vraag {} welk nummer dit is"},
		"de het een van voor in op met aan bij naar uit door over",
		"open start vraag speel begin gebruik alexa amazon echo computer applicatie app skill"},
	"pt": {[]string{"toca a rádio", "liga a rádio", "coloca a rádio", "quero ouvir a rádio"},
		[]string{"o que está tocando", "que música é essa", "qual é o nome dessa música", "quem está cantando", "quem está no ar"},
		[]string{"Alexa, abrir {}", "Alexa, perguntar para {} o que está tocando", "Alexa, perguntar para {} que música é essa"},
		"o a os as um uma uns umas para por de do da dos das em no na com",
		"começar iniciar abrir perguntar abra inicie pergunte usar tocar alexa amazon echo computador aplicativo app skill"},
	"ja": {[]string{"ラジオをかけて", "ラジオを流して", "ラジオを聞かせて", "放送を流して"},
		[]string{"何が流れているか", "今何が流れている", "この曲は何", "この曲の名前を教えて", "誰が歌っている"},
		[]string{"アレクサ、{}を開いて", "アレクサ、{}で何が流れているか", "アレクサ、{}でこの曲の名前を教えて"},
		"", "アレクサ アマゾン エコー スキル アプリ コンピューター"},
}

// AlexaName tells what is wrong with the name people would say to open the skill.
func AlexaName(name, lang string) error {
	w, all := alexaSpeech[lang], strings.Fields(name)
	if n := utf8.RuneCountInString(name); n < 2 || n > 50 {
		return i18n.Err("alexa_name_length")
	}
	for _, x := range all {
		letters := []rune(strings.NewReplacer("'", "", "’", "").Replace(x))
		if len(letters) == 2 && letters[1] == '.' { // u. c. m.
			letters = letters[:1]
		}
		for _, r := range letters {
			switch {
			case unicode.IsDigit(r):
				return i18n.Err("alexa_name_numbers")
			case lang == "ja" && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) && r != 'ー':
				return i18n.Err("alexa_name_japanese")
			case !unicode.In(r, unicode.L, unicode.M) && r != 'ー':
				return i18n.Err("alexa_name_letters")
			}
		}
	}
	never := strings.Fields(w.never)
	if lang == "ja" { // no spaces between the words
		for _, x := range never {
			if strings.Contains(name, x) {
				return i18n.Err("alexa_name_forbidden", "word", x)
			}
		}
		return nil
	}
	for _, x := range all {
		if slices.Contains(never, x) {
			return i18n.Err("alexa_name_forbidden", "word", x)
		}
	}
	switch small := strings.Fields(w.small); {
	case len(all) < 2:
		return i18n.Err("alexa_name_two_words")
	case len(all) == 2 && (slices.Contains(small, all[0]) || slices.Contains(small, all[1])):
		return i18n.Err("alexa_name_two_real_words")
	}
	return nil
}

// AlexaGuess proposes a name from that of the station, or nothing when it takes a person: "Radio 105" has to be written as it
// is said.
func AlexaGuess(station, lang string) string {
	s := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.L, unicode.M, unicode.Nd) || r == '\'' {
			return unicode.ToLower(r)
		}
		return ' '
	}, strings.ReplaceAll(station, "’", "'"))), " ")
	if lang != "ja" && s != "" && !strings.Contains(s, " ") {
		s = "radio " + s
	}
	if AlexaName(s, lang) != nil {
		return ""
	}
	return s
}

// alexaModel is what Alexa has to understand, in one language.
func alexaModel(name, lang string) any {
	w := alexaSpeech[lang]
	intent := func(name string, samples ...string) obj {
		if samples == nil {
			samples = []string{}
		}
		return obj{"name": name, "slots": []obj{}, "samples": samples}
	}
	l := []obj{intent("PlayRadioIntent", w.play...), intent("WhatsPlayingIntent", w.song...)}
	for _, x := range []string{"Pause", "Resume", "Stop", "Cancel", "Help", "Fallback", "NavigateHome", "Next", "Previous", "Repeat", "StartOver", "ShuffleOn", "ShuffleOff", "LoopOn", "LoopOff"} {
		i := intent("AMAZON." + x + "Intent")
		delete(i, "slots")
		l = append(l, i)
	}
	return obj{"interactionModel": obj{"languageModel": obj{"invocationName": name, "intents": l, "types": []obj{}}}}
}

// AlexaTexts are what the form of Amazon asks, for whoever fills it in by hand.
type AlexaTexts struct {
	Locales  []string `json:"locales"`
	Name     string   `json:"name"`
	Summary  string   `json:"summary"`
	About    string   `json:"about"`
	Examples []string `json:"examples"`
	Keywords []string `json:"keywords"`
	Testing  string   `json:"testing"`
}

func (e *Engine) AlexaTexts(x model.Alexa) AlexaTexts {
	st, l := e.st.Load(), x.Locale
	t := AlexaTexts{Locales: alexaLocales[l], Name: Clip(OneLine(st.Name), 50), Summary: Clip(i18n.T(l, "alexa_summary", "station", st.Name), 160), Testing: i18n.T("en", "alexa_testing", "name", x.Name),
		Keywords: []string{"radio", "live", "music"}, Examples: []string{}}
	t.About = i18n.T(l, "alexa_about", "station", st.Name)
	if d := strings.TrimSpace(st.Description); d != "" {
		t.About = Clip(d, 3000) + "\n\n" + t.About
	}
	if g := strings.ToLower(strings.TrimSpace(OneLine(st.Genre))); g != "" && len(g) < 30 && !slices.Contains(t.Keywords, g) {
		t.Keywords = append(t.Keywords, g)
	}
	for _, s := range alexaSpeech[l].examples {
		t.Examples = append(t.Examples, strings.ReplaceAll(s, "{}", x.Name))
	}
	return t
}

// AlexaPackage is the skill in the form that Amazon wants, as a zip.
func (e *Engine) AlexaPackage() ([]byte, error) {
	x := e.st.Load().Alexa
	if x.Name == "" || len(alexaLocales[x.Locale]) == 0 {
		return nil, i18n.Err("alexa_first_the_name")
	}
	if u := e.AlexaURL(); !AlexaCanOpen(u) {
		return nil, i18n.Err("alexa_needs_a_domain_with_https")
	}
	t := e.AlexaTexts(x)
	locales := obj{}
	for _, l := range t.Locales {
		locales[l] = obj{"name": t.Name, "summary": t.Summary, "description": t.About, "examplePhrases": t.Examples, "keywords": t.Keywords,
			"smallIconUri": "file://assets/images/icon-108.png", "largeIconUri": "file://assets/images/icon-512.png"}
	}
	// What the skill does with the data of people is for its owner to declare, not for us.
	skill := obj{"manifest": obj{"manifestVersion": "1.0", "apis": obj{"custom": obj{"endpoint": obj{"uri": e.AlexaURL(), "sslCertificateType": "Trusted"}, "interfaces": []obj{{"type": "AUDIO_PLAYER"}}}},
		"publishingInformation": obj{"category": "STREAMING_SERVICE", "distributionMode": "PUBLIC", "isAvailableWorldwide": true, "testingInstructions": t.Testing, "locales": locales}}}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	var err error
	put := func(name string, b []byte, bad error) {
		if err == nil {
			err = bad
		}
		if err != nil {
			return
		}
		w, bad := z.Create(name)
		if bad == nil {
			_, bad = w.Write(b)
		}
		err = bad
	}
	doc := func(name string, v any) {
		b := new(bytes.Buffer)
		j := json.NewEncoder(b)
		j.SetEscapeHTML(false)
		j.SetIndent("", "  ")
		bad := j.Encode(v)
		put(name, b.Bytes(), bad)
	}
	doc("ask-resources.json", obj{"askcliResourcesVersion": "2020-03-31", "profiles": obj{"default": obj{"skillMetadata": obj{"src": "./skill-package"}}}})
	doc("skill-package/skill.json", skill)
	for _, l := range t.Locales {
		doc("skill-package/interactionModels/custom/"+l+".json", alexaModel(x.Name, x.Locale))
	}
	for _, n := range []int{108, 512} {
		b, bad := e.alexaPicture(n, n)
		put(fmt.Sprintf("skill-package/assets/images/icon-%d.png", n), b, bad)
	}
	if err == nil {
		err = z.Close() // it writes the last part
	}
	return out.Bytes(), err
}

// ---------------------------------------------------------------- pictures

// alexaLook changes when the pictures do: Amazon keeps the old ones as long as the address stays the same.
func alexaLook(st *model.Station) string {
	h := fnv.New32a()
	fmt.Fprint(h, st.Name, st.Branding.Accent, st.Branding.Logo)
	return fmt.Sprintf("%x", h.Sum32())
}

func (e *Engine) alexaPicture(w, h int) ([]byte, error) {
	st := e.st.Load()
	var logo image.Image
	if st.Branding.Logo != "" {
		logo = openImage(e.app.BrandPath(st, "logo"))
	}
	var b bytes.Buffer
	err := png.Encode(&b, video.Icon(st.Name, hexToColor(st.Branding.Accent), logo, w, h))
	return b.Bytes(), err
}

// AlexaPicture is what the devices with a screen show. Each one is drawn once.
func (e *Engine) AlexaPicture(name string) ([]byte, error) {
	size, ok := map[string][2]int{"icon.png": {512, 512}, "background.png": {1024, 640}}[name]
	if !ok {
		return nil, nil
	}
	x := &e.app.alexa
	key := fmt.Sprint(e.id, name, alexaLook(e.st.Load()))
	x.draw.Lock()
	defer x.draw.Unlock()
	if b := x.pics[key]; b != nil {
		return b, nil
	}
	b, err := e.alexaPicture(size[0], size[1])
	if err == nil {
		if x.pics == nil || len(x.pics) > 20 {
			x.pics = map[string][]byte{}
		}
		x.pics[key] = b
	}
	return b, err
}
