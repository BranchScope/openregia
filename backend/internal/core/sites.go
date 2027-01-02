package core

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/idna"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/onpaper"
)

// Which sites may have a station in their pages. A browser says from which page it comes, and programs do not: whoever says nothing
// comes in. So this stops a page that puts our stream on its own site, and not somebody who wants to hide where they are.

// directories are the sites where people look for a radio.
var directories = []string{"tunein.com", "radio.garden", "radio-browser.info", "radio.net", "radio.de", "radio.at", "radio.fr", "radio.it", "radio.es", "radio.pt", "radio.pl", "radio.se",
	"radio.dk", "onlineradiobox.com", "mytuner-radio.com", "streema.com", "internet-radio.com", "shoutcast.com", "xiph.org", "fmstream.org", "audials.com", "raddio.net", "liveonlineradio.net"}

// devices are the pages inside apps and receivers: the Chromecast one, and the one of the apps for Android.
var devices = []string{"gstatic.com", "appassets.androidplatform.net"}

const (
	MaxSites    = 50
	inviteKbps  = 32
	inviteFor   = 60               // seconds, at most
	inviteLong  = 10 * time.Minute // how long somebody is kept on it
	inviteCrowd = 200              // together, for each station
	turnedKept  = 50
)

type sites struct{ list []string }

// Turned is a site that had the invitation in place of the station.
type Turned struct {
	Site  string    `json:"site"`
	Times int       `json:"times"`
	Last  time.Time `json:"last"`
}

type siteGate struct {
	sites  atomic.Pointer[sites] // nil: everybody
	crowd  atomic.Int32
	mu     sync.Mutex
	turned map[string]*Turned
	making sync.Mutex
	tried  time.Time // the last attempt that failed
	wrong  error
	own    []string // see OwnSites
	ownAt  time.Time
}

// SiteName makes a site out of what a person typed: an address, or a name. A site includes those that come under it.
func SiteName(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(strings.Replace(s, "://*.", "://", 1))
	if err != nil {
		return "", false
	}
	h, err := idna.Lookup.ToASCII(strings.TrimPrefix(strings.TrimSuffix(u.Hostname(), "."), "www."))
	if err != nil || len(h) > 253 {
		return "", false
	}
	if _, err := netip.ParseAddr(h); err != nil && !strings.Contains(h, ".") {
		return "", false
	}
	return h, !strings.ContainsAny(h, "/*;, '\"")
}

// CheckSites is for what somebody saves.
func CheckSites(r *model.AccessRules) error {
	keep := []string{}
	for _, s := range r.Sites {
		if strings.TrimSpace(s) == "" {
			continue
		}
		h, ok := SiteName(s)
		if !ok {
			return i18n.Err("this_is_not_a_site", "site", Clip(s, 80))
		}
		if !slices.Contains(keep, h) {
			keep = append(keep, h)
		}
	}
	if len(keep) > MaxSites {
		return i18n.Err("too_many_sites", "max", MaxSites)
	}
	r.Sites = keep
	r.Invite.Text = Clip(strings.TrimSpace(r.Invite.Text), 400)
	if _, ok := FindVoice(r.Invite.Voice); !ok {
		r.Invite.Voice = ""
	}
	return nil
}

func ofSite(host string, list []string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return host == s || strings.HasSuffix(host, "."+s) })
}

// OwnSites are always let in: this server, the one that stands by, and the site of the station. A minute old is good enough: the one that
// stands by is in the database.
func (e *Engine) OwnSites() []string {
	g := &e.visitors
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.ownAt) > time.Minute {
		g.own, g.ownAt = e.ownSites(), time.Now()
	}
	return g.own
}

func (e *Engine) ownSites() []string {
	set, l := e.app.Settings(), []string{}
	for _, s := range []string{set.BaseURL, set.HTTPSDomain, set.SpareDomain, e.app.StandbyAddress(), e.Current().URL} {
		if h, ok := SiteName(s); ok && s != "" && !slices.Contains(l, h) {
			l = append(l, h)
		}
	}
	return l
}

func (e *Engine) syncSites(st *model.Station) {
	e.visitors.mu.Lock()
	e.visitors.ownAt = time.Time{}
	e.visitors.mu.Unlock()
	if !st.Access.OnlySites {
		e.visitors.sites.Store(nil)
		return
	}
	l := slices.Concat(st.Access.Sites, devices)
	if !st.Access.NoDirectories {
		l = append(l, directories...)
	}
	e.visitors.sites.Store(&sites{l})
}

