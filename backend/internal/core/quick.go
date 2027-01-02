package core

import (
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"openregia/internal/video"
)

// The pieces of the video change every second, and are gone within a minute. They stay in memory, as
// long as there is room: the disk of a rented server may stop for a few seconds, whoever is writing on it waits, and the sound
// waits with them.

const quickRoot = "/dev/shm"

type quick struct {
	mu    sync.Mutex
	dir   string // empty: everything stays on the disk
	room  int64
	taken map[string]int64 // bytes set aside for a folder, by its name on the disk
}

// open looks at how much room there is, and forgets what was there before.
func (q *quick) open(root, data string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var fs syscall.Statfs_t
	const tmpfs = 0x01021994
	if syscall.Statfs(root, &fs) != nil || int64(fs.Type) != tmpfs {
		return
	}
	dir := filepath.Join(root, quickName(data))
	if os.RemoveAll(dir) != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	q.dir, q.room = dir, int64(fs.Blocks)*int64(fs.Bsize)/5*4
	if m := totalMemory(); m > 0 {
		q.room = min(q.room, m/8)
	}
}

// quickName is the folder of this copy of OpenRegia: there can be others in the same memory.
func quickName(data string) string {
	h := fnv.New32a()
	_, _ = io.WriteString(h, data)
	return "openregia-" + strconv.FormatUint(uint64(h.Sum32()), 36)
}

// at is where a folder is now. disk is where it would be without memory.
func (q *quick) at(disk string) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.where(disk)
}

func (q *quick) where(disk string) string { // with q.mu held
	if q.taken[disk] == 0 {
		return disk
	}
	return filepath.Join(q.dir, strings.ReplaceAll(strings.Trim(filepath.ToSlash(disk), "/"), "/", "-"))
}

// take asks for room for a folder, and tells where it goes. A folder that is already in memory stays there, if it still fits.
func (q *quick) take(disk string, need int64) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	was := q.taken[disk]
	if need == was {
		return q.where(disk)
	}
	left := q.room + was
	for _, n := range q.taken {
		left -= n
	}
	old := q.where(disk)
	delete(q.taken, disk)
	if q.dir != "" && need > 0 && need <= left {
		if q.taken == nil {
			q.taken = map[string]int64{}
		}
		q.taken[disk] = need
	}
	now := q.where(disk)
	if now != old {
		_ = os.RemoveAll(old)
	}
	return now
}

// free gives back the room of everything under a folder.
func (q *quick) free(disk string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for d := range q.taken {
		if d == disk || strings.HasPrefix(d, disk+string(filepath.Separator)) {
			_ = os.RemoveAll(q.where(d))
			delete(q.taken, d)
		}
	}
}

// VideoDir is where the video of the public page is, CallsVideoDir the one of the calls.
func (e *Engine) VideoDir() string      { return e.app.quick.at(e.dir("video")) }
func (e *Engine) CallsVideoDir() string { return e.app.quick.at(e.dir("calls")) }

// quickVideo finds a place for the pieces of a video: twenty seconds of them, and before an update those of the next 45 too.
func (e *Engine) quickVideo(name string, q video.Quality) string {
	return e.app.quick.take(e.dir(name), int64(q.Video+q.Audio+100)*125*70*5/4)
}

// readAhead reads a track before its time: when it plays, it does not need the disk any more.
func readAhead(file string) {
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = io.CopyN(io.Discard, f, 64<<20) // most of a DJ set of an hour: the rest is read while it plays
}
