package core

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"openregia/internal/eye"
	"openregia/internal/guard"
	"openregia/internal/i18n"
	"openregia/internal/liq"
	"openregia/internal/model"
	"openregia/internal/stream"
)

func matchIP(rules []string, ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	for _, r := range rules {
		r = strings.TrimSpace(r)
		if p, err := netip.ParsePrefix(r); err == nil && p.Contains(addr) {
			return true
		}
		if x, err := netip.ParseAddr(r); err == nil && x.Unmap() == addr {
			return true
		}
	}
	return false
}

// playersLike prepares the names of the players that may not listen. An asterisk stands for anything.
func playersLike(names []string) *[]*regexp.Regexp {
	out := []*regexp.Regexp{}
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, regexp.MustCompile("(?is)^"+strings.ReplaceAll(regexp.QuoteMeta(n), `\*`, ".*")+"$"))
		}
	}
	return &out
}

func (a *App) allowListener(stationID uint, ip, ua string) error {
	st := a.Engine(stationID).Station()
	r := st.Access
	if len(r.AllowedIPs) > 0 && !matchIP(r.AllowedIPs, ip) {
		return i18n.Err("listening_isnt_allowed_from_this_address")
	}
	if matchIP(r.BannedIPs, ip) {
		return i18n.Err("listening_isnt_allowed_from_this_address")
	}
	if l := a.Engine(stationID).refused.Load(); l != nil && slices.ContainsFunc(*l, func(player *regexp.Regexp) bool { return player.MatchString(ua) }) {
		return i18n.Err("this_player_isnt_allowed")
	}
	if len(r.BannedCountries) > 0 {
		if g := a.Geo.Lookup(ip); g.Country != "" && slices.Contains(r.BannedCountries, g.Country) {
			return i18n.Err("listening_isnt_available_in_your_country")
		}
	}
	if st.MaxListeners > 0 {
		if c, _ := a.Hub.Count(stationID); c.Total >= st.MaxListeners {
			return i18n.Err("the_station_has_reached_its_maximum")
		}
	}
	return nil
}

func (a *App) hookListeners() {
	a.Hub.Allow = a.allowListener
	a.Hub.OnConnect = func(c *stream.Client) {
		level := a.Settings().AnalyticsLevel
		if level == "none" {
			c.SetRecord(0)
		} else {
			go func() {
				defer caught("listen")
				l := a.describe(c)
				if level == "anonymous" { // hash that changes every day, no address saved
					l.IP, l.City, l.Lat, l.Lon = "", "", 0, 0
					l.Hash = HashToken(c.Hash + a.Settings().Secret + time.Now().Format("2006-01-02"))[:40]
				}
				a.DB.Create(l)
				c.SetRecord(l.ID)
			}()
		}
		a.Engine(c.StationID).crowdChanged("listener_gained")
	}
	a.Hub.OnDisconnect = func(c *stream.Client) {
		go func() {
			defer caught("listen")
			if id := c.Record(); id != 0 {
				a.DB.Model(&model.Listener{}).Where("id = ?", id).Updates(map[string]any{"ended_at": time.Now(), "bytes": c.Bytes.Load()})
			}
		}()
		a.Engine(c.StationID).crowdChanged("listener_lost")
	}
}

// crowd is what happened among the listeners since the last time everybody was told.
type crowd struct {
	mu   sync.Mutex
	what []string
}

const crowdEvery = 200 * time.Millisecond

// crowdChanged tells everybody how many people listen, a moment later: when many come or go together, the news is one.
func (e *Engine) crowdChanged(trigger string) {
	c := &e.crowd
	c.mu.Lock()
	defer c.mu.Unlock()
	soon := len(c.what) > 0 // somebody is about to tell it
	if !slices.Contains(c.what, trigger) {
		c.what = append(c.what, trigger)
	}
	if soon {
		return
	}
	time.AfterFunc(crowdEvery, func() {
		c.mu.Lock()
		what := c.what
		c.what = nil
		c.mu.Unlock()
		n, _ := e.app.Hub.Count(e.id)
		e.app.Bus.Publish(e.id, "listeners", map[string]int{"total": n.Total, "unique": n.Unique}, true)
		for _, t := range what {
			e.app.Fire(e.id, t, nil)
		}
	})
}

