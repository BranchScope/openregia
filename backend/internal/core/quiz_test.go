package core

import "testing"

func TestGuessed(t *testing.T) {
	for _, x := range []struct {
		answers []string
		said    string
		right   bool
	}{
		{[]string{"Lucio Dalla"}, "secondo me lucio dalla!!", true},
		{[]string{"Lucio Dalla"}, "LUCIO DALA", true},
		{[]string{"Lucio Dalla"}, "Lucio Battisti", false},
		{[]string{"Perché"}, "perche", true},
		{[]string{"Wonderwall"}, "wonder wall", true},
		{[]string{"1969"}, "1968", false},
		{[]string{"1969"}, "nel 1969", true},
		{[]string{"Mina"}, "Mona", false},
		{[]string{"U2"}, "gli u2", true},
		{[]string{"The Beatles", "Beatles"}, "beatels", true},
		{[]string{"東京"}, "東京", true},
		{[]string{"Mina"}, "", false},
		{[]string{""}, "x", false},
	} {
		if Guessed(x.answers, x.said) != x.right {
			t.Error(x)
		}
	}
}
