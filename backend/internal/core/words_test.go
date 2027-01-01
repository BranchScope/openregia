package core

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"openregia/internal/audio"
	"openregia/internal/video"
)

func TestBare(t *testing.T) {
	for in, want := range map[string]string{
		"Perché l’estate è già finita?":      " perche l estate e gia finita ",
		"  Straße, ŁÓDŹ & Øre 3,5  ":         " strasse lodz ore 3 5 ",
		"今日は festival です":                    " 今 日 は festival て す ",
		"?!":                                 " ",
		"Cafe\u0301 con i Måneskin… davvero": " cafe con i maneskin davvero ",
	} {
		if got := string(bare(nil, in)); got != want {
			t.Errorf("%q: %q instead of %q", in, got, want)
		}
	}
}

func TestQuestion(t *testing.T) {
	got := question(`Festival  "Lo stadio di" festival io «Bari»`)
	var show []string
	for _, w := range got {
		show = append(show, string(w.needle()))
	}
	if want := []string{" festival", " lo stadio di ", " io ", " bari "}; !slices.Equal(show, want) {
		t.Errorf("%q instead of %q", show, want)
	}
	if got := question(" ?! \"\" "); len(got) != 0 {
		t.Errorf("no words in there: %v", got)
	}
	if got := question(strings.Repeat("uno due tre quattro cinque sei sette otto nove dieci undici dodici tredici ", 3)); len(got) != wordsMost {
		t.Errorf("%d words", len(got))
	}
}

func TestMarked(t *testing.T) {
	for _, x := range []struct{ text, q, want string }{
		{"L’anno scorso, al Festival dell’Estate, c’erano tutti.", "estate festival", "L’anno scorso, al [Festival] dell’[Estate], c’erano tutti."},
		{"Il festival, l'estate. Festivaliero!", `"festival l'estate" festival`, "Il [festival, l'estate]. [Festivaliero]!"},
		{"音楽の話をします", "音楽", "[音楽]の話をします"},
		{"Nothing here", "festival", "Nothing here"},
		{"Però però", "pero", "[Però] [però]"},
	} {
		got := ""
		for i, p := range marked(x.text, question(x.q)) {
			if i%2 == 1 {
				p = "[" + p + "]"
			}
			got += p
		}
		if got != x.want {
			t.Errorf("%q in %q: %q", x.q, x.text, got)
		}
	}
}

// say writes the words of a recording: sentences of some seconds, one after the other.
func say(t testing.TB, a *App, id uint, lines ...string) Spoken {
	x := &Transcript{Language: "it", Phrases: []Phrase{}}
	for i, l := range lines {
		p := Phrase{From: float64(i * 8), To: float64(i*8 + 6), Text: l}
		for k, w := range strings.Fields(l) {
			p.Words = append(p.Words, video.Word{From: p.From + float64(k)*0.4, To: p.From + float64(k)*0.4 + 0.3, Text: w})
		}
		x.Phrases = append(x.Phrases, p)
		x.Length = p.To + 2
	}
	if err := a.keepWords(recordingKey(id), x); err != nil {
		t.Fatal(err)
	}
	return Spoken{Kind: "recording", ID: id, key: recordingKey(id)}
}

