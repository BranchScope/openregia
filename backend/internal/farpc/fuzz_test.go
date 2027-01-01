package farpc

import "testing"

func FuzzCard(f *testing.F) {
	f.Add(Card{Address: "https://radio.example", Key: "k"}.Pack())
	f.Fuzz(func(_ *testing.T, b []byte) { Unpack(b); Unpack(append(b, mark...)) })
}
