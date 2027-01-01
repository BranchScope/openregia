package api

import (
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

func contentDisposition(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r < 32 || r > 126 || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + url.PathEscape(name)
}

func itoa(n uint) string { return strconv.FormatUint(uint64(n), 10) }

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// own finds something of this station, by the number in the path.
func own[T any](c *Ctx) (*T, error) {
	v := new(T)
	return v, c.DB.Where("station_id = ?", c.Station.ID).First(v, c.ID("id")).Error
}

func readBody(c *Ctx) ([]byte, error) { return io.ReadAll(io.LimitReader(c.R.Body, 8<<20)) }

// saveTemp saves the request body to a temporary file.
func saveTemp(c *Ctx, limit int64) (string, error) {
	f, err := os.CreateTemp(c.App.Path("tmp"), "up-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, http.MaxBytesReader(c.W, c.R.Body, limit))
	f.Close()
	if err != nil || n == 0 {
		os.Remove(f.Name())
		return "", bad("upload_interrupted_or_file_too_large")
	}
	return f.Name(), nil
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func newUUID() string { return uuid.NewString() }

func validURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return bad("invalid_address_it_must_start")
	}
	return nil
}

// bare is an address without what opens it: a user with a password, or a key among the parameters.
func bare(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	u.User, u.RawQuery = nil, ""
	return u.String()
}

// sameHost tells whether two addresses belong to the same server, reached the same way.
func sameHost(a, b string) bool {
	x, e1 := url.Parse(strings.TrimSpace(a))
	y, e2 := url.Parse(strings.TrimSpace(b))
	return e1 == nil && e2 == nil && strings.EqualFold(x.Host, y.Host) && (x.Scheme == y.Scheme || y.Scheme == "https" || y.Scheme == "rtmps")
}

func oneOf(v string, opts ...string) bool { return slices.Contains(opts, v) }
