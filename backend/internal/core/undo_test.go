package core

import (
	"encoding/json"
	"testing"
)

// Many writes on one row count as one, and a row that came and went in the same change is not there.
func TestUndoSortsTheNetEffect(t *testing.T) {
	u := &undoing{keys: map[string][]string{"playlist_media": {"id"}, "playlists": {"id"}, "media": {"id"}}}
	j := func(s string) []byte {
		if s == "" {
			return nil
		}
		return []byte(s)
	}
	row := func(tbl, old, set string) undoRow { return undoRow{Tbl: tbl, Old: j(old), New: j(set)} }
	rows := []undoRow{ // the last write first, as they are read
		row("playlists", `{"id":2,"name":"c"}`, ""),
		row("playlists", `{"id":2,"name":"b"}`, `{"id":2,"name":"c"}`),
		row("media", `{"id":9}`, ""),
		row("media", "", `{"id":9}`),
		row("playlist_media", `{"id":1}`, ""),
		row("playlists", "", `{"id":3}`),
		row("playlists", `{"id":4,"name":"x"}`, `{"id":4,"name":"y"}`),
		row("@file", `{"from":"a"}`, ""),
	}
	gone, edited, added := u.sort(rows)
	if len(gone) != 2 || gone[1].Tbl != "playlist_media" || string(gone[0].Old) != `{"id":2,"name":"b"}` {
		t.Errorf("gone: %+v", gone)
	}
	if len(edited) != 1 || string(edited[0].Old) != `{"id":4,"name":"x"}` {
		t.Errorf("edited: %+v", edited)
	}
	if len(added) != 1 || string(added[0].New) != `{"id":3}` {
		t.Errorf("added: %+v", added)
	}
}

// Inside a group of settings only what was changed goes back: what somebody else touched afterwards stays.
func TestUndoInsideSettings(t *testing.T) {
	u := &undoing{}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	out, clash := u.goBack("stations.broadcast", raw(`{"a":1,"b":1}`), raw(`{"a":2,"b":1}`), raw(`{"a":2,"b":5}`))
	if m := object(out); clash || string(m["a"]) != "1" || string(m["b"]) != "5" {
		t.Errorf("%s, clash %v", out, clash)
	}
	if _, clash := u.goBack("stations.broadcast", raw(`{"a":1}`), raw(`{"a":2}`), raw(`{"a":3}`)); !clash {
		t.Error("what somebody else changed is not said")
	}
}