func TestFindWords(t *testing.T) {
	a := Bare(Config{DataDir: t.TempDir()})
	list := []Spoken{
		say(t, a, 1, "Buongiorno a tutti.", "Oggi parliamo del festival.", "Quello dell’estate, in città.", "E poi la musica."),
		say(t, a, 2, "Il festival dell’estate è finito.", "Ieri sera", "pioveva forte.", "Che peccato per il festival."),
		say(t, a, 3, "Una canzone d’amore.", "La città dorme.", "Arriva", "l’inverno."),
	}
	for _, x := range []struct{ q, want string }{
		{"festival", "1:8 2:0 2:24"},
		{"Festival Estate", "1:16 2:0"},   // in two sentences that follow each other, or in one
		{`"festival dell'estate"`, "2:0"}, // exactly
		{`"ieri sera pioveva"`, "2:8"},    // over the end of a sentence
		{"citta", "1:16 3:8"},             // without the accent
		{"canzon", "3:0"},                 // the beginning is enough
		{"canz", "3:0"},                   // four letters
		{"can", ""},                       // three are a word
		{"quando avete parlato del festival?", "1:8 2:0 2:24 !parlato"}, // without what nobody said, and what is everywhere
		{"inverno festival", "3:24 !festival"},                          // never together: without the most common one
		{`"festival" "inverno"`, ""},                                    // these were asked for
		{"trombone", ""},                                                // never said
		{"", ""},                                                        // nothing asked
		{"peccato festival trombone", "2:24 !trombone"},                 // one that nobody said
		{"festival parliamo estate citta", "1:8"},                       // all near
		{"buongiorno musica", "1:0 !"},                                  // 24 seconds away: too far, so one of the two goes
	} {
		r, err := a.findIn(context.Background(), list, x.q, 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, h := range r.Hits {
			got = append(got, fmt.Sprintf("%d:%g", h.ID, h.From))
		}
		want, left, some := strings.Cut(x.want, "!")
		if strings.TrimSpace(want) != strings.Join(got, " ") && !(some && left == "") || some && left != "" && !slices.Contains(r.Left, left) || some && left == "" && len(r.Left) != 1 {
			t.Errorf("%q: %q, without %q, instead of %q", x.q, got, r.Left, x.want)
		}
		if r.Total != len(r.Hits) {
			t.Errorf("%q: %d in all", x.q, r.Total)
		}
	}
	r, _ := a.findIn(context.Background(), list, "festival", 1, 1)
	if r.Total != 3 || r.In != 2 || len(r.Hits) != 1 || r.Hits[0].ID != 2 || strings.Join(r.Hits[0].After, "") != "Ieri sera" || len(r.Hits[0].Before) > 0 {
		t.Errorf("one page: %+v", r)
	}
	time.Sleep(10 * time.Millisecond)
	say(t, a, 2, "Adesso si parla di trombone.") // written again: what was read before no longer counts
	if r, _ := a.findIn(context.Background(), list, "trombone", 0, 9); r.Total != 1 || r.Hits[0].ID != 2 {
		t.Errorf("new words: %+v", r)
	}
	a.discardWords("2")
	if l, _ := os.ReadDir(a.Path("transcripts")); len(l) != 4 {
		t.Errorf("left behind: %v", l)
	}
}

func TestWithoutCuts(t *testing.T) {
	a := Bare(Config{DataDir: t.TempDir()})
	say(t, a, 1, "uno due tre", "quattro cinque sei", "sette otto nove")
	x, _ := a.TranscriptOf(1)
	y := x.without([]audio.Cut{{0.35, 0.75}, {8, 14}}) // "due", and all of the second sentence
	if len(y.Phrases) != 2 || y.Phrases[0].Text != "uno tre" || y.Phrases[1].Text != "sette otto nove" {
		t.Fatalf("%+v", y.Phrases)
	}
	if at := y.Phrases[1].From; at < 9.59 || at > 9.61 || y.Length < 17.59 || y.Length > 17.61 {
		t.Errorf("at %v of %v", at, y.Length)
	}
	if at, ok := afterCuts(10, []audio.Cut{{8, 14}}); ok || at != 8 {
		t.Errorf("what is gone: %v %v", at, ok)
	}
}

// BenchmarkFindWords is a station with 500 hours of words.
func BenchmarkFindWords(b *testing.B) {
	a := Bare(Config{DataDir: b.TempDir()})
	r := rand.New(rand.NewPCG(1, 2))
	often := rand.NewZipf(r, 1.1, 4, 30_000)
	vocabulary := make([]string, 30_001)
	for i := range vocabulary {
		w := ""
		for range 2 + r.IntN(3) {
			w += string("bcdfglmnprstvz"[r.IntN(14)]) + string("aeiou"[r.IntN(5)])
		}
		vocabulary[i] = w
	}
	var list []Spoken
	for id := range uint(500) {
		x := &Transcript{Length: 3600}
		for at := 0.; at < 3600; {
			p := Phrase{From: at}
			for range 8 + r.IntN(10) {
				w := vocabulary[often.Uint64()]
				p.Words = append(p.Words, video.Word{From: at, To: at + 0.3, Text: w})
				p.Text += " " + w
				at += 0.4
			}
			p.To, p.Text = at, strings.TrimSpace(p.Text)+"."
			x.Phrases = append(x.Phrases, p)
		}
		if id == 250 {
			x.Phrases[100].Text = "E adesso il festival dell’estate."
		}
		if err := a.keepWords(recordingKey(id), x); err != nil {
			b.Fatal(err)
		}
		list = append(list, Spoken{ID: id, key: recordingKey(id)})
	}
	first := time.Now()
	if r, err := a.findIn(context.Background(), list, "festival", 0, 30); err != nil || r.Total != 1 {
		b.Fatal(r, err)
	}
	b.Logf("the first search, that reads the transcripts: %v", time.Since(first))
	size := [2]int64{}
	l, _ := os.ReadDir(a.Path("transcripts"))
	for _, f := range l {
		if fi, err := f.Info(); err == nil && strings.HasPrefix(f.Name(), ".") {
			size[1] += fi.Size()
		} else if err == nil {
			size[0] += fi.Size()
		}
	}
	b.Logf("transcripts %d MB, next to them %d MB", size[0]>>20, size[1]>>20)
	for name, q := range map[string]string{"one": "festival", "phrase": `"il festival dell'estate"`, "question": "quando " + vocabulary[0] + " " + vocabulary[40] + " parlato del festival", "common": vocabulary[0] + " " + vocabulary[1]} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if r, err := a.findIn(context.Background(), list, q, 0, 30); err != nil || r.Total == 0 {
					b.Fatal(r, err)
				}
			}
		})
	}
}
