package core

import (
	"slices"
	"testing"

	"openregia/internal/model"
)

func TestSplitArtists(t *testing.T) {
	for line, want := range map[string][]string{
		"":                                nil,
		"Mina":                            {"Mina"},
		"Mina;Celentano":                  {"Mina", "Celentano"},
		"Mina feat. Celentano":            {"Mina", "Celentano"},
		"Mina (feat. Celentano)":          {"Mina", "Celentano"},
		"Mina Ft Celentano":               {"Mina", "Celentano"},
		"Mina [featuring Celentano]":      {"Mina", "Celentano"},
		"Mina / Celentano; mina":          {"Mina", "Celentano"},
		"AC/DC":                           {"AC/DC"},
		"Earth, Wind & Fire":              {"Earth, Wind & Fire"},
		"Little Feat":                     {"Little Feat"},
		"Craft Spells":                    {"Craft Spells"},
		"Sunn O)))":                       {"Sunn O)))"},
		"Florence (The Band) feat. Shift": {"Florence (The Band)", "Shift"},
		"Mina, Celentano":                 {"Mina", "Celentano"},
		"Mina,Celentano & Battisti":       {"Mina", "Celentano", "Battisti"},
		"Mina & Celentano":                {"Mina & Celentano"},
		"Mina feat. A, B & C":             {"Mina", "A", "B", "C"},
		"Mina feat. A feat. B":            {"Mina", "A", "B"},
		"Earth, Wind and Fire, Mina":      {"Earth, Wind and Fire", "Mina"},
		"Tyler, The Creator, Kali Uchis":  {"Tyler, The Creator", "Kali Uchis"},
		"Drake, The Weeknd":               {"Drake", "The Weeknd"},
		"Beatles, The":                    {"Beatles, The"},
		"Sammy Davis, Jr., Mina":          {"Sammy Davis, Jr.", "Mina"},
		"10,000 Maniacs":                  {"10,000 Maniacs"},
		"Mina, Kool & The Gang":           {"Mina", "Kool & The Gang"},
	} {
		if got := SplitArtists(line); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

func TestTitleGuests(t *testing.T) {
	for title, want := range map[string][]string{
		"Acqua":                       nil,
		"Acqua (feat. Mina)":          {"Mina"},
		"Acqua (Feat Mina)":           {"Mina"},
		"Acqua (feat.Mina)":           {"Mina"},
		"Acqua [ft. Mina, Celentano]": {"Mina", "Celentano"},
		"Acqua (feat. Mina, Celentano & Battisti) [Remix]": {"Mina", "Celentano", "Battisti"},
		"Acqua (feat. Mina, Celentano, and Battisti)":      {"Mina", "Celentano", "Battisti"},
		"Acqua feat. Mina - Radio Edit":                    {"Mina"},
		"Acqua ft Mina (Live)":                             {"Mina"},
		"Acqua featuring Mina x Celentano":                 {"Mina", "Celentano"},
		"Acqua (Night Remix) [feat. Mina e Celentano]":     {"Mina", "Celentano"},
		"Acqua (Night Remix feat. Mina)":                   {"Mina"},
		"Acqua (feat. Tyler, The Creator & Mina)":          {"Tyler, The Creator", "Mina"},
		"Acqua (feat. Drake & The Weeknd)":                 {"Drake", "The Weeknd"},
		"Acqua (feat. Mina, Florence & The Machine)":       {"Mina", "Florence & The Machine"},
		"Acqua (feat. Earth, Wind & Fire)":                 {"Earth, Wind & Fire"},
		"Acqua (feat. Earth, Wind & Fire, Mina)":           {"Earth, Wind & Fire", "Mina"},
		"Acqua (feat. AC/DC / Mina)":                       {"AC/DC", "Mina"},
		"Acqua (feat. Mina) (feat. Celentano)":             {"Mina", "Celentano"},
		"Acqua (feat. Mina (of the Quays))":                {"Mina"},
		"Acqua (with Mina)":                                {"Mina"},
		"Acqua (con Mina & Celentano)":                     {"Mina", "Celentano"},
		"Dance (With You)":                                 nil,
		"Dance (with Me)":                                  nil,
		"Resta (con te)":                                   nil,
		"Six Ft. Under":                                    nil,
		"20 ft Tall":                                       nil,
		"No Small Feat":                                    nil,
		"A Feat of Strength":                               nil,
		"Feat":                                             nil,
		"Defeat Me":                                        nil,
		"Left, Right & Center":                             nil,
		"Acqua (feat. )":                                   nil,
	} {
		if got := TitleGuests(title); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

func TestCredit(t *testing.T) {
	old := model.Media{Artist: "Mina", Artists: []string{"Mina"}}
	for _, x := range []struct {
		name, line string
		list       []string
		wantLine   string
		wantList   []string
	}{
		{"nothing changes", "Mina", []string{"Mina"}, "Mina", []string{"Mina"}},
		{"one more artist", "Mina", []string{"Mina", " Celentano "}, "Mina, Celentano", []string{"Mina", "Celentano"}},
		{"only the line", "Mina feat. Celentano", []string{"Mina"}, "Mina feat. Celentano", []string{"Mina", "Celentano"}},
		{"both", "Mina con Celentano", []string{"Mina", "Celentano"}, "Mina con Celentano", []string{"Mina", "Celentano"}},
		{"no line", "", []string{"Mina", "Celentano"}, "Mina, Celentano", []string{"Mina", "Celentano"}},
		{"nobody", "", nil, "", nil},
	} {
		m := model.Media{Artist: x.line, Artists: x.list}
		if Credit(&old, &m); m.Artist != x.wantLine || !slices.Equal(m.Artists, x.wantList) {
			t.Errorf("%s: %q %q", x.name, m.Artist, m.Artists)
		}
	}
}

func TestNewTitle(t *testing.T) {
	old := model.Media{Title: "Acqua", Artist: "Mina", Artists: []string{"Mina"}}
	m := old
	if m.Title = "Acqua (feat. Celentano)"; true {
		Credit(&old, &m)
	}
	if m.Artist != "Mina" || !slices.Equal(m.Artists, []string{"Mina", "Celentano"}) {
		t.Errorf("a guest in the new title: %q %q", m.Artist, m.Artists)
	}
	old = m
	if m.Artists = []string{"Mina"}; true { // taken off by hand
		Credit(&old, &m)
	}
	if !slices.Equal(m.Artists, []string{"Mina"}) {
		t.Errorf("who chooses the list has the last word: %q", m.Artists)
	}
}

func TestCreditTags(t *testing.T) {
	for _, x := range []struct {
		tags map[string]string
		was  model.Media
		line string
		list []string
	}{
		{map[string]string{"artist": "Mina;Celentano"}, model.Media{}, "Mina, Celentano", []string{"Mina", "Celentano"}},
		{map[string]string{"artist": "Mina con Celentano", "artists": "Mina;Celentano"}, model.Media{}, "Mina con Celentano", []string{"Mina", "Celentano"}},
		{map[string]string{"artist": "Mina feat. Celentano", "artists": "Mina"}, model.Media{}, "Mina feat. Celentano", []string{"Mina", "Celentano"}},
		{map[string]string{"artist": "Mina, Celentano"}, model.Media{Artist: "Mina, Celentano", Artists: []string{"Mina", "Celentano"}}, "Mina, Celentano", []string{"Mina", "Celentano"}},
		{map[string]string{"artist": "Mina", "title": "Acqua (feat. Celentano, Battisti)"}, model.Media{}, "Mina", []string{"Mina", "Celentano", "Battisti"}},
		{map[string]string{"artist": "Mina", "artists": "Mina;Celentano", "title": "Acqua (feat. celentano)"}, model.Media{}, "Mina", []string{"Mina", "Celentano"}},
		{map[string]string{"artist": "Mina, Celentano", "artists": "Mina, Celentano"}, model.Media{}, "Mina, Celentano", []string{"Mina, Celentano"}},
		{map[string]string{"artist": "Mina & Celentano", "title": "Acqua (feat. Celentano)"}, model.Media{}, "Mina & Celentano", []string{"Mina & Celentano"}},
		{map[string]string{"artist": "Mina", "title": "Acqua (feat. Celentano)"}, model.Media{Title: "Acqua (feat. Celentano)", Artist: "Mina", Artists: []string{"Mina"}}, "Mina", []string{"Mina"}},
		{map[string]string{"artist": "Mina", "artists": "Mina", "title": "Acqua (feat. Celentano)"}, model.Media{Title: "Acqua (feat. Celentano)", Artist: "Mina", Artists: []string{"Mina"}}, "Mina", []string{"Mina"}},
		{map[string]string{"artist": "Mina", "title": "Acqua (feat. Celentano)"}, model.Media{Title: "Acqua", Artist: "Mina", Artists: []string{"Mina"}}, "Mina", []string{"Mina", "Celentano"}},
	} {
		m := x.was
		if creditTags(x.tags, x.tags["title"], &m); m.Artist != x.line || !slices.Equal(m.Artists, x.list) {
			t.Errorf("%v: %q %q", x.tags, m.Artist, m.Artists)
		}
	}
}
