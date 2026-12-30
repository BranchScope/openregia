package core

import "testing"

func TestParseTwitch(t *testing.T) {
	for line, want := range map[string]ChatMessage{
		`@badge-info=;display-name=Anna\sB;id=x1;mod=0 :anna!anna@anna.tmi.twitch.tv PRIVMSG #radio :Hello: how are you?`: {ID: "x1", Author: "Anna B", Text: "Hello: how are you?"},
		":bob!bob@bob.tmi.twitch.tv PRIVMSG #radio :\x01ACTION dances\x01":                                                {Author: "bob", Text: "dances"},
	} {
		got, ok := parseTwitch(line)
		want.Platform = "twitch"
		if !ok || got != want {
			t.Errorf("%q: %+v", line, got)
		}
	}
	for _, line := range []string{"", "@a=b", ":tmi.twitch.tv 001 justinfan1 :Welcome", ":x!x@x JOIN #radio", "@a=b :x PRIVMSG #radio"} {
		if m, ok := parseTwitch(line); ok {
			t.Errorf("%q is not a comment: %+v", line, m)
		}
	}
}
