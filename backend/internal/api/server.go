// Package api espone la logica di OpenRegia via HTTP e serve il frontend.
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

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/model"
)

type Server struct {
	app    *core.App
	mux    *http.ServeMux
	routes []Route
	limit  core.Limiter
}

// Route descrive un endpoint: l'elenco alimenta anche la documentazione.
type Route struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Access  string `json:"access"`
	Summary string `json:"summary"`
	Group   string `json:"group"`
}

type Error struct {
	Code int
	Msg  string
	Tag  string
}

func (e *Error) Error() string { return e.Msg }

func bad(f string, a ...any) error { return &Error{400, fmt.Sprintf(f, a...), ""} }

var (
	errAuth     = &Error{401, "Accedi per continuare", "login"}
	errDenied   = &Error{403, "Non hai il permesso per questa operazione", ""}
	errNotFound = &Error{404, "Elemento non trovato", ""}
	errSlow     = &Error{429, "Troppi tentativi: riprova tra qualche minuto", ""}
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
}

type Handler func(c *Ctx) error

func (c *Ctx) JSON(v any) error {
	c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
	if c.W.Header().Get("Cache-Control") == "" {
		c.W.Header().Set("Cache-Control", "no-store")
	}
	return json.NewEncoder(c.W).Encode(v)
}

func (c *Ctx) OK() error { return c.JSON(map[string]bool{"ok": true}) }

