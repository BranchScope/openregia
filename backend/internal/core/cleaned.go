package core

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"openregia/internal/audio"
	"openregia/internal/clean"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// The cleaned copy of a recording is made by a program apart (openregia clean), behind everything else: one at a time, never while
// somebody is live or the processor has other things to do. Then it stops where it is, and goes on later.

const (
	cleanLook  = 5 * time.Second
	cleanLong  = 6 * 3600 // seconds: beyond, it would take too much memory
	cleanBusy  = 70.0     // percent of the processor taken by everything else
	cleanLate  = 6 * time.Hour
	cleanVoice = time.Minute // how long the voices of a show may take to come after it
)

type cleaning struct {
	mu      sync.Mutex
	running bool
	rec     uint // the one being made
	done    float64
	paused  bool
	stop    context.CancelFunc
}

// Cleaning tells how the cleaned copy of a recording is going.
type Cleaning struct {
	Status   string  `json:"status"` // none, waiting, working, ready, error
	Progress float64 `json:"progress"`
	Paused   bool    `json:"paused"` // something more urgent is going on
	Error    string  `json:"error"`
}

func (a *App) CleaningOf(l *model.LiveSession) Cleaning {
	c := Cleaning{Status: cmp.Or(l.CleanState, "none"), Error: l.CleanError}
	if c.Status == "none" && l.CleanPath != "" {
		c.Status = "ready"
	}
	a.cleaning.mu.Lock()
	defer a.cleaning.mu.Unlock()
	if c.Status == "working" && a.cleaning.rec == l.ID {
		c.Progress, c.Paused = a.cleaning.done, a.cleaning.paused
	}
	return c
}

// CleanRecording asks for the cleaned copy of a recording.
func (a *App) CleanRecording(l *model.LiveSession) error {
	if l.RecordingPath == "" {
		return i18n.Err("this_show_was_not_recorded")
	}
	r := a.DB.Model(l).Where("coalesce(clean_state, '') NOT IN ('waiting', 'working')").Updates(map[string]any{"clean_state": "waiting", "clean_error": ""})
	if r.Error == nil && r.RowsAffected == 0 {
		return i18n.Err("wait_until_the_file_is_ready")
	}
	go a.cleanRecordings()
	return r.Error
}

// cleanArrived is called when a recording or its voices have reached the storage. It tells whether what the station does with a new
// recording has to wait for the cleaned copy.
func (a *App) cleanArrived(st *model.Station, l *model.LiveSession, kind string, first bool) bool {
	mode := st.Broadcast.CleanRecordings
	again := l.CleanState != "" || l.CleanPath != "" // there is more than when it was made
	if !again && (mode == "" || kind != "recording") {
		return false
	}
	wait := kind == "recording" && first && mode == "use"
	set := map[string]any{"clean_state": "waiting", "clean_error": ""}
	if wait {
		set["clean_first"] = true
	}
	if err := a.DB.Model(l).Updates(set).Error; err != nil {
		slog.Error("recording not cleaned", "recording", l.ID, "error", err)
		return false
	}
	a.stopCleaning(l.ID)
	go a.cleanRecordings()
	return wait
}

// stopCleaning leaves a copy halfway.
func (a *App) stopCleaning(rec uint) {
	a.cleaning.mu.Lock()
	defer a.cleaning.mu.Unlock()
	if a.cleaning.rec == rec && a.cleaning.stop != nil {
		a.cleaning.stop()
	}
}

// cleanRecordings makes the copies that somebody asked for, until there are no more.
func (a *App) cleanRecordings() {
	defer caught("cleaned")
	c := &a.cleaning
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return
	}
	c.running = true
	defer func() { c.running = false }()
	for a.ctx.Err() == nil {
		var list []model.LiveSession
		if err := a.DB.Where("clean_state IN ('waiting', 'working')").Order("id").Find(&list).Error; err == nil && len(list) == 0 {
			return // whoever asks now waits for the lock, and begins again
		}
		c.mu.Unlock()
		a.safely("recordings to clean", func() { a.cleanNext(list) })
		select {
		case <-a.ctx.Done():
		case <-time.After(cleanLook):
		}
		c.mu.Lock()
	}
}

