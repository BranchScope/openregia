package core

import "testing"

func TestAlike(t *testing.T) {
	for _, x := range []struct {
		ask, name string
		want      bool
	}{
		{"beatles", "The Beatles", true}, {"beatels", "The Beatles", true}, {"baetles", "The Beatles", true}, {"beatle", "The Beatles", true}, {"bea", "The Beatles", true},
		{"beyonce", "Beyoncé", true}, {"jose gonzales", "José González", true}, {"morning musik", "Morning music", true},
		{"jaz", "Jazz at night", true}, {"jzz", "Jazz at night", false}, {"rock", "Jazz at night", false}, {"jazz rock", "Jazz at night", false},
		{"音乐", "夜间音乐", true}, {"", "Jazz", false}, {"jazz", "", false}, {"!!", "Jazz", false},
	} {
		if got := Alike(Words(x.ask), x.name); got > 0 != x.want {
			t.Errorf("%q in %q: %v", x.ask, x.name, got)
		}
	}
	words := Words("jazz")
	if a, b, c := Alike(words, "Jazz"), Alike(words, "Jazz at night"), Alike(words, "Jazzy"); !(a > b && b > c) {
		t.Errorf("the closest name does not come first: %v %v %v", a, b, c)
	}
}

func TestShards(t *testing.T) {
	// Whatever single letter is wrong, one of the pieces is in the right word.
	const right = "yesterday"
	for _, wrong := range []string{"yesterdey", "yasterday", "yestrday", "yessterday", "eysterday", "yetserday", "yestredya"[:7]} {
		if Alike(Words(wrong), right) == 0 {
			t.Errorf("%q is not recognized", wrong)
		}
		ok := false
		for _, p := range Shards(wrong) {
			ok = ok || Alike([]string{p}, right) > 0
		}
		if !ok {
			t.Errorf("%q: no piece of %v is in the right word", wrong, Shards(wrong))
		}
	}
}
