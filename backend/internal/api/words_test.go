package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWords(t *testing.T) {
	long := strings.Repeat("è", longestName+1)
	for body, ok := range map[string]bool{
		`{"name":"Radio"}`:                      true,
		`{"name":"` + long + `"}`:               false,
		`{"name":"` + long[2:] + `"}`:           true,
		`{"text":"` + long + `"}`:               true,
		`{"text":"a\u0000b"}`:                   false,
		`{"deep":[{"x":{"title":"\u0000"}}]}`:   false,
		`{"deep":[{"title":"` + long + `"}]}`:   false,
		`not json, somebody else will complain`: true,
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/x", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if err := checkWords(httptest.NewRecorder(), r); (err == nil) != ok {
			t.Errorf("%.40s: %v", body, err)
		}
		if b, _ := io.ReadAll(r.Body); ok && string(b) != body {
			t.Errorf("the handler no longer finds the body of %.40s", body)
		}
	}
	if checkWords(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/x?q=%00", nil)) == nil {
		t.Error("a letter that does not exist in the address")
	}
}
