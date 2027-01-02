package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

type Ctx struct {
	W       http.ResponseWriter
	R       *http.Request
	S       *Server
	App     *core.App
	DB      *gorm.DB
	User    *model.User
	Session *model.Session
	Station *model.Station
	lang    string
	code    int             // the status of the answer, when it is not the usual one
	change  *core.Change    // what they are doing, when it can be put back
	about   string          // and the name of what they did it to
	tab     string          // the page that listens: see samepage.go
	quiet   bool            // what changes is told in another way to whoever has it open
	key     string          // the API key that asks, if it is one
	held    context.Context // of a connection that stays open: it ends when its owner may not stay any more
	sent    []byte          // what was asked: see two
	access  string          // the permission that this address takes
}

type Handler func(c *Ctx) error

func (c *Ctx) JSON(v any) error {
	c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
	if c.W.Header().Get("Cache-Control") == "" {
		c.W.Header().Set("Cache-Control", "no-store")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mark()
	b = append(i18n.JSON(c.Lang(), b), '\n')
	pack := false
	if len(b) >= packFrom {
		c.W.Header().Add("Vary", "Accept-Encoding")
		if pack = accepts(c.R, "gzip"); pack {
			c.W.Header().Set("Content-Encoding", "gzip")
		}
	}
	if c.code != 0 {
		c.W.WriteHeader(c.code)
	}
	if !pack {
		_, err = c.W.Write(b)
		return err
	}
	z := packers.Get().(*gzip.Writer)
	defer packers.Put(z)
	z.Reset(c.W)
	if _, err = z.Write(b); err != nil {
		return err
	}
	return z.Close()
}

// A playlist of fifty thousand tracks is 15 MB of text, and 2.4 when it is packed: on a phone it is the
// difference between waiting and not. Short answers stay as they are, there are many more of them and nothing to gain.
const packFrom = 16 << 10

var packers = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return z }}

// Lang returns the language of the person making the request.
func (c *Ctx) Lang() string {
	if c.lang == "" {
		c.lang = i18n.Lang(c.R)
	}
	return c.lang
}

func (c *Ctx) OK() error { return c.JSON(map[string]bool{"ok": true}) }

func (c *Ctx) Bind(v any) error {
	b, err := io.ReadAll(http.MaxBytesReader(c.W, c.R.Body, 8<<20))
	if c.sent = b; err != nil || json.NewDecoder(bytes.NewReader(b)).Decode(v) != nil {
		return bad("invalid_data")
	}
	return nil
}

func (c *Ctx) ID(name string) uint {
	n, _ := strconv.ParseUint(c.R.PathValue(name), 10, 32)
	return uint(n)
}

func (c *Ctx) Q(name string) string { return c.R.URL.Query().Get(name) }

func (c *Ctx) QInt(name string, def, maxV int) int {
	n, err := strconv.Atoi(c.Q(name))
	if err != nil || n < 0 {
		return def
	}
	return min(n, maxV)
}

func (c *Ctx) IP() string { return c.App.ClientIP(c.R) }

// Net is what attempts are counted by.
func (c *Ctx) Net() string { return core.NetOf(c.IP()) }

// IPHash recognizes the same visitor without keeping their address.
func (c *Ctx) IPHash() string { return core.HashToken(c.Net() + c.App.Settings().Secret)[:32] }

// Loc is the time zone of the station.
func (c *Ctx) Loc() *time.Location { return c.App.Engine(c.Station.ID).Loc() }

// Range reads ?from=YYYY-MM-DD&to=YYYY-MM-DD in the station's time zone. "to" is included:
// "today" means the whole day, from midnight to the next midnight.
func (c *Ctx) Range(days int) (time.Time, time.Time) {
	loc := c.Loc()
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	from, e1 := time.ParseInLocation("2006-01-02", c.Q("from"), loc)
	to, e2 := time.ParseInLocation("2006-01-02", c.Q("to"), loc)
	if t, err := time.Parse(time.RFC3339, c.Q("from")); err == nil { // exact instant
		from, e1 = t.In(loc), nil
	}
	if e1 != nil {
		from = today.AddDate(0, 0, -days+1)
	}
	if t, err := time.Parse(time.RFC3339, c.Q("to")); err == nil {
		return from, t.In(loc)
	}
	if e2 != nil {
		to = today
	}
	return from, to.AddDate(0, 0, 1)
}

func (c *Ctx) Audit(op, class string, id any, target string, changes map[string]any) {
	st := uint(0)
	if c.Station != nil {
		st = c.Station.ID
	}
	c.about = target
	c.App.Audit(c.User, op, class, fmt.Sprint(id), target, st, changes)
}

// mark tells the page that what it asked for can be put back.
func (c *Ctx) mark() {
	if c.change != nil && c.W.Header().Get("X-Change") == "" && c.App.Kept(c.change) {
		c.W.Header().Set("X-Change", strconv.FormatInt(c.change.ID, 10))
		c.W.Header().Set("X-Change-Of", url.PathEscape(clip(c.about, 60)))
	}
}

// CSV writes a file that Excel opens correctly in the reader's language: UTF-8 with BOM, and
// semicolons where the comma is the decimal separator. Cells that would start like a
// formula are neutralized. Column names are translated.
func (c *Ctx) CSV(name string, head []string, rows func(add func(...any))) error {
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	io.WriteString(c.W, "\uFEFF")
	w := csv.NewWriter(c.W)
	comma := i18n.DecimalComma(c.Lang())
	if comma {
		w.Comma = ';'
	}
	for i := range head {
		head[i] = i18n.T(c.Lang(), head[i])
	}
	w.Write(head)
	rows(func(v ...any) {
		out := make([]string, len(v))
		for i, x := range v {
			s := i18n.Show(c.Lang(), fmt.Sprint(x))
			if d, ok := x.(decimal); ok {
				if s = strconv.FormatFloat(float64(d), 'f', 2, 64); comma {
					s = strings.Replace(s, ".", ",", 1)
				}
			}
			if _, isStr := x.(string); isStr && s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
				s = "'" + s
			}
			out[i] = s
		}
		w.Write(out)
	})
	w.Flush()
	return w.Error()
}
