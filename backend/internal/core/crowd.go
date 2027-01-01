package core

import (
	"cmp"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// How many people can the server take? Another copy of this program pretends to be a hundred listeners, then a thousand: they come
// in from where the real ones do, and get the same sound at the same pace. Here we watch what it costs, and stop well before it
// can be heard. What one of them costs tells how many would fit; the line towards the internet is not used, so it is worked out.
//
// Nobody else can pass for one of them: they carry a word that changes every time, and is only in the memory of the two programs.

const (
	crowdRow    = "crowd"
	crowdHeader = "X-OpenRegia-Crowd"
	crowdMost   = 5 * time.Minute
	crowdTries  = 8    // for each way to listen: twelve seconds each
	crowdFull   = 0.8  // of the processor: beyond that, something begins to wait
	crowdStop   = 0.75 // here the climb ends
	crowdFar    = 10   // times as many as were there: further than that, it would be guessing
	crowdAlarm  = 0.88 // and here it ends at once
	crowdLine   = 0.9  // of the line towards the internet
	crowdExtra  = 1.06 // what the network adds to the sound, to carry it

	// What a listener takes, for when the server is too busy with something else to tell. The system carries the sound through the
	// network on nobody's account. nginx works as much as this program does, and puts aside something for each connection: more
	// when it is encrypted.
	crowdSystem      = 1.4
	crowdNginx       = 2
	crowdBytes       = 32 << 10
	crowdBytesNginx  = 40 << 10
	crowdBytesSecure = 100 << 10
)

// crowdSteps are the heights it stops at, to measure. The automatic quality asks for more work: fewer are enough.
var crowdSteps = map[string][]int{"direct": {100, 250, 500, 1000, 2000, 4000}, "auto": {100, 250, 500, 1000, 2000}}

type pretenders struct {
	mu   sync.Mutex // what is written in the database
	key  atomic.Pointer[string]
	seen atomic.Int64
	work atomic.Pointer[CrowdWork]
}

// CrowdWork is how far it has gone.
type CrowdWork struct {
	Step   string `json:"step"` // looking, direct, auto, stopped
	People int    `json:"people"`
	Target int    `json:"target"`
	CPU    int    `json:"cpu"` // percent of the machine
	Error  string `json:"error"`
}

// CrowdRun is what was measured.
type CrowdRun struct {
	At        time.Time      `json:"at"`
	Seconds   int            `json:"seconds"`
	Station   string         `json:"station"`
	Through   string         `json:"through"` // nginx, carrier, here: where they came in
	Secure    bool           `json:"secure"`
	Cores     int            `json:"cores"`
	Memory    uint64         `json:"memory"`
	Free      uint64         `json:"free"`      // memory, before they came
	There     int            `json:"there"`     // people who were listening for real
	Used      float64        `json:"used"`      // kbit/s that leave for something else
	Places    int            `json:"places"`    // connections that can stay open together
	Direct    *CrowdWay      `json:"direct"`    // one connection that never ends
	Auto      *CrowdWay      `json:"auto"`      // the automatic quality, in pieces. nil: it is off
	Qualities []CrowdQuality `json:"qualities"` // of the station
}

type CrowdQuality struct {
	Name string  `json:"name"`
	Kbps float64 `json:"kbps"`
	Auto bool    `json:"auto"`
}

// CrowdWay is one of the two ways to listen.
type CrowdWay struct {
	Kbps  float64     `json:"kbps"`  // that each of them got
	Top   int         `json:"top"`   // how many were there together, with the sound in order
	Stop  string      `json:"stop"`  // why it did not climb further: cpu, memory, sound, places. Empty: it got to the end
	Idle  float64     `json:"idle"`  // cores at work, without them
	CPU   float64     `json:"cpu"`   // cores that each of them takes
	Bytes float64     `json:"bytes"` // and memory
	Disk  float64     `json:"disk"`  // and what we read from the disk for each of them, in bytes a second
	First int         `json:"first"` // ms before the first sound, for nineteen out of twenty
	Doubt bool        `json:"doubt"` // the server had other things to do: the processor is worked out from what this program took
	Steps []CrowdStep `json:"steps"`
}

type CrowdStep struct {
	People int     `json:"people"`
	CPU    float64 `json:"cpu"`  // cores at work in the machine, without who pretends and the jobs that give way to everything else
	Ours   float64 `json:"ours"` // the ones of this program
	Own    float64 `json:"own"`  // the ones of who pretends
	Disk   float64 `json:"disk"` // bytes a second
	Late   int     `json:"late"`
}

// CrowdVerdict is how many people fit, at one quality.
type CrowdVerdict struct {
	CrowdQuality
	People  int    `json:"people"`
	Limit   string `json:"limit"` // what gives in first: cpu, network, memory, places, sound. tried: nothing, as far as we can tell
	CPU     int    `json:"cpu"`
	Memory  int    `json:"memory"`
	Network int    `json:"network"` // 0: nobody has written how fast the line is
	Places  int    `json:"places"`
}

// CrowdState is what is kept: the last time, and the speed of the line, in Mbit/s.
type CrowdState struct {
	Line int       `json:"line"`
	Run  *CrowdRun `json:"run"`
}

func (a *App) CrowdState() (s CrowdState) {
	var row model.SettingRow
	if a.DB.Where("key = ?", crowdRow).Limit(1).Find(&row).RowsAffected > 0 {
		_ = json.Unmarshal(row.Value, &s)
	}
	return s
}

func (a *App) changeCrowd(change func(*CrowdState)) error {
	a.crowd.mu.Lock()
	defer a.crowd.mu.Unlock()
	s := a.CrowdState()
	change(&s)
	return putRow(a.DB, crowdRow, s)
}

// SetLine writes how fast the server sends to the internet, in Mbit/s. 0: nobody knows.
func (a *App) SetLine(mbit int) error { return a.changeCrowd(func(s *CrowdState) { s.Line = mbit }) }

func (a *App) CrowdWork() *CrowdWork { return a.crowd.work.Load() }

// Verdicts works out how many people fit at each quality. It is an estimate: beyond the top that was reached, it takes for granted
// that one more listener costs as much as the ones before.
func (s *CrowdState) Verdicts() []CrowdVerdict {
	out := []CrowdVerdict{}
	r := s.Run
	if r == nil {
		return out
	}
	for _, q := range r.Qualities {
		w := r.Direct
		if q.Auto {
			w = r.Auto
		}
		if w == nil || w.Top == 0 || q.Kbps <= 0 {
			continue
		}
		v := CrowdVerdict{CrowdQuality: q, Places: r.Places}
		v.CPU = r.There + int(max(crowdFull*float64(r.Cores)-w.Idle, 0)/w.CPU)
		v.Memory = r.There + int(max(float64(r.Free)-float64(memoryLeft(r.Memory)), 0)/w.Bytes)
		v.People, v.Limit = v.CPU, "cpu"
		less := func(n int, what string) {
			if n < v.People {
				v.People, v.Limit = n, what
			}
		}
		less(v.Memory, "memory")
		less(v.Places, "places")
		if s.Line > 0 {
			v.Network = int(max(float64(s.Line)*1000*crowdLine-r.Used, 0) / (q.Kbps * crowdExtra))
			less(v.Network, "network")
		}
		if w.Stop == "sound" {
			less(w.Top, "sound")
		}
		less(w.Top*crowdFar, "tried")
		out = append(out, v)
	}
	return out
}

// memoryLeft is what has to stay free for the rest.
func memoryLeft(total uint64) uint64 { return max(total/10, 300<<20) }

// pretends tells whether who asks is one of the made-up listeners.
func (a *App) pretends(r *http.Request) bool {
	k := a.crowd.key.Load()
	if k == nil || subtle.ConstantTimeCompare([]byte(r.Header.Get(crowdHeader)), []byte(*k)) != 1 {
		return false
	}
	a.crowd.seen.Add(1)
	return true
}

// StartCrowd begins to climb. See CrowdWork for how it goes.
func (a *App) StartCrowd(station uint) error {
	e := a.Engine(station)
	if e.Station().ID == 0 || !e.Running() || len(e.Mounts()) == 0 {
		return i18n.Err("the_station_isnt_broadcasting")
	}
	ctx, leave, err := a.apart.begin(a, "crowd", crowdMost)
	if err != nil {
		return err
	}
	a.crowd.work.Store(&CrowdWork{Step: "looking"})
	go func() {
		defer leave()
		r, err := a.runCrowd(ctx, e)
		if why := context.Cause(ctx); why != nil {
			err = why
		}
		if err == nil {
			err = a.changeCrowd(func(s *CrowdState) { s.Run = r })
		}
		if err != nil {
			slog.Info("the trial with pretend listeners was stopped", "why", err)
			a.crowd.work.Store(&CrowdWork{Step: "stopped", Error: Explain(err)})
			return
		}
		a.crowd.work.Store(nil)
	}()
	return nil
}

// ---------------------------------------------------------------- the one who watches

// crowdOrders is what the other program needs to know, and crowdGoal where to climb to.
type crowdOrders struct {
	Address string `json:"address"`
	Secure  bool   `json:"secure"`
	Host    string `json:"host"`
	Key     string `json:"key"`
	Direct  string `json:"direct"` // the paths
	Auto    string `json:"auto"`
}

type crowdGoal struct {
	Way string `json:"way"`
	To  int    `json:"to"`
}

// crowdNews is what it says, twice a second. The numbers go up from the beginning of each way.
type crowdNews struct {
	Way    string  `json:"way"`
	At     float64 `json:"at"`  // seconds
	In     int     `json:"in"`  // who is getting the sound
	Out    int     `json:"out"` // who could not come in, or was sent away
	Late   int     `json:"late"`
	Bytes  int64   `json:"bytes"`
	First  int     `json:"first"`
	CPU    float64 `json:"cpu"`    // seconds of processor
	System float64 `json:"system"` // and how many of them in the system
	Memory uint64  `json:"memory"`
}

// glance is how the machine is doing at one moment.
type glance struct {
	at                time.Time
	busy, kind, total float64 // kind: without the jobs that give way
	self              float64 // this program
	free, taken       uint64  // memory: of the machine, and of this program
	disk              float64
	news              crowdNews
}

type climber struct {
	a     *App
	run   *CrowdRun
	goals *io.PipeWriter
	news  atomic.Pointer[crowdNews]
	over  chan error
	holes int64
	late  int64
	idle  CrowdStep // the last moment without anybody
	rest  glance
	seen  []glance // the last seconds
}

func (a *App) runCrowd(ctx context.Context, e *Engine) (*CrowdRun, error) {
	began := time.Now()
	st := e.Station()
	m := cmp.Or(e.Mount(""), &e.Mounts()[0])
	key := HashToken(Token(24))
	a.crowd.key.Store(&key)
	defer a.crowd.key.Store(nil)
	o := crowdOrders{Key: key, Direct: "/listen/" + st.ShortName + "/" + m.Name, Host: a.Settings().HTTPSDomain}
	people, _ := a.Hub.Count(0)
	r := &CrowdRun{At: began, Station: st.Name, Cores: runtime.NumCPU(), Places: 1 << 30, There: people.Total}
	if err := a.crowdDoor(ctx, &o, r); err != nil {
		return nil, err
	}
	for _, x := range e.Mounts() {
		r.Qualities = append(r.Qualities, CrowdQuality{Name: x.Name, Kbps: a.kbpsOf(&st, &x)})
	}
	if st.EnableHLS {
		o.Auto = "/hls/" + st.ShortName + "/"
	}
	var files syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &files) == nil && files.Cur < 1<<30 {
		r.Places = min(r.Places, int(files.Cur)*9/10)
	}
	if r.Through == "nginx" { // it opens a connection towards us for each person, from one address: the system has these many ports
		r.Places = min(r.Places, 28000)
	}
	in, goals := io.Pipe()
	c := &climber{a: a, run: r, goals: goals, over: make(chan error, 1)}
	c.news.Store(&crowdNews{})
	go func() {
		err := runApart(ctx, "crowd", in, func(b []byte) {
			var n crowdNews
			if json.Unmarshal(b, &n) == nil {
				c.news.Store(&n)
			}
		})
		in.CloseWithError(io.ErrClosedPipe)
		c.over <- err
	}()
	defer func() {
		goals.Close()
		<-c.over
	}()
	if err := c.tell(o); err != nil {
		return nil, err
	}
	c.holes, c.late = c.trouble()
	r.Memory = uint64(totalMemory())
	before, sent := c.look(), a.sentNow()
	var enough errEnough
	if err := c.wait(ctx, 4*time.Second); errors.As(err, &enough) {
		return nil, i18n.Err("the_server_is_too_busy_to_try")
	} else if err != nil {
		return nil, err
	}
	c.rest = c.look()
	c.idle = c.rest.step(before, r.Cores)
	r.Free = c.rest.free
	r.Used = max((a.sentNow()-sent)/time.Since(before.at).Seconds()*8/1000, 0)
	var err error
	if r.Direct, err = c.climb(ctx, "direct"); err != nil {
		return nil, err
	}
	if o.Auto != "" {
		if r.Auto, err = c.climb(ctx, "auto"); err != nil {
			return nil, err
		}
		if r.Auto.Top > 0 {
			r.Qualities = append(r.Qualities, CrowdQuality{Kbps: r.Auto.Kbps, Auto: true})
		}
	}
	if r.Direct.Top == 0 {
		return nil, i18n.Err("the_server_is_too_busy_to_try")
	}
	r.Seconds = int(time.Since(began).Seconds())
	return r, nil
}