func (a *App) cleanNext(list []model.LiveSession) {
	a.tooLate(list)
	if !a.spare() {
		return
	}
	for _, l := range list {
		st := a.Engine(l.StationID).Station()
		coming := l.VoicesPath == "" && st.Broadcast.RecordVoices && l.EndedAt != nil && time.Since(*l.EndedAt) < cleanVoice
		if coming || a.waits(l.ID, "voices") || a.waits(l.ID, "recording") {
			continue
		}
		if !a.clips.turn.TryLock() { // whoever is writing down the words finishes first
			return
		}
		err := a.cleanOne(&st, &l)
		if a.ctx.Err() != nil {
			return // it begins again with the server
		}
		if err != nil {
			slog.Warn("recording not cleaned", "recording", l.ID, "error", err)
			a.DB.Model(&l).Where("clean_state = 'working'").Updates(map[string]any{"clean_state": "error", "clean_error": i18n.Pack(err)})
		}
		a.Bus.Publish(l.StationID, "live", nil, false)
		if a.DB.First(&l, l.ID).Error == nil && l.CleanState != "waiting" {
			a.cleanIsOver(&l)
		}
		return
	}
}

// cleanIsOver lets go what was waiting, whether there is a cleaned copy or not.
func (a *App) cleanIsOver(l *model.LiveSession) {
	if r := a.DB.Model(l).Where("clean_first").Update("clean_first", false); r.Error == nil && r.RowsAffected > 0 {
		a.recorded(l)
	}
}

// tooLate publishes the recordings as they are, when the server never has time to spare.
func (a *App) tooLate(list []model.LiveSession) {
	for _, l := range list {
		if l.CleanFirst && l.EndedAt != nil && time.Since(*l.EndedAt) > cleanLate {
			a.cleanIsOver(&l)
		}
	}
}

// spare tells whether the server has nothing better to do.
func (a *App) spare() bool {
	for _, e := range a.Engines() {
		if e.isLive() {
			return false
		}
	}
	return a.calm()
}

// calm tells whether there is processor left for what can wait.
func (a *App) calm() bool {
	a.vitals.mu.Lock()
	defer a.vitals.mu.Unlock()
	n := len(a.vitals.last)
	return !a.Passive() && (n == 0 || elseBusy(a.vitals.last[n-1].CPU, a.vitals.work.Jobs, runtime.NumCPU()) < cleanBusy)
}

// elseBusy is how much of the processor is taken by what cannot wait, in percent.
func elseBusy(cpu, jobs float64, cores int) float64 { return cpu - jobs/float64(cores) }

