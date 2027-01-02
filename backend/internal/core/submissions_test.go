package core

import (
	"strings"
	"testing"

	"openregia/internal/model"
)

func TestCleanISRC(t *testing.T) {
	for in, want := range map[string]string{"IT-ABC-26-00001": "ITABC2600001", "isrc itabc2600001": "ITABC2600001", "US 3X1 20 12345": "US3X12012345", "1TABC2600001": "", "ITABC260000": "", "ITABC26O0001": "", "": "", "ITABC2600001 x": ""} {
		if got := CleanISRC(in); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

func TestPlainLine(t *testing.T) {
	for in, want := range map[string]string{"  A\n song\t here ": "A song here", "\u202egnp.exe": "gnp.exe", "a\x00b": "ab", "àèìòùàèìòùàèì": "àèìòùàèìòùàè", "one two three four": "one two thre"} {
		if got := plainLine(in, 12); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

// The words of the station come first, and a yes counts only for the text that was read.
func TestTermsToSubmit(t *testing.T) {
	st := &model.Station{Name: "Radio Example", Submit: model.SubmitConfig{Terms: map[string]string{"it": "Ho i diritti, {station}"}}}
	it, en := TermsToSubmit(st, "it"), TermsToSubmit(st, "en")
	if it.Text != "Ho i diritti, Radio Example" || en.Text != UsualSubmitTerms("en", st.Name) || it.Read == en.Read {
		t.Errorf("%+v %+v", it, en)
	}
	st.Submit.Terms["en"] = "I own it"
	if de := TermsToSubmit(st, "de"); de.Text != "I own it" {
		t.Errorf("without words in that language, those in English: %+v", de)
	}
	was := it.Read
	st.Submit.Terms["it"] = "Ho i diritti"
	if TermsToSubmit(st, "it").Read == was {
		t.Error("the text changed and its code did not")
	}
}

func TestSubmitBytes(t *testing.T) {
	st := &model.Station{}
	if SubmitBytes(st) != SubmitMB<<20 {
		t.Error("the usual size")
	}
	if st.Submit.MostMB = 20; SubmitBytes(st) != 20<<20 {
		t.Error("the one that was chosen")
	}
	if p := SubmitPart(7, strings.Repeat("a", 32)); p != "artist7."+strings.Repeat("a", 16) || strings.HasPrefix(SubmitPart(71, "abc"), "artist7.") {
		t.Error(p)
	}
}
