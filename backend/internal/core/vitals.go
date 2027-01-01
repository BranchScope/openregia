package core

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// What the server is doing: a look every ten seconds, a row of the database every five minutes, seven days of history, and a
// warning when things are about to be heard by who listens.

const (
	vitalEvery  = 10 * time.Second
	vitalBucket = 5 * time.Minute
	vitalDays   = 7
)

// Work is how much of a core each part takes, in percent.
type Work struct {
	Radio   float64 `json:"radio"`   // Liquidsoap: it mixes the programming
	Sound   float64 `json:"sound"`   // the encoders of the addresses that somebody listens to
	Video   float64 `json:"video"`   // the lives, the public page and the calls
	Jobs    float64 `json:"jobs"`    // what can wait: volume of new tracks, transcripts, backups
	Program float64 `json:"program"` // OpenRegia itself
	Other   float64 `json:"other"`   // everything else on the machine, database included
}

type vitals struct {
	mu    sync.Mutex
	now   model.Vital
	last  []model.Vital // one a look, the last ten minutes
	work  Work
	since struct {
		at                  time.Time
		busy, stolen, total float64         // of the machine, in seconds
		procs               map[int]float64 // seconds of each program of ours
		late                map[uint]int64  // by station
		holes, drop         int64
		silent              time.Duration
		stuck               float64
	}
	told map[string]time.Time // when each warning was given
	well map[string]time.Time // the last time it was not needed
	on   map[string]bool
}

func (a *App) watchVitals() {
	t := time.NewTicker(vitalEvery)
	defer t.Stop()
	for {
		a.safely("vitals", a.look)
		select {
		case <-a.ctx.Done():
			a.keepVital()
			return
		case <-t.C:
		}
	}
}

func (a *App) safely(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("task interrupted", "name", name, "err", r)
		}
	}()
	f()
}

// look measures what changed since the last time.
func (a *App) look() {
	v := &a.vitals
	now := time.Now()
	s := model.Vital{Moment: now.UTC().Truncate(vitalBucket), Samples: 1}
	busy, stolen, total := machineTime()
	procs := ourPrograms()
	late := map[uint]int64{}
	for _, e := range a.Engines() {
		if x := e.video.Load(); x != nil {
			late[e.id] = x.Late()
		}
	}
	holes, silent, drop := a.Hub.Trouble()
	stuck := diskWaits()
	if m, err := mem.VirtualMemory(); err == nil {
		s.Memory = m.UsedPercent
	}
	v.mu.Lock()
	if dt := now.Sub(v.since.at).Seconds(); !v.since.at.IsZero() && dt > 1 && total > v.since.total {
		s.CPU = (busy - v.since.busy) / (total - v.since.total) * 100
		s.CPUMax = s.CPU
		s.Stolen = (stolen - v.since.stolen) / (total - v.since.total) * 100
		s.Holes, s.Silent, s.Dropped = holes-v.since.holes, (silent - v.since.silent).Seconds(), drop-v.since.drop
		s.Stuck = max(stuck-v.since.stuck, 0)
		for id, n := range late {
			if was := v.since.late[id]; n >= was {
				s.Late += n - was
			} else { // the encoder started again, and counts from zero
				s.Late += n
			}
		}
		v.work = share(procs, v.since.procs, dt, s.CPU*float64(runtime.NumCPU()))
		v.last = append(v.last, s)
		if over := len(v.last) - int(10*time.Minute/vitalEvery); over > 0 {
			v.last = v.last[over:]
		}
		if v.now.Samples > 0 && v.now.Moment != s.Moment {
			old := v.now
			v.now = model.Vital{}
			go a.safely("vitals", func() { a.saveVital(old) })
		}
		v.now = addVital(v.now, s)
	}
	v.since.at, v.since.busy, v.since.stolen, v.since.total, v.since.late = now, busy, stolen, total, late
	v.since.holes, v.since.silent, v.since.drop, v.since.stuck = holes, silent, drop, stuck
	v.since.procs = map[int]float64{}
	for id, p := range procs {
		v.since.procs[id] = p.seconds
	}
	v.mu.Unlock()
	a.warnVitals(now)
}