// Stranger is the site that sent somebody here, when the station does not want it. Empty: welcome.
func (e *Engine) Stranger(r *http.Request) string {
	s := e.visitors.sites.Load()
	if s == nil {
		return ""
	}
	from := r.Header.Get("Origin")
	if from == "" || from == "null" {
		from = r.Referer()
	}
	u, err := url.Parse(from)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	here, _, _ := strings.Cut(strings.ToLower(r.Host), ":")
	if h == "" || h == here || ofSite(h, s.list) || ofSite(h, e.OwnSites()) {
		return ""
	}
	if ip, err := netip.ParseAddr(h); err == nil { // a player at home
		if ip = ip.Unmap(); ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			return ""
		}
	} else if onpaper.Inside(h) {
		return ""
	}
	return h
}

// turnAway remembers a site, for the page where the station decides.
func (e *Engine) turnAway(site string) {
	g := &e.visitors
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.turned == nil {
		g.turned = map[string]*Turned{}
	}
	t := g.turned[site]
	if t == nil {
		if len(g.turned) >= turnedKept {
			old := ""
			for k, x := range g.turned {
				if old == "" || x.Last.Before(g.turned[old].Last) {
					old = k
				}
			}
			delete(g.turned, old)
		}
		t = &Turned{Site: site}
		g.turned[site] = t
	}
	t.Times, t.Last = t.Times+1, time.Now()
}

// TurnedAway lists the sites that had the invitation since the program started and would have it now too.
func (e *Engine) TurnedAway() []Turned {
	g, out := &e.visitors, []Turned{}
	s := g.sites.Load()
	own := e.OwnSites()
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, t := range g.turned {
		if s != nil && !ofSite(t.Site, s.list) && !ofSite(t.Site, own) {
			out = append(out, *t)
		}
	}
	slices.SortFunc(out, func(a, b Turned) int { return b.Last.Compare(a.Last) })
	return out
}

// Ancestors are the pages where a browser may show our players, for Content-Security-Policy. Empty: all of them.
func (e *Engine) Ancestors() string {
	s := e.visitors.sites.Load()
	if s == nil {
		return ""
	}
	l := "'self'"
	for _, h := range slices.Concat(s.list, e.OwnSites()) {
		l += " http://" + h + ":*" // https as well, says the standard
		if _, err := netip.ParseAddr(h); err != nil {
			l += " http://*." + h + ":*"
		}
	}
	return l
}

// ---------------------------------------------------------------- the invitation

// InviteText is what the invitation says when nobody wrote it.
func (e *Engine) InviteText() string {
	st := e.Current()
	if st.Access.Invite.Text != "" {
		return st.Access.Invite.Text
	}
	at := cmp.Or(st.URL, e.app.Settings().BaseURL)
	if h, ok := SiteName(at); ok && at != "" {
		return e.app.T("invite_text_at", "name", st.Name, "site", h)
	}
	return e.app.T("invite_text", "name", st.Name)
}

func (e *Engine) invitePath() string {
	i := e.Current().Access.Invite
	id := "v|" + i.Voice + "|" + e.InviteText()
	if i.MediaID != nil {
		id = "m|" + utoa(*i.MediaID)
	} else if i.Voice == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return e.dir("invite-" + hex.EncodeToString(sum[:8]) + ".mp3")
}

// InviteState says whether the invitation is ready, and what went wrong.
func (e *Engine) InviteState() (ready bool, wrong error) {
	p := e.invitePath()
	if p == "" {
		return false, nil
	}
	if _, err := os.Stat(p); err == nil {
		return true, nil
	}
	e.visitors.mu.Lock()
	defer e.visitors.mu.Unlock()
	return false, e.visitors.wrong
}

// MakeInvite prepares the sound, unless it is already there..
func (e *Engine) MakeInvite() {
	g := &e.visitors
	if !g.making.TryLock() {
		return
	}
	defer g.making.Unlock()
	to := e.invitePath()
	if to == "" {
		return
	}
	if _, err := os.Stat(to); err == nil {
		return
	}
	err := e.makeInvite(to)
	g.mu.Lock()
	g.wrong, g.tried = err, time.Time{}
	if err != nil {
		g.tried = time.Now()
		slog.Warn("the invitation for the other sites is not ready", "station", e.id, "err", err)
	}
	g.mu.Unlock()
	if err != nil {
		return
	}
	l, _ := filepath.Glob(e.dir("invite-*"))
	for _, f := range l {
		if f != to {
			os.Remove(f)
		}
	}
}