func (a *App) describe(c *stream.Client) *model.Listener {
	g := a.Geo.Lookup(c.IP)
	d := ParseUA(c.UserAgent)
	mount := c.Mount
	if _, m, ok := strings.Cut(mount, "/"); ok && c.Kind == "stream" {
		mount = m
	}
	return &model.Listener{StationID: c.StationID, Mount: mount, Kind: c.Kind, IP: c.IP, Hash: c.Hash, UserAgent: Clip(Clean(c.UserAgent), 400), Client: d.Client, OS: d.OS, Device: d.Device,
		Country: g.Country, Region: g.Region, City: g.City, Lat: g.Lat, Lon: g.Lon, StartedAt: c.Started}
}

// LiveListeners lists who is connected right now.
func (a *App) LiveListeners(station uint) []*model.Listener {
	out := []*model.Listener{}
	anon := a.Settings().AnalyticsLevel != "full"
	for _, c := range a.Hub.Clients(station) {
		l := a.describe(c)
		l.ID, l.Bytes, l.Seconds = uint(c.ID), c.Bytes.Load(), time.Since(c.Started).Seconds()
		if anon {
			l.IP = ""
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(x, y *model.Listener) int { return x.StartedAt.Compare(y.StartedAt) })
	return out
}

func (a *App) KickListener(station uint, id uint64) bool {
	return a.Hub.Drop(station, id)
}

// ---------------------------------------------------------------- listening

func (a *App) StationByName(name string) *model.Station {
	a.emu.RLock()
	for _, e := range a.engines {
		if st := e.Station(); st.ShortName == name {
			a.emu.RUnlock()
			return &st
		}
	}
	a.emu.RUnlock()
	return nil
}

// PublicStation returns a station whose page is open to everyone, or nil.
func (a *App) PublicStation(id uint) *model.Station {
	a.emu.RLock()
	e := a.engines[id]
	a.emu.RUnlock()
	if e == nil {
		return nil
	}
	if st := e.Station(); st.IsEnabled && st.EnablePublicPage {
		return &st
	}
	return nil
}

// MainStation returns the main station if one was chosen and its page is open.
func (a *App) MainStation() *model.Station { return a.PublicStation(a.Settings().MainStationID) }

// ServeListen handles /listen/{station}/{mount}, both from the site and from the streaming port.
func (a *App) ServeListen(w http.ResponseWriter, r *http.Request, station, mount string) {
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Icy-MetaData, Range")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	st := a.StationByName(station)
	if st == nil || !st.IsEnabled {
		http.Error(w, i18n.T(i18n.Lang(r), "station_not_found"), http.StatusNotFound)
		return
	}
	if c := a.Engine(st.ID).Channel(); c != nil && subtle.ConstantTimeCompare([]byte(mount), []byte(c.Code)) == 1 {
		c.Serve(w, r)
		return
	}
	base := strings.TrimSuffix(strings.TrimSuffix(mount, ".m3u"), ".pls")
	m := a.Engine(st.ID).Mount(base)
	if m == nil {
		m = a.Engine(st.ID).languageMount(base)
	}
	if m == nil {
		http.Error(w, i18n.T(i18n.Lang(r), "stream_not_found"), http.StatusNotFound)
		return
	}
	if base != mount {
		servePlaylistFile(w, r, a, st, m, mount)
		return
	}
	if e := a.Engine(st.ID); r.URL.Query().Get("show") == "" {
		if site := e.Stranger(r); site != "" {
			e.serveInvite(w, r, site)
			return
		}
	}
	hub := a.Hub.Mount(st.ShortName + "/" + m.Name)
	if hub == nil {
		http.Error(w, i18n.T(i18n.Lang(r), "stream_not_active"), http.StatusServiceUnavailable)
		return
	}
	if ua := r.UserAgent(); r.URL.Query().Get("on") == "alexa" && !strings.Contains(ua, "Alexa") { // the skill says so, the device does not always
		r.Header.Set("User-Agent", strings.TrimSpace("Alexa "+ua))
	}
	meta := stream.Meta{Pretend: a.pretends(r), Name: st.Name, Genre: st.Genre, Description: st.Description, URL: st.URL, MaxDuration: time.Duration(m.MaxListenerHours) * time.Hour,
		Burst: st.Broadcast.ListenBuffer, Tag: r.URL.Query().Get("tag")}
	look := strings.HasPrefix(r.UserAgent(), eye.Agent) // see internal/eye: only what is on air right now, and not for long
	if look {
		meta.Unseen, meta.Burst, meta.MaxDuration = true, 0, eye.Longest
	} else if v, err := strconv.ParseFloat(r.URL.Query().Get("burst"), 64); err == nil && v >= 0 { // the management area asks for the shortest possible delay
		meta.Burst = min(v, stream.MaxBurst)
	} else {
		meta.Burst = hub.Reserve(meta.Burst, r.UserAgent())
	}
	if ms, err := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64); err == nil && ms > 0 && st.BackMinutes > 0 {
		meta.From = time.UnixMilli(ms)
	} else if m.IntroPath != "" && !look && r.URL.Query().Get("show") == "" {
		meta.Intro, _ = os.ReadFile(m.IntroPath)
	}
	if key := r.URL.Query().Get("show"); key != "" { // another radio takes a show from here: that and nothing else
		g := a.Given(key)
		if g == nil || g.StationID != st.ID {
			http.Error(w, i18n.T(i18n.Lang(r), "stream_not_found"), http.StatusNotFound)
			return
		}
		meta.Part = func() (from, to time.Time) { return a.sharedPart(key) }
		if from, to := meta.Part(); from.IsZero() || !to.IsZero() {
			w.Header().Set("Retry-After", "2")
			http.Error(w, i18n.T(i18n.Lang(r), "stream_not_active"), http.StatusServiceUnavailable)
			return
		}
		meta.Tag = g.Tag()
	}
	if r.Method != http.MethodHead && (meta.Pretend || a.allowListener(st.ID, a.ClientIP(r), r.UserAgent()) == nil) {
		a.Engine(st.ID).Arouse(r.Context(), m.RelayURL == "" && liq.OnDemand(st, m))
	}
	a.Hub.Serve(w, r, hub, a.ClientIP(r), meta)
}

