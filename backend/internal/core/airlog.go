package core

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"gorm.io/gorm"

	"openregia/internal/audio"
	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/storage"
	"openregia/internal/stream"
)

// The record of everything that goes on air: a file an hour, written here and then sent to the storage that the station chose. In
// each file the sound is always where the clock says: what is missing is silence, and it is written down as a hole.

const (
	airFolder  = "on-air"                // in the storage
	airRoom    = 2 << 30                 // bytes left on the disk: below this the music needs them more
	airHole    = 1500 * time.Millisecond // less than this is the server catching its breath
	airWait    = 3 * time.Second         // a hole is one when what is missing has not come by then
	airSilence = time.Minute             // without sound for longer, the file ends
	AirPiece   = 3 * time.Hour           // the longest piece one can take away
)

// What the record is doing.
const (
	AirOn      = "on"
	AirWaiting = "waiting" // there is no sound
	AirFull    = "full"    // the disk is
	AirFailing = "failing"
)

type tape struct {
	e    *Engine
	quit chan struct{}
	done chan struct{}

	conf    model.AirLog
	part    *model.AirPart
	in      io.WriteCloser
	wait    func() error
	n       int64     // samples written in this file
	hz      stream.Hz // how many a second come
	stocked stream.Hz // the same, in what was left before an update
	turn    time.Time // when the next file begins
	till    time.Time // nothing before this is missing
	held    []byte    // what came after a hole, while it may still not be one
	since   time.Time // the first of it
	again   time.Time // after something went wrong, when to try once more
	ending  sync.WaitGroup
}

// tendAir starts and stops the record as the station wants. Only the loop of the station calls it.
func (e *Engine) tendAir() {
	on := e.Current().AirLog.On && e.Current().IsEnabled && !e.app.Passive() && !e.app.Cfg.DisableEngines
	if t := e.air; t != nil && !on {
		e.stopAir()
	} else if t == nil && on {
		t = &tape{e: e, quit: make(chan struct{}), done: make(chan struct{})}
		e.air = t
		go e.safely(t.run)
	}
}

func (e *Engine) stopAir() {
	if t := e.air; t != nil {
		close(t.quit)
		<-t.done
		e.air = nil
		e.recording.Store("")
	}
}

