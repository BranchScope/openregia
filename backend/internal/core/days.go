package core

import (
	"context"
	"encoding/binary"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/model"
)

// A busy station has millions of listens in a year, and reading them all to draw a page took more than a minute. So a day that is over is
// put together once: who listened, from where, with what, and when. The statistics add up the days, and read the listens themselves only
// for what is left: today, or half a day. The numbers are the same, down to the person.

// Listened is a stretch of time, up to a day, with the listens it had.
type Listened struct {
	From, To time.Time
	Seconds  float64
	People   []uint64 // who listened, each once
	Parts    []ListenedPart
	Spans    []ListenedSpan
	open     []uint // the listens that were still going on when the day was put together, in the order they have in Spans
}

// ListenedPart are the listens from the same place with the same program.
type ListenedPart struct {
	Country, City, Client, OS, Device, Mount string
	Lat, Lon                                 int32 // tenths of a degree
	Began                                    int64 // listens that began in this stretch
	Carried                                  int64 // and those that had begun before
	Seconds                                  float64
	Who                                      []int32 // places in People
}

// ListenedSpan is one listen.
type ListenedSpan struct {
	Who     int32 // a place in People
	Began   bool  // in this stretch, not before
	At, End int64 // milliseconds since 1970. The end of one that goes on is now
}

// What a page needs of the days. Who listened always comes.
const (
	ListenedParts = 1 << iota
	ListenedSpans
)

const (
	dayFormat = 1                // of the three pieces: a day written in another way is made again
	daySettle = 15 * time.Minute // after midnight: who has just left is written down a moment later
	dayMost   = 40               // days read together
)

// listened reads the listens of a stretch of time.
func (a *App) listened(ctx context.Context, station uint, from, to time.Time) (*Listened, error) {
	d := &Listened{From: from, To: to}
	rows, err := a.DB.WithContext(ctx).Raw(`SELECT id, hashtextextended(hash, 0), (extract(epoch FROM started_at) * 1000000)::bigint, (extract(epoch FROM ended_at) * 1000000)::bigint, country, CASE WHEN city = '' THEN '' ELSE city || ', ' || country END, client, os, device, mount,
			coalesce(round(lat::numeric, 1) * 10, 0)::int, coalesce(round(lon::numeric, 1) * 10, 0)::int
		FROM listeners l WHERE station_id = ? AND device <> 'bot' AND `+ListenSpan("l")+` && tstzrange(?, ?)`, station, from, to).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct {
		country, city, client, os, device, mount string
		lat, lon                                 int32
	}
	type pair struct {
		part int
		who  int32
	}
	who, parts, met := map[uint64]int32{}, map[key]int{}, map[pair]bool{}
	now := time.Now().UnixMicro()
	first, last := from.UnixMicro(), to.UnixMicro()
	for rows.Next() {
		var id uint
		var hash, at int64
		var end *int64
		var k key
		if err := rows.Scan(&id, &hash, &at, &end, &k.country, &k.city, &k.client, &k.os, &k.device, &k.mount, &k.lat, &k.lon); err != nil {
			return nil, err
		}
		w, ok := who[uint64(hash)]
		if !ok {
			w = int32(len(d.People))
			who[uint64(hash)] = w
			d.People = append(d.People, uint64(hash))
		}
		i, ok := parts[k]
		if !ok {
			i = len(d.Parts)
			parts[k] = i
			d.Parts = append(d.Parts, ListenedPart{Country: k.country, City: k.city, Client: k.client, OS: k.os, Device: k.device, Mount: k.mount, Lat: k.lat, Lon: k.lon})
		}
		p := &d.Parts[i]
		if !met[pair{i, w}] {
			met[pair{i, w}] = true
			p.Who = append(p.Who, w)
		}
		s := ListenedSpan{Who: w, Began: at >= first, At: at / 1000}
		until := now
		if end == nil {
			d.open = append(d.open, id)
			s.End = math.MaxInt64
		} else {
			until = *end
			s.End = until / 1000
		}
		if s.Began {
			p.Began++
		} else {
			p.Carried++
		}
		long := float64(min(until, last)-max(at, first)) / 1e6
		p.Seconds += long
		d.Seconds += long
		d.Spans = append(d.Spans, s)
	}
	return d, rows.Err()
}

