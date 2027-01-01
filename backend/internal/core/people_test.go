package core

import (
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"openregia/internal/model"
)

// Who adds a table has to say whether it holds something about people: otherwise whoever asks for their data would not get it all.
func TestPeople(t *testing.T) {
	schema.RegisterSerializer("secret", schema.JSONSerializer{})
	seems := map[string][]string{} // the texts that by their name are about somebody
	about := regexp.MustCompile(`^(e?mails?|phone|ip|ip_hash|nick|user_agent|contact|user_name|endpoint)$`)
	cols := map[string][]string{"openregia_undo": {"id", "change", "tbl", "old", "new"}} // the only one that is not in model.All
	for _, m := range model.All() {
		s, err := schema.Parse(m, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		cols[s.Table] = s.DBNames
		for _, f := range s.Fields {
			if f.DataType != schema.Bool && about.MatchString(f.DBName) {
				seems[s.Table] = append(seems[s.Table], f.DBName)
			}
		}
		for _, r := range s.Relationships.Many2Many {
			cols[r.JoinTable.Table] = r.JoinTable.DBNames
		}
	}
	parts := []string{}
	for _, p := range noticeParts {
		parts = append(parts, p.ID)
	}
	in := map[string]int{}
	for _, x := range people {
		in[x.Table]++
		have, ok := cols[x.Table]
		if !ok {
			t.Errorf("people: there is no table %q", x.Table)
		}
		for _, c := range slices.Concat(x.Find, x.Words, x.Show) {
			if !strings.Contains(c, " ") && !slices.Contains(have, c) {
				t.Errorf("people: %s has no column %q", x.Table, c)
			}
		}
		if x.Told != "" && !slices.Contains(parts, x.Told) {
			t.Errorf("people: the notice has no part %q, where %s should be told", x.Told, x.Table)
		}
		if x.What == "" || x.Apart == "" && (len(x.Show) == 0 || len(x.Find)+len(x.Words) == 0 && x.Mine == "" && x.Like == "") {
			t.Errorf("people: %s says neither how to find somebody nor why it cannot be done", x.Table)
		}
	}
	for _, n := range nobody {
		in[n]++
		if _, ok := cols[n]; !ok {
			t.Errorf("nobody: there is no table %q", n)
		}
	}
	for n := range cols {
		switch {
		case in[n] == 0:
			t.Errorf("the table %q is not in the list of people.go. If it holds something about people add a line to people, otherwise its name to nobody", n)
		case in[n] > 1:
			t.Errorf("the table %q is in the lists of people.go %d times", n, in[n])
		case slices.Contains(nobody, n) && seems[n] != nil:
			t.Errorf("the table %q is in nobody, but it seems to have something about people: %v", n, seems[n])
		}
	}
}

func TestPersonTyped(t *testing.T) {
	a := Bare(Config{})
	a.settings.Store(&Settings{Secret: "s"})
	for typed, want := range map[string]any{"Anna": nil, "+39 333 123-4567": "%331234567%", "06/1234567": "%061234567%", "12345": nil, "anna99999999": nil} {
		if got := (&Person{Typed: typed}).args(a, 1, false)["digits"]; got != want {
			t.Errorf("%s: %v, not %v", typed, got, want)
		}
	}
	if got := (&Person{Typed: `50%_\`}).args(a, 1, false)["like"]; got != `%50\%\_\\%` {
		t.Errorf("what has a meaning in LIKE: %v", got)
	}
	if got := (&Person{Typed: "Al"}).args(a, 1, false)["like"]; got != "Al" {
		t.Errorf("two letters are the whole name: %v", got)
	}
	x := Personal{Table: "x", Find: []string{"name"}, Mine: "t.ip = @ip"}
	if w, _ := x.where(&Person{IP: "203.0.113.1"}); w != "(t.station_id = @station) AND (t.ip = @ip)" {
		t.Error(w)
	}
	x.Mine = ""
	if w, _ := x.where(&Person{IP: "203.0.113.1"}); w != "" {
		t.Error("a table without addresses is not searched by address", w)
	}
}
