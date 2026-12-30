package core

import (
	"encoding/json"
	"slices"
	"testing"

	"openregia/internal/model"
)

func TestPickRecording(t *testing.T) {
	var list []mbRecording
	if err := json.Unmarshal([]byte(`[{"id":"live","score":100,"title":"Azzurro (live)","length":330000,"artist-credit":[{"name":"Adriano Celentano"}]},
		{"id":"cover","score":98,"title":"Azzurro","length":221000,"artist-credit":[{"name":"Somebody Else"}]},
		{"id":"right","score":96,"title":"Azzurro","length":221000,"artist-credit":[{"name":"Adriano Celentano"}]},
		{"id":"weak","score":40,"title":"Azzurro","artist-credit":[{"name":"Adriano Celentano"}]}]`), &list); err != nil {
		t.Fatal(err)
	}
	m := &model.Media{Title: "AZZURRO", Artist: "Adriano Celentano", Length: 223}
	if r := pickRecording(m, list); r == nil || r.ID != "right" {
		t.Errorf("%+v", r)
	}
	if r := pickRecording(&model.Media{Title: "Azzurro", Artist: "Nobody", Length: 223}, list); r != nil {
		t.Errorf("picked %s", r.ID)
	}
	if r := pickRecording(m, list[3:]); r != nil {
		t.Error("too weak to be sure")
	}
}

func TestWriters(t *testing.T) {
	var rel []mbRelation
	if err := json.Unmarshal([]byte(`[{"type":"producer","artist":{"name":"X"}},{"type":"performance","work":{"relations":[{"type":"lyricist","artist":{"name":"Vito Pallavicini"}},{"type":"composer","artist":{"name":"Paolo Conte"}},{"type":"composer","artist":{"name":"Paolo Conte"}}]}}]`), &rel); err != nil {
		t.Fatal(err)
	}
	if w := writers(rel); !slices.Equal(w, []string{"Paolo Conte", "Vito Pallavicini"}) {
		t.Error(w)
	}
}
