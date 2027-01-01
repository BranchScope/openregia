package core

import (
	"fmt"
	"testing"
)

func TestTogether(t *testing.T) {
	var x lounges
	const began, least = 1e12, 1e12 + 6000
	a := x.meet("1|abcd", "a", began, least, 0, 1e12)
	b := x.meet("1|abcd", "b", began, least, 0, 1e12+1000)
	if a.Line != least || b.Line != least || b.Devices != 2 {
		t.Fatal("two devices, one line", a, b)
	}
	b = x.meet("1|abcd", "b", began, least, began+9000, 1e12+5000) // its network is slow
	a = x.meet("1|abcd", "a", began, least, 0, 1e12+9000)
	if a.Line != least || a.Next != began+9300 || a.Next != b.Next || a.From != b.From || a.From != 1e12+5000+notice {
		t.Fatal("they move together, later", a, b)
	}
	if a = x.meet("1|abcd", "a", began, least, 0, a.From); a.Line != began+9300 || a.Behind != 9300 {
		t.Fatal("moved", a)
	}
	if a = x.meet("1|abcd", "a", began, least, began+90_000, 1e12+30_000); a.Next != began+behindMost || a.Devices != 1 {
		t.Fatal("no farther than that, and the other one went away", a)
	}
	if a = x.meet("1|abcd", "a", began+1e9, least+1e9, 0, 1e12+60_000); a.Line != least+1e9 || a.From > 1e12+60_000 {
		t.Fatal("the broadcast began again: at once", a)
	}
	if a = x.meet("1|abcd", "a", began, least, 0, 1e12+300_000); a.Line != least {
		t.Fatal("everybody had left: from the beginning", a)
	}
	for i := range devicesMost {
		x.meet("1|full", fmt.Sprint(i), began, least, 0, 1e12)
	}
	if x.meet("1|full", "one more", began, least, 0, 1e12) != nil || x.meet("1|full", "7", began, least, 0, 1e12) == nil {
		t.Fatal("a limit for the devices")
	}
}
