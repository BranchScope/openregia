package core

import "testing"

func TestVerdict(t *testing.T) {
	for _, x := range []struct {
		yes, no int
		want    string
	}{
		{0, 0, "few"}, {5, 0, "few"}, {0, 9, "few"}, // all of them agree, and they are still too few
		{10, 0, "yes"}, {0, 10, "no"}, {7, 3, "split"}, {9, 3, "split"}, {10, 2, "yes"},
		{59, 41, "split"}, {62, 38, "yes"}, {38, 62, "no"}, {500, 500, "split"}, {600, 400, "yes"},
	} {
		if got := Verdict(x.yes, x.no); got != x.want {
			t.Errorf("%d yes, %d no: %s instead of %s", x.yes, x.no, got, x.want)
		}
	}
}
