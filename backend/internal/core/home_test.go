package core

import (
	"testing"

	"openregia/internal/model"
)

func TestHomeAddress(t *testing.T) {
	for in, want := range map[string]string{"broker.example.com": "broker.example.com 1883", "mqtt://192.168.1.5:1884/": "192.168.1.5 1884", "[2001:db8::1]:1883": "2001:db8::1 1883", "2001:db8::1": "2001:db8::1 1883"} {
		if h, p, err := homeAddress(&model.SmartHome{Address: in}); err != nil || h+" "+p != want {
			t.Errorf("%q: %q %q %v", in, h, p, err)
		}
	}
	if _, p, _ := homeAddress(&model.SmartHome{Address: "broker.example.com", Secure: true}); p != "8883" {
		t.Error("the port with encryption is", p)
	}
	for _, in := range []string{"", "a b", "user@host", "host:0", "host:99999", "host/path"} {
		if _, _, err := homeAddress(&model.SmartHome{Address: in}); err == nil {
			t.Errorf("%q is accepted", in)
		}
	}
}
