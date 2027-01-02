package api

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"html"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// web serves the frontend files; any other address opens the application.
func (s *Server) web(w http.ResponseWriter, r *http.Request) {
	p := filepathOf(r.URL.Path)
	if p != "/" {
		if s.webFile(w, r, p) {
			return
		}
		if path.Ext(p) != "" && strings.HasPrefix(p, "/assets/") {
			http.NotFound(w, r)
			return
		}
	}
	b := s.page
	if len(b) == 0 {
		http.Error(w, "The interface is not installed", http.StatusInternalServerError)
		return
	}
	seg := strings.Split(strings.Trim(p, "/"), "/")
	st := s.app.StationByName(seg[0])
	frames := "" // the pages that may show the player, when the station chose them
	if seg[0] == "" && s.app.Settings().MainHome {
		st = s.app.MainStation()
	}
	if st != nil && len(seg) == 2 && seg[1] == "embed" {
		e := s.app.Engine(st.ID)
		if site := e.Stranger(r); site != "" && r.Header.Get("Sec-Fetch-Dest") != "document" {
			e.InvitePage(w, r, site)
			return
		}
		if l := e.Ancestors(); l != "" {
			frames = "; frame-ancestors " + l
			w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+frames)
		}
	}
	desk := len(seg) == 2 && seg[1] == "dj" // it can be installed on a phone, as the page of the station can
	// A private link says nothing of what it opens, and no search engine keeps it.
	if len(seg) == 3 && (seg[1] == "month" || seg[1] == "sponsor" || seg[1] == "place") {
		w.Header().Set("X-Robots-Tag", "noindex")
		st = nil
	}
	if st != nil && len(seg) == 2 && seg[1] == "status" && st.Status.On { // it is there even when the page of the station is not
		b = titleTag.ReplaceAllLiteral(b, s.statusHead(st))
	} else if st != nil && (st.EnablePublicPage || desk) { // preview shown when the link is shared
		desc := st.Description
		if desc == "" {
			desc = s.app.T("listen_to_station_online", "station", st.Name)
		}
		name, img, manifest := st.Name, s.app.URL("/api/public/"+st.ShortName+"/art/default"), "/api/public/"+st.ShortName+"/manifest.webmanifest"
		if desk {
			name, desc = s.app.T("studio_of_name", "name", st.Name), s.app.T("broadcast_from_your_browser_without_installing")
			manifest += "?dj=1"
		}
		if len(seg) == 3 && seg[1] == "show" {
			var sh model.Show
			if id, err := strconv.Atoi(seg[2]); err == nil && s.app.DB.Where("station_id = ? AND is_enabled", st.ID).First(&sh, id).Error == nil {
				name, desc, img = sh.Name+", "+st.Name, cmp.Or(sh.Text, desc), s.app.URL("/api/public/"+st.ShortName+"/shows/"+seg[2]+"/poster.jpg?shape=wide")
				manifest += "?show=" + seg[2]
			}
		}
		var about []byte
		if len(seg) == 3 && seg[1] == "event" && st.EnablePublicPage {
			var v model.Event
			if id, err := strconv.Atoi(seg[2]); err == nil && s.app.DB.Where("station_id = ? AND is_enabled", st.ID).First(&v, id).Error == nil {
				name, desc, img, about = v.Title+", "+st.Name, core.EventLine(&v, s.app.Settings().Locale, s.app.Engine(st.ID).Loc(), time.Time{}), s.app.URL(eventArt(st, &v)), aboutEvent(s.app, st, &v)
				if v.Text != "" {
					desc += ". " + v.Text
				}
			}
		}
		if len(seg) > 1 && len(seg) < 4 && seg[1] == "archive" && st.Archive.On && st.EnablePublicPage {
			id := 0
			if len(seg) == 3 {
				id, _ = strconv.Atoi(seg[2])
			}
			var words, photo string
			name, words, photo = aboutPiece(s.app, st, uint(max(id, 0)))
			desc, img = cmp.Or(words, desc), cmp.Or(photo, img)
		}
		tags := fmt.Sprintf(`<title>%s</title><meta name="description" content="%s"><meta property="og:title" content="%s"><meta property="og:description" content="%s"><meta property="og:type" content="music.radio_station"><meta property="og:image" content="%s"><link rel="manifest" href="%s">`,
			html.EscapeString(name), html.EscapeString(desc), html.EscapeString(name), html.EscapeString(desc), html.EscapeString(img), html.EscapeString(manifest))
		if about == nil && len(seg) < 2 && st.EnablePublicPage && st.IsEnabled {
			about = s.app.Engine(st.ID).AboutStation()
		}
		if about != nil {
			tags += `<script type="application/ld+json">` + string(about) + `</script>`
		}
		if st.Found.Cars { // where the car radios find the names and the logos, when the page is the website of the station
			tags += `<link rel="radioepg" href="` + html.EscapeString(s.app.URL(core.CarPath)) + `">`
		}
		b = titleTag.ReplaceAllLiteral(b, []byte(tags))
		if st.Branding.PublicJS != "" { // the administrator's own code runs in this page and in no other: see useExtras
			w.Header().Set("Content-Security-Policy", pageRules(anyScript, s.app.Secure(r), strings.Contains(p, "/embed"))+frames)
			b = bytes.Replace(b, []byte("</head>"), []byte(`<meta name="openregia-own-code" content="yes"></head>`), 1)
		}
		if st.EnablePublicPage && st.IsEnabled && !desk {
			// what the page would ask first: see first.ts. It comes before the script of index.html, which reads it. Go writes < as \u003c, so nothing in it can close the tag
			if first, err := json.Marshal(map[string]any{"/status": aboutUs(s.app), "/public/" + st.ShortName: stationPage(s.app, st)}); err == nil {
				b = bytes.Replace(b, []byte("<head>"), append(append([]byte(`<head><script type="application/json" id="openregia-first">`), first...), `</script>`...), 1)
			}
		}
	} else {
		tags := "<title>" + html.EscapeString(s.app.Settings().InstanceName) + "</title>"
		if st == nil && slices.Contains([]string{"", "login", "stations", "station", "system", "account"}, seg[0]) { // the panel can be installed too: on iPhone it is the only way to have its notifications
			tags += `<link rel="manifest" href="/api/manifest.webmanifest"><link rel="apple-touch-icon" href="/icons/openregia-180.png">`
		}
		if len(seg) == 3 && seg[1] == "place" { // on the home screen of a tablet it starts by itself
			tags += `<link rel="manifest" href="` + html.EscapeString("/api/public/"+url.PathEscape(seg[0])+"/place/"+url.PathEscape(seg[2])+"/manifest.webmanifest") + `">`
		}
		b = titleTag.ReplaceAllLiteral(b, []byte(tags))
	}
	b = bytes.Replace(b, []byte("</head>"), []byte(`<meta name="openregia-build" content="`+html.EscapeString(s.build)+`"></head>`), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// filepathOf takes out of an address everything that would lead outside the folder of the pages.
func filepathOf(p string) string { return path.Clean("/" + strings.ReplaceAll(p, "\\", "/")) }

// webFile serves a file of the interface, if there is one at that address. The big ones are there already compressed (see
// frontend/packed.ts), so that nobody has to do it again at every visit.
func (s *Server) webFile(w http.ResponseWriter, r *http.Request, p string) bool {
	f := filepath.Join(s.app.Cfg.WebDir, filepath.FromSlash(p))
	fi, err := os.Stat(f)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	h := w.Header()
	if strings.HasPrefix(p, "/assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	if kind := mime.TypeByExtension(path.Ext(p)); kind != "" && r.Header.Get("Range") == "" {
		for _, x := range [...]struct{ name, ext string }{{"br", ".br"}, {"gzip", ".gz"}} {
			if fi, err := os.Stat(f + x.ext); err == nil && accepts(r, x.name) {
				h.Set("Content-Type", kind)
				h.Set("Content-Encoding", x.name)
				h.Set("Content-Length", strconv.FormatInt(fi.Size(), 10)) // with a compressed file, ServeFile leaves it out
				h.Add("Vary", "Accept-Encoding")
				f += x.ext
				break
			}
		}
	}
	http.ServeFile(w, r, f)
	return true
}

// accepts tells whether a browser can open a kind of compression.
func accepts(r *http.Request, name string) bool {
	for x := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		if kind, q, _ := strings.Cut(strings.TrimSpace(x), ";"); strings.TrimSpace(kind) == name {
			return strings.Trim(q, " q=0.") != "" || q == ""
		}
	}
	return false
}

