// Package api exposes OpenRegia over HTTP and serves the frontend.
package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

type Server struct {
	build  string // which pages this program serves: whoever has others loads them again
	app    *core.App
	mux    *http.ServeMux
	routes []Route
	limit  core.Limiter
	rooms  rooms
	remote remote
}

// Route describes an endpoint: the list also feeds the documentation.
type Route struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Access  string `json:"access"`
	Summary string `json:"summary"`
	Group   string `json:"group"`
}

type Error struct {
	Code int
	Err  error
	Tag  string
}

func (e *Error) Error() string         { return e.Err.Error() }
func (e *Error) In(lang string) string { return i18n.Error(lang, e.Err) }
func (e *Error) Unwrap() error         { return e.Err }

func bad(text string, args ...any) error { return &Error{400, i18n.Err(text, args...), ""} }

var (
	errAuth     = &Error{401, i18n.Err("sign_in_to_continue"), "login"}
	errDenied   = &Error{403, i18n.Err("you_dont_have_permission_to_do"), ""}
	errNotFound = &Error{404, i18n.Err("item_not_found"), ""}
	errSlow     = &Error{429, i18n.Err("too_many_attempts_try_again"), ""}
)

type Ctx struct {
	W       http.ResponseWriter
	R       *http.Request
	S       *Server
	App     *core.App
	DB      *gorm.DB
	User    *model.User
	Session *model.Session
	Station *model.Station
	lang    string
}

type Handler func(c *Ctx) error

func (c *Ctx) JSON(v any) error {
	c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
	if c.W.Header().Get("Cache-Control") == "" {
		c.W.Header().Set("Cache-Control", "no-store")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = c.W.Write(append(i18n.JSON(c.Lang(), b), '\n'))
	return err
}

// Lang returns the language of the person making the request.
func (c *Ctx) Lang() string {
	if c.lang == "" {
		c.lang = i18n.Lang(c.R)
	}
	return c.lang
}

func (c *Ctx) OK() error { return c.JSON(map[string]bool{"ok": true}) }

func (c *Ctx) Bind(v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(c.W, c.R.Body, 8<<20)).Decode(v); err != nil {
		return bad("invalid_data")
	}
	return nil
}

func (c *Ctx) ID(name string) uint {
	n, _ := strconv.ParseUint(c.R.PathValue(name), 10, 32)
	return uint(n)
}

func (c *Ctx) Q(name string) string { return c.R.URL.Query().Get(name) }
func (c *Ctx) QInt(name string, def, maxV int) int {
	n, err := strconv.Atoi(c.Q(name))
	if err != nil || n < 0 {
		return def
	}
	return min(n, maxV)
}
func (c *Ctx) IP() string { return c.App.ClientIP(c.R) }

// Net is what attempts are counted by.
func (c *Ctx) Net() string { return core.NetOf(c.IP()) }

// IPHash recognizes the same visitor without keeping their address.
func (c *Ctx) IPHash() string { return core.HashToken(c.Net() + c.App.Settings().Secret)[:32] }

func (c *Ctx) Loc() *time.Location {
	if l, err := time.LoadLocation(c.Station.Timezone); err == nil {
		return l
	}
	return time.UTC
}

// Range reads ?from=YYYY-MM-DD&to=YYYY-MM-DD in the station's time zone. "to" is included:
// "today" means the whole day, from midnight to the next midnight.
func (c *Ctx) Range(days int) (time.Time, time.Time) {
	loc := c.Loc()
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	from, e1 := time.ParseInLocation("2006-01-02", c.Q("from"), loc)
	to, e2 := time.ParseInLocation("2006-01-02", c.Q("to"), loc)
	if t, err := time.Parse(time.RFC3339, c.Q("from")); err == nil { // exact instant
		from, e1 = t.In(loc), nil
	}
	if e1 != nil {
		from = today.AddDate(0, 0, -days+1)
	}
	if t, err := time.Parse(time.RFC3339, c.Q("to")); err == nil {
		return from, t.In(loc)
	}
	if e2 != nil {
		to = today
	}
	return from, to.AddDate(0, 0, 1)
}

func (c *Ctx) Audit(op, class string, id any, target string, changes map[string]any) {
	st := uint(0)
	if c.Station != nil {
		st = c.Station.ID
	}
	c.App.Audit(c.User, op, class, fmt.Sprint(id), target, st, changes)
}

