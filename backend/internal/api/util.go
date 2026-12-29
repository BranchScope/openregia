package api

import (
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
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

func readBody(c *Ctx) ([]byte, error) { return io.ReadAll(io.LimitReader(c.R.Body, 8<<20)) }

// saveTemp salva il corpo della richiesta in un file temporaneo.
func saveTemp(c *Ctx, limit int64) (string, error) {
	f, err := os.CreateTemp(c.App.Path("tmp"), "up-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, http.MaxBytesReader(c.W, c.R.Body, limit))
	f.Close()
	if err != nil || n == 0 {
		os.Remove(f.Name())
		return "", bad("Caricamento interrotto o file troppo grande")
	}
	return f.Name(), nil
}
