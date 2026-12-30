package api

import (
	"testing"

	"openregia/internal/model"
)

func TestPatch(t *testing.T) {
	st := model.Station{ID: 3, Name: "Old"}
	if err := patch(&st, []byte(`{"id":9,"name":"A\u0000 radio\u0007","description":"one\ntwo"}`)); err != nil {
		t.Fatal(err)
	}
	if st.ID != 3 {
		t.Error("the number of a station can't be chosen from outside")
	}
	if st.Name != "A radio" {
		t.Errorf("control characters stay: %q", st.Name)
	}
	if st.Description != "one\ntwo" {
		t.Errorf("new lines are lost: %q", st.Description)
	}
	for k := range map[string]bool{"intro_path": true, "fallback_path": true, "recording_path": true, "media_path": true} {
		if !protected[k] {
			t.Errorf("%s names a file of the server: only an upload may set it", k)
		}
	}
	var w model.Webhook
	if err := patch(&w, []byte(`{"config":{"url":"https://a.example/\u0001x"}}`)); err != nil {
		t.Fatal(err)
	}
	if w.Config["url"] != "https://a.example/x" {
		t.Errorf("a list of settings isn't cleaned: %q", w.Config["url"])
	}
}

func TestSameHost(t *testing.T) {
	for _, x := range []struct {
		a, b string
		same bool
	}{
		{"https://a.example/x", "https://a.example/y", true},
		{"http://a.example/x", "https://A.example/x", true},
		{"https://a.example/x", "http://a.example/x", false}, // the secret would travel in the open
		{"https://a.example/x", "https://b.example/x", false},
		{"rtmp://a.example/live", "rtmp://a.example:1936/live", false},
	} {
		if sameHost(x.a, x.b) != x.same {
			t.Errorf("%s and %s: %v", x.a, x.b, !x.same)
		}
	}
}