func (t *tape) run() {
	defer close(t.done)
	t.e.recording.Store(AirWaiting)
	t.till = t.e.app.closeAir(t.e.id)
	stock := t.stock()
	if stock != nil {
		defer stock.Close()
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var r *stream.Reading
	var pos int64
	for n := 0; ; {
		if r == nil {
			if m := t.e.master(); m != nil {
				r = m.Read(pos)
				if hz := m.Hz(); hz != t.hz { // a file has one rate
					t.flush()
					t.end()
					t.hz = hz
				}
			}
		}
		var next *stream.Reading // nothing to read: only the clock goes on
		if next = r; next == nil {
			next = new(stream.Reading)
		}
		pcm, at, end, ok := next.Next(tick.C, t.quit)
		select {
		case <-t.quit:
			if r != nil {
				r.Stop()
			}
			t.end()
			t.ending.Wait()
			return
		default:
		}
		switch {
		case !ok: // the disk stood still for too long: what came meanwhile is still set aside
			r.Stop()
			r = nil
		case pcm != nil:
			pos = end
			if stock != nil {
				if t.stocked == t.hz {
					t.fill(stock, at.Add(-t.hz.Time(int64(len(pcm)/4))))
				}
				stock.Close()
				stock = nil
			}
			t.take(pcm, at)
		default:
			if n++; n%10 == 0 {
				t.look()
			}
		}
	}
}

// look checks now and then that things are still as they were.
func (t *tape) look() {
	switch {
	case t.part == nil:
		if t.e.recording.Load() == AirOn {
			t.e.recording.Store(AirWaiting)
		}
	case time.Since(t.now()) > airSilence:
		t.flush()
		t.end()
		t.e.recording.Store(AirWaiting)
	case t.conf != airConf(t.e.Current()) || t.e.app.tight(t.part.StorageID):
		t.end()
	default:
		t.e.app.DB.Model(t.part).Select("ends").Updates(&model.AirPart{Ends: t.now()})
	}
}

// airConf is what a file depends on.
func airConf(st *model.Station) model.AirLog {
	c := st.AirLog
	c.Days, c.StorageID = 0, cmp.Or(c.StorageID, st.RecordingsStorageID)
	return c
}

// now is the moment that the file has got to.
func (t *tape) now() time.Time { return t.part.Begins.Add(t.hz.Time(t.n)) }

// take gets some sound, and when it ended.
func (t *tape) take(pcm []byte, at time.Time) {
	begins := at.Add(-t.hz.Time(int64(len(pcm) / 4)))
	if t.part == nil {
		if time.Now().Before(t.again) {
			return
		}
		if skip := t.hz.Of(t.till.Sub(begins).Seconds()); skip > 0 && skip < t.hz.Of(60) {
			if skip >= int64(len(pcm)/4) {
				return
			}
			pcm, begins = pcm[skip*4:], t.till
		}
		if !t.open(begins) {
			return
		}
	}
	gap := begins.Sub(t.now()) - t.hz.Time(int64(len(t.held)/4))
	switch {
	case gap > airSilence:
		t.flush()
		t.end()
		if t.open(begins) {
			t.write(pcm)
		}
		return
	case gap <= airHole:
		t.flush() // it was only late
		t.write(pcm)
		return
	case len(t.held) == 0:
		t.since = at
	}
	t.held = append(t.held, pcm...)
	if at.Sub(t.since) < airWait {
		return
	}
	from := t.now()
	t.part.Holes = append(t.part.Holes, model.AirHole{From: from, To: from.Add(gap)})
	t.e.app.DB.Model(t.part).Select("holes").Updates(t.part)
	held := t.held
	t.held = nil
	t.write(make([]byte, t.hz.Of(gap.Seconds())*4))
	t.write(held)
}

func (t *tape) flush() {
	if t.part != nil && len(t.held) > 0 {
		held := t.held
		t.held = nil
		t.write(held)
	}
}

func (t *tape) write(pcm []byte) {
	for len(pcm) > 0 && t.part != nil {
		left := t.hz.Of(t.turn.Sub(t.now()).Seconds()) * 4
		if left <= 0 {
			at := t.turn
			t.end()
			if !t.open(at) {
				return
			}
			continue
		}
		k := min(int64(len(pcm)), left)
		if _, err := t.in.Write(pcm[:k]); err != nil {
			slog.Error("the record of what goes on air stopped", "station", t.e.id, "err", err)
			t.end()
			t.again = time.Now().Add(5 * time.Second)
			t.e.recording.Store(AirFailing)
			return
		}
		t.n += k / 4
		t.e.recorded.Store(t.now().UnixMilli())
		pcm = pcm[k:]
	}
}

// open begins a file.
func (t *tape) open(at time.Time) bool {
	e := t.e
	t.conf, t.again = airConf(e.Current()), time.Now().Add(5*time.Second)
	p := &model.AirPart{StationID: e.id, Begins: at, Ends: at, StorageID: t.conf.StorageID, Open: true, Holes: []model.AirHole{}}
	if e.app.tight(p.StorageID) {
		if e.recording.Swap(AirFull) != AirFull {
			slog.Warn("the disk is nearly full: what goes on air is not recorded", "station", e.id)
		}
		return false
	}
	local := at.In(e.Loc())
	ext := ".mp3"
	if t.conf.Format == "opus" {
		ext = ".ogg"
	}
	err := errors.Join(os.MkdirAll(e.app.Path("air", utoa(e.id)), 0o700), insert(e.app, "air_parts", p, &p.ID, "station_id = ? AND begins = ?", e.id, at))
	if err == nil { // with its number: when the clocks go back the same hour comes twice
		p.File = e.app.Path("air", utoa(e.id), local.Format("2006-01-02_15-04-05")+"_"+utoa(p.ID)+ext)
		err = e.app.write(func(db *gorm.DB) error {
			return db.Model(&model.AirPart{}).Where("id = ?", p.ID).Update("file", p.File).Error
		})
	}
	if err == nil {
		t.in, t.wait, err = stream.ToFile(t.conf.Format, t.conf.Kbps, t.hz, p.File)
	}
	if err != nil {
		if p.ID > 0 {
			_ = e.app.write(func(db *gorm.DB) error { return db.Delete(&model.AirPart{}, p.ID).Error })
		}
		if e.recording.Swap(AirFailing) != AirFailing {
			slog.Error("what goes on air cannot be recorded", "station", e.id, "err", err)
		}
		return false
	}
	t.part, t.n, t.again = p, 0, time.Time{}
	t.turn = time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, local.Location())
	for t.turn = t.turn.Add(time.Hour); !t.turn.After(at); { // where the clocks go back, that hour comes twice
		t.turn = t.turn.Add(time.Hour)
	}
	e.recording.Store(AirOn)
	return true
}

