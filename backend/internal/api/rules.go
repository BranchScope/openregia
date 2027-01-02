package api

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"
)

// What a browser may do inside our pages (Content-Security-Policy). Only the scripts we built can run: words written by
// somebody else stay words, even if one day we forget to treat them as such.

// anyScript is for the public page of a station where an administrator added their own code: it often brings in that of others.
const anyScript = "'self' 'unsafe-inline' https:"

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// ownScripts lists the scripts we built. The few lines written inside the page are known by their fingerprint.
func ownScripts(page []byte) string {
	l := "'self'"
	for _, m := range inlineScript.FindAllSubmatch(page, -1) {
		sum := sha256.Sum256(m[1])
		l += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	return l
}

// pageRules: pictures and sounds may come from anywhere, because the logos and the streams of other stations do.
func pageRules(scripts string, secure, embeddable bool) string {
	calls := "connect-src 'self' blob: data: https: wss:"
	if !secure { // without a domain everything travels like this, the standby server included
		calls += " http: ws:"
	}
	l := []string{"default-src 'self'", "script-src " + scripts, "worker-src 'self' blob:",
		"style-src 'self' 'unsafe-inline' https:", "font-src 'self' data: https:", // the style that an administrator may add
		"img-src 'self' data: blob: http: https:", "media-src 'self' data: blob: http: https:", calls, "frame-src 'self' http: https:",
		"object-src 'none'", "base-uri 'none'", "form-action 'self'"}
	if !embeddable { // the control panel and the public pages cannot be shown inside other sites; the players can
		l = append(l, "frame-ancestors 'self'")
	}
	return strings.Join(l, "; ")
}

// onlyHTTPS sends to HTTPS whoever arrives without it, if the administrator wants so. From the first visit on, the browser goes
// there by itself: nobody on the way can hold it back on the plain address.
func (s *Server) onlyHTTPS(w http.ResponseWriter, r *http.Request) (sent bool) {
	st := s.app.Settings()
	domain, ready := st.HTTPSDomain, s.app.CertReady()
	if s.app.OnSpare(r) {
		domain, ready = st.SpareDomain, s.app.SpareAddress() != ""
	}
	if domain == "" || !strings.EqualFold(r.Host, domain) {
		return false
	}
	secure := s.app.Secure(r)
	if secure && ready {
		s.app.SayHTTP3(w, r)
	}
	switch {
	case secure && !st.ForceHTTPS: // whoever changed their mind must be able to come back
		w.Header().Set("Strict-Transport-Security", "max-age=0")
	case secure && ready:
		w.Header().Set("Strict-Transport-Security", "max-age=2592000") // as long as a certificate has left when it is renewed
	case !secure && st.ForceHTTPS && ready:
		http.Redirect(w, r, "https://"+domain+r.URL.RequestURI(), http.StatusPermanentRedirect)
		return true
	}
	return false
}