func (e *Engine) makeInvite(to string) error {
	i := e.Current().Access.Invite
	src := ""
	if i.MediaID != nil {
		var m model.Media
		if err := e.app.DB.Where("storage_id = ?", e.Current().MediaStorageID).First(&m, *i.MediaID).Error; err != nil {
			return i18n.Err("the_recording_is_not_here_any_more")
		}
		d, err := e.app.Driver(m.StorageID)
		if err != nil {
			return err
		}
		if src, err = d.Local(m.Path); err != nil {
			return err
		}
	} else {
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Minute) // the first time the voice is downloaded
		defer stop()
		var err error
		if src, err = e.app.Speak(ctx, i.Voice, e.InviteText(), 1); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	defer os.Remove(to + ".tmp")
	if err := audio.Loop(src, to+".tmp", inviteKbps, inviteFor); err != nil {
		return err
	}
	return os.Rename(to+".tmp", to)
}

// invite reads the sound, and has it made if it should be there and is not: after going back to a backup, for instance.
func (e *Engine) invite() []byte {
	p := e.invitePath()
	if p == "" {
		return nil
	}
	if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
		return b
	}
	g := &e.visitors
	g.mu.Lock()
	again := time.Since(g.tried) > 10*time.Minute
	g.mu.Unlock()
	if again {
		go e.safely(e.MakeInvite)
	}
	return nil
}

func noInvite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, i18n.T(i18n.Lang(r), "only_on_the_site_of_the_station"), http.StatusForbidden)
}

// serveInvite plays the invitation again and again, at the pace at which it is heard.
func (e *Engine) serveInvite(w http.ResponseWriter, r *http.Request, site string) {
	e.turnAway(site)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	b := e.invite()
	if b == nil || e.visitors.crowd.Add(1) > inviteCrowd {
		if b != nil {
			e.visitors.crowd.Add(-1)
		}
		noInvite(w, r)
		return
	}
	defer e.visitors.crowd.Add(-1)
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("icy-name", OneLine(e.Current().Name))
	if r.Method == http.MethodHead {
		return
	}
	once := inviteLength(b)
	t := time.NewTicker(once)
	defer t.Stop()
	fl := http.NewResponseController(w)
	for end := time.Now().Add(inviteLong); time.Now().Before(end); {
		_ = fl.SetWriteDeadline(time.Now().Add(once + 30*time.Second))
		if _, err := w.Write(b); err != nil || fl.Flush() != nil {
			return
		}
		select {
		case <-t.C:
		case <-r.Context().Done():
			return
		}
	}
}

func inviteLength(b []byte) time.Duration {
	return max(time.Duration(len(b))*time.Second/(inviteKbps*125), time.Second)
}

const inviteFile = "invite.mp3"

// inviteHLS is the same for who listens in pieces: one piece, many times.
func (e *Engine) inviteHLS(w http.ResponseWriter, r *http.Request, file, site string) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	b := []byte(nil)
	if file == inviteFile || strings.HasSuffix(file, ".m3u8") { // a piece of the station, asked from another site: no
		b = e.invite()
	}
	if b == nil {
		noInvite(w, r)
		return
	}
	if file == inviteFile {
		h.Set("Content-Type", "audio/mpeg")
		h.Set("Cache-Control", "public, max-age=3600")
		h.Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = w.Write(b)
		return
	}
	e.turnAway(site)
	h.Set("Content-Type", hlsTypes[".m3u8"])
	h.Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, inviteList(inviteLength(b), filepath.Base(e.invitePath())))
}

func inviteList(once time.Duration, mark string) string {
	var l strings.Builder
	fmt.Fprintf(&l, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n", int(once.Seconds())+1)
	for i := range max(int(inviteLong/once), 1) {
		if i > 0 {
			l.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&l, "#EXTINF:%.3f,\n%s?%s\n", once.Seconds(), inviteFile, mark)
	}
	l.WriteString("#EXT-X-ENDLIST\n")
	return l.String()
}

// InvitePage is what the other sites show in place of our player.
func (e *Engine) InvitePage(w http.ResponseWriter, r *http.Request, site string) {
	e.turnAway(site)
	st, lang := e.Current(), i18n.Lang(r)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'")
	fmt.Fprintf(w, `<!doctype html><html lang="%s"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light dark"><title>%s</title>
<style>body{margin:0;min-height:100vh;display:grid;place-content:center;justify-items:center;gap:12px;padding:12px;box-sizing:border-box;text-align:center;font:16px/1.4 system-ui,sans-serif}
p{margin:0;max-width:34em}a{color:inherit;font-weight:600;padding:8px 16px;border:1px solid;border-radius:8px;text-decoration:none}a:focus-visible{outline:3px solid;outline-offset:2px}</style>
<p>%s</p><a href="%s" target="_blank" rel="noopener">%s</a></html>`, html.EscapeString(lang), html.EscapeString(st.Name), html.EscapeString(e.InviteText()),
		html.EscapeString("/"+st.ShortName), html.EscapeString(i18n.T(lang, "listen_to_name", "name", st.Name)))
}
