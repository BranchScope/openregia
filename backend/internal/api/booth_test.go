package api

import (
	"testing"

	"openregia/internal/core"
	"openregia/internal/model"
)

// Who may answer the cues: who is on air. Only the DJ made for an account says whose it is, and its name has a number in it.
func TestWhoSpeaksInTheBooth(t *testing.T) {
	x := newTryout(t)
	dj := func(name string) *model.Streamer {
		d := &model.Streamer{StationID: x.st.ID, Username: name, DisplayName: name, PasswordHash: "x", IsActive: true}
		if err := x.app.DB.Create(d).Error; err != nil {
			t.Fatal(err)
		}
		return d
	}
	own, anna, rex := dj("studio-7"), dj("studio-anna"), dj("rex")
	for _, c := range []struct {
		name string
		me   aide
		on   *model.Streamer
		want bool
	}{
		{"nobody is on air", aide{dj: rex.ID}, nil, true},
		{"the DJ on air", aide{dj: rex.ID}, rex, true},
		{"another DJ", aide{dj: anna.ID}, rex, false},
		{"the account on air", aide{user: 7}, own, true},
		{"another account", aide{user: 8}, own, false},
		{"who is on air with their account, and came in as a DJ", aide{dj: rex.ID}, own, false},
		{"an account, with a DJ on air", aide{user: 8}, rex, true},
		{"an account, with a DJ on air whose name only looks like one", aide{user: 8}, anna, true},
	} {
		var l *core.Live
		if c.on != nil {
			l = &core.Live{StreamerID: c.on.ID}
		}
		if got := speaks(&c.me, l, x.s.booths.account(x.st.ID, l)); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
