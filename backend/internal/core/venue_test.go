package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestVenueCode(t *testing.T) {
	x := &evening{Secret: "a secret of this test"}
	now := time.Unix(1_900_000_000, 0)
	c := x.code(now)
	if len(c) != 6 || strings.Trim(c, venueSigns) != "" || c != x.code(now.Add(5*time.Second)) || c == x.code(now.Add(venueTurn)) {
		t.Errorf("the code of the screen: %q", c)
	}
	for after, want := range map[time.Duration]bool{0: true, venueTurn: true, 2 * venueTurn: true, 3 * venueTurn: false, -venueTurn: false} {
		if got := x.opensWith(c, now.Add(after)); got != want {
			t.Errorf("after %s the code opens: %v", after, got)
		}
	}
	if !x.opensWith(" "+strings.ToLower(c[:3])+"-"+c[3:], now) {
		t.Error("written by hand it does not open")
	}
	if x.opensWith("", now) || (&evening{Secret: "another"}).opensWith(c, now) {
		t.Error("it opens without the code, or with the one of another evening")
	}
}

func TestVenuePhone(t *testing.T) {
	x := &evening{Secret: "a secret of this test"}
	tok := x.token("abc")
	if x.phone(tok) != "abc" {
		t.Error("a phone is not known any more")
	}
	for _, bad := range []string{"", ".", "abc", "abc.", "abd" + tok[3:], tok + "x", (&evening{Secret: "another"}).token("abc")} {
		if p := x.phone(bad); p != "" {
			t.Errorf("%q is taken for the phone %q", bad, p)
		}
	}
}

func TestVenueApplause(t *testing.T) {
	now := time.Now()
	v := &venue{here: map[string]int{}, claps: map[string]time.Time{}}
	for i := range 20 {
		v.here[utoa(uint(i))] = 1
	}
	for i := range 5 {
		v.claps[utoa(uint(i))] = now
	}
	v.claps["19"] = now.Add(-2 * venueClap)
	if a := v.applause(now); a.People != 5 || a.Level != 0.25 {
		t.Errorf("5 of 20 clap: %+v", a)
	}
	if len(v.claps) != 5 {
		t.Error("who stopped is still there")
	}
	v.here, v.claps = map[string]int{"a": 1}, map[string]time.Time{"a": now}
	if a := v.applause(now); a.Level >= 0.5 {
		t.Errorf("one person alone is not a full room: %+v", a)
	}
}

func TestVenueTellsNobody(t *testing.T) {
	x := &evening{Key: "the-key", Secret: "the-secret", Voters: map[string]int{"phone-1": 0}, Lines: []phoneLine{{VenueLine{ID: 1, Name: "Ann", Text: "hello"}, "phone-1"}}, Waiting: []phoneLine{{VenueLine{ID: 2, Text: "not yet"}, "phone-2"}},
		Question: &VenueQuestion{ID: 3, Text: "?", Choices: []string{"a", "b"}, Votes: []int{1, 0}, Total: 1, Open: true}}
	b, _ := json.Marshal(x.view(2))
	for _, no := range []string{"the-key", "the-secret", "phone-1", "phone-2", "not yet"} {
		if strings.Contains(string(b), no) {
			t.Errorf("everybody is told %q: %s", no, b)
		}
	}
	w := x.view(2)
	x.Question.Votes[0] = 9
	if w.Question.Votes[0] != 1 {
		t.Error("what was told changes afterwards")
	}
	x.retire()
	if x.Question != nil || len(x.Voters) != 0 || len(x.Night.Asked) != 1 || x.Night.Asked[0].Votes[0] != 9 {
		t.Errorf("the result is not among the totals: %+v", x.Night)
	}
}
