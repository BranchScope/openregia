package rate

import "testing"

func TestMeter(t *testing.T) {
	var m Meter
	if m.read(100) != (Reading{}) {
		t.Error("nothing went through")
	}
	for s := int64(100); s < 200; s++ {
		n := 40_000 // 320 kbps
		if s == 170 {
			n = 400 * 1024
		}
		m.add(n/2, s)
		m.add(n/2, s)
	}
	if r := m.read(200); r.Kbps != 320 || r.Peak != 400 {
		t.Errorf("%+v", r)
	}
	if r := m.read(203); r.Kbps != 224 { // three seconds of nothing
		t.Errorf("%+v", r)
	}
	if r := m.read(300); r.Kbps != 0 || r.Peak != 0 || r.Total == 0 {
		t.Errorf("%+v", r)
	}
}