// end closes the file, and lets it go to the storage.
func (t *tape) end() {
	p := t.part
	if p == nil {
		return
	}
	p.Ends, t.till = t.now(), t.now()
	t.part, t.held = nil, nil
	in, wait, a := t.in, t.wait, t.e.app
	t.ending.Go(func() {
		in.Close()
		if err := wait(); err != nil {
			slog.Warn("a file of what goes on air did not end well", "station", p.StationID, "err", err)
		}
		a.airEnded(p)
		go a.sendAir()
	})
}

func (a *App) airEnded(p *model.AirPart) {
	if fi, err := os.Stat(p.File); err == nil {
		p.Size = fi.Size()
	}
	if p.Size == 0 || p.Ends.Sub(p.Begins) < time.Second {
		os.Remove(p.File)
		_ = a.write(func(db *gorm.DB) error { return db.Delete(&model.AirPart{}, p.ID).Error })
		return
	}
	p.Open = false
	_ = a.write(func(db *gorm.DB) error {
		return db.Model(&model.AirPart{ID: p.ID}).Select("ends", "size", "open", "holes").Updates(p).Error
	})
}

// closeAir looks at the files that a sudden stop left open, and says where the record of a station has got to.
func (a *App) closeAir(station uint) (till time.Time) {
	var left []model.AirPart
	a.DB.Where("station_id = ? AND open", station).Order("id").Find(&left)
	for i := range left {
		p := &left[i]
		if inf, err := audio.Probe(p.File); err == nil && inf.Duration > 0 {
			p.Ends = p.Begins.Add(time.Duration(inf.Duration * float64(time.Second)))
		}
		a.airEnded(p)
	}
	var last model.AirPart
	a.DB.Where("station_id = ?", station).Order("ends DESC").Limit(1).Find(&last)
	return last.Ends
}

// stock is the sound that people heard while OpenRegia was away for an update: see comeback.go.
func (t *tape) stock() *os.File {
	c := t.e.away.Load()
	if c == nil || c.waking || t.till.Before(c.note.At) {
		return nil
	}
	f, err := os.Open(t.e.dir(meanwhileFile))
	if err != nil {
		return nil
	}
	if _, err := f.Seek((c.place(t.till)-c.note.Pos)*4, io.SeekStart); err != nil {
		f.Close()
		return nil
	}
	t.stocked = stream.Hz(c.note.Hz.Num())
	return f
}

// fill records the stock, up to where the sound begins again.
func (t *tape) fill(stock *os.File, to time.Time) {
	left := t.hz.Of(to.Sub(t.till).Seconds()) * 4
	b := make([]byte, t.hz.Of(1)*4)
	for at := t.till; left > 0; {
		k, err := io.ReadFull(stock, b[:min(left, int64(len(b)))])
		if k /= 4; k > 0 {
			at = at.Add(t.hz.Time(int64(k)))
			t.take(b[:k*4], at)
		}
		if left -= int64(k) * 4; err != nil {
			return
		}
	}
}

