package core

import (
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang"

	"openregia/internal/i18n"
)

// Where the listeners are, from their addresses. The database is on this server: nothing is asked outside.

type GeoInfo struct {
	Country, Region, City string
	Lat, Lon              float64
}

// Geo reads an MMDB database (DB-IP Lite or GeoLite2) saved locally: listeners' addresses
// are never sent to external services.
type Geo struct {
	mu   sync.RWMutex
	path string
	db   *maxminddb.Reader
}

func NewGeo(dir string) *Geo {
	g := &Geo{path: path.Join(dir, "city.mmdb")}
	_ = g.Load()
	return g
}

func (g *Geo) Load() error {
	db, err := maxminddb.Open(g.path) // the file stays on disk: reading all of it would take 120 MB of memory, or twice that
	if err != nil {
		return err
	}
	g.set(db)
	return nil
}

func (g *Geo) set(db *maxminddb.Reader) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.db != nil {
		_ = g.db.Close()
	}
	g.db = db
}

func (g *Geo) Info() map[string]any {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.db == nil {
		return map[string]any{"installed": false}
	}
	return map[string]any{"installed": true, "type": g.db.Metadata.DatabaseType, "built_at": time.Unix(int64(g.db.Metadata.BuildEpoch), 0)}
}

func (g *Geo) Lookup(ip string) (out GeoInfo) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	a := net.ParseIP(ip)
	if g.db == nil || a == nil {
		return
	}
	var r struct {
		Country struct {
			ISO string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
		Subdivisions []struct {
			Names map[string]string `maxminddb:"names"`
		} `maxminddb:"subdivisions"`
		City struct {
			Names map[string]string `maxminddb:"names"`
		} `maxminddb:"city"`
		Location struct {
			Lat float64 `maxminddb:"latitude"`
			Lon float64 `maxminddb:"longitude"`
		} `maxminddb:"location"`
	}
	if g.db.Lookup(a, &r) != nil {
		return
	}
	out.Country, out.Lat, out.Lon, out.City = r.Country.ISO, r.Location.Lat, r.Location.Lon, r.City.Names["en"]
	if len(r.Subdivisions) > 0 {
		out.Region = r.Subdivisions[0].Names["en"]
	}
	return
}

// DownloadGeo downloads the free DB-IP City Lite database (CC BY 4.0 license).
func (a *App) DownloadGeo() error {
	var last error
	cl := &http.Client{Timeout: 10 * time.Minute}
	for _, d := range []time.Time{time.Now(), time.Now().AddDate(0, 0, -20)} { // in the first days of the month only the previous one may exist
		last = func() error {
			res, err := cl.Get("https://download.db-ip.com/free/dbip-city-lite-" + d.Format("2006-01") + ".mmdb.gz")
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusOK {
				return i18n.Err("db_ip_answered_with_status_code", "code", res.StatusCode)
			}
			z, err := gzip.NewReader(res.Body)
			if err != nil {
				return err
			}
			return a.InstallGeo(z)
		}()
		if last == nil {
			return nil
		}
	}
	return last
}

func (a *App) InstallGeo(r io.Reader) error {
	dst := a.Path("geo", "city.mmdb")
	f, err := os.Create(dst + ".tmp")
	if err != nil {
		return err
	}
	defer os.Remove(dst + ".tmp")
	_, err = io.Copy(f, io.LimitReader(r, 2<<30))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	test := &Geo{path: dst + ".tmp"}
	if err := test.Load(); err != nil {
		return i18n.Err("the_file_isnt_a_valid_mmdb")
	}
	test.set(nil)
	if err := os.Rename(dst+".tmp", dst); err != nil {
		return err
	}
	return a.Geo.Load()
}

func (a *App) RemoveGeo() {
	os.Remove(a.Path("geo", "city.mmdb"))
	a.Geo.set(nil)
}