// CSV writes a file that Excel opens correctly in the reader's language: UTF-8 with BOM, and
// semicolons where the comma is the decimal separator. Cells that would start like a
// formula are neutralized. Column names are translated.
func (c *Ctx) CSV(name string, head []string, rows func(add func(...any))) error {
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	io.WriteString(c.W, "\uFEFF")
	w := csv.NewWriter(c.W)
	comma := i18n.DecimalComma(c.Lang())
	if comma {
		w.Comma = ';'
	}
	for i := range head {
		head[i] = i18n.T(c.Lang(), head[i])
	}
	w.Write(head)
	rows(func(v ...any) {
		out := make([]string, len(v))
		for i, x := range v {
			s := i18n.Show(c.Lang(), fmt.Sprint(x))
			if d, ok := x.(decimal); ok {
				if s = strconv.FormatFloat(float64(d), 'f', 2, 64); comma {
					s = strings.Replace(s, ".", ",", 1)
				}
			}
			if _, isStr := x.(string); isStr && s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
				s = "'" + s
			}
			out[i] = s
		}
		w.Write(out)
	})
	w.Flush()
	return w.Error()
}

// Access levels: "public", "user", "global:action", "station:action".
func (s *Server) handle(method, p, access, summary string, h Handler) {
	group := i18n.Note("system")
	switch {
	case strings.HasPrefix(p, "/api/public"):
		group = i18n.Note("public")
	case strings.HasPrefix(p, "/api/stations/{station}"):
		group = i18n.Note("station")
	case strings.HasPrefix(p, "/api/me"), strings.HasPrefix(p, "/api/auth"):
		group = i18n.Note("my_account")
	}
	s.routes = append(s.routes, Route{method, p, access, i18n.Note(summary), group})
	s.mux.HandleFunc(method+" "+p, func(w http.ResponseWriter, r *http.Request) {
		c := &Ctx{W: w, R: r, S: s, App: s.app, DB: s.app.DB.WithContext(r.Context())}
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("unexpected error", "path", r.URL.Path, "err", v, "stack", string(debug.Stack()))
				s.fail(w, r, errors.New("panic"))
			}
		}()
		if err := s.authorize(c, access); err != nil {
			s.fail(w, r, err)
			return
		}
		if err := checkWords(w, r); err != nil {
			s.fail(w, r, err)
			return
		}
		if err := h(c); err != nil {
			s.fail(w, r, err)
		}
	})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	switch {
	case errors.As(err, &e):
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, os.ErrNotExist):
		e = errNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		e = &Error{409, i18n.Err("an_item_with_the_same_name"), ""}
	case r.Context().Err() != nil:
		return
	case refused(err):
		e = &Error{400, i18n.Err("invalid_data"), ""}
	default:
		var m *i18n.Message
		if errors.As(err, &m) { // written for people
			e = &Error{400, m, ""}
		} else {
			slog.Error("request failed", "path", r.URL.Path, "err", err)
			e = &Error{500, i18n.Err("something_went_wrong_the_details"), ""}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Del("Content-Disposition")
	w.WriteHeader(e.Code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": i18n.Error(i18n.Lang(r), e.Err), "code": e.Tag})
}

const cookieName = "openregia_session"

func (s *Server) identify(c *Ctx) error {
	if u, ok := c.R.Context().Value(asUser{}).(*model.User); ok {
		c.User = u
		return nil
	}
	key := c.R.Header.Get("X-API-Key")
	if v, ok := strings.CutPrefix(c.R.Header.Get("Authorization"), "Bearer "); ok && key == "" {
		key = v
	}
	if key != "" {
		u, err := c.App.UserByAPIKey(key)
		if err != nil {
			return &Error{401, i18n.Err("invalid_api_key"), ""}
		}
		c.User = u
		return nil
	}
	ck, err := c.R.Cookie(cookieName)
	if err != nil {
		return nil
	}
	ses, err := c.App.SessionByToken(ck.Value)
	if err != nil {
		return nil
	}
	c.Session = ses
	if !ses.TwoFAOk {
		return nil
	}
	// With the cookie, changes need a header that another site cannot add.
	if m := c.R.Method; m != http.MethodGet && m != http.MethodHead && c.R.Header.Get("X-OpenRegia") == "" {
		return &Error{403, i18n.Err("request_refused_the_x_openregia_header"), ""}
	}
	if u, err := c.App.UserByID(ses.UserID); err == nil {
		c.User = u
	}
	return nil
}

func (s *Server) authorize(c *Ctx, access string) error {
	if err := s.identify(c); err != nil {
		return err
	}
	if m := c.R.Method; m != http.MethodGet && m != http.MethodHead && c.App.Passive() {
		if p := c.R.URL.Path; !strings.HasPrefix(p, "/api/auth") && !strings.HasPrefix(p, "/api/standby") {
			return &Error{409, i18n.Err("this_is_the_standby_server_make"), "standby"}
		}
	}
	kind, action, _ := strings.Cut(access, ":")
	if kind == "public" {
		// Another site could sign people in with an account of its own, and see what they do with it.
		if p := c.R.URL.Path; c.R.Method != http.MethodGet && c.R.Header.Get("Origin") != "" && c.R.Header.Get("X-OpenRegia") == "" && (p == "/api/setup" || strings.HasPrefix(p, "/api/auth/")) {
			return &Error{403, i18n.Err("request_refused_the_x_openregia_header"), ""}
		}
		return nil
	}
	if c.User == nil {
		return errAuth
	}
	switch kind {
	case "global":
		if !core.CanGlobal(c.User, action) {
			return errDenied
		}
	case "super":
		if !core.IsSuper(c.User) {
			return errDenied
		}
		if name := c.R.PathValue("station"); name != "" {
			st, err := s.station(name)
			if err != nil {
				return err
			}
			c.Station = st
		}
	case "station":
		st, err := s.station(c.R.PathValue("station"))
		if err != nil {
			return err
		}
		if !core.CanStation(c.User, st.ID, action) {
			return errDenied
		}
		c.Station = st
	}
	return nil
}

// station finds a station by UUID, by number or by short address.
func (s *Server) station(ref string) (*model.Station, error) {
	var st model.Station
	q := s.app.DB
	if id, err := uuid.Parse(ref); err == nil {
		q = q.Where("uuid = ?", id)
	} else if n, err := strconv.Atoi(ref); err == nil {
		q = q.Where("id = ?", n)
	} else {
		q = q.Where("short_name = ?", ref)
	}
	if err := q.First(&st).Error; err != nil {
		return nil, &Error{404, i18n.Err("station_not_found"), ""}
	}
	return &st, nil
}

// ---------------------------------------------------------------- partial updates

// What only the server writes: who somebody is, whose something is, and where files are on the disk.
var protected = map[string]bool{"id": true, "uuid": true, "station_id": true, "created_at": true, "storage_id": true, "unique_id": true, "guid": true,
	"intro_path": true, "fallback_path": true, "recording_path": true, "media_path": true}

// patch applies only the fields present in the JSON. Lists are replaced, nested
// structures are updated field by field.
func patch(dst any, body []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return bad("invalid_data")
	}
	v := reflect.ValueOf(dst).Elem()
	t := v.Type()
	for i := range t.NumField() {
		tag, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		raw, ok := m[tag]
		if !ok || tag == "" || tag == "-" || protected[tag] {
			continue
		}
		f := v.Field(i)
		if f.Kind() == reflect.Struct && f.Type() != reflect.TypeOf(time.Time{}) {
			if err := patch(f.Addr().Interface(), raw); err != nil {
				return err
			}
			continue
		}
		f.SetZero()
		if err := json.Unmarshal(raw, f.Addr().Interface()); err != nil {
			return bad("the_field_name_isnt_valid", "name", tag)
		}
		tidy(f)
	}
	return nil
}

