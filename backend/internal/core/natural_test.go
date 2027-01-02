package core

import (
	"strings"
	"testing"
	"time"

	"openregia/internal/model"
)

func TestTongue(t *testing.T) {
	for home, l := range map[string]map[string]string{
		"it": {
			"Time Signal": "en", "The Rolling Stones": "en", "Bohemian Rhapsody": "", "Smells Like Teen Spirit": "en", "Don't Stop Me Now": "en", "Sweet Child o' Mine": "en",
			"The Weeknd": "en", "Shape of You": "en", "Blinding Lights": "en", "Someone Like You": "en", "Red Hot Chili Peppers": "en", "Coldplay": "", "Billie Jean": "", "Rolling in the Deep": "en",
			"La Bicicleta": "", "Despacito": "", "La vie en rose": "fr", "Non, je ne regrette rien": "fr", "Ne me quitte pas": "fr", "99 Luftballons": "", "Die Toten Hosen": "de", "Wind of Change": "en",
			"Cesare Cremonini": "it", "Azzurro": "", "Nel blu dipinto di blu": "it", "Con te partirò": "it", "Volare": "it", "Sapore di sale": "it", "La solitudine": "it", "Albachiara": "", "Vita spericolata": "it",
			"Imagine": "", "Yesterday": "en", "Hey Jude": "", "Zombie": "", "One": "en", "Amateur": "", "Cose molto piccole": "it", "Laura Pausini": "it", "Måneskin": "", "Zitti e buoni": "",
			"Garota de Ipanema": "pt", "Hijo de la Luna": "es", "Bailando": "es", "Калинка": "ru", "上を向いて歩こう": "ja", "": "",
		},
		"en": {
			"Con te partirò": "it", "Nel blu dipinto di blu": "it", "Laura Pausini": "it", "Andrea Bocelli": "it", "Ti amo": "it", "Bésame mucho": "", "La vie en rose": "fr", "Time Signal": "en", "Queen": "en", "Rosalía": "",
			"Sotto le stelle": "it", "Hotel California": "", "La La Land": "",
		},
	} {
		for s, want := range l {
			if got := tongue(s, home); got != want && !(got == "" || want == "" && got == home) {
				t.Errorf("%s, in %s: %q instead of %q", s, home, got, want)
			} else if got != want {
				t.Logf("%s, in %s: %q instead of %q", s, home, got, want)
			}
		}
	}
}

func TestNaturalKeys(t *testing.T) {
	for k, want := range map[string]bool{"st3-it-F1": true, "st3-en-M5-lively": true, "st3-ja-F2-calm": true, "st3-xx-F1": false, "st3-it-F6": false, "st3-it-F1-loud": false, "st3-it-F1-care": true, "st3-en-M5-lively-care": true, "st3-en-M5-care-lively": false, "care": false, "st3-it": false, "": false, "../st3-it-F1": false} {
		if v, ok := FindVoice(k); ok != want || ok && (v.Lang != k[4:6] || v.Size < 300<<20) {
			t.Error(k, v, ok)
		}
	}
	if f := naturalFiles(); len(f.Files) != 16 || len(f.Sources) != 2 {
		t.Error("the list of the files", len(f.Files))
	}
}

func TestNamed(t *testing.T) {
	for _, x := range [][3]string{
		{"st3-it-F1", "Time Signal", "*[en: Time Signal]*"},
		{"st3-it-F1-calm", "Time Signal", "[en: Time Signal]"},
		{"st3-it-F1", "Cesare Cremonini", "*Cesare Cremonini*"},
		{"st3-it-F1", "  A*B [x] ", "*A B (x)*"},
		{"it_IT-paola-medium", "Time Signal", "Time Signal"},
		{"st3-en-M1", "Con te partirò", "*[it: Con te partirò]*"},
	} {
		if got := named(x[0], x[1], true); got != x[2] {
			t.Errorf("%s: %q", x[1], got)
		}
	}
	if s := Plain("Say *now* and [en: Time Signal], *[it: ciao]* 5 * 3 * 2"); s != "Say now and Time Signal, ciao 5 * 3 * 2" {
		t.Error(s)
	}
}

func TestPronounce(t *testing.T) {
	l := []model.Pronunciation{{Word: "Salmo", Say: "Sàlmo"}, {Word: "AC/DC", Say: "[en: ay see dee see]"}, {Word: "Rai", Say: "Rai Uno"}, {Word: "U2", Say: "iu tu"}, {Word: "price", Say: "$1"}, {Word: "Hey Jude", Say: "[en: hey dʒuːd]"}}
	for in, want := range map[string]string{
		"Con Salmo, e salmo. Salmone no":       "Con Sàlmo, e Sàlmo. Salmone no",
		"Salmo Salmo Salmo":                    "Sàlmo Sàlmo Sàlmo",
		"Ecco gli AC/DC!":                      "Ecco gli [en: ay see dee see]!",
		"La Rai dice":                          "La Rai Uno dice",
		"*[en: U2]* e [en: The U2 live]":       "*iu tu* e [en: The iu tu live]",
		"the price is":                         "the $1 is",
		"*[en: Hey Jude]* [en: Hey Jude live]": "*[en: hey dʒuːd]* [en: Hey Jude live]",
		"niente":                               "niente",
	} {
		if got := Pronounce(in, l); got != want {
			t.Errorf("%q: %q instead of %q", in, got, want)
		}
	}
	if got := CheckPronunciations([]model.Pronunciation{{Word: " a ", Say: "b\nc"}, {Word: "", Say: "x"}, {Word: strings.Repeat("w", 99), Say: "x"}}); len(got) != 2 || got[0].Word != "a" || got[0].Say != "b c" || len(got[1].Word) > 60 {
		t.Error(got)
	}
}

// The voice that takes its time never makes who waits go away.
func TestCare(t *testing.T) {
	for _, x := range []struct {
		left   time.Duration
		always bool
		texts  int
		want   float64
	}{{speakIn, false, 1, 15}, {speakIn, false, 3, 5}, {3 * time.Minute, false, 1, 100}, {0, true, 1, 100}, {-time.Second, false, 1, 1}, {speakIn, false, 0, 15}} {
		if got := careFor(x.left, x.always, x.texts); got != x.want {
			t.Error(x, got)
		}
	}
	a := Bare(Config{})
	if !withCare("st3-it-F1-calm-care") || withCare("st3-it-F1") || withCare("it_IT-care") {
		t.Error("which voices take their time")
	}
	a.speech.jobs = map[int]*speechJob{1: {ID: 1, Key: "st3-it-F1-care", Name: "F1", Care: true, until: time.Now().Add(speakIn)}, 2: {ID: 2, Key: "st3-it-F1", Name: "F1"}}
	for _, j := range a.SpeechWork() {
		if j.Care != (j.Within > 0) || j.Within > 8 || j.Soon != (j.ID == 1) {
			t.Errorf("%+v", j)
		}
	}
}