func addVital(a, b model.Vital) model.Vital {
	n := float64(a.Samples)
	return model.Vital{Moment: b.Moment, Samples: a.Samples + 1, CPU: (a.CPU*n + b.CPU) / (n + 1), CPUMax: max(a.CPUMax, b.CPU), Stolen: (a.Stolen*n + b.Stolen) / (n + 1), Memory: (a.Memory*n + b.Memory) / (n + 1),
		Late: a.Late + b.Late, Holes: a.Holes + b.Holes, Silent: a.Silent + b.Silent, Dropped: a.Dropped + b.Dropped}
}

// saveVital adds to the row of those five minutes: the server may have been restarted halfway.
func (a *App) saveVital(v model.Vital) {
	if v.Samples == 0 || a.Passive() {
		return
	}
	a.DB.Exec(`INSERT INTO vitals (moment, samples, cpu, cpu_max, stolen, memory, late, holes, silent, dropped) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (moment) DO UPDATE SET cpu = (vitals.cpu * vitals.samples + excluded.cpu * excluded.samples) / (vitals.samples + excluded.samples),
		stolen = (vitals.stolen * vitals.samples + excluded.stolen * excluded.samples) / (vitals.samples + excluded.samples),
		memory = (vitals.memory * vitals.samples + excluded.memory * excluded.samples) / (vitals.samples + excluded.samples), cpu_max = GREATEST(vitals.cpu_max, excluded.cpu_max),
		late = vitals.late + excluded.late, holes = vitals.holes + excluded.holes, silent = vitals.silent + excluded.silent, dropped = vitals.dropped + excluded.dropped,
		samples = vitals.samples + excluded.samples`, v.Moment, v.Samples, v.CPU, v.CPUMax, v.Stolen, v.Memory, v.Late, v.Holes, v.Silent, v.Dropped)
	a.DB.Exec("DELETE FROM vitals WHERE moment < ?", v.Moment.AddDate(0, 0, -vitalDays))
}

// keepVital saves what there is before the end.
func (a *App) keepVital() {
	a.vitals.mu.Lock()
	v := a.vitals.now
	a.vitals.now = model.Vital{}
	a.vitals.mu.Unlock()
	a.saveVital(v)
}

// Vitals returns the history: every five minutes for a day, every hour for more.
func (a *App) Vitals(days int) []model.Vital {
	days = min(max(days, 1), vitalDays)
	out := []model.Vital{}
	from := time.Now().UTC().AddDate(0, 0, -days)
	step := "moment"
	if days > 1 {
		step = "date_trunc('hour', moment)"
	}
	a.DB.Raw(`SELECT `+step+` AS moment, sum(cpu * samples) / sum(samples) AS cpu, max(cpu_max) AS cpu_max, sum(stolen * samples) / sum(samples) AS stolen, sum(memory * samples) / sum(samples) AS memory, sum(late) AS late, sum(holes) AS holes,
		sum(silent) AS silent, sum(dropped) AS dropped FROM vitals WHERE moment >= ? GROUP BY 1 ORDER BY 1`, from).Scan(&out)
	a.vitals.mu.Lock()
	defer a.vitals.mu.Unlock()
	if n := a.vitals.now; n.Samples > 0 { // these five minutes are not over
		if l := len(out); l > 0 && (out[l-1].Moment.Equal(n.Moment) || days > 1 && out[l-1].Moment.Equal(n.Moment.Truncate(time.Hour))) {
			x := &out[l-1]
			x.CPUMax, x.Late, x.Holes, x.Silent, x.Dropped = max(x.CPUMax, n.CPUMax), x.Late+n.Late, x.Holes+n.Holes, x.Silent+n.Silent, x.Dropped+n.Dropped
		} else {
			out = append(out, n)
		}
	}
	return out
}

// Work tells which part of OpenRegia is using the processor.
func (a *App) Work() Work { a.vitals.mu.Lock(); defer a.vitals.mu.Unlock(); return a.vitals.work }

// ---------------------------------------------------------------- where the work comes from

type program struct {
	kind    string
	seconds float64
}

