package api

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"openregia/internal/i18n"
)

func TestCSVColumns(t *testing.T) {
	dir := t.TempDir()
	for lang, texts := range map[string]string{
		"en": `"title": "Title", "artist": "Artist", "artists": "Artists", "fade_in": "Fade in"`,
		"it": `"title": "Titolo", "artist": "Artista", "artists": "Artisti", "fade_in": "Dissolvenza in entrata"`,
		"de": `"title": "Titel", "artist": "Künstler", "artists": "Künstler", "fade_in": "Einblenden"`,
	} {
		if err := os.WriteFile(filepath.Join(dir, lang+".json"), []byte(`{"x": {`+texts+`}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	i18n.Load(dir)
	want := map[string]int{"id": 0, "title": 1, "artist": 2, "artists": 3, "fade_in": 4, "field:mood": 5}
	for lang, head := range map[string][]string{
		"by hand": {"ID", " title", "Artist", "artists", "fade_in", "field:mood"},
		"en":      {"id", "Title", "Artist", "Artists", "Fade in", "field:mood"},
		"it":      {"id", "Titolo", "Artista", "Artisti", "Dissolvenza in entrata", "field:mood"},
		"de":      {"id", "Titel", "Künstler", "Künstler", "Einblenden", "field:mood"},
	} {
		for _, who := range []string{"en", lang, "fr"} { // whoever imports it may speak another language
			if got := csvColumns(head, who); !maps.Equal(got, want) {
				t.Errorf("%s, read in %s: %v", lang, who, got)
			}
		}
	}
}
