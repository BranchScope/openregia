package core

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"
	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The fire drill, from inside: this is the program on the side that builds the copy, breaks things around it, and listens. See drill.go.

const (
	drillPeople = 3
	drillCalm   = 12 * time.Second // between one break and the next
	drillGrace  = 90 * time.Second // to be well again
)

// drillBreaks are the things that break, in order, and for how long. The storage needs longer: the next tracks are already here.
var drillBreaks = []struct {
	kind string
	long time.Duration
}{{"engine", 0}, {"database", 60 * time.Second}, {"disk", 60 * time.Second}, {"storage", 100 * time.Second}}

// FireDrill is what the other copy of the program does.
func FireDrill(ctx context.Context, in io.Reader, out io.Writer) error {
	var o drillOrders
	if err := json.NewDecoder(in).Decode(&o); err != nil || o.Dir == "" || o.Database == "" {
		return errors.New("this command is for OpenRegia itself: the button is in System > Status")
	}
	// From here on not even by mistake: whatever it starts only knows the addresses of the copy.
	keep := map[string]string{"PATH": os.Getenv("PATH"), "WEB_DIR": os.Getenv("WEB_DIR"), "LOCALES_DIR": os.Getenv("LOCALES_DIR"), "SMALL": os.Getenv("SMALL")}
	os.Clearenv()
	for k, v := range keep {
		if v != "" {
			os.Setenv(k, v)
		}
	}
	said := json.NewEncoder(out)
	r := &drillRun{o: o, say: func(x drillLine) { _ = said.Encode(x) }}
	defer r.close()
	return r.run(ctx)
}

type drillRun struct {
	o     drillOrders
	say   func(drillLine)
	web   string // http://address of the copy
	sound string
	db    *gorm.DB // straight to its database
	dams  map[string]*dam
	cmd   *exec.Cmd
	gone  chan struct{} // the copy is not running any more
	last  lastWords
	crowd []*drillEar
	mu    sync.Mutex
	began map[time.Time]bool // the tracks that people saw starting
	shut  []func()
}

func (r *drillRun) close() {
	for _, f := range slices.Backward(r.shut) {
		f()
	}
}

func (r *drillRun) run(ctx context.Context) error {
	r.say(drillLine{Work: &DrillWork{Step: "starting"}})
	ctx, stop := context.WithCancel(ctx)
	r.shut = append(r.shut, stop)
	if err := r.build(ctx); err != nil {
		return err
	}
	if err := r.start(ctx); err != nil {
		return err
	}
	for _, b := range drillBreaks {
		r.say(drillLine{Work: &DrillWork{Step: b.kind}})
		p := DrillPart{Kind: b.kind, Skipped: b.kind == "storage" && !r.o.Remote}
		if !p.Skipped {
			if err := r.wait(ctx, drillCalm); err != nil {
				return err
			}
			if err := r.breakIt(ctx, &p, b.long); err != nil {
				return err
			}
		}
		r.say(drillLine{Part: &p})
		if p.Back < 0 { // on a copy that is not well there is nothing else to learn
			return nil
		}
	}
	return nil
}

func (r *drillRun) wait(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.gone:
		return fmt.Errorf("the copy stopped: %s", r.last.String())
	case <-time.After(d):
		return nil
	}
}

// ---------------------------------------------------------------- the copy

