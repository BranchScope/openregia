package core

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"openregia/internal/model"
)

// cable goes between the program and its database, and can be cut or get stuck.
type cable struct {
	to         string
	cut, stuck atomic.Bool
}

func (c *cable) carry(from, to net.Conn) {
	defer from.Close()
	defer to.Close()
	b := make([]byte, 64<<10)
	for {
		_ = from.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		n, err := from.Read(b)
		for c.stuck.Load() {
			time.Sleep(10 * time.Millisecond)
		}
		if slow, ok := err.(net.Error); c.cut.Load() || err != nil && !(ok && slow.Timeout()) {
			return
		}
		if _, err := to.Write(b[:n]); err != nil {
			return
		}
	}
}

// through puts the cable in front of the database of the tests.
func through(t *testing.T) *cable {
	at, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil || at.Host == "" {
		t.Skip("no TEST_DATABASE_URL")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	c := &cable{to: at.Host}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", c.to)
			if err != nil || c.cut.Load() {
				in.Close()
				continue
			}
			go c.carry(in, out)
			go c.carry(out, in)
		}
	}()
	at.Host = l.Addr().String()
	t.Setenv("TEST_DATABASE_URL", at.String())
	return c
}

func until(t *testing.T, what string, most time.Duration, f func() bool) {
	t.Helper()
	for end := time.Now().Add(most); !f(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited too long: " + what)
		}
	}
}

func TestTheDatabaseGoesAway(t *testing.T) {
	for _, how := range []string{"cut", "stuck"} {
		t.Run(how, func(t *testing.T) {
			c := through(t)
			a, e := trial(t)
			ms := e.music(t, 60, 200)
			p := &model.Playlist{StationID: e.id, Name: "Songs", Type: model.PlaylistDefault, Source: model.SourceSongs, Order: model.OrderShuffle, IsEnabled: true, Weight: 1}
			if err := a.DB.Create(p).Error; err != nil {
				t.Fatal(err)
			}
			var in []model.PlaylistMedia
			for i, m := range ms {
				in = append(in, model.PlaylistMedia{PlaylistID: p.ID, MediaID: m.ID, Position: i, ShufflePos: i * 7919 % 1000, Pending: true})
				var l model.StorageLocation
				a.DB.First(&l, m.StorageID)
				f := filepath.Join(l.Path, m.Path)
				_ = os.MkdirAll(filepath.Dir(f), 0o755)
				_ = os.WriteFile(f, []byte("x"), 0o644)
			}
			a.DB.Create(&in)
			pending := func() (n int64) {
				a.DB.Model(&model.PlaylistMedia{}).Where("playlist_id = ? AND pending", p.ID).Count(&n)
				return
			}
			e.locked(e.fill)
			before := pending()
			e.lookAhead()
			if n := len(e.spares); n < 17 || n > 25 {
				t.Fatalf("%d spare tracks for an hour", n)
			}
			if pending() != before {
				t.Error("looking ahead took tracks from the playlist")
			}

			var heard []string
			qid := regexp.MustCompile(`openregia_qid="(\d+)".*title="([^"]+)"`)
			play := func() {
				t.Helper()
				began := time.Now()
				m := qid.FindStringSubmatch(e.next())
				if m == nil {
					t.Fatalf("nothing to play after %s", time.Since(began))
				}
				if time.Since(began) > 20*time.Second {
					t.Errorf("the next track took %s", time.Since(began))
				}
				e.locked(func() {
					if e.now != nil {
						e.now.StartedAt = e.now.StartedAt.Add(-time.Minute) // it has lasted a while
					}
				})
				e.feedback([]byte(`{"openregia_qid":"` + m[1] + `"}`))
				heard = append(heard, m[2])
			}
			play()
			play()
			c.cut.Store(how == "cut")
			c.stuck.Store(how == "stuck")
			for range 30 {
				play()
			}
			if !a.DatabaseAway() {
				t.Error("nobody noticed")
			}
			l := &model.Listener{StationID: e.id, Hash: "h", StartedAt: time.Now()}
			if err := insert(a, "listeners", l, &l.ID, "hash = ?", "h"); err != nil || l.ID == 0 {
				t.Error("a listener has no number", err)
			}
			c.cut.Store(false)
			c.stuck.Store(false)
			until(t, "the database is back", 20*time.Second, func() bool { return !a.behind() })
			play()

			var hs []model.SongHistory
			a.DB.Where("station_id = ?", e.id).Order("started_at").Find(&hs)
			var written []string
			ids := map[uint]bool{}
			for i, h := range hs {
				written, ids[h.ID] = append(written, h.Title), true
				if h.EndedAt == nil && i < len(hs)-1 {
					t.Errorf("%s has no end", h.Title)
				}
			}
			if !slices.Equal(written, heard) || len(ids) != len(heard) {
				t.Errorf("heard   %q\nwritten %q", heard, written)
			}
			for i, x := range heard {
				if slices.Contains(heard[max(0, i-15):i], x) {
					t.Errorf("%s came back too soon", x)
				}
			}
			var queue []model.QueueItem
			a.DB.Where("station_id = ?", e.id).Find(&queue)
			for _, q := range queue {
				if slices.Contains(heard[3:len(heard)-1], q.Title) && !q.Sent && len(heard) < 60 {
					t.Errorf("%s has played and is still in the queue", q.Title)
				}
			}
			var twice int64
			a.DB.Model(&model.Listener{}).Where("hash = 'h'").Count(&twice)
			if twice != 1 {
				t.Errorf("%d listeners instead of one", twice)
			}
		})
	}
}

