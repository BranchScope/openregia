package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/model"
)

// leftover is what a show leaves behind: its recording, its video, the voices one by one. It goes to the storage of the
// recordings, which may be on the internet and not answer, or take an hour. Until it has arrived the file waits here, on this disk,
// also through a restart.
type leftover struct {
	Station uint   `json:"station"`
	Session uint   `json:"session"`
	Kind    string `json:"kind"` // recording, video, voices
	To      string `json:"to"`
}

// leaving are the ones on their way.
type leaving struct {
	sync.Mutex
	now    map[leftover]bool
	failed map[leftover]time.Time // since when
}

// stuck counts those the storage has not wanted for a few minutes. One that is taking a long time to go up is fine.
func (l *leaving) stuck(now time.Time) (n int) {
	l.Lock()
	defer l.Unlock()
	for _, t := range l.failed {
		if now.Sub(t) > 5*time.Minute {
			n++
		}
	}
	return n
}

const waitingDir = "waiting"

// keep takes a file, and sends it to the storage. An error means that it could not even stay here.
func (a *App) keep(x leftover, file string) error {
	b, _ := json.Marshal(x)
	n := a.Path(waitingDir, fmt.Sprintf("%019d-%s", time.Now().UnixNano(), Token(4))) // the order of the names is the one of arrival
	err := errors.Join(os.MkdirAll(a.Path(waitingDir), 0o700), os.WriteFile(n+".json", b, 0o600))
	if err == nil {
		err = os.Rename(file, n+".file")
	}
	if err != nil { // a disk without room, perhaps: the storage may have some
		forget([]string{n})
		return errors.Join(err, a.put(x, file))
	}
	if a.behind() {
		return nil
	}
	if _, err := a.send(x); err != nil {
		slog.Warn("the storage of the recordings does not answer: they wait here", "station", x.Station, "kind", x.Kind, "err", err)
	}
	return nil
}

// send takes one thing to the storage, and tells whether it has left. If more than one version of it is waiting, the last one is
// the good one.
func (a *App) send(x leftover) (left bool, err error) {
	a.leaving.Lock()
	if a.leaving.now[x] { // sendWaiting comes back for the new one
		a.leaving.Unlock()
		return false, nil
	}
	if a.leaving.now == nil {
		a.leaving.now, a.leaving.failed = map[leftover]bool{}, map[leftover]time.Time{}
	}
	a.leaving.now[x] = true
	a.leaving.Unlock()
	defer func() {
		a.leaving.Lock()
		delete(a.leaving.now, x)
		if err == nil {
			delete(a.leaving.failed, x)
		} else if a.leaving.failed[x].IsZero() {
			a.leaving.failed[x] = time.Now()
		}
		a.leaving.Unlock()
	}()
	list := a.waiting()[x]
	if len(list) == 0 {
		return false, nil
	}
	var here int64
	if err := a.DB.Model(&model.LiveSession{}).Where("id = ? AND station_id = ?", x.Session, x.Station).Count(&here).Error; err != nil {
		return false, err
	}
	if here > 0 { // otherwise somebody has deleted the show
		if err := a.put(x, list[len(list)-1]+".file"); err != nil {
			return false, err
		}
	}
	forget(list)
	return true, nil
}

func (a *App) put(x leftover, file string) error {
	fi, err := os.Stat(file)
	if err != nil {
		return err
	}
	st := a.Engine(x.Station).Station()
	d, err := a.Driver(st.RecordingsStorageID)
	if err != nil {
		return err
	}
	if err := d.Put(x.To, file); err != nil {
		return err
	}
	var l model.LiveSession
	if err := a.DB.First(&l, x.Session).Error; errors.Is(err, gorm.ErrRecordNotFound) { // somebody has deleted the show while this was going up
		return d.Delete(x.To)
	} else if err != nil {
		return err
	}
	first := l.RecordingPath == ""
	if err := a.DB.Model(&l).Updates(map[string]any{x.Kind + "_path": x.To, x.Kind + "_size": fi.Size()}).Error; err != nil {
		return err
	}
	a.Bus.Publish(x.Station, "live", nil, false)
	if x.Kind != "video" && a.cleanArrived(&st, &l, x.Kind, first) {
		return nil
	}
	if x.Kind == "recording" && first {
		a.recorded(&l)
	}
	return nil
}

// recorded does what the station wants to happen with a new recording.
func (a *App) recorded(l *model.LiveSession) {
	a.publishLive(l)
	a.automate(l.StationID, "recording", nil, l)
}

// waiting are the files that have not arrived yet: their names without the ending, from the oldest.
func (a *App) waiting() map[leftover][]string {
	out := map[leftover][]string{}
	l, _ := os.ReadDir(a.Path(waitingDir))
	for _, f := range l {
		n, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok {
			continue
		}
		n = a.Path(waitingDir, n)
		var x leftover
		b, err := os.ReadFile(n + ".json")
		if err != nil || json.Unmarshal(b, &x) != nil {
			continue
		}
		if _, err := os.Stat(n + ".file"); err == nil {
			out[x] = append(out[x], n)
		} else if fi, err := f.Info(); err == nil && time.Since(fi.ModTime()) > time.Hour { // cut by a sudden stop
			forget([]string{n})
		}
	}
	return out
}

// waits tells whether something of a show has not arrived yet.
func (a *App) waits(session uint, kind string) bool {
	for x := range a.waiting() {
		if x.Session == session && x.Kind == kind {
			return true
		}
	}
	return false
}

func forget(names []string) {
	for _, n := range names {
		_ = errors.Join(os.Remove(n+".file"), os.Remove(n+".json"))
	}
}

// sendWaiting tries again.
func (a *App) sendWaiting() {
	if a.behind() { // a show that the database does not know yet looks like one that was deleted
		return
	}
	list := a.waiting()
	order := slices.SortedFunc(maps.Keys(list), func(x, y leftover) int { return strings.Compare(list[x][0], list[y][0]) })
	closed := map[uint]bool{} // the stations whose storage still does not answer
	for _, x := range order {
		if closed[x.Station] {
			continue
		}
		left, err := a.send(x)
		if err != nil {
			closed[x.Station] = true
		} else if left {
			slog.Info("what was waiting for the storage has left", "station", x.Station, "file", filepath.Base(x.To))
		}
	}
}
