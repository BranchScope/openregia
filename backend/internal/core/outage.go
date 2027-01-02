package core

import (
	"context"
	"database/sql/driver"
	"errors"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The database may go away for a while: an update of it, a disk that stands still, somebody who stops the wrong container. Who
// listens must not notice. The next tracks are already in memory (see spares.go), and what there is to write waits here, in order,
// until the database is back.

const (
	dbSlow   = 8 * time.Second // a question without an answer for this long: is the database still there?
	dbAnswer = 3 * time.Second // how long it has to say so
)

var errAway = errors.New("the database does not answer")

const closing = "57P" // how the codes of a database that is closing, or opening, begin

// setAside are the numbers kept for the rows that are born while the database is away: whoever needs the number does not wait,
// and no row is written twice.
var setAside = map[string]int{"song_histories": 1000, "listeners": 10000, "live_sessions": 20, "air_parts": 50}

type outage struct {
	at   *pgx.ConnConfig // to ask whether it is there, on a connection of its own
	ctx  context.Context // nil: nobody looks after it, as in the commands
	db   *gorm.DB
	back func(since time.Time)

	away             atomic.Bool // nobody even tries to connect
	asking, settling sync.Mutex

	mu      sync.Mutex
	since   time.Time
	wires   map[*wire]struct{}
	late    []func(*gorm.DB) error
	numbers map[string][]uint
}

// wire is a connection that knows when something was asked that has had no answer yet.
type wire struct {
	net.Conn
	o     *outage
	asked atomic.Int64
}

func (w *wire) Write(b []byte) (int, error) {
	w.asked.CompareAndSwap(0, time.Now().UnixNano())
	return w.Conn.Write(b)
}

func (w *wire) Read(b []byte) (int, error) {
	n, err := w.Conn.Read(b)
	if n > 0 {
		w.asked.Store(0)
	}
	return n, err
}

func (w *wire) Close() error {
	w.o.mu.Lock()
	delete(w.o.wires, w)
	w.o.mu.Unlock()
	return w.Conn.Close()
}

// door is where all the connections to the database begin.
type door struct {
	driver.Connector
	o *outage
}

func (d door) Connect(ctx context.Context) (driver.Conn, error) {
	if d.o.away.Load() {
		return nil, errAway
	}
	c, err := d.Connector.Connect(ctx)
	if err != nil && ctx.Err() == nil {
		d.o.lost(err)
	}
	return c, err
}

func newOutage(at *pgx.ConnConfig) *outage {
	o := &outage{at: at.Copy(), wires: map[*wire]struct{}{}, numbers: map[string][]uint{}}
	dial := at.DialFunc
	at.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		w := &wire{Conn: c, o: o}
		o.mu.Lock()
		o.wires[w] = struct{}{}
		o.mu.Unlock()
		return w, nil
	}
	return o
}

// watch begins to look after the database. back is called every time it has come back, and has been told everything.
func (o *outage) watch(ctx context.Context, db *gorm.DB, back func(since time.Time)) {
	o.ctx, o.db, o.back = ctx, db, back
	o.reserve()
	go func() {
		t := time.NewTicker(dbSlow / 3)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				if o.stuck(now) {
					o.lost(errors.New("a question has had no answer"))
				}
			}
		}
	}()
}

func (o *outage) stuck(now time.Time) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for w := range o.wires {
		if at := w.asked.Load(); at != 0 && now.Sub(time.Unix(0, at)) > dbSlow {
			return true
		}
	}
	return false
}

func (o *outage) there() error {
	ctx, cancel := context.WithTimeout(o.ctx, dbAnswer)
	defer cancel()
	c, err := pgx.ConnectConfig(ctx, o.at)
	if said := (*pgconn.PgError)(nil); errors.As(err, &said) && !strings.HasPrefix(said.Code, closing) {
		return nil // it is there, and only takes nobody else: who knocks hears why
	}
	if err != nil {
		return err
	}
	defer c.Close(ctx)
	_, err = c.Exec(ctx, "SELECT 1")
	return err
}