func servePlaylistFile(w http.ResponseWriter, r *http.Request, a *App, st *model.Station, m *model.Mount, name string) {
	base := a.Settings().BaseURL
	if base == "" {
		base = "http://" + r.Host
		if a.Secure(r) {
			base = "https://" + r.Host
		}
	}
	u := strings.TrimRight(base, "/") + "/listen/" + st.ShortName + "/" + url.PathEscape(m.Name)
	all := []string{u}
	if b := a.StandbyAddress(); b != "" { // players go to the second address when the first doesn't answer
		all = append(all, b+"/listen/"+st.ShortName+"/"+url.PathEscape(m.Name))
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+st.ShortName+filepath.Ext(name)+`"`)
	if strings.HasSuffix(name, ".pls") {
		w.Header().Set("Content-Type", "audio/x-scpls")
		fmt.Fprintf(w, "[playlist]\nNumberOfEntries=%d\n", len(all))
		for i, x := range all {
			fmt.Fprintf(w, "File%d=%s\nTitle%d=%s\nLength%d=-1\n", i+1, x, i+1, OneLine(st.Name), i+1)
		}
		fmt.Fprint(w, "Version=2\n")
		return
	}
	w.Header().Set("Content-Type", "audio/x-mpegurl")
	fmt.Fprint(w, "#EXTM3U\n")
	for _, x := range all {
		fmt.Fprintf(w, "#EXTINF:-1,%s\n%s\n", OneLine(st.Name), x)
	}
}

var hlsName = regexp.MustCompile(`^[A-Za-z0-9_.-]+\.(m3u8|ts|aac|mp4|m4s)$`)

