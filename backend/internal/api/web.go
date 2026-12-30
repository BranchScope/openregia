package api

import (
	"bytes"
	"cmp"
	"fmt"
	"html"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/model"
)

// web serves the frontend files; any other address opens the application.
func (s *Server) web(w http.ResponseWriter, r *http.Request) {
	p := path.Clean(r.URL.Path)
	if p != "/" {
		f := filepath.Join(s.app.Cfg.WebDir, filepath.FromSlash(p))
		if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() {
			if strings.HasPrefix(p, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFile(w, r, f)
			return
		}
		if path.Ext(p) != "" && strings.HasPrefix(p, "/assets/") {
			http.NotFound(w, r)
			return
		}
	}
	b, _ := os.ReadFile(filepath.Join(s.app.Cfg.WebDir, "index.html"))
	if len(b) == 0 {
		http.Error(w, "The interface is not installed", http.StatusInternalServerError)
		return
	}
	seg := strings.Split(strings.Trim(p, "/"), "/")
	st := s.app.StationByName(seg[0])
	if seg[0] == "" && s.app.Settings().MainHome {
		st = s.app.MainStation()
	}
	if st != nil && st.EnablePublicPage { // preview shown when the link is shared
		desc := st.Description
		if desc == "" {
			desc = s.app.T("listen_to_station_online", "station", st.Name)
		}
		name, img, manifest := st.Name, s.app.URL("/api/public/"+st.ShortName+"/art/default"), "/api/public/"+st.ShortName+"/manifest.webmanifest"
		if len(seg) == 3 && seg[1] == "show" {
			var sh model.Show
			if id, err := strconv.Atoi(seg[2]); err == nil && s.app.DB.Where("station_id = ? AND is_enabled", st.ID).First(&sh, id).Error == nil {
				name, desc, img = sh.Name+", "+st.Name, cmp.Or(sh.Text, desc), s.app.URL("/api/public/"+st.ShortName+"/shows/"+seg[2]+"/poster.jpg?shape=wide")
				manifest += "?show=" + seg[2]
			}
		}
		tags := fmt.Sprintf(`<title>%s</title><meta name="description" content="%s"><meta property="og:title" content="%s"><meta property="og:description" content="%s"><meta property="og:type" content="music.radio_station"><meta property="og:image" content="%s"><link rel="manifest" href="%s">`,
			html.EscapeString(name), html.EscapeString(desc), html.EscapeString(name), html.EscapeString(desc), html.EscapeString(img), html.EscapeString(manifest))
		b = titleTag.ReplaceAllLiteral(b, []byte(tags))
	} else {
		b = titleTag.ReplaceAllLiteral(b, []byte("<title>"+html.EscapeString(s.app.Settings().InstanceName)+"</title>"))
	}
	b = bytes.Replace(b, []byte("</head>"), []byte(`<meta name="openregia-build" content="`+html.EscapeString(s.build)+`"></head>`), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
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
			"responses": map[string]any{"200": map[string]any{"description": "OK"}, "default": map[string]any{"description": "Error", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}}}}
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
