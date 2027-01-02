// Package api exposes OpenRegia over HTTP and serves the frontend.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"uuid"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

type Server struct {
	page    []byte // the application, as built
	run     string // the scripts a browser may run inside it
	build   string // which pages this program serves: whoever has others loads them again
	app     *core.App
	mux     *http.ServeMux
	routes  []Route
	limit   core.Limiter
	lists   sync.Map // the beginning of the public lists of tracks: see publicSongs
	rooms   rooms
	booths  booths
	films   filmSets
	roads   roads
	here    hub
	remote  remote
	removed tally      // tracks taken away by each person: see two.go
	asking  sync.Mutex // one request of a track at a time: two that arrive together would both find that nobody has asked for it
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

// handle adds an endpoint. Who may use it: "public", "user", "super", "global:action" or "station:action". When the path
// has a {station}, c.Station is the one asked for.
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
		c := &Ctx{W: w, R: r, S: s, App: s.app, DB: s.app.DB.WithContext(r.Context()), access: access}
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
		if c.User != nil && access != "public" && (len(c.User.Access) > 0 || c.key != "" || strings.Contains(r.Header.Get("Accept"), "text/event-stream") || r.Header.Get("Upgrade") != "") {
			session := ""
			if c.Session != nil {
				session = c.Session.ID
			}
			var end func()
			c.held, end = s.app.Hold(r.Context(), c.User.ID, c.key, session)
			defer end()
			r = r.WithContext(c.held)
			c.R = r
		}
		if err := checkWords(w, r); err != nil {
			s.fail(w, r, err)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && c.User != nil && access != "public" {
			ctx, change := core.WithChange(r.Context(), access)
			c.change, c.DB, c.App = change, s.app.DB.WithContext(ctx), s.app.With(context.WithoutCancel(ctx))
			defer func() {
				st := uint(0)
				if c.Station != nil {
					st = c.Station.ID
				}
				s.tellChange(c, change)
				s.app.Closed(change, c.User, i18n.Note(summary), st)
			}()
		}
		if err := h(c); err != nil {
			s.fail(w, r, err)
		}
	})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	switch {
	case errors.As(err, &e) && (e.Code == http.StatusTooManyRequests || !s.app.DatabaseAway()):
	case s.app.DatabaseAway(): // also where it looks like a wrong password, or a track that is not there
		e = &Error{503, i18n.Err("the_radio_goes_on_but_its_database_does_not_answer"), "database"}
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

// identify finds out who is asking. An *Error is for them; any other means that the database didn't answer, and nobody knows yet.
func (s *Server) identify(c *Ctx) error {
	if u, ok := c.R.Context().Value(asUser{}).(*model.User); ok {
		c.User = u
		return nil
	}
	key := c.R.Header.Get("X-API-Key")
	if v, ok := strings.CutPrefix(c.R.Header.Get("Authorization"), "Bearer "); ok && key == "" && !strings.Contains(c.R.URL.Path, "/whip") { // there it is the one of the DJ
		key = v
	}
	if key != "" {
		u, err := c.App.UserByAPIKey(key)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &Error{401, i18n.Err("invalid_api_key"), ""}
		}
		var closed *i18n.Message
		if errors.As(err, &closed) {
			return &Error{401, closed, ""}
		}
		c.User = u
		c.key, _, _ = strings.Cut(key, ":")
		return err
	}
	ck, err := c.R.Cookie(cookieName)
	if err != nil {
		return nil
	}
	ses, err := c.App.SessionByToken(ck.Value)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	c.Session = ses
	if !ses.TwoFAOk {
		return nil
	}
	// With the cookie, changes need a header that another site cannot add.
	if m := c.R.Method; m != http.MethodGet && m != http.MethodHead && c.R.Header.Get("X-OpenRegia") == "" {
		return &Error{403, i18n.Err("request_refused_the_x_openregia_header"), ""}
	}
	u, err := c.App.UserByID(ses.UserID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if ses.Air > 0 {
		c.App.StillOnAir(u, ses.Air)
	}
	if c.App.Barred(u) == nil {
		c.User = u
	}
	return nil
}

func (s *Server) authorize(c *Ctx, access string) error {
	kind, action, _ := strings.Cut(access, ":")
	var told *Error
	if err := s.identify(c); errors.As(err, &told) || err != nil && kind != "public" {
		return err
	}
	if m := c.R.Method; m != http.MethodGet && m != http.MethodHead && c.App.Passive() {
		if p := c.R.URL.Path; !strings.HasPrefix(p, "/api/auth") && !strings.HasPrefix(p, "/api/standby") {
			return &Error{409, i18n.Err("this_is_the_standby_server_make"), "standby"}
		}
	}
	switch {
	case kind == "public":
		// Another site could sign people in with an account of its own, and see what they do with it.
		if p := c.R.URL.Path; c.R.Method != http.MethodGet && c.R.Header.Get("Origin") != "" && c.R.Header.Get("X-OpenRegia") == "" && (p == "/api/setup" || strings.HasPrefix(p, "/api/auth/")) {
			return &Error{403, i18n.Err("request_refused_the_x_openregia_header"), ""}
		}
	case c.User == nil:
		return errAuth
	case kind == "global" && !core.CanGlobal(c.User, action), kind == "super" && !core.IsSuper(c.User):
		return errDenied
	}
	ref := c.R.PathValue("station")
	if ref == "" && kind != "station" {
		return nil
	}
	if kind == "public" && c.R.Method == http.MethodGet { // covers and titles are asked for all the time, and the radio knows its stations by heart
		if c.Station = s.app.StationByName(ref); c.Station != nil {
			return nil
		}
	}
	st, err := s.station(ref)
	if err != nil {
		return err
	}
	if kind == "station" && !core.CanStation(c.User, st.ID, action) {
		return errDenied
	}
	c.Station = st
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
	err := q.First(&st).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || refused(err) {
		return nil, &Error{404, i18n.Err("station_not_found"), ""}
	}
	return &st, err
}

func New(app *core.App) *Server {
	s := &Server{app: app, mux: http.NewServeMux()}
	s.page, _ = os.ReadFile(filepath.Join(app.Cfg.WebDir, "index.html"))
	s.run = ownScripts(s.page)
	s.build = core.Version + "-" + core.HashToken(string(s.page))[:8] // the names of the files in it change with what they contain
	s.authRoutes()
	s.accountRoutes()
	s.settingsRoutes()
	s.userRoutes()
	s.storageRoutes()
	s.findRoutes()
	s.keyRoutes()
	s.systemRoutes()
	s.drillRoutes()
	s.stationRoutes()
	s.stationFileRoutes()
	s.arrivalRoutes()
	s.eyeRoutes()
	s.broadcastRoutes()
	s.airRoutes()
	s.channelRoutes()
	s.outputRoutes()
	s.integrationRoutes()
	s.alexaRoutes()
	s.videoRoutes()
	s.botRoutes()
	s.clipRoutes()
	s.spokenRoutes()
	s.djRoutes()
	s.mediaRoutes()
	s.doubleRoutes()
	s.xrayRoutes()
	s.detailRoutes()
	s.singingRoutes()
	s.pointRoutes()
	s.jingleRoutes()
	s.auditionRoutes()
	s.cleanRoutes()
	s.playlistRoutes()
	s.clockRoutes()
	s.seasonRoutes()
	s.templateRoutes()
	s.programmingRoutes()
	s.rundownRoutes()
	s.reportRoutes()
	s.studioRoutes()
	s.samePageRoutes()
	s.searchRoutes()
	s.roomRoutes()
	s.padRoutes()
	s.bedRoutes()
	s.boxRoutes()
	s.practiceRoutes()
	s.preparedRoutes()
	s.reelRoutes()
	s.newsroomRoutes()
	s.serialRoutes()
	s.thisDayRoutes()
	s.boardRoutes()
	s.planRoutes()
	s.shiftLogRoutes()
	s.weekRoutes()
	s.sponsorRoutes()
	s.submissionRoutes()
	s.deviceRoutes()
	s.numbersRoutes()
	s.shopRoutes()
	s.foundRoutes()
	s.statusRoutes()
	s.adSalesRoutes()
	s.bulletinRoutes()
	s.shiftRoutes()
	s.automationRoutes()
	s.homeRoutes()
	s.alarmRoutes()
	s.podcastRoutes()
	s.programRoutes()
	s.gameRoutes()
	s.goalRoutes()
	s.supporterRoutes()
	s.languageRoutes()
	s.matchRoutes()
	s.cameraRoutes()
	s.sharedRoutes()
	s.showRoutes()
	s.posterRoutes()
	s.socialRoutes()
	s.trackRoutes()
	s.memoryRoutes()
	s.tapeRoutes()
	s.archiveRoutes()
	s.eventRoutes()
	s.guestRoutes()
	s.boothRoutes()
	s.venueRoutes()
	s.consentRoutes()
	s.privacyRoutes()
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
			http.Error(w, "database not reachable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("X-OpenRegia", app.Who())
		w.Header().Set("X-OpenRegia-Build", s.build) // a page that was waiting learns whether it is an old one
		if h, _, _ := net.SplitHostPort(r.RemoteAddr); net.ParseIP(h).IsLoopback() && r.Header.Get("X-Real-IP") == "" {
			for _, n := range app.LiveNow() { // see "openregia on-air"
				w.Header().Add("X-OpenRegia-Live", url.QueryEscape(n))
			}
		}
		io.WriteString(w, "ok")
	})
	listen := func(w http.ResponseWriter, r *http.Request) {
		app.ServeListen(w, r, r.PathValue("station"), r.PathValue("mount"))
	}
	s.mux.HandleFunc("GET /listen/{station}/{mount...}", listen)
	s.mux.HandleFunc("GET /listen/{station}", listen)
	s.mux.HandleFunc("GET /hls/{station}/{file}", func(w http.ResponseWriter, r *http.Request) {
		app.ServeHLS(w, r, r.PathValue("station"), "", r.PathValue("file"))
	})
	s.mux.HandleFunc("GET /hls/{station}/{code}/{file}", func(w http.ResponseWriter, r *http.Request) {
		app.ServeHLS(w, r, r.PathValue("station"), r.PathValue("code"), r.PathValue("file"))
	})
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Permissions-Policy", "geolocation=(), payment=(), usb=(), serial=(), browsing-topics=()")
	p := r.URL.Path
	embeddable := strings.HasPrefix(p, "/listen/") || strings.HasPrefix(p, "/hls/") || strings.HasPrefix(p, "/assets/") || strings.Contains(p, "/embed")
	if s.onlyHTTPS(w, r) {
		return
	}
	if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/listen/") || strings.HasPrefix(p, "/hls/") || p == "/healthz" || p == core.CarPath {
		if !embeddable { // there are no pages in here: a file that claims to be one can neither run nor load anything
			h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; media-src 'self'; frame-ancestors 'self'")
		}
		if r.Header.Get("Accept") == "text/event-stream" {
			var end func()
			r, end = s.app.WhileHere(r)
			defer end()
		}
		s.mux.ServeHTTP(w, r)
		return
	}
	h.Set("Content-Security-Policy", pageRules(s.run, s.app.Secure(r), embeddable))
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