func (a *App) ServeHLS(w http.ResponseWriter, r *http.Request, station, file string) {
	st := a.StationByName(station)
	if st != nil {
		if e := a.Engine(st.ID); e.visitors.sites.Load() != nil {
			if site := e.Stranger(r); site != "" || file == inviteFile {
				e.inviteHLS(w, r, file, site)
				return
			}
			w.Header().Set("Vary", "Origin, Referer")
		}
	}
	watch := strings.HasPrefix(file, "video")
	if st == nil || !hlsName.MatchString(file) || !watch && !st.EnableHLS || watch && !a.Engine(st.ID).pageHere(st) {
		http.NotFound(w, r)
		return
	}
	e := a.Engine(st.ID)
	if h := e.hls.Load(); h != nil && !watch {
		if a.allowListener(st.ID, a.ClientIP(r), r.UserAgent()) == nil {
			e.Arouse(r.Context(), true)
		}
		if b, local := h.FileFor(r.Context(), a.ClientIP(r), file, r.URL.Query()); b == nil {
			http.NotFound(w, r)
		} else if a.countHLS(w, r, st, file, int64(len(b))) {
			if local { // who listens from elsewhere gets another one
				w.Header().Set("Cache-Control", "private, max-age=60")
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			_, _ = w.Write(b)
		}
		return
	}
	if !watch {
		http.NotFound(w, r)
		return
	}
	e.watchedAt.Store(time.Now().UnixMilli())
	a.serveHLS(w, r, st, e.VideoDir(), file)
}

// ServeBotsSound hands the sound of a station to the calls before anything compresses it, as an endless WAV file. Discord
// gets it this way, because every channel has a quality of its own.
func (a *App) ServeBotsSound(w http.ResponseWriter, r *http.Request, station uint) {
	a.Engine(station).Arouse(r.Context(), true)
	m := a.Engine(station).master()
	if m == nil {
		http.NotFound(w, r)
		return
	}
	ch, stop := m.TapFrom(2)
	defer stop()
	w.Header().Set("Content-Type", stream.Master)
	if _, err := w.Write(stream.MasterHead()); err != nil {
		return
	}
	pass(w, r, ch)
}

// ServeBotsOpus hands the same sound already encoded, for the calls that can send it as it is.
func (a *App) ServeBotsOpus(w http.ResponseWriter, r *http.Request, station uint) {
	a.Engine(station).Arouse(r.Context(), true)
	ch, stop, err := a.Engine(station).opus.Join()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer stop()
	w.Header().Set("Content-Type", "audio/ogg")
	pass(w, r, ch)
}

// pass writes a sound that never ends, as long as it comes and somebody takes it.
func pass(w http.ResponseWriter, r *http.Request, ch <-chan []byte) {
	fl := http.NewResponseController(w)
	for {
		select {
		case b, ok := <-ch:
			if !ok {
				return
			}
			_ = fl.SetWriteDeadline(time.Now().Add(20 * time.Second))
			if _, err := w.Write(b); err != nil || fl.Flush() != nil {
				return
			}
		case <-time.After(30 * time.Second): // the station stopped
			return
		case <-r.Context().Done():
			return
		}
	}
}

// ServeBotsVideo hands the video to the calls, even when people cannot watch it on the public page.
func (a *App) ServeBotsVideo(w http.ResponseWriter, r *http.Request, station uint, file string) {
	if !strings.HasPrefix(file, "video") || !hlsName.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	e := a.Engine(station)
	st := e.Station()
	from, err := strconv.Atoi(r.URL.Query().Get("from"))
	if err != nil || !strings.HasSuffix(file, ".m3u8") {
		a.serveHLS(w, r, &st, e.CallsVideoDir(), file)
		return
	}
	// A call reads sound and picture on their own: this way both start from the same piece.
	b, err := os.ReadFile(filepath.Join(e.CallsVideoDir(), file))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, playlistFrom(string(b), from))
}

// playlistFrom drops the pieces of an HLS playlist that come before a number.
func playlistFrom(list string, from int) string {
	head, rest, _ := strings.Cut(list, "#EXTINF:")
	m := mediaSequence.FindStringSubmatch(head)
	if m == nil || rest == "" {
		return list
	}
	first, _ := strconv.Atoi(m[1])
	pieces := strings.Split(rest, "#EXTINF:")
	drop := min(max(from-first, 0), len(pieces)-1)
	head = strings.Replace(head, m[0], "#EXT-X-MEDIA-SEQUENCE:"+strconv.Itoa(first+drop), 1)
	return head + "#EXTINF:" + strings.Join(pieces[drop:], "#EXTINF:")
}

var mediaSequence = regexp.MustCompile(`#EXT-X-MEDIA-SEQUENCE:(\d+)`)

var hlsTypes = map[string]string{".m3u8": "application/vnd.apple.mpegurl", ".aac": "audio/aac", ".ts": "video/mp2t", ".mp4": "video/mp4", ".m4s": "video/iso.segment"}