// pack writes a day for the database. People are kept as they are, and the rest as the distance from what comes before.
func (d *Listened) pack(station uint) *model.ListenerDay {
	m := &model.ListenerDay{StationID: station, Start: d.From, Stop: d.To, Seconds: d.Seconds, People: []byte{dayFormat}, Parts: []byte{dayFormat}, Spans: []byte{dayFormat}}
	for _, h := range d.People {
		m.People = binary.LittleEndian.AppendUint64(m.People, h)
	}
	b := binary.AppendUvarint(m.Parts, uint64(len(d.Parts)))
	for i := range d.Parts {
		p := &d.Parts[i]
		for _, s := range []string{p.Country, p.City, p.Client, p.OS, p.Device, p.Mount} {
			b = append(binary.AppendUvarint(b, uint64(len(s))), s...)
		}
		b = binary.AppendVarint(binary.AppendVarint(b, int64(p.Lat)), int64(p.Lon))
		b = binary.AppendUvarint(binary.AppendUvarint(b, uint64(p.Began)), uint64(p.Carried))
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(p.Seconds))
		b = binary.AppendUvarint(b, uint64(len(p.Who)))
		was := int32(0)
		for _, w := range slices.Sorted(slices.Values(p.Who)) {
			b, was = binary.AppendUvarint(b, uint64(w-was)), w
		}
	}
	m.Parts = b
	b = binary.AppendUvarint(m.Spans, uint64(len(d.open)))
	for _, id := range d.open {
		b = binary.AppendUvarint(b, uint64(id))
	}
	was := d.From.UnixMilli()
	for _, s := range d.Spans {
		long := int64(0) // one that goes on
		if s.End != math.MaxInt64 {
			long = s.End - s.At + 1
		}
		b = binary.AppendUvarint(binary.AppendVarint(binary.AppendUvarint(b, uint64(s.Who)), s.At-was), uint64(long))
		was = s.At
	}
	m.Spans = b
	return m
}

// unpacked reads a day back. Nothing: it is in another format, or damaged.
func unpacked(m *model.ListenerDay) (d *Listened) {
	defer func() {
		if recover() != nil {
			d = nil
		}
	}()
	d = &Listened{From: m.Start, To: m.Stop, Seconds: m.Seconds}
	if m.People[0] != dayFormat || len(m.People)%8 != 1 {
		return nil
	}
	d.People = make([]uint64, len(m.People)/8)
	for i := range d.People {
		d.People[i] = binary.LittleEndian.Uint64(m.People[1+8*i:])
	}
	var b []byte
	number := func() uint64 {
		n, size := binary.Uvarint(b)
		b = b[size:]
		return n
	}
	signed := func() int64 {
		n, size := binary.Varint(b)
		b = b[size:]
		return n
	}
	if len(m.Parts) > 0 {
		if b = m.Parts[1:]; m.Parts[0] != dayFormat {
			return nil
		}
		d.Parts = make([]ListenedPart, number())
		for i := range d.Parts {
			p := &d.Parts[i]
			for _, s := range []*string{&p.Country, &p.City, &p.Client, &p.OS, &p.Device, &p.Mount} {
				n := number()
				*s, b = string(b[:n]), b[n:]
			}
			p.Lat, p.Lon = int32(signed()), int32(signed())
			p.Began, p.Carried = int64(number()), int64(number())
			p.Seconds, b = math.Float64frombits(binary.LittleEndian.Uint64(b)), b[8:]
			p.Who = make([]int32, number())
			was := int32(0)
			for j := range p.Who {
				was += int32(number())
				p.Who[j] = was
			}
		}
	}
	if len(m.Spans) > 0 {
		if b = m.Spans[1:]; m.Spans[0] != dayFormat {
			return nil
		}
		d.open = make([]uint, number())
		for i := range d.open {
			d.open[i] = uint(number())
		}
		d.Spans = make([]ListenedSpan, 0, len(b)/8)
		first := d.From.UnixMilli()
		for was := first; len(b) > 0; {
			s := ListenedSpan{Who: int32(number())}
			s.At = was + signed()
			s.Began, s.End = s.At >= first, math.MaxInt64
			if long := int64(number()); long > 0 {
				s.End = s.At + long - 1
			}
			was = s.At
			d.Spans = append(d.Spans, s)
		}
	}
	return d
}

// EachListened hands over the listens of a period, a day at a time and in order, with at least what is asked for.
func (e *Engine) EachListened(ctx context.Context, from, to time.Time, what int, take func(*Listened)) error {
	a := e.app
	if now := time.Now(); to.After(now.Add(24 * time.Hour)) { // nobody listened yet
		to = now.Add(24 * time.Hour)
	}
	loc := e.Loc()
	var days []dayPart
	for at := from; at.Before(to); {
		end := midnight(at.In(loc), 1)
		if end.After(to) {
			end = to
		}
		days = append(days, dayPart{at, end})
		at = end
	}
	fields := "start, stop, seconds, people"
	if what&ListenedParts != 0 {
		fields += ", parts"
	}
	if what&ListenedSpans != 0 {
		fields += ", spans"
	}
	for some := range slices.Chunk(days, dayMost) {
		var rows []model.ListenerDay
		if err := a.DB.WithContext(ctx).Select(fields).Where("station_id = ? AND start >= ? AND stop <= ?", e.id, some[0].from, some[len(some)-1].to).Find(&rows).Error; err != nil {
			return err
		}
		ready := map[int64]*model.ListenerDay{}
		for i := range rows {
			ready[rows[i].Start.Unix()] = &rows[i]
		}
		got, errs := make([]*Listened, len(some)), make([]error, len(some))
		var all sync.WaitGroup
		turns := make(chan struct{}, 4)
		for i, x := range some {
			turns <- struct{}{}
			all.Go(func() {
				defer func() { <-turns }()
				if m := ready[x.from.Unix()]; m != nil && m.Stop.Equal(x.to) {
					if got[i] = unpacked(m); got[i] != nil {
						errs[i] = a.ended(ctx, got[i])
						return
					}
				}
				if got[i], errs[i] = a.putTogether(ctx, e.id, x, loc); errs[i] == nil {
					got[i].goesOn()
				}
			})
		}
		all.Wait()
		for i, d := range got {
			if errs[i] != nil {
				return errs[i]
			}
			take(d)
		}
	}
	return ctx.Err()
}

