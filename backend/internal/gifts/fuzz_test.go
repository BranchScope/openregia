package gifts

import (
	"testing"
	"time"
)

func FuzzGifts(f *testing.F) {
	f.Add([]byte(`{"type":"checkout.session.completed","data":{"object":{"amount_total":500,"currency":"eur"}}}`))
	f.Add([]byte("data=%7B%22verification_token%22%3A%22k%22%2C%22amount%22%3A%223.00%22%7D"))
	f.Fuzz(func(_ *testing.T, b []byte) {
		now := time.Unix(1700000000, 0)
		_, _ = kofi("k", b)
		_, _ = stripe("k", "t=1700000000,v1="+sign("k", append([]byte("1700000000."), b...)), b, now)
		_, _ = coffee("k", sign("k", b), b)
		for _, k := range []string{"", "streamelements", "json", "form"} {
			_, _ = other(k, b)
		}
	})
}
