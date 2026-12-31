package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openregia/internal/core"
)

func TestPageRules(t *testing.T) {
	run := ownScripts([]byte(`<head><script>alert(1)</script><script type="module" src="/a.js"></script></head>`))
	if run != "'self' 'sha256-bhHHL3z2vDgxUt0W3dWQOrprscmda2Y5pLsLg4GF+pI='" {
		t.Error("scripts:", run)
	}
	x := pageRules(run, true, false)
	for _, want := range []string{"script-src " + run + ";", "object-src 'none'", "base-uri 'none'", "frame-ancestors 'self'"} {
		if !strings.Contains(x, want) {
			t.Errorf("%q is missing in %s", want, x)
		}
	}
	if strings.Contains(x, " ws:") {
		t.Error("over HTTPS nothing goes out in the clear:", x)
	}
	if y := pageRules(run, false, true); strings.Contains(y, "frame-ancestors") || !strings.Contains(y, " ws:") {
		t.Error("a player without a domain:", y)
	}
}

func TestPagesStayInTheirFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web", "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"secret.txt": "secret", "web/index.html": "<title>x</title></head>", "web/assets/a.js": "let a"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{app: &core.App{Cfg: core.Config{WebDir: filepath.Join(dir, "web")}}}
	for _, p := range []string{"/../secret.txt", "../secret.txt", "/assets/../../secret.txt", "/assets/..\\..\\secret.txt", "//../secret.txt"} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.URL.Path = p
		w := httptest.NewRecorder()
		if s.webFile(w, r, filepathOf(p)) || strings.Contains(w.Body.String(), "secret") {
			t.Errorf("%q gets out of the folder", p)
		}
	}
	w := httptest.NewRecorder()
	if !s.webFile(w, httptest.NewRequest(http.MethodGet, "/assets/a.js", nil), "/assets/a.js") || w.Body.String() != "let a" {
		t.Error("the files of the pages are not found")
	}
}
