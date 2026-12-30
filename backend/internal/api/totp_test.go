package api

import (
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestTotpOnce(t *testing.T) {
	const secret = "JBSWY3DPEHPK3PXP"
	now := time.Unix(1_800_000_000, 0)
	code := func(at time.Time) string { c, _ := totp.GenerateCode(secret, at); return c }
	if err := checkTotp(7, secret, code(now), now); err != nil {
		t.Fatal(err)
	}
	if checkTotp(7, secret, code(now), now.Add(20*time.Second)) == nil {
		t.Error("the same code worked twice")
	}
	if err := checkTotp(8, secret, code(now), now); err != nil {
		t.Error("somebody else's code:", err)
	}
	if err := checkTotp(7, secret, code(now.Add(30*time.Second)), now.Add(35*time.Second)); err != nil {
		t.Error("the next one:", err)
	}
	if checkTotp(7, secret, code(now.Add(90*time.Second)), now) == nil || checkTotp(9, secret, "", now) == nil {
		t.Error("a wrong code")
	}
}