// tidy takes control characters away from every text just received.
func tidy(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		if s := core.Clean(v.String()); s != v.String() && v.CanSet() {
			v.SetString(s)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			tidy(v.Elem())
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() != reflect.Uint8 {
			for i := range v.Len() {
				tidy(v.Index(i))
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				tidy(v.Field(i))
			}
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if x := v.MapIndex(k); x.Kind() == reflect.String {
				v.SetMapIndex(k, reflect.ValueOf(core.Clean(x.String())).Convert(x.Type()))
			}
		}
	}
}

func toMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

var secretKey = regexp.MustCompile(`(?i)pass|secret|token|key|hash`)

func diff(before, after map[string]any) map[string]any {
	out := map[string]any{}
	for k, n := range after {
		o := before[k]
		if reflect.DeepEqual(o, n) {
			continue
		}
		if secretKey.MatchString(k) || k == "config" {
			out[k] = "changed"
			continue
		}
		if a, ok := o.(map[string]any); ok {
			if b, ok := n.(map[string]any); ok {
				for kk, vv := range diff(a, b) {
					out[k+"."+kk] = vv
				}
				continue
			}
		}
		out[k] = []any{o, n}
	}
	return out
}

// ---------------------------------------------------------------- startup

func New(app *core.App) *Server {
	s := &Server{app: app, mux: http.NewServeMux()}
	page, _ := os.ReadFile(filepath.Join(app.Cfg.WebDir, "index.html"))
	s.build = core.Version + "-" + core.HashToken(string(page))[:8] // the names of the files in it change with what they contain
	s.authRoutes()
	s.adminRoutes()
	s.stationRoutes()
	s.mediaRoutes()
	s.playlistRoutes()
	s.reportRoutes()
	s.studioRoutes()
	s.padRoutes()
	s.shiftRoutes()
	s.automationRoutes()
	s.alarmRoutes()
	s.podcastRoutes()
	s.programRoutes()
	s.showRoutes()
	s.guestRoutes()
	s.remoteRoutes()
	s.publicRoutes()
	s.standbyRoutes()
	s.handle("GET", "/api/routes", "user", "list_of_all_endpoints", func(c *Ctx) error { return c.JSON(s.routes) })
	s.handle("GET", "/api/openapi.json", "public", "openapi_description", s.openapi)
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, r, &Error{404, i18n.Err("there_is_no_such_api_endpoint"), ""})
	})
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if db, err := app.DB.DB(); err != nil || db.PingContext(r.Context()) != nil {
			http.Error(w, "database not reachable", 503)
			return
		}
		w.Header().Set("X-OpenRegia", app.Who())
		io.WriteString(w, "ok")
	})
	listen := func(w http.ResponseWriter, r *http.Request) {
		app.ServeListen(w, r, r.PathValue("station"), r.PathValue("mount"))
	}
	s.mux.HandleFunc("GET /listen/{station}/{mount...}", listen)
	s.mux.HandleFunc("GET /listen/{station}", listen)
	s.mux.HandleFunc("GET /hls/{station}/{file}", func(w http.ResponseWriter, r *http.Request) {
		app.ServeHLS(w, r, r.PathValue("station"), r.PathValue("file"))
	})
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	p := r.URL.Path
	embeddable := strings.HasPrefix(p, "/listen/") || strings.HasPrefix(p, "/hls/") || strings.HasPrefix(p, "/assets/") || strings.Contains(p, "/embed")
	if !embeddable { // the management area cannot be embedded in other sites; the players can
		h.Set("Content-Security-Policy", "frame-ancestors 'self'")
	}
	if st := s.app.Settings(); st.ForceHTTPS && r.Host == st.HTTPSDomain && s.app.CertReady() && !s.app.Secure(r) {
		http.Redirect(w, r, "https://"+st.HTTPSDomain+r.URL.RequestURI(), http.StatusPermanentRedirect)
		return
	}
	if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/listen/") || strings.HasPrefix(p, "/hls/") || p == "/healthz" {
		s.mux.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if seg := strings.Split(strings.Trim(p, "/"), "/"); len(seg) == 4 && seg[1] == "podcast" && seg[3] == "feed" {
		s.feed(w, r, seg[0], seg[2])
		return
	}
	s.web(w, r)
}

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
		http.Error(w, "The interface is not installed", 500)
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
				name, desc, img = sh.Name+", "+st.Name, first(sh.Text, desc), s.app.URL("/api/public/"+st.ShortName+"/shows/"+seg[2]+"/poster.jpg?shape=wide")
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
		if r.Method == "POST" || r.Method == "PUT" {
			op["requestBody"] = map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}}}}
		}
		paths[p][strings.ToLower(r.Method)] = op
	}
	c.W.Header().Set("Access-Control-Allow-Origin", "*")
	return c.JSON(map[string]any{"openapi": "3.1.0", "info": map[string]string{"title": "OpenRegia API", "version": core.Version}, "servers": []any{map[string]string{"url": first(s.app.Settings().BaseURL, "/")}}, "paths": paths,
		"components": map[string]any{"securitySchemes": map[string]any{"apiKey": map[string]string{"type": "apiKey", "in": "header", "name": "X-API-Key"}},
			"schemas": map[string]any{"Error": map[string]any{"type": "object", "properties": map[string]any{"error": map[string]string{"type": "string"}, "code": map[string]string{"type": "string"}}}}}})
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func validURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return bad("invalid_address_it_must_start")
	}
	return nil
}

// sameHost tells whether two addresses belong to the same server, reached the same way.
func sameHost(a, b string) bool {
	x, e1 := url.Parse(strings.TrimSpace(a))
	y, e2 := url.Parse(strings.TrimSpace(b))
	return e1 == nil && e2 == nil && strings.EqualFold(x.Host, y.Host) && (x.Scheme == y.Scheme || y.Scheme == "https" || y.Scheme == "rtmps")
}

func oneOf(v string, opts ...string) bool { return slices.Contains(opts, v) }