func (a *App) serveHLS(w http.ResponseWriter, r *http.Request, st *model.Station, dir, file string) {
	p := filepath.Join(dir, file)
	fi, err := os.Stat(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if a.countHLS(w, r, st, file, fi.Size()) {
		http.ServeFile(w, r, p)
	}
}

// countHLS describes the file that is about to go out, and remembers who listens. false: they may not.
func (a *App) countHLS(w http.ResponseWriter, r *http.Request, st *model.Station, file string, size int64) bool {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", hlsTypes[path.Ext(file)])
	if strings.HasSuffix(file, ".m3u8") {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=60")
		name, _, _ := strings.Cut(file, "_")
		if i := strings.LastIndex(file, "_"); i > 0 {
			name = file[:i]
		}
		if a.pretends(r) {
			return true
		}
		if err := a.Hub.TouchHLS(st.ID, name, a.ClientIP(r), r.UserAgent(), size); err != nil {
			http.Error(w, i18n.Error(i18n.Lang(r), err), http.StatusForbidden)
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- streaming port

// StreamServer speaks the Icecast protocol: it receives Liquidsoap and the DJs, and serves the listeners.
func (a *App) StreamServer() *http.Server {
	return &http.Server{Handler: http.HandlerFunc(a.streamHandler), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10}
}

func (a *App) streamHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Server", "OpenRegia")
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && !near(host) { // no proxy in between: it is the visitor who wrote these
		for _, h := range proxyHeads {
			r.Header.Del(h)
		}
	}
	p := strings.Trim(r.URL.Path, "/")
	switch {
	case r.Method == "SOURCE" || r.Method == http.MethodPut || (r.Method == http.MethodPost && p != ""):
		a.ingest(w, r, p)
	case p == "admin/metadata" || p == "admin.cgi":
		a.updateMetadata(w, r)
	case p == "status-json.xsl":
		a.icecastStatus(w)
	case r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions:
		p = strings.TrimPrefix(p, "listen/")
		st, m, _ := strings.Cut(p, "/")
		a.ServeListen(w, r, st, m)
	default:
		http.Error(w, i18n.T(i18n.Lang(r), "method_not_supported"), http.StatusMethodNotAllowed)
	}
}

type sourceConn struct {
	r     io.Reader
	close func()
	ok    func() error
	deny  func(code int, msg string)
}

// takeover takes control of the connection: an Icecast source sends audio without a
// length, which normal HTTP does not allow for.
func takeover(w http.ResponseWriter, r *http.Request) (*sourceConn, error) {
	if slices.Contains(r.TransferEncoding, "chunked") {
		rc := http.NewResponseController(w)
		_ = rc.EnableFullDuplex()
		return &sourceConn{r: r.Body, close: func() { _ = rc.SetReadDeadline(time.Now()) },
			ok: func() error { w.WriteHeader(http.StatusOK); return rc.Flush() }, deny: func(c int, m string) { http.Error(w, m, c) }}, nil
	}
	h, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("connection can't be used")
	}
	expect := strings.EqualFold(r.Header.Get("Expect"), "100-continue")
	c, buf, err := h.Hijack()
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Time{})
	return &sourceConn{r: buf.Reader, close: func() { c.Close() },
		ok: func() error {
			s := "HTTP/1.0 200 OK\r\nServer: OpenRegia\r\n\r\n"
			if expect {
				s = "HTTP/1.1 100 Continue\r\n\r\n"
			}
			_, err := io.WriteString(c, s)
			return err
		},
		deny: func(code int, m string) {
			hd := ""
			if code == 401 {
				hd = "WWW-Authenticate: Basic realm=\"OpenRegia\"\r\n"
			}
			fmt.Fprintf(c, "HTTP/1.0 %d %s\r\nServer: OpenRegia\r\n%sContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\n\r\n%s", code, http.StatusText(code), hd, len(m), m)
			c.Close()
		}}, nil
}

func (a *App) ingest(w http.ResponseWriter, r *http.Request, p string) {
	name, mount, _ := strings.Cut(p, "/")
	st := a.StationByName(name)
	user, pass, _ := r.BasicAuth()
	ct := r.Header.Get("Content-Type")
	conn, err := takeover(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if st == nil {
		conn.deny(404, "Station not found: use /station-name as the mount")
		return
	}
	defer conn.close()
	if user == "source" && eq(pass, st.ApiSecret) { // it is our own Liquidsoap
		if id, ok := strings.CutPrefix(mount, liq.OwnMount("")); ok {
			o := a.Engine(st.ID).own(id)
			if o == nil {
				conn.deny(404, "unknown sound")
			} else if conn.ok() == nil {
				o.Receive(conn.r, conn.close)
			}
			return
		}
		m := a.Hub.Mount(st.ShortName + "/" + mount)
		if m == nil {
			conn.deny(404, "unknown mount")
			return
		}
		if conn.ok() == nil {
			_ = a.Hub.Publish(m, ct, conn.r, conn.close)
		}
		return
	}
	ip := NetOf(a.ClientIP(r))
	if !djLimiter.Allow(ip, 12, time.Minute) {
		conn.deny(429, "Too many attempts, try again in a minute")
		return
	}
	s, err := a.AuthStreamer(st.ID, user, pass)
	if err != nil {
		slog.Info("DJ refused", "station", st.ShortName, "user", user, "reason", err)
		a.Engine(st.ID).logf("Live show refused for %q: %v", user, err)
		conn.deny(401, err.Error())
		return
	}
	djLimiter.Reset(ip)
	accepted := false
	err = a.Engine(st.ID).GoLive(s, ct, clientName(r.UserAgent()), "", conn.r, conn.close, func(*Live) error { accepted = true; return conn.ok() })
	if err != nil && !accepted {
		conn.deny(403, err.Error())
	}
}

var djLimiter Limiter

func clientName(ua string) string {
	if ua == "" {
		return i18n.Note("unknown_program")
	}
	return Clip(OneLine(ua), 80)
}

func eq(a, b string) bool { return a != "" && HashToken(a) == HashToken(b) }

// updateMetadata receives the titles, from Liquidsoap and from the DJs' programs.
func (a *App) updateMetadata(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mount := strings.Trim(q.Get("mount"), "/")
	user, pass, ok := r.BasicAuth()
	if !ok { // Shoutcast passes the password in the address
		pass = q.Get("pass")
	}
	if mount == "" {
		if s, rest, ok := splitShoutPass(pass); ok {
			mount, pass = s, rest
		}
	}
	name, sub, _ := strings.Cut(mount, "/")
	st := a.StationByName(name)
	if st == nil {
		http.Error(w, i18n.T(i18n.Lang(r), "station_not_found"), http.StatusNotFound)
		return
	}
	song := q.Get("song")
	if song == "" {
		song = songText(q.Get("artist"), q.Get("title"))
	}
	if !utf8.ValidString(song) { // old programs that send Latin-1
		if s, err := charmap.Windows1252.NewDecoder().String(song); err == nil {
			song = s
		}
	}
	song = OneLine(song)
	if user == "source" && eq(pass, st.ApiSecret) {
		if m := a.Hub.Mount(st.ShortName + "/" + sub); m != nil {
			m.SetTitle(song)
		}
		io.WriteString(w, `<?xml version="1.0"?><iceresponse><message>Metadata update successful</message><return>1</return></iceresponse>`)
		return
	}
	ip := NetOf(a.ClientIP(r))
	if !djLimiter.Allow(ip, 12, time.Minute) { // the same passwords open the live show
		http.Error(w, i18n.T(i18n.Lang(r), "too_many_attempts_try_again"), http.StatusTooManyRequests)
		return
	}
	s, err := a.AuthStreamer(st.ID, user, pass)
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Basic realm="OpenRegia"`)
		http.Error(w, i18n.Error(i18n.Lang(r), err), http.StatusUnauthorized)
		return
	}
	djLimiter.Reset(ip)
	e := a.Engine(st.ID)
	if l := e.Live(); l != nil && l.StreamerID == s.ID {
		if song != "" {
			e.SetLiveTitle(l, song)
		}
		w.Header().Set("Content-Type", "text/xml")
		io.WriteString(w, `<?xml version="1.0"?><iceresponse><message>Metadata update successful</message><return>1</return></iceresponse>`)
		return
	}
	http.Error(w, i18n.T(i18n.Lang(r), "you_arent_live"), http.StatusBadRequest)
}

func (a *App) icecastStatus(w http.ResponseWriter) {
	type src struct {
		Listeners int    `json:"listeners"`
		URL       string `json:"listenurl"`
		Name      string `json:"server_name"`
		Title     string `json:"title"`
		Bitrate   int    `json:"bitrate"`
	}
	out := []src{}
	for _, e := range a.Engines() {
		st := e.Station()
		if !st.EnablePublicPage {
			continue
		}
		_, per := a.Hub.Count(st.ID)
		for _, m := range e.Mounts() {
			if !m.IsVisible {
				continue
			}
			k := st.ShortName + "/" + m.Name
			t := ""
			if h := a.Hub.Mount(k); h != nil {
				t = h.Title()
			}
			out = append(out, src{per[k].Total, a.URL("/listen/" + k), st.Name, t, m.Bitrate})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(map[string]any{"icestats": map[string]any{"server_id": "OpenRegia", "source": out}})
}

// ---------------------------------------------------------------- Shoutcast v1

// splitShoutPass: the v1 protocol only has the password, so it carries the station too:
// "station:user:password".
func splitShoutPass(s string) (station, rest string, ok bool) {
	station, rest, ok = strings.Cut(strings.TrimSpace(s), ":")
	return station, rest, ok && strings.Contains(rest, ":")
}

func (a *App) ServeShoutcast(l net.Listener) { _ = letIn(l, a.shoutcast) }

// letIn serves who connects, until the door is closed. With too many files open nobody can come in, but only for a while.
func letIn(l net.Listener, serve func(net.Conn)) error {
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err != nil {
			slog.Warn("a connection cannot come in", "address", l.Addr(), "err", err)
			time.Sleep(time.Second)
			continue
		}
		go func() {
			defer guard.Catch(l.Addr().String(), c)
			serve(c)
		}()
	}
}

func (a *App) shoutcast(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	most := &io.LimitedReader{R: c, N: 64 << 10} // whoever hasn't said the password yet doesn't get to fill the memory
	br := bufio.NewReader(most)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	if strings.HasPrefix(line, "GET ") { // title update on the same port
		req, err := http.ReadRequest(bufio.NewReader(io.MultiReader(strings.NewReader(line), br)))
		if err != nil {
			return
		}
		req.RemoteAddr = c.RemoteAddr().String()
		rw := &miniResponse{h: http.Header{}, code: 200}
		a.updateMetadata(rw, req)
		b, _ := httputil.DumpResponse(&http.Response{ProtoMajor: 1, StatusCode: rw.code, Header: rw.h, ContentLength: int64(len(rw.b)), Body: io.NopCloser(strings.NewReader(rw.b))}, true)
		c.Write(b)
		return
	}
	ip, _, _ := net.SplitHostPort(c.RemoteAddr().String())
	ip = NetOf(ip)
	name, rest, ok := splitShoutPass(line)
	st := a.StationByName(name)
	if !ok || st == nil || !djLimiter.Allow(ip, 12, time.Minute) {
		io.WriteString(c, "invalid password\r\n")
		return
	}
	s, err := a.AuthStreamer(st.ID, "", rest)
	if err != nil {
		io.WriteString(c, "invalid password\r\n")
		return
	}
	djLimiter.Reset(ip)
	io.WriteString(c, "OK2\r\nicy-caps:11\r\n\r\n")
	ct := "audio/mpeg"
	for {
		h, err := br.ReadString('\n')
		if err != nil {
			return
		}
		h = strings.TrimSpace(h)
		if h == "" {
			break
		}
		if k, v, ok := strings.Cut(h, ":"); ok && strings.EqualFold(k, "content-type") {
			ct = strings.TrimSpace(v)
		}
	}
	_ = c.SetDeadline(time.Time{})
	most.N = math.MaxInt64
	if err := a.Engine(st.ID).GoLive(s, ct, "Shoutcast v1", "", br, func() { c.Close() }, nil); err != nil {
		slog.Info("DJ refused", "station", st.ShortName, "reason", err)
	}
}

type miniResponse struct {
	h    http.Header
	code int
	b    string
}

func (m *miniResponse) Header() http.Header         { return m.h }
func (m *miniResponse) WriteHeader(c int)           { m.code = c }
func (m *miniResponse) Write(b []byte) (int, error) { m.b += string(b); return len(b), nil }

func portOf(addr string) int {
	_, p, _ := net.SplitHostPort(addr)
	n, _ := strconv.Atoi(p)
	return n
}