// ---------------------------------------------------------------- where the files are

// AirFree is how much room is left for the record of a station: on this server, where it is written, and in its storage if that is
// here too. here is false when it is somewhere else, and nobody knows.
func (a *App) AirFree(storageID uint) (free uint64, here bool) {
	dirs := []string{a.Cfg.DataDir}
	var l model.StorageLocation
	if here = a.DB.Limit(1).Find(&l, storageID).Error == nil && l.Adapter == "local"; here {
		dirs = append(dirs, l.Path)
	}
	free = math.MaxUint64
	for _, d := range dirs {
		if u, err := disk.Usage(d); err == nil {
			free = min(free, u.Free)
		}
	}
	return
}

func (a *App) tight(storageID uint) bool { free, _ := a.AirFree(storageID); return free < airRoom }

// sendAir takes the files that are ready to their storage. Those that cannot leave wait here.
func (a *App) sendAir() {
	defer caught("airlog")
	if !a.airSending.TryLock() {
		return
	}
	defer a.airSending.Unlock()
	var ready []model.AirPart
	a.DB.Where("path = '' AND NOT open").Order("id").Find(&ready)
	closed := map[uint]bool{}
	for _, p := range ready {
		if closed[p.StorageID] || a.ctx.Err() != nil {
			continue
		}
		if err := a.putAir(&p); err != nil {
			closed[p.StorageID] = true
			slog.Warn("the storage does not take what was recorded on air: it waits here", "station", p.StationID, "err", err)
		}
	}
}

func (a *App) putAir(p *model.AirPart) error {
	d, err := a.Driver(p.StorageID)
	if err != nil {
		return err
	}
	to := path.Join(airFolder, utoa(p.StationID), p.Begins.In(a.Engine(p.StationID).Loc()).Format(time.DateOnly), filepath.Base(p.File))
	if err := d.Put(to, p.File); err != nil {
		return err
	}
	if r := a.DB.Model(p).Update("path", to); r.Error != nil {
		return r.Error
	} else if r.RowsAffected == 0 { // the station was deleted meanwhile
		_ = d.Delete(to)
	}
	os.Remove(p.File)
	return nil
}

// AirFile is where a part can be read, on this server.
func (a *App) AirFile(p *model.AirPart) (string, error) {
	if p.Path == "" {
		return p.File, nil
	}
	d, err := a.Driver(p.StorageID)
	if err != nil {
		return "", err
	}
	return d.Local(p.Path)
}

// oldAir deletes what is older than each station wants.
func (a *App) oldAir(now time.Time) {
	for _, e := range a.Engines() {
		days := e.Current().AirLog.Days
		if days <= 0 {
			continue
		}
		var old []model.AirPart
		a.DB.Where("station_id = ? AND NOT open AND ends < ?", e.id, now.AddDate(0, 0, -days)).Order("id").Find(&old)
		a.DropAir(old)
	}
}

// DropAir deletes some files for good.
func (a *App) DropAir(parts []model.AirPart) {
	closed := map[uint]bool{}
	for _, p := range parts {
		if closed[p.StorageID] {
			continue
		}
		if p.Path != "" {
			d, err := a.Driver(p.StorageID)
			if err == nil {
				err = d.Delete(p.Path)
			}
			if err != nil && !storage.Missing(err) { // it stays in the list, and this comes back for it
				closed[p.StorageID] = true
				slog.Warn("an old file of what went on air cannot be deleted", "station", p.StationID, "err", err)
				continue
			}
		} else {
			os.Remove(p.File)
		}
		a.DB.Delete(&p)
	}
}

// ---------------------------------------------------------------- listening

// AirState is what the page shows about the record.
type AirState struct {
	State string     `json:"state"` // empty: it is off
	First *time.Time `json:"first"`
	Size  int64      `json:"size"`
	Late  int64      `json:"late"` // files that the storage has not taken yet, after an hour
}

