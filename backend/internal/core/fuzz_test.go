package core

import (
	"strings"
	"testing"
)

// What other people's servers and programs say.
func FuzzOutside(f *testing.F) {
	f.Add(`<?xml version="1.0"?><rss><channel><item><title>A</title><description>&lt;b&gt;B&lt;/b&gt;</description><pubDate>Fri, 01 Jan 2027 10:00:00 GMT</pubDate></item></channel></rss>`)
	f.Add(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><title type="html">A</title><updated>2027-01-01T10:00:00Z</updated></entry></feed>`)
	f.Add("[playlist]\nFile1=http://radio.example/a\nTitle1=A\nNumberOfEntries=1\n")
	f.Add("@badge-info=;display-name=Some\\sbody;id=1 :some!some@some.tmi.twitch.tv PRIVMSG #radio :hello")
	f.Add(`{"segments":[{"start":1,"end":2,"text":"hi","words":[{"word":"hi","start":1,"end":2}]}]}`)
	f.Add("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15")
	f.Fuzz(func(_ *testing.T, s string) {
		_, _ = readFeed(strings.NewReader(s))
		_, _ = readWhisper(strings.NewReader(s))
		parseRemoteList(s)
		parseTwitch(s)
		ParseUA(s)
		tags([]byte(s))
		OneLine(s)
		splitShoutPass(s)
	})
}