// machineTime tells how long the cores worked, how long they waited because the provider had lent them to somebody else, and how
// long they have been on.
func machineTime() (busy, stolen, total float64) {
	t, err := cpu.Times(false)
	if err != nil || len(t) == 0 {
		return 0, 0, 0
	}
	x := t[0]
	total = x.User + x.Nice + x.System + x.Idle + x.Iowait + x.Irq + x.Softirq + x.Steal
	return total - x.Idle - x.Iowait - x.Steal, x.Steal, total
}

// diskWaits tells for how many seconds somebody has been waiting for the disk, since the machine is on. 0: this system does not say.
func diskWaits() float64 {
	b, _ := os.ReadFile("/proc/pressure/io")
	_, s, _ := strings.Cut(string(b), "total=")
	s, _, _ = strings.Cut(s, "\n")
	us, _ := strconv.ParseFloat(s, 64)
	return us / 1e6
}

// ourPrograms reads how long each program next to this one has worked.
func ourPrograms() map[int]program {
	out := map[int]program{}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		id, _ := strconv.Atoi(filepath.Base(d))
		stat, err := os.ReadFile(d + "/stat")
		if err != nil {
			continue
		}
		args, _ := os.ReadFile(d + "/cmdline")
		_, rest, ok := strings.Cut(string(stat), ") ") // the name may contain anything
		f := strings.Fields(rest)
		if !ok || len(f) < 17 || len(args) == 0 {
			continue
		}
		user, _ := strconv.ParseFloat(f[11], 64)
		system, _ := strconv.ParseFloat(f[12], 64)
		nice, _ := strconv.Atoi(f[16])
		out[id] = program{programKind(id == os.Getpid(), strings.Split(string(args), "\x00"), nice), (user + system) / 100}
	}
	return out
}

func programKind(self bool, args []string, nice int) string {
	name := filepath.Base(args[0])
	switch all := strings.Join(args, " "); {
	case self:
		return "program"
	case name == "liquidsoap":
		return "radio"
	case nice >= 10: // what can wait runs behind everything else
		return "jobs"
	case name == "aac" && nice == 0, name == "ffmpeg" && strings.Contains(all, "-c:a libmp3lame") && nice == 0:
		return "sound"
	case name == "ffmpeg", name == "aac":
		return "video"
	}
	return "program"
}

func share(now map[int]program, before map[int]float64, dt, machine float64) (w Work) {
	for id, p := range now {
		was, ok := before[id]
		if !ok || p.seconds < was { // it has just started
			was = 0
		}
		use := (p.seconds - was) / dt * 100
		switch p.kind {
		case "radio":
			w.Radio += use
		case "sound":
			w.Sound += use
		case "video":
			w.Video += use
		case "jobs":
			w.Jobs += use
		default:
			w.Program += use
		}
	}
	w.Other = max(machine-w.Radio-w.Sound-w.Video-w.Jobs-w.Program, 0)
	return w
}

// ---------------------------------------------------------------- warnings

// Warning is something that is about to be heard, or already is.
type Warning struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Advice string `json:"advice"`
}

// troubles looks at the last five minutes, and at the last ten for the sound.
func (v *vitals) troubles(free, total uint64) (out []Warning) {
	recent := v.last[max(0, len(v.last)-int(vitalBucket/vitalEvery)):]
	if len(recent) >= int(vitalBucket/vitalEvery)-2 {
		var use, memory, stolen float64
		var late int64
		for _, x := range recent {
			use, memory, stolen, late = use+x.CPU/float64(len(recent)), memory+x.Memory/float64(len(recent)), stolen+x.Stolen/float64(len(recent)), late+x.Late
		}
		if stolen > 10 {
			advice := i18n.Note("write_to_the_provider_or_change_server")
			if v.work.Video > 50 { // half a core: it can go somewhere else
				advice = i18n.Note("write_to_the_provider_or_make_the_video_elsewhere")
			}
			out = append(out, Warning{"stolen", i18n.Note("the_provider_takes_percent_of_the_processor", "percent", int(stolen)), advice})
		}
		if use+stolen > 90 {
			out = append(out, Warning{"cpu", i18n.Note("the_processor_has_been_at_percent", "percent", int(use)), i18n.Note("lower_the_quality_of_the_video_or_get_a_bigger_server")})
		}
		if memory > 93 {
			out = append(out, Warning{"memory", i18n.Note("the_memory_is_almost_over", "percent", int(memory)), i18n.Note("lower_the_quality_of_the_video_or_get_a_bigger_server")})
		}
		if late > 300 { // ten seconds of video
			out = append(out, Warning{"late", i18n.Note("the_video_lost_n_frames", "n", late), i18n.Note("lower_the_quality_of_the_video_or_get_a_bigger_server")})
		}
	}
	if n, why := whyHoles(v.last); n >= 3 {
		out = append(out, Warning{"holes", i18n.Note("the_sound_stopped_n_times", "n", n), why})
	}
	if total > 0 && (free < 1e9 || free < total/50) {
		out = append(out, Warning{"disk", i18n.Note("n_gb_free_on_the_disk", "free", gb(free), "total", gb(total)), i18n.Note("when_the_disk_is_full_everything_stops")})
	}
	return out
}