func (c *Ctx) Bind(v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(c.W, c.R.Body, 8<<20)).Decode(v); err != nil {
		return bad("Dati non validi")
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

// IPHash riconosce lo stesso visitatore senza conservare il suo indirizzo.
func (c *Ctx) IPHash() string { return core.HashToken(c.IP() + c.App.Settings().Secret)[:32] }

func (c *Ctx) Loc() *time.Location {
	if l, err := time.LoadLocation(c.Station.Timezone); err == nil {
		return l
	}
	return time.UTC
}

// Range legge ?from=AAAA-MM-GG&to=AAAA-MM-GG nel fuso della stazione. "to" è compreso:
// "oggi" significa esattamente 24 ore, dalla mezzanotte alla mezzanotte successiva.
func (c *Ctx) Range(days int) (time.Time, time.Time) {
	loc := c.Loc()
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	from, e1 := time.ParseInLocation("2006-01-02", c.Q("from"), loc)
	to, e2 := time.ParseInLocation("2006-01-02", c.Q("to"), loc)
	if t, err := time.Parse(time.RFC3339, c.Q("from")); err == nil { // istante preciso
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

// CSV scrive un file leggibile da Excel: separatore ";" e BOM UTF-8. Le celle che
// comincerebbero come una formula vengono neutralizzate.
func (c *Ctx) CSV(name string, head []string, rows func(add func(...any))) error {
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	io.WriteString(c.W, "\uFEFF")
	w := csv.NewWriter(c.W)
	w.Comma = ';'
	w.Write(head)
	rows(func(v ...any) {
		out := make([]string, len(v))
		for i, x := range v {
			s := fmt.Sprint(x)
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

// Livelli di accesso: "public", "user", "global:azione", "station:azione".
func (s *Server) handle(method, p, access, summary string, h Handler) {
	group := "Sistema"
	switch {
	case strings.HasPrefix(p, "/api/public"):
		group = "Pubblico"
	case strings.HasPrefix(p, "/api/stations/{station}"):
		group = "Stazione"
	case strings.HasPrefix(p, "/api/me"), strings.HasPrefix(p, "/api/auth"):
		group = "Account"
	}
	s.routes = append(s.routes, Route{method, p, access, summary, group})
	s.mux.HandleFunc(method+" "+p, func(w http.ResponseWriter, r *http.Request) {
		c := &Ctx{W: w, R: r, S: s, App: s.app, DB: s.app.DB.WithContext(r.Context())}
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("errore imprevisto", "percorso", r.URL.Path, "errore", v, "stack", string(debug.Stack()))
				s.fail(w, r, errors.New("panic"))
			}
		}()
		if err := s.authorize(c, access); err != nil {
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
		e = &Error{409, "Esiste già un elemento con lo stesso nome", ""}
	case r.Context().Err() != nil:
		return
	default:
		// I messaggi scritti da noi cominciano con la maiuscola e sono adatti alle persone.
		if m := err.Error(); m != "" && m[0] >= 'A' && m[0] <= 'Z' && !strings.HasPrefix(m, "ERROR") {
			e = &Error{400, m, ""}
		} else {
			slog.Error("richiesta non riuscita", "percorso", r.URL.Path, "err", err)
			e = &Error{500, "Qualcosa è andato storto. I dettagli sono nel log di sistema.", ""}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Del("Content-Disposition")
	w.WriteHeader(e.Code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": e.Msg, "code": e.Tag})
}

const cookieName = "openregia_session"

func (s *Server) identify(c *Ctx) error {
	key := c.R.Header.Get("X-API-Key")
	if v, ok := strings.CutPrefix(c.R.Header.Get("Authorization"), "Bearer "); ok && key == "" {
		key = v
	}
	if key != "" {
		u, err := c.App.UserByAPIKey(key)
		if err != nil {
			return &Error{401, "Chiave API non valida", ""}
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
	// Con il cookie, le modifiche richiedono un'intestazione che un altro sito non può aggiungere.
	if m := c.R.Method; m != http.MethodGet && m != http.MethodHead && c.R.Header.Get("X-OpenRegia") == "" {
		return &Error{403, "Richiesta rifiutata: manca l'intestazione X-OpenRegia", ""}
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
	kind, action, _ := strings.Cut(access, ":")
	if kind == "public" {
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

func (s *Server) station(ref string) (*model.Station, error) {
	var st model.Station
	q := s.app.DB
	if n, err := strconv.Atoi(ref); err == nil {
		q = q.Where("id = ?", n)
	} else {
		q = q.Where("short_name = ?", ref)
	}
	if err := q.First(&st).Error; err != nil {
		return nil, &Error{404, "Stazione non trovata", ""}
	}
	return &st, nil
}

// ---------------------------------------------------------------- modifica parziale

var protected = map[string]bool{"id": true, "station_id": true, "created_at": true, "storage_id": true, "unique_id": true, "guid": true}

// patch applica solo i campi presenti nel JSON. Le liste vengono sostituite, le
// strutture annidate si aggiornano campo per campo.
func patch(dst any, body []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return bad("Dati non validi")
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
			return bad("Il campo «%s» non è valido", tag)
		}
	}
	return nil
}

func toMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

var secretKey = regexp.MustCompile(`(?i)pass|secret|token|key`)

func diff(before, after map[string]any) map[string]any {
	out := map[string]any{}
	for k, n := range after {
		o := before[k]
		if reflect.DeepEqual(o, n) {
			continue
		}
		if secretKey.MatchString(k) || k == "config" {
			out[k] = "modificato"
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

// ---------------------------------------------------------------- avvio

func New(app *core.App) *Server {
	s := &Server{app: app, mux: http.NewServeMux()}
	s.authRoutes()
	s.adminRoutes()
	s.stationRoutes()
	s.mediaRoutes()
	s.playlistRoutes()
	s.reportRoutes()
	s.studioRoutes()
	s.podcastRoutes()
	s.publicRoutes()
	s.handle("GET", "/api/routes", "user", "Elenco di tutti gli endpoint", func(c *Ctx) error { return c.JSON(s.routes) })
	s.handle("GET", "/api/openapi.json", "public", "Descrizione OpenAPI", s.openapi)
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		s.fail(w, r, &Error{404, "Indirizzo API inesistente", ""})
	})
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if db, err := app.DB.DB(); err != nil || db.PingContext(r.Context()) != nil {
			http.Error(w, "database non raggiungibile", 503)
			return
		}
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
	if !embeddable { // il gestionale non può essere incluso in altri siti; i lettori sì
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
		http.Error(w, "metodo non ammesso", http.StatusMethodNotAllowed)
		return
	}
	if seg := strings.Split(strings.Trim(p, "/"), "/"); len(seg) == 4 && seg[1] == "podcast" && seg[3] == "feed" {
		s.feed(w, r, seg[0], seg[2])
		return
	}
	s.web(w, r)
}

// web serve i file del frontend; ogni altro indirizzo apre l'applicazione.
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
		http.Error(w, "Il frontend non è installato", 500)
		return
	}
	seg := strings.Split(strings.Trim(p, "/"), "/")
	if st := s.app.StationByName(seg[0]); st != nil && st.EnablePublicPage { // anteprima quando si condivide il link
		desc := st.Description
		if desc == "" {
			desc = "Ascolta " + st.Name + " in streaming"
		}
		img := s.app.URL("/api/public/" + st.ShortName + "/art/default")
		tags := fmt.Sprintf(`<title>%s</title><meta name="description" content="%s"><meta property="og:title" content="%s"><meta property="og:description" content="%s"><meta property="og:type" content="music.radio_station"><meta property="og:image" content="%s"><link rel="manifest" href="/api/public/%s/manifest.webmanifest">`,
			html.EscapeString(st.Name), html.EscapeString(desc), html.EscapeString(st.Name), html.EscapeString(desc), html.EscapeString(img), st.ShortName)
		b = titleTag.ReplaceAllLiteral(b, []byte(tags))
	} else {
		b = titleTag.ReplaceAllLiteral(b, []byte("<title>"+html.EscapeString(s.app.Settings().InstanceName)+"</title>"))
	}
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
		op := map[string]any{"summary": r.Summary, "tags": []string{r.Group}, "parameters": params, "description": "Accesso: " + r.Access,
			"responses": map[string]any{"200": map[string]any{"description": "OK"}, "default": map[string]any{"description": "Errore", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}}}}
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
		return bad("Indirizzo non valido: deve iniziare con http:// o https://")
	}
	return nil
}

func oneOf(v string, opts ...string) bool { return slices.Contains(opts, v) }
