package core

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"openregia/internal/model"
)

var brandKinds = []string{"logo", "logo_large", "background", "default_art"}

// BrandPath is where the logo, the background and the default cover of a station are.
func (a *App) BrandPath(st *model.Station, kind string) string {
	ext := ".jpg"
	if strings.HasPrefix(kind, "logo") {
		ext = ".png"
	}
	return a.Path("branding", Slug(st.ShortName)+"-"+strconv.Itoa(int(st.ID))+"-"+kind+ext)
}

// RenameBranding keeps the images of a station when its address changes.
func (a *App) RenameBranding(old, st *model.Station) {
	for _, k := range brandKinds {
		_ = os.Rename(a.BrandPath(old, k), a.BrandPath(st, k))
	}
}

// copyBranding gives a copied station its own images: the page of the original can change without touching it.
func (a *App) copyBranding(from, to *model.Station) {
	for _, k := range brandKinds {
		copyFile(a.BrandPath(from, k), a.BrandPath(to, k))
	}
	files, _ := filepath.Glob(a.PicturePath(from.ID, "*"))
	for _, f := range files {
		copyFile(f, a.PicturePath(to.ID, strings.TrimSuffix(filepath.Base(f), ".webp")))
	}
}

func copyFile(from, to string) bool {
	b, err := os.ReadFile(from)
	if err != nil {
		return false // there is no such file
	}
	_ = os.MkdirAll(filepath.Dir(to), 0o755)
	if err := os.WriteFile(to, b, 0o644); err != nil {
		slog.Warn("file not copied", "err", err)
		return false
	}
	return true
}

// PicturePath is where a picture used by the themes of a station is.
func (a *App) PicturePath(station uint, id string) string {
	return a.Path("branding", "pictures", strconv.Itoa(int(station)), id+".webp")
}

// CleanPictures removes the pictures that no theme uses. The recent ones stay: someone may be about to save them.
func (a *App) CleanPictures(st *model.Station) {
	used := map[string]bool{}
	for _, t := range st.Branding.Themes {
		for _, b := range t.Blocks {
			used[b.Image] = true
		}
	}
	files, _ := filepath.Glob(a.PicturePath(st.ID, "*"))
	for _, f := range files {
		fi, err := os.Stat(f)
		if err == nil && !used[strings.TrimSuffix(filepath.Base(f), ".webp")] && time.Since(fi.ModTime()) > 48*time.Hour {
			_ = os.Remove(f)
		}
	}
}