var titleTag = regexp.MustCompile(`<title>.*?</title>`)

func (s *Server) openapi(c *Ctx) error {
	paths := map[string]map[string]any{}
	param := regexp.MustCompile(`\{([a-z_]+)(\.\.\.)?\}`)
	for _, r := range s.routes {
		p := strings.ReplaceAll(r.Path, "...", "")
		if paths[p] == nil {
			paths[p] = map[string]any{}
		}
		params := []any{}
		for _, m := range param.FindAllStringSubmatch(r.Path, -1) {
			params = append(params, map[string]any{"name": m[1], "in": "path", "required": true, "schema": map[string]string{"type": "string"}})
		}
		op := map[string]any{"summary": r.Summary, "tags": []string{r.Group}, "parameters": params, "description": "Access: " + r.Access,
			"responses": map[string]any{"2XX": map[string]any{"description": "OK"}, "default": map[string]any{"description": "Error", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}}}}
		if r.Access != "public" {
			op["security"] = []any{map[string]any{"apiKey": []string{}}}
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			op["requestBody"] = map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}}}}
		}
		paths[p][strings.ToLower(r.Method)] = op
	}
	c.W.Header().Set("Access-Control-Allow-Origin", "*")
	return c.JSON(map[string]any{"openapi": "3.1.0", "info": map[string]string{"title": "OpenRegia API", "version": core.Version}, "servers": []any{map[string]string{"url": cmp.Or(s.app.Settings().BaseURL, "/")}}, "paths": paths,
		"components": map[string]any{"securitySchemes": map[string]any{"apiKey": map[string]string{"type": "apiKey", "in": "header", "name": "X-API-Key"}},
			"schemas": map[string]any{"Error": map[string]any{"type": "object", "properties": map[string]any{"error": map[string]string{"type": "string"}, "code": map[string]string{"type": "string"}}}}}})
}
