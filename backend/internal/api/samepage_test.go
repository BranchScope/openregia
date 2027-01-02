package api

import (
	"encoding/json"
	"slices"
	"testing"

	"openregia/internal/model"
)

func TestOnlyMine(t *testing.T) {
	row := &model.Rundown{Name: "Morning", Items: []model.RundownItem{{ID: "a", Kind: "talk", Title: "Hello"}}}
	for name, x := range map[string]struct {
		body, left string
		both       bool
	}{
		"without a base nothing is touched":     {`{"name":"Night","items":[]}`, `{"name":"Night","items":[]}`, false},
		"what was not changed is not sent":      {`{"name":"Night","items":null,"_base":{"name":"Morning","items":[]}}`, `{"name":"Night"}`, false},
		"what the other changed stays":          {`{"name":"Evening","show_id":3,"_base":{"name":"Evening","show_id":null}}`, `{"show_id":3}`, false},
		"both changed the same":                 {`{"name":"Night","_base":{"name":"Evening"}}`, `{"name":"Night"}`, true},
		"both changed it in the same way":       {`{"name":"Morning","_base":{"name":"Evening"}}`, `{"name":"Morning"}`, false},
		"the number of an item does not count":  {`{"items":[{"id":"z","kind":"talk","title":"Bye"}],"_base":{"items":[{"id":"x","kind":"talk","title":"Hello","seconds":0,"media_id":0,"took":0,"text":""}]}}`, `{"items":[{"id":"z","kind":"talk","title":"Bye"}]}`, false},
		"an item the other added is not lost":   {`{"items":[{"id":"z","kind":"talk","title":"Bye"}],"_base":{"items":[]}}`, `{"items":[{"id":"z","kind":"talk","title":"Bye"}]}`, true},
		"a field that was not there is nothing": {`{"name":"Night","_base":{}}`, `{"name":"Night"}`, true},
	} {
		got, both := onlyMine([]byte(x.body), row)
		var a, b any
		_, _ = json.Unmarshal(got, &a), json.Unmarshal([]byte(x.left), &b)
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if both != x.both || string(ja) != string(jb) {
			t.Errorf("%s: %s %v", name, got, both)
		}
	}
	if a, b := alike("2026-12-30T20:00:00.000Z"), alike("2026-12-30T21:00:00+01:00"); a != b {
		t.Errorf("the same moment: %v %v", a, b)
	}
}

func TestMoved(t *testing.T) {
	ids := []uint{1, 2, 3, 4}
	for _, x := range []struct {
		id, after, before uint
		want              []uint
	}{{4, 1, 2, []uint{1, 4, 2, 3}}, {3, 0, 1, []uint{3, 1, 2, 4}}, {1, 4, 0, []uint{2, 3, 4, 1}}, {4, 9, 2, []uint{1, 4, 2, 3}}, {4, 9, 8, ids}, {9, 1, 2, ids}} {
		if got := moved(ids, x.id, x.after, x.before); !slices.Equal(got, x.want) {
			t.Errorf("%+v: %v", x, got)
		}
	}
}

func TestNameItems(t *testing.T) {
	old := []model.RundownItem{{ID: "a", Kind: "talk", Title: "One"}, {ID: "b", Kind: "talk", Title: "Two"}}
	l := []model.RundownItem{{Kind: "talk", Title: "Two"}, {ID: "a", Kind: "talk", Title: "Uno"}, {ID: "a", Kind: "talk", Title: "Copy"}, {Kind: "talk", Title: "New"}}
	nameItems(old, l)
	if l[0].ID != "b" || l[1].ID != "a" || l[2].ID == "a" || l[2].ID == "" || l[3].ID == "" || l[3].ID == l[2].ID {
		t.Errorf("%+v", l)
	}
	r := &model.Rundown{Items: []model.RundownItem{{}, {ID: "x"}}}
	if _ = r.AfterFind(nil); r.Items[0].ID != "i0" || r.Items[1].ID != "x" {
		t.Errorf("%+v", r.Items)
	}
}

func TestAround(t *testing.T) {
	all := map[string]tab{"1-a": {user: 1, name: "Anna", on: "x"}, "1-b": {user: 1, name: "Anna"}, "2-a": {user: 2, name: "Bruno"}}
	if l := around(all, "2-a"); len(l) != 1 || l[0] != (companion{"Anna", false, "x"}) {
		t.Errorf("for Bruno: %+v", l)
	}
	if l := around(all, "1-b"); len(l) != 2 || l[0] != (companion{"Anna", true, "x"}) || l[1].Name != "Bruno" {
		t.Errorf("for the other window of Anna: %+v", l)
	}
}