// cleanOne makes one. It is called with the turn of the heavy works taken, and gives it back.
func (a *App) cleanOne(st *model.Station, l *model.LiveSession) error {
	turn := true
	defer func() {
		if turn {
			a.clips.turn.Unlock()
		}
	}()
	if r := a.DB.Model(l).Where("recording_path <> ''").Updates(map[string]any{"clean_state": "working", "clean_error": ""}); r.Error != nil || r.RowsAffected == 0 {
		return r.Error
	}
	a.Bus.Publish(l.StationID, "live", nil, false)
	ctx, stop := context.WithCancel(a.ctx)
	defer stop()
	c := &a.cleaning
	show := func(rec uint, done float64, paused bool, stop context.CancelFunc) {
		c.mu.Lock()
		c.rec, c.done, c.paused, c.stop = rec, done, paused, stop
		c.mu.Unlock()
	}
	show(l.ID, 0, false, stop)
	defer show(0, 0, false, nil)

	dir := a.Path("tmp", "clean-"+utoa(l.ID))
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	src, done, err := a.near(l, l.RecordingPath)
	if err != nil {
		return err
	}
	defer done()
	inf, err := audio.Probe(src)
	if err != nil {
		return err
	}
	f, err := audio.ProbeFormat(src)
	if err != nil {
		return err
	}
	if inf.Duration > cleanLong {
		return i18n.Err("recordings_over_n_hours_are_not_cleaned", "n", cleanLong/3600)
	}
	need := uint64(inf.Duration*160_000) + uint64(l.VoicesSize+2*l.RecordingSize) + 500e6
	if d, err := disk.Usage(a.Cfg.DataDir); err == nil && d.Free < need {
		return i18n.Err("cleaning_needs_n_gb_free", "n", gb(need), "free", gb(d.Free))
	}
	job := clean.Job{Mix: src, Length: inf.Duration, Out: filepath.Join(dir, "clean."+f.Ext()), Encoder: f.Encoder(), Dir: dir}
	if l.VoicesPath != "" {
		if job.Voices, err = a.unzipVoices(l, dir); err != nil { // the recording alone is better than nothing
			slog.Warn("the voices of a show cannot be opened", "recording", l.ID, "error", err)
		}
	}
	rep, err := a.cleanApart(ctx, job, &turn, func(p float64, paused bool) { show(l.ID, p, paused, stop) })
	if err != nil {
		if ctx.Err() != nil && a.ctx.Err() == nil { // somebody does not want it anymore
			return nil
		}
		return err
	}
	fi, err := os.Stat(job.Out)
	if err != nil {
		return err
	}
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	to := strings.TrimSuffix(l.RecordingPath, path.Ext(l.RecordingPath)) + "-clean-" + strconv.FormatInt(time.Now().Unix(), 36) + "." + f.Ext()
	if err := d.Put(to, job.Out); err != nil {
		return err
	}
	set := map[string]any{"clean_path": to, "clean_size": fi.Size(), "clean_way": rep.Way, "clean_state": ""}
	if l.CleanFirst {
		set["clean_used"] = true
	}
	old := l.CleanPath
	r := a.DB.Model(l).Where("clean_state = 'working' AND recording_path = ?", l.RecordingPath).Updates(set)
	if r.Error != nil || r.RowsAffected == 0 { // it was deleted in the meantime, or there is more to clean
		_ = d.Delete(to)
		return r.Error
	}
	if old != "" {
		_ = d.Delete(old)
	}
	a.editAgain(l)
	slog.Info("recording cleaned", "recording", l.ID, "way", rep.Way, "voices", rep.Used, "talk", int(rep.Talk))
	return nil
}

// editAgain makes the edited copy again, from the sound that is used now.
func (a *App) editAgain(l *model.LiveSession) {
	if l.EditedPath == "" || len(l.Cuts) == 0 {
		return
	}
	if err := a.Edit(l, l.Cuts); err != nil {
		slog.Warn("recording not edited again", "recording", l.ID, "error", err)
	}
}

func (a *App) cleanApart(ctx context.Context, job clean.Job, turn *bool, said func(p float64, paused bool)) (rep clean.Report, err error) {
	if err = a.byItself(ctx, "clean", job, job.Length, turn, said, &rep); err == nil && rep.Way == "" {
		err = errors.New("no answer")
	}
	return rep, err
}

// byItself runs the program for one of its long works, and stops it for as long as there is something more urgent. The answer goes in rep.
func (a *App) byItself(ctx context.Context, work string, job any, length float64, turn *bool, said func(p float64, paused bool), rep any) error {
	me, err := os.Executable()
	if err != nil {
		return err
	}
	done, err := a.heavy(ctx)
	if err != nil {
		return err
	}
	defer done()
	b, err := json.Marshal(job)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", me, work)
	cmd.Env = append(os.Environ(), "GOMAXPROCS=1", "GOGC=50")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	all := func(s syscall.Signal) error { return syscall.Kill(-cmd.Process.Pid, s) } // the decoders too
	cmd.Cancel = func() error { return all(syscall.SIGKILL) }
	var wrong bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(b), &wrong
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	lines := make(chan string)
	go func() {
		defer close(lines)
		s := bufio.NewScanner(out)
		for s.Buffer(nil, 16<<20); s.Scan(); { // the parts of a long tape are on one line
			lines <- s.Text()
		}
	}()
	look := time.NewTicker(cleanLook)
	defer look.Stop()
	worked, most := time.Duration(0), 10*time.Minute+time.Duration(length*4)*time.Second
	p, late := 0.0, false
	for open := true; open; {
		select {
		case s, ok := <-lines:
			if open = ok; !ok {
				break
			}
			if v, err := strconv.ParseFloat(s, 64); err == nil {
				p = v
				said(p, !*turn)
			} else {
				_ = json.Unmarshal([]byte(s), rep)
			}
		case <-look.C:
			switch free := a.spare(); {
			case *turn && !free:
				if all(syscall.SIGSTOP) == nil {
					a.clips.turn.Unlock()
					*turn = false
				}
			case !*turn && free && a.clips.turn.TryLock():
				*turn = true
				_ = all(syscall.SIGCONT)
			case *turn:
				if worked += cleanLook; worked > most {
					late = true
					_ = cmd.Cancel()
				}
			}
			said(p, !*turn)
		}
	}
	err = cmd.Wait()
	switch {
	case late:
		return i18n.Err("it_took_too_long")
	case err != nil:
		return fmt.Errorf("%w: %.300s", err, strings.TrimSpace(wrong.String()))
	}
	return nil
}

