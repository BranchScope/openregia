package core

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

func TestConsentTerms(t *testing.T) {
	dir := t.TempDir()
	for lang, text := range map[string]string{
		"en": `{"x":{"guest_terms":"Welcome to {station}.","use_live":"Live.","use_podcast":"A podcast?","use_clips":"Videos?"}}`,
		"it": `{"x":{"guest_terms":"Benvenuto a {station}.","use_live":"In diretta.","use_podcast":"Un podcast?","use_clips":"Video?"}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, lang+".json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	i18n.Load(dir)
	st := &model.Station{Name: "Radio Lina", Consent: model.Consent{On: true, Uses: []string{"clips", "podcast"}, Texts: map[string]string{"it": "Ciao da {station}."}}}
	it, en := ConsentTerms(st, "it"), ConsentTerms(st, "en")
	if it.Text != "Ciao da Radio Lina." || !strings.Contains(en.Text, "Radio Lina") || en.Text == it.Text {
		t.Errorf("%q, %q", it.Text, en.Text)
	}
	if len(it.Uses) != 2 || it.Uses[0].ID != "podcast" || it.Uses[0].Text == en.Uses[0].Text {
		t.Errorf("%+v", it.Uses)
	}
	if !strings.Contains(it.Whole(), it.Uses[1].Text) || !strings.Contains(it.Whole(), it.Live) {
		t.Error("what is kept is not all that was read")
	}
	marks := map[string]bool{it.Read: true, en.Read: true}
	st.Consent.Uses = []string{"podcast"} // one question less is another text
	marks[ConsentTerms(st, "it").Read] = true
	st.Name = "Radio Nora"
	marks[ConsentTerms(st, "it").Read] = true
	if len(marks) != 4 {
		t.Errorf("only %d marks for four texts", len(marks))
	}
	st.Consent.Texts["en"] = "Hello."
	if got := ConsentTerms(st, "de").Text; got != "Hello." {
		t.Errorf("another language reads %q", got)
	}
}

func TestSaid(t *testing.T) {
	terms := &Terms{Uses: []Use{{ID: "replay"}, {ID: "podcast"}, {ID: "clips"}}}
	if _, _, err := terms.agreed(map[string]bool{"replay": true, "podcast": false}); err == nil {
		t.Error("a question without an answer")
	}
	asked, yes, err := terms.agreed(map[string]bool{"replay": true, "podcast": true, "clips": false, "other": true})
	if err != nil || len(asked) != 3 || !reflect.DeepEqual(yes, []string{"replay", "podcast"}) {
		t.Errorf("%v %v %v", asked, yes, err)
	}
	now := time.Now()
	g := &model.GuestConsent{Asked: asked, Agreed: yes}
	if s := SaidBy(g); !s.Waiting || len(s.No) != 0 {
		t.Errorf("not asked yet: %+v", s)
	}
	g.AnsweredAt = &now
	if s := SaidBy(g); s.Waiting || !reflect.DeepEqual(s.No, []string{"clips"}) {
		t.Errorf("one no: %+v", s)
	}
	g.Withdrawn = map[string]time.Time{"replay": now}
	if s := SaidBy(g); !reflect.DeepEqual(s.No, []string{"replay", "clips"}) {
		t.Errorf("and one withdrawn: %+v", s)
	}
	if SaidAloud(&model.Station{}, g, "en", nil) == nil {
		t.Error("an answer was written over another")
	}
}