// whyHoles counts how many times the sound stopped, and says what the server was going through in those moments.
func whyHoles(l []model.Vital) (holes int64, why string) {
	var disk, busy int64
	stuck := 0.0
	for i, x := range l {
		if x.Holes == 0 {
			continue
		}
		holes += x.Holes
		wait := x.Stuck
		if i > 0 { // the hole is counted when it ends
			wait += l[i-1].Stuck
		}
		if wait >= 1 {
			disk += x.Holes
			stuck = max(stuck, wait)
		} else if x.CPU+x.Stolen > 85 || x.Stolen > 10 {
			busy += x.Holes
		}
	}
	switch {
	case disk*2 > holes:
		return holes, i18n.Note("the_disk_of_the_server_did_not_answer", "seconds", int(stuck+.5))
	case busy*2 > holes:
		return holes, i18n.Note("the_processor_had_too_much_to_do")
	}
	return holes, i18n.Note("look_at_the_logs_of_the_station")
}

// Warnings are the ones to show now.
func (a *App) Warnings() []Warning {
	var free, total uint64
	if d, err := disk.Usage(a.Cfg.DataDir); err == nil {
		free, total = d.Free, d.Total
	}
	stay := a.leaving.stuck(time.Now())
	a.vitals.mu.Lock()
	defer a.vitals.mu.Unlock()
	out := a.vitals.troubles(free, total)
	if stay > 0 {
		out = append(out, Warning{"waiting", i18n.Note("the_storage_of_the_recordings_does_not_answer", "n", stay), i18n.Note("the_files_are_safe_and_leave_by_themselves")})
	}
	for _, w := range []*Warning{a.BackupTrouble(), a.CertTrouble()} {
		if w != nil {
			out = append(out, *w)
		}
	}
	return out
}

// warnVitals writes to who looks after the server: once, and again only if it comes back after a quarter of an hour of calm.
func (a *App) warnVitals(now time.Time) {
	list := a.Warnings()
	v := &a.vitals
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.on == nil {
		v.on, v.well = map[string]bool{}, map[string]time.Time{}
	}
	here := map[string]bool{}
	for _, w := range list {
		here[w.ID] = true
		delete(v.well, w.ID)
		if v.on[w.ID] {
			continue
		}
		v.on[w.ID] = true
		slog.Warn("the server is in trouble", "what", w.ID, "text", i18n.Show("en", w.Text))
		if !a.Passive() {
			a.Tell(0, "logs", func(lang string) string {
				return "🌡️ " + i18n.Show(lang, w.Text) + "\n" + i18n.Show(lang, w.Advice)
			})
		}
	}
	for id := range v.on {
		if here[id] {
			continue
		}
		if v.well[id].IsZero() {
			v.well[id] = now
		} else if now.Sub(v.well[id]) > 15*time.Minute {
			delete(v.on, id)
			delete(v.well, id)
		}
	}
}

// ---------------------------------------------------------------- for Prometheus

