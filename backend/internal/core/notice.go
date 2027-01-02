package core

import (
	"cmp"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"

	"openregia/internal/carry"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The page people see when this program has been away for some seconds. The carrier shows it, and has it from before: the name, the
// logo and the color of each station, and the words in every language.

//go:embed notice.html
var noticePage string

const (
	noticeLogo  = 150 << 10 // a bigger one stays out
	noticeLogos = 4 << 20   // and all of them together
	usualColor  = "#e4572e"
)

var plainColor = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)

// noticeWords are the texts of the page, by the names they have in it.
var noticeWords = map[string]string{"said": i18n.Key("we_are_updating_the_radio"), "quiet": i18n.Key("we_are_updating_the_radio_quiet"), "panel_said": i18n.Key("openregia_is_being_updated"), "listen_now": i18n.Key("listen"), "stop": i18n.Key("stop")}

func (a *App) notice() *carry.Notice {
	n := &carry.Notice{Page: noticePage, Faces: map[string]carry.Face{}, Words: map[string]map[string]string{}, Then: map[string]string{}, Proxy: a.Settings().TrustProxy}
	for _, l := range i18n.Languages() {
		n.Words[l], n.Then[l] = map[string]string{}, i18n.Then(l)
		for id, key := range noticeWords {
			if s := i18n.Own(l, key); s != "" {
				n.Words[l][id] = s
			}
		}
	}
	set := a.Settings()
	room := noticeLogos
	home := carry.Face{Name: cmp.Or(set.InstanceName, "OpenRegia"), Accent: usualColor, Lang: set.Locale}
	for _, e := range a.Engines() {
		st := e.Current()
		f := a.face(st, &room)
		n.Faces[st.ShortName] = f
		if st.ID == set.MainStationID && set.MainHome {
			home = f
		}
	}
	n.Faces[""] = home
	b, _ := json.Marshal(n)
	sum := sha256.Sum256(b)
	n.Stamp = hex.EncodeToString(sum[:12])
	return n
}

func (a *App) face(st *model.Station, room *int) carry.Face {
	f := carry.Face{Name: st.Name, Accent: usualColor, Lang: a.Settings().Locale, Said: st.Meanwhile.Words}
	if plainColor.MatchString(st.Branding.Accent) {
		f.Accent = st.Branding.Accent
	}
	if st.IsEnabled && len(a.Engine(st.ID).Mounts()) > 0 && st.Meanwhile.Play != "off" {
		f.Listen = "/listen/" + st.ShortName
	}
	if st.Branding.Logo != "" {
		if b, err := os.ReadFile(a.BrandPath(st, "logo")); err == nil && len(b) <= min(noticeLogo, *room) {
			*room -= len(b)
			f.Logo = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		}
	}
	return f
}

// tendNotice gives the carrier the page, if the one it has is another one.
func (a *App) tendNotice(have string) error {
	if n := a.notice(); n.Stamp != have {
		return carry.Tell(n)
	}
	return nil
}
