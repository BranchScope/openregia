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
	} {
		if got := SplitArtists(line); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", line, got, want)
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
	} {
		m := x.was
		if creditTags(x.tags, &m); m.Artist != x.line || !slices.Equal(m.Artists, x.list) {
			t.Errorf("%v: %q %q", x.tags, m.Artist, m.Artists)
		}
	}
}
