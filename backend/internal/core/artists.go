package core

import (
	"regexp"
	"slices"
	"strings"

	"openregia/internal/model"
)

// Who plays a track is kept twice: as people read it, "Mina feat. Adriano Celentano", and as single artists, so that
// charts, searches and the distance between two tracks of the same artist recognize each of them.

// between separates two artists. A comma, an "&" or a "/" without spaces can be part of a name: Earth, Wind & Fire, AC/DC.
var between = regexp.MustCompile(`(?i)\s*[;\x00]\s*|\s+/\s+|\s+[(\[]?(?:feat|ft)\.?\s+|\s+[(\[]?featuring\s+`)

// SplitArtists finds the single artists in a line.
func SplitArtists(line string) []string {
	out := between.Split(line, -1)
	for i, a := range out {
		if i > 0 && !strings.ContainsAny(a, "([") { // what is left of "(feat. Somebody)"
			out[i] = strings.TrimRight(a, ")] ")
		}
	}
	return cleanArtists(out)
}

func cleanArtists(list []string) []string {
	out := []string{}
	for _, a := range list {
		if a = strings.TrimSpace(a); a != "" && !slices.ContainsFunc(out, func(b string) bool { return strings.EqualFold(a, b) }) {
			out = append(out, a)
		}
	}
	return out
}

// CleanCredit tidies up two forms that somebody chose together.
func CleanCredit(m *model.Media) {
	m.Artist, m.Artists = strings.TrimSpace(m.Artist), cleanArtists(m.Artists)
}

// Credit keeps the two forms in step after a change: whoever writes only one of them gets the other.
func Credit(old, m *model.Media) {
	CleanCredit(m)
	line, list := m.Artist != old.Artist, !slices.Equal(m.Artists, old.Artists)
	switch {
	case list && (!line || m.Artist == ""):
		m.Artist = strings.Join(m.Artists, ", ")
	case line && !list || len(m.Artists) == 0:
		m.Artists = SplitArtists(m.Artist)
	}
}

// creditTags reads who plays from the tags of a file. ARTISTS is the list some programs, like Picard, write next to
// the line people read.
func creditTags(t map[string]string, m *model.Media) {
	line := firstTag(t, "artist", "album_artist", "albumartist")
	found := SplitArtists(line)
	if more := SplitArtists(t["artists"]); len(more) >= len(found) && len(more) > 1 {
		found = more
	}
	if strings.ContainsAny(line, ";\x00") {
		line = strings.Join(SplitArtists(line), ", ")
	}
	if line == m.Artist && len(m.Artists) > len(found) { // some files cannot keep the list: the one written here stays
		return
	}
	m.Artist, m.Artists = line, found
}

// fillArtists finds the single artists of the music that was there before OpenRegia told them apart.
func (a *App) fillArtists() error {
	if err := a.DB.Exec(`UPDATE media SET artists = CASE WHEN trim(artist) = '' THEN '[]'::jsonb ELSE jsonb_build_array(trim(artist)) END
		WHERE artists IS NULL AND artist !~* '[;/]|\y(feat|ft|featuring)\y'`).Error; err != nil {
		return err
	}
	var lines []string
	if err := a.DB.Model(&model.Media{}).Where("artists IS NULL").Distinct().Pluck("artist", &lines).Error; err != nil {
		return err
	}
	for _, line := range lines {
		if err := a.DB.Model(&model.Media{}).Where("artists IS NULL AND artist = ?", line).Select("artists").Updates(&model.Media{Artists: SplitArtists(line)}).Error; err != nil {
			return err
		}
	}
	return nil
}

// together finds the tracks played by more than one artist.
func (a *App) together(ids []uint) map[uint][]string {
	out := map[uint][]string{}
	if len(ids) == 0 {
		return out
	}
	var ms []model.Media
	a.DB.Select("id", "artists").Where("id IN ? AND jsonb_array_length(CASE WHEN jsonb_typeof(artists) = 'array' THEN artists ELSE '[]' END) > 1", ids).Find(&ms)
	for _, m := range ms {
		out[m.ID] = m.Artists
	}
	return out
}