// build makes the database and the folder of the copy, with its station and its music.
func (r *drillRun) build(ctx context.Context) error {
	var ports [5]int
	for i := range ports {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		defer l.Close() // all of them together, or the same one could come twice
		ports[i] = l.Addr().(*net.TCPAddr).Port
	}
	at, err := pgxConfig(r.o.Database)
	if err != nil {
		return err
	}
	network, address := pgconn.NetworkAddress(at.Host, at.Port)
	r.dams = map[string]*dam{}
	g, err := newDam(func() (net.Conn, error) { return net.DialTimeout(network, address, 5*time.Second) })
	if err != nil {
		return err
	}
	r.dams["database"] = g
	r.shut = append(r.shut, g.close)
	through, err := throughDam(r.o.Database, g.port())
	if err != nil {
		return err
	}
	data, closed := filepath.Join(r.o.Dir, "data"), "http://127.0.0.1:9/" // nobody answers there
	on := func(i int) string { return "127.0.0.1:" + strconv.Itoa(ports[i]) }
	for k, v := range map[string]string{
		"DATABASE_URL": through, "DATA_DIR": data, "KEY_DIR": filepath.Join(r.o.Dir, "secret"), "SETUP_CODE": "off",
		"HTTP_ADDR": on(0), "STREAM_ADDR": on(1), "INTERNAL_ADDR": on(2), "HARBOR_BASE": strconv.Itoa(ports[3] - 1), "SRT_ADDR": on(4),
		"HTTPS_ADDR": "none", "SHOUTCAST_ADDR": "none", "SFTP_ADDR": "none", // these doors stay shut
		"CARRIER": filepath.Join(r.o.Dir, "none"), "CARRIER_DOORS": filepath.Join(r.o.Dir, "none"), "BOTS_DIR": filepath.Join(r.o.Dir, "none"), "UPDATES_DIR": filepath.Join(r.o.Dir, "none"),
		"HTTP_PROXY": closed, "HTTPS_PROXY": closed, "RELEASES_URL": closed, "TELEGRAM_API": closed, "CLOCK_URL": closed,
	} {
		os.Setenv(k, v)
	}
	r.web, r.sound = "http://"+on(0), "http://"+on(1)
	cfg := LoadConfig()
	cfg.DisableEngines = true
	a, err := New(cfg)
	if err != nil {
		return err
	}
	defer func() {
		a.stop()
		if db, err := a.DB.DB(); err == nil {
			db.Close()
		}
	}()
	if err := a.UpdateSettings(func(s *Settings) error {
		s.SetupDone, s.UpdateCheck, s.GeoAuto, s.BackupEnabled, s.BackupTest, s.DatabaseCare, s.StunURL, s.BaseURL = true, false, false, false, false, false, "none", r.web
		return nil
	}); err != nil {
		return err
	}
	st := r.o.Station
	music := filepath.Join(r.o.Dir, "music")
	l := &model.StorageLocation{Type: model.StoreMedia, Name: "music", Adapter: "local", Path: music}
	if r.o.Remote {
		if err := r.store(l, music); err != nil {
			return err
		}
	}
	if err := a.DB.Create(l).Error; err != nil {
		return err
	}
	st.MediaStorageID = l.ID
	if err := a.CreateStation(&st); err != nil {
		return err
	}
	a.DB.Where("station_id = ?", st.ID).Delete(&model.Mount{})
	a.DB.Where("station_id = ?", st.ID).Delete(&model.HlsStream{})
	for i := range r.o.Mounts {
		r.o.Mounts[i].ID, r.o.Mounts[i].StationID = 0, st.ID
		if err := a.DB.Create(&r.o.Mounts[i]).Error; err != nil {
			return err
		}
	}
	if _, err := a.syncStorage(l.ID, true); err != nil {
		return err
	}
	if r.db, _, err = OpenDB(Config{DatabaseURL: r.o.Database, KeyDir: filepath.Join(r.o.Dir, "secret"), DataDir: data}); err != nil {
		return err
	}
	r.shut = append(r.shut, func() {
		if db, err := r.db.DB(); err == nil {
			db.Close()
		}
	})
	return ctx.Err()
}

// throughDam is the same database, by another door.
func throughDam(address string, port int) (string, error) {
	u, err := url.Parse(address)
	if err != nil {
		return "", err
	}
	u.Host = "127.0.0.1:" + strconv.Itoa(port)
	q := u.Query()
	q.Del("host")
	q.Del("port")
	if m := q.Get("sslmode"); m == "verify-full" || m == "verify-ca" { // the name of the real one is not that of the door
		q.Set("sslmode", "require")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// store is the storage on the internet of the copy: a small SFTP server, which only reads.
func (r *drillRun) store(l *model.StorageLocation, dir string) error {
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	key, err := ssh.NewSignerFromKey(k)
	if err != nil {
		return err
	}
	password := Token(18)
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if string(p) != password {
			return nil, errors.New("access denied")
		}
		return nil, nil
	}}
	cfg.AddHostKey(key)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	in, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	g, err := newDam(func() (net.Conn, error) { return net.Dial("tcp", in.Addr().String()) })
	if err != nil {
		return err
	}
	r.dams["storage"] = g
	r.shut = append(r.shut, func() { g.close(); in.Close(); root.Close() })
	go func() {
		for {
			c, err := in.Accept()
			if err != nil {
				return
			}
			go serveDrillStore(c, cfg, root)
		}
	}()
	l.Adapter, l.Path, l.SftpHost, l.SftpPort, l.SftpUser, l.SftpPassword, l.SftpHostKey = "sftp", "/", "127.0.0.1", g.port(), "drill", password, ssh.FingerprintSHA256(key.PublicKey())
	return nil
}