// crowdDoor finds where the real listeners come in: our nginx, the carrier, or right here.
func (a *App) crowdDoor(ctx context.Context, o *crowdOrders, r *CrowdRun) error {
	_, port, _ := net.SplitHostPort(a.Cfg.HTTPAddr)
	_, secure, _ := net.SplitHostPort(a.Cfg.HTTPSAddr)
	type door struct {
		name, address string
		secure        bool
	}
	doors := []door{{"nginx", a.Cfg.Proxy + ":8443", true}, {"nginx", a.Cfg.Proxy + ":8080", false}, {"carrier", "carrier:8080", false}, {"here", "127.0.0.1:" + secure, true}, {"here", "127.0.0.1:" + port, false}}
	if x := a.Cfg.CrowdAddress; x != "" {
		doors = []door{{"carrier", x, false}}
	}
	for _, d := range doors {
		if d.secure && o.Host == "" || d.name == "nginx" && a.Cfg.Proxy == "" {
			continue
		}
		c := http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{TLSClientConfig: crowdTLS(o.Host), DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, map[bool]string{true: "https://", false: "http://"}[d.secure]+d.address+o.Direct, nil)
		if err != nil {
			return err
		}
		if o.Host != "" {
			req.Host = o.Host
		}
		req.Header.Set(crowdHeader, o.Key)
		seen := a.crowd.seen.Load()
		res, err := c.Do(req)
		if err != nil {
			continue
		}
		res.Body.Close()
		if res.StatusCode == http.StatusOK && a.crowd.seen.Load() > seen { // it is really us, behind that name
			o.Address, o.Secure, r.Through, r.Secure = d.address, d.secure, d.name, d.secure
			if o.Host == "" {
				o.Host = d.address
			}
			return nil
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return i18n.Err("the_station_isnt_broadcasting")
}

// crowdTLS does not look at the certificate: the name inside the server is not the one it was made for, and who answers is
// recognized another way.
func crowdTLS(host string) *tls.Config {
	return &tls.Config{ServerName: host, InsecureSkipVerify: true}
}

// kbpsOf is how much a quality weighs, measured when nobody chose it.
func (a *App) kbpsOf(st *model.Station, m *model.Mount) float64 {
	if m.Format == "flac" || m.Bitrate == 0 {
		if h := a.Hub.Mount(st.ShortName + "/" + m.Name); h != nil {
			if k := h.Flow().In.Kbps; k > 0 {
				return float64(k)
			}
		}
		return 900
	}
	return float64(m.Bitrate)
}

// sentNow tells how many bytes left this machine, without the ones of who is listening: they are people too.
func (a *App) sentNow() float64 {
	n := 0.0
	doors, _ := psnet.IOCounters(true)
	for _, d := range doors {
		if d.Name != "lo" { // what the programs in here say to each other does not leave
			n += float64(d.BytesSent)
		}
	}
	for _, e := range a.Engines() {
		st := e.Station()
		for _, m := range e.Mounts() {
			if h := a.Hub.Mount(st.ShortName + "/" + m.Name); h != nil {
				n -= float64(h.Flow().Out.Total)
			}
		}
		n -= float64(a.Hub.HLSOut(e.id).Total)
	}
	return n
}

func (c *climber) tell(v any) error {
	b, err := json.Marshal(v)
	if err == nil {
		_, err = c.goals.Write(append(b, '\n'))
	}
	return err
}

// trouble is what the real listeners would have heard.
func (c *climber) trouble() (holes, late int64) {
	holes, _, dropped := c.a.Hub.Trouble()
	for _, e := range c.a.Engines() {
		if x := e.video.Load(); x != nil {
			late += x.Late()
		}
	}
	return holes + dropped, late
}

func (c *climber) look() glance {
	g := glance{at: time.Now(), news: *c.news.Load()}
	if t, err := cpu.Times(false); err == nil && len(t) > 0 {
		x := t[0]
		g.kind = x.User + x.System + x.Irq + x.Softirq + x.Steal
		g.busy = g.kind + x.Nice
		g.total = g.busy + x.Idle + x.Iowait
	}
	if m, err := mem.VirtualMemory(); err == nil {
		g.free = m.Available
	}
	g.self, _ = ownTime()
	g.taken = residentMemory()
	b, _ := os.ReadFile("/proc/self/io")
	_, read, _ := strings.Cut(string(b), "read_bytes: ")
	_, _ = fmt.Sscan(read, &g.disk)
	return g
}

// step is what happened between two moments.
func (g glance) step(since glance, cores int) CrowdStep {
	took := g.at.Sub(since.at).Seconds()
	system := 0.0 // of who pretends, who gives way too: the rest of their time is not in "kind"
	s := CrowdStep{People: g.news.In, Ours: (g.self - since.self) / took, Disk: (g.disk - since.disk) / took}
	if g.news.Way == since.news.Way && g.news.At > since.news.At {
		took := g.news.At - since.news.At
		s.Own = (g.news.CPU - since.news.CPU) / took
		s.Late = g.news.Late - since.news.Late
		system = (g.news.System - since.news.System) / took
	}
	if g.total > since.total {
		s.CPU = max((g.kind-since.kind)/(g.total-since.total)*float64(cores)-system, 0)
	}
	return s
}

// errEnough ends a climb, not the trial: what was measured is good.
type errEnough string

func (e errEnough) Error() string { return string(e) }

// wait lets some time go by, with an eye on everything that must not happen.
func (c *climber) wait(ctx context.Context, long time.Duration) error {
	end := time.Now().Add(long)
	for time.Now().Before(end) {
		if err := c.beat(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (c *climber) beat(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case err := <-c.over:
		c.over <- err
		return i18n.Err("the_pretend_listeners_stopped_error", "error", err)
	case <-time.After(250 * time.Millisecond):
	}
	g := c.look()
	c.seen = append(c.seen, g)
	c.seen = c.seen[max(0, len(c.seen)-12):] // three seconds
	use := 0.0
	if s := c.seen[0]; g.total > s.total {
		use = (g.busy - s.busy) / (g.total - s.total)
	}
	if w := c.a.crowd.work.Load(); w != nil && w.Step != "looking" {
		n := *w
		n.People, n.CPU = g.news.In, int(use*100+.5)
		c.a.crowd.work.Store(&n)
	}
	holes, late := c.trouble()
	switch {
	case holes > c.holes, late > c.late+15: // half a second of video
		return errEnough("sound")
	case len(c.seen) == 12 && use > crowdAlarm:
		return errEnough("cpu")
	case g.free < memoryLeft(c.run.Memory):
		return errEnough("memory")
	}
	return nil
}

// climb goes up a step at a time, and measures each of them.
func (c *climber) climb(ctx context.Context, way string) (*CrowdWay, error) {
	w := &CrowdWay{Steps: []CrowdStep{}}
	last := glance{}
	finish := func(err error) (*CrowdWay, error) {
		var enough errEnough
		if err != nil && !errors.As(err, &enough) {
			return nil, err
		}
		w.Stop = string(enough)
		if err := c.tell(crowdGoal{way, 0}); err != nil {
			return nil, err
		}
		c.a.crowd.work.Store(&CrowdWork{Step: way})
		for range 2 { // they leave, and everything settles: then a look at how the server is without them
			from := c.look()
			c.holes, c.late = c.trouble()
			if err := c.wait(ctx, 4*time.Second); err != nil && !errors.As(err, &enough) {
				return nil, err
			}
			rest := c.look()
			if idle := rest.step(from, c.run.Cores); from.news.In == 0 && rest.news.In == 0 {
				c.sum(w, last, rest, idle)
				c.rest, c.idle = rest, idle
				return w, nil
			}
		}
		c.sum(w, last, c.rest, c.idle)
		return w, nil
	}
	steps := slices.Clone(crowdSteps[way])
	for len(steps) > 0 {
		n := steps[0]
		steps = steps[1:]
		c.a.crowd.work.Store(&CrowdWork{Step: way, Target: n, People: c.news.Load().In})
		if err := c.tell(crowdGoal{way, n}); err != nil {
			return nil, err
		}
		for end := time.Now().Add(20 * time.Second); ; {
			if err := c.beat(ctx); err != nil {
				return finish(err)
			}
			if x := c.news.Load(); x.Way == way && x.In >= n-n/100 {
				break
			} else if x.Way == way && x.Out > n/50 || time.Now().After(end) {
				return finish(errEnough("places"))
			}
		}
		if err := c.wait(ctx, 3*time.Second); err != nil { // the sound set aside for who comes in has gone out
			return finish(err)
		}
		from := c.look()
		if err := c.wait(ctx, 8*time.Second); err != nil {
			return finish(err)
		}
		to := c.look()
		s := to.step(from, c.run.Cores)
		if s.Late > max(n/100, 1) {
			return finish(errEnough("sound"))
		}
		w.Steps = append(w.Steps, s)
		last = to
		w.Top, w.First = n, to.news.First
		w.Kbps = float64(to.news.Bytes-from.news.Bytes) * 8 / 1000 / (to.news.At - from.news.At) / float64(n)
		if len(steps) == 0 {
			break
		}
		if next := c.reachable(w.Steps); next < steps[0] { // not that far in one go: as high as it goes without being felt
			if next < n*13/10 || len(w.Steps) == crowdTries {
				return finish(errEnough("cpu"))
			}
			steps = append([]int{next}, steps...)
		}
	}
	return finish(nil)
}

// reachable tells how many there can be before the processor is as busy as we want it, counting who pretends too. Where something
// else is going on the machine says little: then it is three times what we can tell from this program.
func (c *climber) reachable(l []CrowdStep) int {
	all := func(s CrowdStep) float64 { return s.CPU + s.Own }
	last := l[len(l)-1]
	left := crowdStop*float64(c.run.Cores) - all(last)
	_, each := slope(l, c.idle, all)
	if most := 3 * c.least(l); each <= 0 || each > most {
		each = most
	}
	return last.People + int(left/each)
}

// least is the processor that each of them takes, as far as we can tell from this program alone.
func (c *climber) least(l []CrowdStep) float64 {
	_, each := slope(l, c.idle, func(s CrowdStep) float64 { return s.Ours })
	if c.run.Through == "nginx" {
		each *= crowdNginx
	}
	return max(each*crowdSystem, 1e-6)
}

// slope is how much of something each listener takes, and how much there is without any: the line that passes closest to the steps.
// The encoders start with the first listener, so the moment without anybody is only good when there is a single step.
func slope(l []CrowdStep, nobody CrowdStep, of func(CrowdStep) float64) (idle, each float64) {
	if len(l) == 1 {
		l = []CrowdStep{nobody, l[0]}
	}
	var n, x, y, xx, xy float64
	for _, s := range l {
		p := float64(s.People)
		n, x, y, xx, xy = n+1, x+p, y+of(s), xx+p*p, xy+p*of(s)
	}
	if d := n*xx - x*x; n > 1 && d > 0 {
		each = (n*xy - x*y) / d
		return (y - each*x) / n, each
	}
	return 0, 0
}

// sum tells what one of them costs. The machine has the whole of it, nginx and the network too, but also whatever else happened
// meanwhile. So it is believed only when what they took stands out from how much the rest moved by itself, and is not too much to be
// true: otherwise it is worked out from what this program alone took.
func (c *climber) sum(w *CrowdWay, last, rest glance, idle CrowdStep) {
	if w.Top == 0 {
		return
	}
	top := float64(w.Top)
	aside := 0.0
	if c.run.Through == "nginx" {
		aside = crowdBytesNginx
		if c.run.Secure {
			aside = crowdBytesSecure
		}
	}
	machine := func(s CrowdStep) float64 { return s.CPU }
	least := c.least(w.Steps)
	base, each := slope(w.Steps, c.idle, machine)
	moved := math.Abs(idle.CPU - c.idle.CPU)
	for _, s := range w.Steps {
		moved = max(moved, math.Abs(s.CPU-base-each*float64(s.People)))
	}
	w.CPU = max(each, least)
	if w.Doubt = each*top < 3*moved || each > 3*least; w.Doubt {
		w.CPU = least
	}
	for _, s := range w.Steps {
		w.Idle += max(s.CPU-w.CPU*float64(s.People), 0) / float64(len(w.Steps))
	}
	w.Disk = math.Inf(1)
	for _, s := range w.Steps { // the tracks are read too, now and then: what listeners cause is there at every step
		w.Disk = min(w.Disk, s.Disk/float64(s.People))
	}

	w.Bytes = max((float64(last.taken)-float64(c.rest.taken))/top, crowdBytes) + aside
	took := float64(c.rest.free) - float64(last.free) - float64(last.news.Memory)
	if moved := math.Abs(float64(rest.free+rest.taken) - float64(c.rest.free+c.rest.taken)); took > 3*moved {
		w.Bytes = max(w.Bytes, took/top)
	}
}