// lost is for who got no answer. When it returns, away says whether the database is still there.
func (o *outage) lost(why error) {
	if o == nil || o.ctx == nil || o.ctx.Err() != nil || !o.asking.TryLock() {
		return
	}
	defer o.asking.Unlock()
	if o.away.Load() {
		return
	}
	err := o.there()
	if err == nil {
		return
	}
	o.mu.Lock()
	o.away.Store(true)
	if o.since.IsZero() {
		o.since = time.Now()
	}
	wires := slices.Collect(maps.Keys(o.wires))
	o.mu.Unlock()
	slog.Error("the database does not answer: the music goes on from memory", "err", why)
	if said := (*pgconn.PgError)(nil); !errors.As(err, &said) { // otherwise it is closing, and finishes with who is inside
		for _, w := range wires { // who is waiting there would wait for ever
			w.Conn.Close()
		}
	}
	go func() {
		for o.there() != nil {
			select {
			case <-o.ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
		o.away.Store(false)
		o.settle()
	}()
}

// settle writes down what was waiting.
func (o *outage) settle() {
	o.settling.Lock()
	defer o.settling.Unlock()
	for n, tries := 0, 0; o.ctx.Err() == nil; {
		o.mu.Lock()
		if o.away.Load() {
			o.mu.Unlock()
			return
		}
		if len(o.late) == 0 {
			since := o.since
			o.since = time.Time{}
			o.mu.Unlock()
			if !since.IsZero() {
				slog.Info("the database is back", "after", time.Since(since).Round(time.Second), "written", n)
				o.reserve()
				o.back(since)
			}
			return
		}
		f := o.late[0]
		o.mu.Unlock()
		err := o.db.Transaction(f)
		if unreachable(err) && tries < 5 {
			tries++
			if o.lost(err); !o.away.Load() {
				time.Sleep(time.Second)
			}
			continue
		}
		if err != nil {
			slog.Error("something that was waiting for the database could not be written", "err", err)
		}
		n, tries = n+1, 0
		o.mu.Lock()
		o.late = o.late[1:]
		o.mu.Unlock()
	}
}

func (o *outage) reserve() {
	for table, want := range setAside {
		o.mu.Lock()
		n := want - len(o.numbers[table])
		o.mu.Unlock()
		var more []uint
		if n*2 > want && o.db.Raw(`SELECT nextval(pg_get_serial_sequence(?, 'id')) FROM generate_series(1, ?)`, table, n).Scan(&more).Error == nil {
			o.mu.Lock()
			o.numbers[table] = append(o.numbers[table], more...)
			o.mu.Unlock()
		}
	}
}

func (o *outage) number(table string) (n uint) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if l := o.numbers[table]; len(l) > 0 {
		n, o.numbers[table] = l[0], l[1:]
	}
	return n
}

// unreachable tells an error of somebody who got no answer from one of somebody who got a no.
func unreachable(err error) bool {
	var connecting *pgconn.ConnectError
	var said *pgconn.PgError
	switch {
	case err == nil, errors.Is(err, context.Canceled):
		return false
	case errors.As(err, &connecting):
		return true
	case errors.As(err, &said):
		return strings.HasPrefix(said.Code, closing)
	}
	return !slices.ContainsFunc([]error{gorm.ErrRecordNotFound, gorm.ErrDuplicatedKey, gorm.ErrForeignKeyViolated, gorm.ErrCheckConstraintViolated, gorm.ErrMissingWhereClause},
		func(no error) bool { return errors.Is(err, no) })
}

// DatabaseAway tells that the database is not there.
func (a *App) DatabaseAway() bool { return a.gap != nil && a.gap.away.Load() }

// behind tells that the database does not know everything yet: it is away, or has just come back.
func (a *App) behind() bool {
	if a.gap == nil {
		return false
	}
	a.gap.mu.Lock()
	defer a.gap.mu.Unlock()
	return a.gap.away.Load() || len(a.gap.late) > 0
}

// write does something in the database, now or when it is back. f may run twice: the second time nothing changes. An error is a no
// of the database.
func (a *App) write(f func(db *gorm.DB) error) error {
	o := a.gap
	if o == nil || o.ctx == nil {
		return f(a.DB)
	}
	wait := func(always bool) bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		if always = always || o.away.Load() || len(o.late) > 0; always {
			o.late = append(o.late, f)
		}
		return always
	}
	if wait(false) {
		return nil
	}
	err := f(a.DB)
	if !unreachable(err) {
		return err
	}
	wait(true)
	if o.lost(err); !o.away.Load() {
		go o.settle()
	}
	return nil
}

// insert writes a new row, now or when the database is back: its number is there at once. same finds the row itself, in case the
// database went away after having written it and before saying so.
func insert[T any](a *App, table string, row *T, id *uint, same string, args ...any) error {
	if !a.behind() {
		err := a.DB.Create(row).Error
		if !unreachable(err) || a.gap == nil || a.gap.ctx == nil {
			return err
		}
		a.gap.lost(err)
	}
	if *id = a.gap.number(table); *id == 0 {
		return errAway
	}
	late, n := *row, *id
	return a.write(func(db *gorm.DB) error {
		if err := db.Where(same, args...).Where("id <> ?", n).Delete(new(T)).Error; err != nil {
			return err
		}
		return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&late).Error
	})
}

// lastOf reads something of a station or, while the database is away, gives what was there the last time.
func lastOf[T any](a *App, station uint, of func(*Engine) *kept[[]T], read func() ([]T, error)) []T {
	a.emu.RLock()
	e := a.engines[station]
	a.emu.RUnlock()
	if e == nil { // deleted a moment ago
		l, _ := read()
		return l
	}
	return of(e).get(0, read)
}

// caughtUp puts in order what depends on the database, after it was away.
func (a *App) caughtUp(since time.Time) {
	for h := since.UTC().Truncate(time.Hour); h.Before(time.Now()); h = h.Add(time.Hour) {
		a.uniques(h)
	}
	for _, e := range a.Engines() {
		e.SongsChanged()
		e.MarkDirty()
	}
}