type dayPart struct{ from, to time.Time }

// whole tells whether it is a day from midnight to midnight that is over.
func (x dayPart) whole(loc *time.Location) bool {
	from := x.from.In(loc)
	return midnight(from, 0).Equal(x.from) && midnight(from, 1).Equal(x.to) && time.Since(x.to) > daySettle
}

// midnight is when the day of that moment begins, or one so many days later.
func midnight(t time.Time, later int) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+later, 0, 0, 0, 0, t.Location())
}

// ended looks at how the listens that were going on when the day was put together have ended.
func (a *App) ended(ctx context.Context, d *Listened) error {
	if len(d.open) == 0 || len(d.Spans) == 0 {
		return nil
	}
	var rows []model.Listener
	if err := a.DB.WithContext(ctx).Select("id, ended_at").Where("id IN ? AND ended_at IS NOT NULL", d.open).Find(&rows).Error; err != nil {
		return err
	}
	end := map[uint]int64{}
	for _, r := range rows {
		end[r.ID] = r.EndedAt.UnixMilli()
	}
	n := 0
	for i := range d.Spans {
		if s := &d.Spans[i]; s.End == math.MaxInt64 {
			if at, ok := end[d.open[n]]; ok {
				s.End = at
			}
			n++
		}
	}
	d.goesOn()
	return nil
}

// goesOn says that what has not ended lasts until now.
func (d *Listened) goesOn() {
	now := time.Now().UnixMilli()
	for i := range d.Spans {
		if d.Spans[i].End == math.MaxInt64 {
			d.Spans[i].End = now
		}
	}
}

// putTogether reads the listens of a stretch of time and, if it is a day that is over, writes it down.
func (a *App) putTogether(ctx context.Context, station uint, x dayPart, loc *time.Location) (*Listened, error) {
	if !x.whole(loc) || a.Passive() {
		return a.listened(ctx, station, x.from, x.to)
	}
	a.days.RLock()
	defer a.days.RUnlock()
	d, err := a.listened(ctx, station, x.from, x.to)
	if err == nil {
		err = a.DB.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).Create(d.pack(station)).Error
	}
	return d, err
}

// tendDays puts together the days that are not yet, the last ones first and without hurry, and forgets those whose listens are gone.
func (a *App) tendDays() {
	for _, e := range a.Engines() {
		loc := e.Loc()
		var first *time.Time
		if a.DB.Model(&model.Listener{}).Select("min(started_at)").Where("station_id = ?", e.id).Row().Scan(&first) != nil {
			return
		}
		if first == nil {
			a.DB.Where("station_id = ?", e.id).Delete(&model.ListenerDay{})
			continue
		}
		var have []time.Time
		a.DB.Model(&model.ListenerDay{}).Where("station_id = ?", e.id).Pluck("start", &have)
		done := map[int64]bool{}
		for _, t := range have {
			if !midnight(t.In(loc), 0).Equal(t) { // the station changed its time zone
				a.DB.Where("station_id = ? AND start = ?", e.id, t).Delete(&model.ListenerDay{})
			}
			done[t.Unix()] = true
		}
		made, began := 0, time.Now()
		for day := midnight(time.Now().In(loc), -1); !midnight(day, 1).Before(*first); day = midnight(day, -1) {
			x := dayPart{day, midnight(day, 1)}
			if done[day.Unix()] || !x.whole(loc) {
				continue
			}
			at := time.Now()
			if _, err := a.putTogether(a.ctx, e.id, x, loc); err != nil {
				return
			}
			made++
			select { // the database is there for who listens first
			case <-time.After(2 * time.Since(at)):
			case <-a.ctx.Done():
				return
			}
		}
		if made > 1 {
			slog.Info("the days of the statistics are ready", "station", e.id, "days", made, "took", time.Since(began).Round(time.Second))
		}
	}
}

// forgetListens changes some listens of who asked to be forgotten, and takes away the days they are in: they are made again without them.
func (a *App) forgetListens(change, where string, args map[string]any) (n int64, err error) {
	a.days.Lock()
	defer a.days.Unlock()
	return n, a.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`DELETE FROM listener_days d USING (SELECT t.station_id, min(t.started_at) AS a, max(coalesce(t.ended_at, now())) AS b FROM listeners t WHERE `+where+` GROUP BY 1) x
			WHERE d.station_id = x.station_id AND d.stop >= x.a AND d.start <= x.b`, args).Error; err != nil {
			return err
		}
		q := tx.Exec(change, args)
		n = q.RowsAffected
		return q.Error
	})
}