// Metrics writes the state of the server the way Prometheus reads it.
func (a *App) Metrics() string {
	var b strings.Builder
	head := func(name, kind, help string) {
		fmt.Fprintf(&b, "# HELP openregia_%s %s\n# TYPE openregia_%[1]s %[3]s\n", name, help, kind)
	}
	one := func(name, kind, help string, v float64) {
		head(name, kind, help)
		fmt.Fprintf(&b, "openregia_%s %s\n", name, strconv.FormatFloat(v, 'f', -1, 64))
	}
	head("info", "gauge", "The version that is running.")
	fmt.Fprintf(&b, "openregia_info{version=%s} 1\n", label(Version))
	one("uptime_seconds", "gauge", "Time since OpenRegia started.", time.Since(a.Started).Seconds())
	busy, stolen, total := machineTime()
	one("machine_cpu_busy_seconds_total", "counter", "Time the cores of the machine spent working, added together.", busy)
	one("machine_cpu_stolen_seconds_total", "counter", "Time the cores waited because the provider had given them to other customers.", stolen)
	one("machine_cpu_seconds_total", "counter", "Time the cores of the machine have been on, added together.", total)
	one("machine_cores", "gauge", "Cores of the machine.", float64(runtime.NumCPU()))
	if m, err := mem.VirtualMemory(); err == nil {
		one("machine_memory_used_bytes", "gauge", "Memory in use on the machine.", float64(m.Used))
		one("machine_memory_bytes", "gauge", "Memory of the machine.", float64(m.Total))
	}
	if d, err := disk.Usage(a.Cfg.DataDir); err == nil {
		one("disk_free_bytes", "gauge", "Free space where OpenRegia keeps its files.", float64(d.Free))
		one("disk_bytes", "gauge", "Space where OpenRegia keeps its files.", float64(d.Total))
	}
	w := a.Work()
	head("work_cores", "gauge", "Cores used by each part, in the last ten seconds.")
	for _, x := range []struct {
		part string
		v    float64
	}{{"radio", w.Radio}, {"sound", w.Sound}, {"video", w.Video}, {"jobs", w.Jobs}, {"openregia", w.Program}, {"other", w.Other}} {
		fmt.Fprintf(&b, "openregia_work_cores{part=%q} %.4f\n", x.part, x.v/100)
	}
	holes, silent, drop := a.Hub.Trouble()
	one("sound_holes_total", "counter", "Times the sound of a station stopped for a second or more.", float64(holes))
	one("sound_holes_seconds_total", "counter", "How long it stopped, added together.", silent.Seconds())
	one("listeners_dropped_total", "counter", "Listeners disconnected because their connection could not keep up.", float64(drop))
	type row struct {
		name  string
		e     *Engine
		st    *model.Station
		total int
	}
	var rows []row
	for _, e := range a.Engines() {
		c, _ := a.Hub.Count(e.id)
		st := e.Current()
		rows = append(rows, row{label(st.ShortName), e, st, c.Total})
	}
	each := func(name, kind, help string, v func(row) float64) {
		head(name, kind, help)
		for _, r := range rows {
			fmt.Fprintf(&b, "openregia_%s{station=%s} %s\n", name, r.name, strconv.FormatFloat(v(r), 'f', -1, 64))
		}
	}
	yes := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	each("station_on_air", "gauge", "1 when the station is broadcasting.", func(r row) float64 { return yes(r.e.Running()) })
	each("station_live", "gauge", "1 during a live show.", func(r row) float64 { return yes(r.e.Live() != nil) })
	each("station_listeners", "gauge", "People listening.", func(r row) float64 { return float64(r.total) })
	each("station_restarts", "gauge", "Times the audio engine started again by itself.", func(r row) float64 { return float64(r.e.Status().Restarts) })
	each("video_frames_late_total", "counter", "Frames of the video skipped because the processor could not keep up.", func(r row) float64 {
		if x := r.e.video.Load(); x != nil {
			return float64(x.Late())
		}
		return 0
	})
	head("live_video_on_air", "gauge", "1 when a platform is receiving the live video.")
	for _, r := range rows {
		states, _ := r.e.VideoStates()
		for _, l := range r.e.Lives() {
			fmt.Fprintf(&b, "openregia_live_video_on_air{station=%s,platform=%s,live=\"%d\"} %g\n", r.name, label(l.Platform), l.ID, yes(states[strconv.Itoa(int(l.ID))].Status == "on_air"))
		}
	}
	return b.String()
}

// label puts a value between quotes, as Prometheus wants it.
func label(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}
