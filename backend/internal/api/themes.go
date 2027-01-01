package api

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"openregia/internal/model"
)

var (
	looks     = []string{"classic", "dial", "poster", "cassette", "sky", "sleeve"}
	fonts     = []string{"", "archivo", "saira", "anybody", "shantell", "forum", "hanken"}
	corners   = []string{"", "square", "soft", "round"}
	blocks    = []string{"schedule", "about", "history", "requests", "chart", "messages", "podcasts", "shows", "events", "ondemand", "others", "text", "picture", "link"}
	themeID   = regexp.MustCompile(`^[a-z0-9]{4,24}$`)
	pictureID = regexp.MustCompile(`^[a-zA-Z0-9_-]{8,64}$`)
)

func checkThemes(b *model.Branding) error {
	if len(b.Themes) > 30 {
		return bad("too_many_themes")
	}
	seen := map[string]bool{}
	for i := range b.Themes {
		t := &b.Themes[i]
		t.Name = strings.TrimSpace(t.Name)
		if !themeID.MatchString(t.ID) || oneOf(t.ID, looks...) || seen[t.ID] || !oneOf(t.Look, looks...) || !oneOf(t.Font, fonts...) || !oneOf(t.Corners, corners...) || len(t.Blocks) > 40 {
			return bad("the_theme_isnt_valid")
		}
		seen[t.ID] = true
		if t.Name == "" || utf8.RuneCountInString(t.Name) > 60 {
			return bad("give_the_theme_a_name")
		}
		if t.Accent != "" && !hexColor.MatchString(t.Accent) || t.Page != "" && !hexColor.MatchString(t.Page) {
			return bad("the_color_must")
		}
		ids := map[string]bool{}
		for j := range t.Blocks {
			x := &t.Blocks[j]
			if !themeID.MatchString(x.ID) || ids[x.ID] || !oneOf(x.Kind, blocks...) || x.Image != "" && !pictureID.MatchString(x.Image) || utf8.RuneCountInString(x.Title) > 200 || utf8.RuneCountInString(x.Text) > 5000 {
				return bad("the_theme_isnt_valid")
			}
			ids[x.ID] = true
			if x.Link = strings.TrimSpace(x.Link); !safeLink(x.Link) {
				return bad("a_link_must_start_with_https")
			}
		}
	}
	if b.Theme != "" && !oneOf(b.Theme, looks...) && !seen[b.Theme] {
		b.Theme = "" // its theme was deleted
	}
	return nil
}

// safeLink accepts only addresses that open something: never code.
func safeLink(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && len(s) <= 1000 && (oneOf(u.Scheme, "http", "https") && u.Host != "" || oneOf(u.Scheme, "mailto", "tel") && u.Opaque != "")
}

// publicTheme is what the public page needs: the name of an official theme, or a whole one of the station.
func publicTheme(b *model.Branding) any {
	for i := range b.Themes {
		if b.Themes[i].ID == b.Theme {
			return b.Themes[i]
		}
	}
	if b.Theme == "" {
		return "classic"
	}
	return b.Theme
}
