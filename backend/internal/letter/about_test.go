package letter

import (
	"errors"
	"net/textproto"
	"testing"
)

func TestAbout(t *testing.T) {
	said := errors.New("said")
	for _, x := range []struct {
		code          int
		msg           string
		refused, gone bool
	}{
		{550, "5.1.1 No such user", true, true},
		{550, "5.2.1 The account is disabled", true, true},
		{550, "No such user", true, false},
		{550, "relay not permitted", true, false},
		{450, "4.2.0 Greylisted", true, false},
		{554, "5.7.1 Relay access denied", false, false},
		{450, "4.7.1 Too many mails", false, false},
		{421, "Try later", false, false},
		{452, "4.5.3 Too many recipients", false, false},
	} {
		var r Refused
		if ok := errors.As(about(&textproto.Error{Code: x.code, Msg: x.msg}, said), &r); ok != x.refused || r.Gone != x.gone {
			t.Errorf("%d %s: refused %v, gone %v", x.code, x.msg, ok, r.Gone)
		}
	}
	if errors.As(about(errors.New("the line fell"), said), new(Refused)) {
		t.Error("a line that falls is not about the address")
	}
}