func serveDrillStore(c net.Conn, cfg *ssh.ServerConfig, root *os.Root) {
	defer c.Close()
	sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		ch, rq, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			for q := range rq {
				_ = q.Reply(q.Type == "subsystem", nil)
			}
		}()
		go func() {
			defer ch.Close()
			h := &jail{root: root, changed: func() {}}
			_ = sftp.NewRequestServer(ch, sftp.Handlers{FileGet: h, FilePut: shutTight{}, FileCmd: shutTight{}, FileList: h}).Serve()
		}()
	}
}

// shutTight is a storage where nothing can be changed.
type shutTight struct{}

func (shutTight) Filewrite(*sftp.Request) (io.WriterAt, error) { return nil, os.ErrPermission }
func (shutTight) Filecmd(*sftp.Request) error                  { return os.ErrPermission }

// start turns the copy on, and waits until it is heard.
func (r *drillRun) start(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	r.cmd = exec.Command(self, "serve")
	r.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	r.cmd.Stdout, r.cmd.Stderr = &r.last, &r.last
	if err := r.cmd.Start(); err != nil {
		return err
	}
	r.gone = make(chan struct{})
	go func() { _ = r.cmd.Wait(); close(r.gone) }()
	r.shut = append(r.shut, func() { // there is nobody to say goodbye to
		for _, p := range family(r.cmd.Process.Pid) {
			_ = syscall.Kill(p, syscall.SIGKILL)
		}
		<-r.gone
	})
	ears, hush := context.WithCancel(ctx)
	r.shut = append(r.shut, hush)
	main := r.o.Mounts[0].Name
	r.began = map[time.Time]bool{}
	for deadline := time.Now().Add(2 * time.Minute); ; {
		if err := r.wait(ctx, 500*time.Millisecond); err != nil {
			return err
		}
		if len(r.crowd) == 0 && r.healthy() {
			for range drillPeople {
				x := &drillEar{url: r.sound + "/listen/drill/" + main}
				r.crowd = append(r.crowd, x)
				go x.listen(ears)
			}
			go r.follow(ears)
		}
		if len(r.crowd) > 0 && r.heard(3*time.Second) {
			return nil
		}
		if time.Now().After(deadline) {
			return i18n.Err("the_copy_for_the_drill_did_not_start")
		}
	}
}

var drillWeb = &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}} // no proxy: it is here