// CleanApart is the other side of it: openregia clean, and openregia tape.
func CleanApart(ctx context.Context, in io.Reader, out io.Writer) error {
	return otherSide(ctx, in, out, clean.Run)
}

func MendApart(ctx context.Context, in io.Reader, out io.Writer) error {
	return otherSide(ctx, in, out, clean.Mend)
}

func otherSide[J, R any](ctx context.Context, in io.Reader, out io.Writer, work func(context.Context, J, func(float64)) (R, error)) error {
	var j J
	if err := json.NewDecoder(in).Decode(&j); err != nil {
		return err
	}
	last := -1.0
	rep, err := work(ctx, j, func(p float64) {
		if p >= last+0.002 {
			last = p
			fmt.Fprintf(out, "%.3f\n", p)
		}
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(rep)
}

// unzipVoices takes out of the archive of a show the voices one by one.
func (a *App) unzipVoices(l *model.LiveSession, dir string) (list []string, err error) {
	file, done, err := a.near(l, l.VoicesPath)
	if err != nil {
		return nil, err
	}
	defer done()
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	for i, f := range z.File {
		if !audio.IsAudio(f.Name) || int64(f.UncompressedSize64) > l.VoicesSize*2 {
			continue
		}
		to := filepath.Join(dir, "voice-"+strconv.Itoa(i)+strings.ToLower(filepath.Ext(f.Name)))
		if err := unzip(f, to); err != nil {
			return nil, err
		}
		list = append(list, to)
	}
	return list, nil
}

func unzip(f *zip.File, to string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)))
	return errors.Join(err, out.Close())
}

// UseClean chooses between the recording and its cleaned copy: for the podcasts, the short videos, the downloads.
func (a *App) UseClean(l *model.LiveSession, use bool) error {
	if use && l.CleanPath == "" {
		return i18n.Err("there_is_no_cleaned_copy")
	}
	if l.CleanUsed == use {
		return nil
	}
	if s := a.EditOf(l.ID).Status; s == "waiting" || s == "working" {
		return i18n.Err("wait_until_the_file_is_ready")
	}
	if err := a.DB.Model(l).Update("clean_used", use).Error; err != nil {
		return err
	}
	a.editAgain(l)
	return nil
}

// ForgetClean deletes the cleaned copy of a recording, or stops making it.
func (a *App) ForgetClean(st *model.Station, l *model.LiveSession) error {
	if l.CleanPath == "" && l.CleanState == "" {
		return nil
	}
	old, used := l.CleanPath, l.CleanUsed && l.CleanPath != ""
	if err := a.DB.Model(l).Updates(map[string]any{"clean_path": "", "clean_size": 0, "clean_way": "", "clean_state": "", "clean_error": "", "clean_used": false}).Error; err != nil {
		return err
	}
	a.stopCleaning(l.ID)
	if old != "" {
		d, err := a.Driver(st.RecordingsStorageID)
		if err != nil {
			return err
		}
		if err := d.Delete(old); err != nil {
			return err
		}
	}
	if used {
		a.editAgain(l)
	}
	return nil
}
