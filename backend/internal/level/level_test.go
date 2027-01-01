package level

import (
	"encoding/binary"
	"math"
	"testing"
)

func tone(hz, amp float64, seconds int) []byte {
	b := make([]byte, 0, seconds*44100*4)
	for i := range seconds * 44100 {
		s := uint16(int16(math.Round(amp * 32767 * math.Sin(2*math.Pi*hz*float64(i)/44100))))
		b = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(b, s), s)
	}
	return b
}

func TestLoudness(t *testing.T) {
	m := New(44100)
	if r, _, _ := m.Read(); r.Loudness != Floor {
		t.Error("silence at the start")
	}
	m.Add(tone(997, math.Pow(10, -20.0/20), 4)) // by the standard, in stereo this reads -20 LUFS
	r, _, _ := m.Read()
	if math.Abs(r.Loudness+20) > 0.1 || math.Abs(r.Left+20) > 0.05 || math.Abs(r.Right+20) > 0.05 || r.Full != 0 {
		t.Errorf("%+v", r)
	}
	m.Add(tone(997, 1, 1))
	if r, _, _ = m.Read(); r.Left < -0.01 || r.Full == 0 {
		t.Errorf("%+v", r)
	}
}
