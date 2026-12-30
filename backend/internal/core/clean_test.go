package core

import (
	"testing"
	"unicode/utf8"
)

func TestClip(t *testing.T) {
	for _, x := range []struct {
		in   string
		n    int
		want string
	}{{"abc", 5, "abc"}, {"abcdef", 3, "abc"}, {"perché", 6, "perch"}, {"日本", 4, "日"}, {"日本", 2, ""}, {"a\xffb", 9, "ab"}} {
		if s := Clip(x.in, x.n); s != x.want || !utf8.ValidString(s) {
			t.Errorf("%q at %d: %q", x.in, x.n, s)
		}
	}
}

func TestClean(t *testing.T) {
	if s := Clean("a\x00b\x07\nc\td\x7f"); s != "ab\nc\td" {
		t.Errorf("%q", s)
	}
	if s := OneLine(" a\r\nb\x00\x1b[31m \xff"); s != "a  b[31m" {
		t.Errorf("%q", s)
	}
}
