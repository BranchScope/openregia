package api

import "testing"

func TestRanking(t *testing.T) {
	var r ranking
	for _, x := range []struct {
		name string
		who  int32
		sec  float64
	}{{"IT", 0, 10}, {"FR", 0, 10}, {"IT", 0, 5}, {"FR", 0, 1}, {"FR", 1, 1}, {"DE", 5, 12}, {"FR", 0, 0}} {
		r.saw(r.add(x.name, 1, x.sec), x.who)
	}
	l := r.top(5)
	if len(l) != 3 || l[0] != (count{Name: "IT", N: 2, Unique: 1, Seconds: 15}) || l[1].Name != "DE" || l[2] != (count{Name: "FR", N: 4, Unique: 2, Seconds: 12}) {
		t.Errorf("%+v", l)
	}
	if len(r.top(1)) != 1 {
		t.Error("only the first")
	}
}

func TestMedian(t *testing.T) {
	for _, x := range []struct {
		of   map[int64]int64
		want float64
	}{{nil, 0}, {map[int64]int64{7: 1}, 7}, {map[int64]int64{10: 1, 20: 1}, 15}, {map[int64]int64{1: 5, 60: 1, 100: 5}, 60}, {map[int64]int64{1: 3, 9: 1}, 1}} {
		n := int64(0)
		for _, k := range x.of {
			n += k
		}
		if m := median(x.of, n); m != x.want {
			t.Errorf("%v: %v", x.of, m)
		}
	}
}