func (e *Engine) AirState() (s AirState) {
	e.app.DB.Model(&model.AirPart{}).Where("station_id = ?", e.id).Select("min(begins) AS first, coalesce(sum(size), 0) AS size, count(*) FILTER (WHERE path = '' AND NOT open AND ends < ?) AS late", time.Now().Add(-time.Hour)).Scan(&s)
	s.State, _ = e.recording.Load().(string)
	return
}

// AirBetween gives the files with something of a time in them.
func (e *Engine) AirBetween(from, to time.Time) []model.AirPart {
	out := []model.AirPart{}
	e.app.DB.Where("station_id = ? AND (ends > ? OR open) AND begins < ?", e.id, from, to).Order("begins, id").Find(&out)
	for i := range out {
		if p, now := &out[i], time.UnixMilli(e.recorded.Load()); p.Open && now.After(p.Ends) { // it is written down every ten seconds
			p.Ends = now
		}
	}
	return slices.DeleteFunc(out, func(p model.AirPart) bool { return !p.Ends.After(from) })
}

// AirHoles says when nothing was recorded between two moments, as far as the files say.
func AirHoles(parts []model.AirPart, from, to time.Time) []model.AirHole {
	out := []model.AirHole{}
	add := func(a, b time.Time) {
		if a.Before(from) {
			a = from
		}
		if b.After(to) {
			b = to
		}
		if b.Sub(a) >= airHole {
			out = append(out, model.AirHole{From: a, To: b})
		}
	}
	till := from
	for _, p := range parts {
		add(till, p.Begins)
		for _, h := range p.Holes {
			add(h.From, h.To)
		}
		if p.Ends.After(till) {
			till = p.Ends
		}
	}
	add(till, to)
	return out
}

var errNoAir = i18n.Err("nothing_was_recorded_then")

// AirCut writes what went on air between two moments as an MP3. Where nothing was recorded there is silence.
func (e *Engine) AirCut(ctx context.Context, from, to time.Time, w io.Writer) error {
	parts := e.AirBetween(from, to)
	if len(parts) == 0 {
		return errNoAir
	}
	files := make([]string, len(parts)) // all of them first: silence in place of a file that cannot be read would pass for the record
	for i := range parts {
		var err error
		if files[i], err = e.app.AirFile(&parts[i]); err != nil {
			return i18n.Err("the_storage_cant_be_reached_error", "error", Explain(err))
		}
	}
	hz := e.hz()
	in, out, err := stream.Encode(audio.Behind(ctx), "mp3", 128, hz)
	if err != nil {
		return err
	}
	go func() {
		defer caught("airlog")
		defer in.Close()
		at := from
		quiet := func(until time.Time) error {
			n, err := io.Copy(in, io.LimitReader(silence{}, hz.Of(until.Sub(at).Seconds())*4))
			at = at.Add(hz.Time(n / 4))
			return err
		}
		for i := range parts {
			p := &parts[i]
			if quiet(p.Begins) != nil {
				return
			}
			end := p.Ends
			if end.After(to) || p.Open {
				end = to
			}
			if !end.After(at) {
				continue
			}
			n, err := audio.Play(audio.Behind(ctx), files[i], hz.Num(), at.Sub(p.Begins).Seconds(), end.Sub(at).Seconds(), in)
			if at = at.Add(hz.Time(n / 4)); err != nil {
				return
			}
		}
		_ = quiet(to)
	}()
	_, err = io.Copy(w, out)
	return errors.Join(err, out.Close())
}

// silence never ends.
type silence struct{}

func (silence) Read(b []byte) (int, error) { clear(b); return len(b), nil }

// AirClock reads a moment of a day, in the time of the station.
func (e *Engine) AirClock(day, clock string) (time.Time, error) {
	if strings.Count(clock, ":") == 1 {
		clock += ":00"
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", day+" "+clock, e.Loc())
	if err != nil {
		return t, i18n.Err("write_the_time_like_this")
	}
	return t, nil
}