func TestNextSpare(t *testing.T) {
	now := time.Now()
	e := &Engine{app: &App{appState: &appState{}}, sent: map[uint]model.QueueItem{}}
	e.st.Store(&model.Station{})
	add := func(id uint, at time.Duration, q model.QueueItem) {
		q.Title, q.MediaID, q.PlayAt = "m"+utoa(id), &id, now.Add(at)
		e.spares = append(e.spares, spare{q: q, m: &model.Media{ID: id}})
	}
	add(1, -20*time.Minute, model.QueueItem{})                    // its time has gone
	add(2, -20*time.Minute, model.QueueItem{ID: 7, Manual: true}) // somebody wants it
	add(3, time.Minute, model.QueueItem{})                        // heard a moment ago
	add(4, time.Minute, model.QueueItem{IsJingle: true})          // heard too, but it is a jingle
	add(5, 2*time.Minute, model.QueueItem{})                      //
	add(6, -time.Hour, model.QueueItem{IsJingle: true})           // late
	add(7, 3*time.Minute, model.QueueItem{ID: 9, Manual: true})   // handed over already
	for i, m := range []uint{3, 4} {
		at := now.Add(-time.Duration(10-i) * time.Minute)
		e.sent[100+m] = model.QueueItem{ID: 100 + m, MediaID: &m, SentAt: &at}
	}
	e.sent[9] = model.QueueItem{ID: 9, SentAt: &now}
	n := uint(200)
	var got []string
	for range 7 {
		s := e.nextSpare()
		if s == nil {
			t.Fatal("nothing")
		}
		got = append(got, s.q.Title)
		at := now.Add(time.Duration(n) * time.Second)
		n++
		e.sent[n] = model.QueueItem{ID: n, MediaID: s.q.MediaID, SentAt: &at}
	}
	// Then the songs go around, from the one that nobody has heard for longest.
	if want := []string{"m2", "m4", "m5", "m1", "m7", "m3", "m2"}; !slices.Equal(got, want) {
		t.Errorf("%q instead of %q", got, want)
	}
	if e.spares = nil; e.nextSpare() != nil {
		t.Error("something out of nothing")
	}
}
