package api

import (
	"fmt"
	"html"
	"net/http"
	"os"
	"strings"
	"unicode"

	"openregia/internal/model"
)

func songArt(c *Ctx) error {
	if id := strings.TrimSuffix(c.R.PathValue("id"), ".jpg"); id != "default" {
		var m model.Media
		if c.DB.Where("storage_id = ? AND unique_id = ?", c.Station.MediaStorageID, id).First(&m).Error == nil && m.ArtAt > 0 {
			if serveImage(c, c.App.MediaArt(&m)) {
				return nil
			}
		}
	}
	return defaultArt(c)
}

func brandingImage(c *Ctx) error {
	k := c.R.PathValue("kind")
	if _, ok := brandFiles[k]; ok && serveImage(c, c.brandPath(k)) {
		return nil
	}
	if k == "logo" {
		return defaultArt(c)
	}
	return errNotFound
}

func themePicture(c *Ctx) error {
	if id := c.R.PathValue("id"); pictureID.MatchString(id) && serveImage(c, c.App.PicturePath(c.Station.ID, id)) {
		return nil
	}
	return errNotFound
}

func streamerArt(c *Ctx) error {
	var d model.Streamer
	if c.DB.Where("station_id = ?", c.Station.ID).First(&d, c.ID("id")).Error == nil && serveImage(c, c.App.Path("art", "streamer", itoa(d.ID)+".jpg")) {
		return nil
	}
	return defaultArt(c)
}

func serveImage(c *Ctx, p string) bool {
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	if c.Q("v") != "" {
		c.W.Header().Set("Cache-Control", "public, max-age=2592000")
	} else {
		c.W.Header().Set("Cache-Control", "public, max-age=60")
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	http.ServeContent(c.W, c.R, p, fi.ModTime(), f)
	return true
}

// defaultArt uses the station's cover, or draws one in its color.
func defaultArt(c *Ctx) error {
	st := c.Station
	if st.Branding.DefaultArt != "" && serveImage(c, c.brandPath("default_art")) {
		return nil
	}
	ini := ""
	for _, w := range strings.Fields(st.Name) {
		if r := []rune(w)[0]; unicode.IsLetter(r) || unicode.IsDigit(r) {
			ini += string(unicode.ToUpper(r))
		}
		if len([]rune(ini)) == 2 {
			break
		}
	}
	col := st.Branding.Accent
	if !hexColor.MatchString(col) {
		col = "#e4572e"
	}
	h := c.W.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	fmt.Fprintf(c.W, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 600 600"><rect width="600" height="600" fill="%s"/><g fill="none" stroke="#fff" stroke-opacity=".22" stroke-width="26"><circle cx="0" cy="600" r="180"/><circle cx="0" cy="600" r="290"/><circle cx="0" cy="600" r="400"/><circle cx="0" cy="600" r="510"/></g><text x="548" y="236" text-anchor="end" font-family="system-ui,Segoe UI,Helvetica,Arial,sans-serif" font-size="210" font-weight="800" letter-spacing="-8" fill="#fff">%s</text></svg>`, col, html.EscapeString(ini))
	return nil
}