// healthy tells whether the copy answers, and its database answers to it.
func (r *drillRun) healthy() bool {
	res, err := drillWeb.Get(r.web + "/healthz")
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// follow writes down the tracks that begin, as somebody looking at the page would see them.
func (r *drillRun) follow(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		res, err := drillWeb.Get(r.web + "/api/public/drill/nowplaying")
		if err != nil {
			continue
		}
		var np struct {
			Now *struct {
				StartedAt time.Time `json:"started_at"`
			} `json:"now"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&np)
		res.Body.Close()
		if err == nil && np.Now != nil && !np.Now.StartedAt.IsZero() {
			r.mu.Lock()
			r.began[np.Now.StartedAt] = true
			r.mu.Unlock()
		}
	}
}

// ---------------------------------------------------------------- what breaks

func (r *drillRun) breakIt(ctx context.Context, p *DrillPart, long time.Duration) error {
	for _, x := range r.crowd {
		x.reset()
	}
	began := time.Now()
	mend := func() {}
	switch p.Kind {
	case "engine":
		for _, pid := range family(r.cmd.Process.Pid) {
			if programName(pid) == "liquidsoap" {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	case "database":
		r.dams["database"].set(damShut)
		mend = func() { r.dams["database"].set(damOpen) }
	case "disk": // what the database writes is on the same disk, almost always: it stops too
		r.full(true)
		r.dams["database"].set(damShut)
		mend = func() { r.full(false); r.dams["database"].set(damOpen) }
	case "storage":
		r.forget(3)
		r.dams["storage"].set(damMute)
		mend = func() { r.dams["storage"].set(damOpen) }
	}
	err := r.wait(ctx, long)
	mend()
	if err != nil {
		return err
	}
	mended := time.Now()
	p.Seconds = mended.Sub(began).Seconds()
	var used int64
	if g := r.dams[p.Kind]; g != nil {
		used = g.passed.Load()
	}
	well := func() bool {
		switch {
		case !r.healthy() || !r.heard(2*time.Second):
			return false
		case p.Kind == "storage":
			return r.dams["storage"].passed.Load() > used
		}
		return true
	}
	p.Back = -1
	for time.Since(mended) < drillGrace {
		if err := r.wait(ctx, 250*time.Millisecond); err != nil {
			return err
		}
		if well() {
			p.Back = math.Max(0, math.Round((time.Since(mended)-2*time.Second).Seconds()*10)/10) // it had been well for two seconds
			break
		}
	}
	until := time.Now()
	// The tracks that began in the meantime may be written down later, all together.
	if err := r.wait(ctx, 8*time.Second); err != nil {
		return err
	}
	r.mu.Lock()
	for t := range r.began {
		if t.After(began) && t.Before(until) {
			p.Tracks++
		}
	}
	r.mu.Unlock()
	var written int64
	r.db.Model(&model.SongHistory{}).Where("started_at BETWEEN ? AND ?", began, until).Count(&written)
	p.Lost = max(0, p.Tracks-int(written))
	for _, x := range r.crowd {
		quiet, left := x.sum()
		p.Quiet, p.Left = math.Max(p.Quiet, quiet), p.Left+left
	}
	return nil
}

// forget leaves only the last tracks that were kept ready. Here all of them would be, and in a library of thousands almost none is.
func (r *drillRun) forget(but int) {
	type kept struct {
		path string
		at   time.Time
	}
	var l []kept
	_ = filepath.WalkDir(filepath.Join(r.o.Dir, "data", "cache"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				l = append(l, kept{p, fi.ModTime()})
			}
		}
		return nil
	})
	slices.SortFunc(l, func(a, b kept) int { return b.at.Compare(a.at) })
	for _, x := range l[min(but, len(l)):] {
		_ = os.Remove(x.path)
	}
}

// full makes every program of the copy unable to write a single byte in a file, as on a disk without room. Nothing is filled: it is
// a limit of theirs, which goes away with them.
func (r *drillRun) full(on bool) {
	n := uint64(math.MaxUint64)
	if on {
		n = 0
	}
	for range 2 { // those born while we were counting have the limit of who made them
		for _, pid := range family(r.cmd.Process.Pid) {
			var was unix.Rlimit
			if unix.Prlimit(pid, unix.RLIMIT_FSIZE, nil, &was) == nil {
				_ = unix.Prlimit(pid, unix.RLIMIT_FSIZE, &unix.Rlimit{Cur: min(n, was.Max), Max: was.Max}, nil)
			}
		}
	}
}

// family is a program with everything it has started. Nobody else can be in there.
func family(pid int) []int {
	sons := map[int][]int{}
	l, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, f := range l {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := string(b)
		id, _ := strconv.Atoi(s[:max(0, strings.IndexByte(s, ' '))])
		if w := strings.Fields(s[strings.LastIndexByte(s, ')')+1:]); len(w) > 1 && w[0] != "Z" { // after the name, which can have anything in it
			of, _ := strconv.Atoi(w[1])
			sons[of] = append(sons[of], id)
		}
	}
	out := []int{pid}
	for i := 0; i < len(out); i++ {
		out = append(out, sons[out[i]]...)
	}
	return out
}

func programName(pid int) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	return strings.TrimSpace(string(b))
}

// ---------------------------------------------------------------- the door between the copy and something else

const (
	damOpen = iota
	damShut // as when a program stops
	damMute // as when the line drops: nobody says no, and nobody answers
)

type dam struct {
	l      net.Listener
	to     func() (net.Conn, error)
	passed atomic.Int64

	mu    sync.Mutex
	turn  *sync.Cond
	state int
	conns map[net.Conn]bool
	over  bool
}

func newDam(to func() (net.Conn, error)) (*dam, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	g := &dam{l: l, to: to, conns: map[net.Conn]bool{}}
	g.turn = sync.NewCond(&g.mu)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go g.pass(c)
		}
	}()
	return g, nil
}

func (g *dam) port() int { return g.l.Addr().(*net.TCPAddr).Port }

func (g *dam) set(state int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state = state; state == damShut {
		for c := range g.conns {
			c.Close()
		}
	}
	g.turn.Broadcast()
}

func (g *dam) close() {
	g.l.Close()
	g.mu.Lock()
	g.over = true
	g.mu.Unlock()
	g.set(damShut)
}

// may waits while the door is mute, and tells whether it is open.
func (g *dam) may() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for g.state == damMute && !g.over {
		g.turn.Wait()
	}
	return g.state == damOpen
}

func (g *dam) keep(c net.Conn) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state == damShut {
		return false
	}
	g.conns[c] = true
	return true
}

func (g *dam) pass(c net.Conn) {
	defer func() {
		c.Close()
		g.mu.Lock()
		delete(g.conns, c)
		g.mu.Unlock()
	}()
	if !g.keep(c) || !g.may() {
		return
	}
	d, err := g.to()
	if err != nil {
		return
	}
	defer d.Close()
	done := make(chan struct{}, 2)
	flow := func(to, from net.Conn) {
		defer func() { done <- struct{}{} }()
		b := make([]byte, 32<<10)
		for {
			n, err := from.Read(b)
			if n > 0 {
				if !g.may() {
					return
				}
				g.passed.Add(int64(n))
				if _, err := to.Write(b[:n]); err != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}
	go flow(d, c)
	go flow(c, d)
	<-done
}

// ---------------------------------------------------------------- who listens

// drillEar is a player: it puts two seconds aside, plays at the pace of a clock, and comes back by itself when it is cut off.
type drillEar struct {
	url string

	mu     sync.Mutex
	have   float64 // seconds of sound that have arrived and were not played
	loud   []bool  // whether each tenth of a second of those can be heard
	quiet  float64
	run    float64 // seconds of silence in a row
	left   int
	hushed time.Time // the last moment of silence
}

const (
	earRate  = 8000
	earTenth = earRate / 10
	earFloor = 33   // of 32768: -60 dB
	earPause = 1.5  // a silence this short is part of the music
	earAside = 2.0  // seconds that a player keeps
	earMost  = 30.0 // and never more than this
)

func (x *drillEar) reset() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.quiet, x.run, x.left = 0, 0, 0
}

func (x *drillEar) sum() (quiet float64, left int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.run > earPause {
		quiet = x.run
	}
	return math.Round((x.quiet+quiet)*10) / 10, x.left
}

func (r *drillRun) heard(last time.Duration) bool {
	for _, x := range r.crowd {
		x.mu.Lock()
		ok := !x.hushed.IsZero() && time.Since(x.hushed) >= last
		x.mu.Unlock()
		if !ok {
			return false
		}
	}
	return true
}

func (x *drillEar) listen(ctx context.Context) {
	x.hushed = time.Now()
	go x.play(ctx)
	for ctx.Err() == nil {
		x.hear(ctx)
		x.mu.Lock()
		x.left++
		x.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// hear is one connection, until it is closed.
func (x *drillEar) hear(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, x.url, nil)
	if err != nil {
		return
	}
	res, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(q)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "quiet", "-fflags", "+nobuffer", "-probesize", "8192", "-analyzeduration", "0", "-i", "pipe:0", "-ac", "1", "-ar", strconv.Itoa(earRate), "-f", "s16le", "-flush_packets", "1", "pipe:1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	go func() { _, _ = io.Copy(in, res.Body); in.Close() }()
	b, src := make([]byte, earTenth*2), bufio.NewReader(out)
	for {
		if _, err := io.ReadFull(src, b); err != nil {
			break
		}
		var sum float64
		for i := 0; i < len(b); i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(b[i:])))
			sum += v * v
		}
		x.mu.Lock()
		if x.have < earMost {
			x.have += 0.1
			x.loud = append(x.loud, math.Sqrt(sum/earTenth) > earFloor)
		}
		x.mu.Unlock()
	}
	_ = cmd.Wait()
}

func (x *drillEar) play(ctx context.Context) {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	aside := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		x.mu.Lock()
		aside = aside && len(x.loud) > 0 || float64(len(x.loud))/10 >= earAside
		loud := false
		if aside {
			loud = x.loud[0]
			x.loud, x.have = x.loud[1:], x.have-0.1
		}
		if !loud {
			x.hushed = time.Now()
			x.run += 0.1
		} else {
			if x.run > earPause {
				x.quiet += x.run
			}
			x.run = 0
		}
		x.mu.Unlock()
	}
}
