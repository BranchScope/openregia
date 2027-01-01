package core

import "testing"

func TestRefusedWord(t *testing.T) {
	words := []string{"ass", "stupid*", "go away", "idiota"}
	for s, want := range map[string]bool{
		"as soon as you can":          false,
		"what an ass":                 true,
		"ASSSS":                       true,
		"a $$ b":                      false,
		"stupidly good":               true,
		"you are s t u p i d":         true,
		"st.up.id":                    true,
		"stup1d":                      true,
		"go and then come away":       false,
		"Go   awaaay!":                true,
		"che idióta":                  true,
		"idiotas":                     false,
		"passion for the grass":       false,
		"a b c d e":                   false,
		"questa canzone è bellissima": false,
	} {
		if got := refusedWord(s, words); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
	if refusedWord("anything", nil) {
		t.Error("without words everything is accepted")
	}
}

func TestHasLink(t *testing.T) {
	for s, want := range map[string]bool{
		"https://example.com/x": true, "www.example.org": true, "look at example.com": true, "example.it/page": true, "write to me@example.it": true,
		"nice song.it makes me dance": false, "3.5 out of 5": false, "ciao...come stai?": false, "@anna that one": false, "and/or": false, "12:30": false,
	} {
		if got := hasLink(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

func TestImpostor(t *testing.T) {
	djs := []string{"Anna", "DJ Kevin Rossi", ""}
	for nick, want := range map[string]bool{
		"Anna": true, "a n n a": true, "ANN4": true, "Dj Anna": true, "the real Anna": true, "Аnnа": true, // these last ones have two Cyrillic letters
		"Kevin Rossi": true, "kevin.rossi": true, "Radio Example": true, "Radio Example official": true, "RadioExamp1e": true, "example": true,
		"Admin": true, "the staff": true, "M0derator": true,
		"Giovanna": false, "Hannah": false, "Anna B": false, "Kevin": false, "Marco": false, "Exam": false, "Radiohead": false,
	} {
		if got := impostor(nick, "Radio Example", djs); got != want {
			t.Errorf("%q: %v", nick, got)
		}
	}
}

func TestTidyText(t *testing.T) {
	for s, want := range map[string]string{
		"  hello \n there ":         "hello there",
		"a\u202eb\u200bc":           "abc",
		"e\u0301\u0301\u0301\u0301": "e\u0301\u0301",
		"👨\u200d👩\u200d👧 ❤\ufe0f":   "👨\u200d👩\u200d👧 ❤\ufe0f",
	} {
		if got := tidyText(s); got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
}
