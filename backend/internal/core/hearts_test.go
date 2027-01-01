package core

import "testing"

func TestFewHearts(t *testing.T) {
	for _, x := range []struct {
		got      int
		expected float64
		few      bool
	}{
		{0, 0, false}, {0, 3, false}, {0, 4.5, false}, {0, 4.7, true}, {1, 5, false}, {1, 7, true},
		{5, 5, false}, {900, 1000, true}, {950, 1000, false}, {1000, 1000, false}, {3000, 1000, false},
	} {
		if few := fewHearts(x.got, x.expected); few != x.few {
			t.Errorf("%d hearts where %g were expected: %v", x.got, x.expected, few)
		}
	}
}
