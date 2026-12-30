package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"openregia/internal/core"
)

func TestWebFile(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"assets/a.js": "plain", "assets/a.js.br": "small", "assets/a.js.gz": "medium", "b.js": "alone"} {
		f := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{app: &core.App{Cfg: core.Config{WebDir: dir}}}
	for _, c := range []struct{ path, accept, asked, encoding, body string }{
		{"/assets/a.js", "gzip, deflate, br, zstd", "", "br", "small"},
		{"/assets/a.js", "gzip, br;q=0", "", "gzip", "medium"},
		{"/assets/a.js", "gzip;q=0.5", "", "gzip", "medium"},
		{"/assets/a.js", "", "", "", "plain"},
		{"/assets/a.js", "br", "bytes=0-1", "", "pl"},
		{"/b.js", "br", "", "", "alone"},
	} {
		r, w := httptest.NewRequest("GET", c.path, nil), httptest.NewRecorder()
		r.Header.Set("Accept-Encoding", c.accept)
		if c.asked != "" {
			r.Header.Set("Range", c.asked)
		}
		if !s.webFile(w, r, c.path) || w.Body.String() != c.body || w.Header().Get("Content-Encoding") != c.encoding {
			t.Errorf("%s, %q: %q as %q", c.path, c.accept, w.Body, w.Header().Get("Content-Encoding"))
		}
		if kind := w.Header().Get("Content-Type"); kind != "text/javascript; charset=utf-8" {
			t.Errorf("%s: %s", c.path, kind)
		}
	}
	if s.webFile(httptest.NewRecorder(), httptest.NewRequest("GET", "/c.js", nil), "/c.js") {
		t.Error("a file that is not there")
	}
}
