package core

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"openregia/internal/video"
)

func TestReadWhisper(t *testing.T) {
	// "perché" arrives with its last letter split between two tokens, and "[_BEG_]" is not a word
	doc := `{"result":{"language":"it"},"transcription":[
	{"offsets":{"from":0,"to":3000},"text":"x","tokens":[
		{"text":"[_BEG_]","offsets":{"from":0,"to":0}},{"text":" Ciao","offsets":{"from":100,"to":400}},{"text":",","offsets":{"from":400,"to":450}},
		{"text":" perch","offsets":{"from":500,"to":800}},{"text":"` + "\xc3" + `","offsets":{"from":800,"to":850}},{"text":"` + "\xa9" + `","offsets":{"from":850,"to":900}},{"text":"?","offsets":{"from":900,"to":950}},
		{"text":" Bene","offsets":{"from":1200,"to":1500}},{"text":".","offsets":{"from":1500,"to":1550}}]},
	{"offsets":{"from":3000,"to":6000},"text":"x","tokens":[{"text":" [","offsets":{"from":3000,"to":3100}},{"text":"Musica","offsets":{"from":3100,"to":5000}},{"text":"]","offsets":{"from":5000,"to":5100}}]}]}`
	x, err := readWhisper(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Phrases) != 2 || x.Phrases[0].Text != "Ciao, perché?" || x.Phrases[1].Text != "Bene." || x.Language != "it" || x.Length != 6 {
		t.Fatalf("%+v", x)
	}
	if w := x.Phrases[0].Words; len(w) != 2 || w[1].From != 0.5 || w[1].To != 0.95 {
		t.Fatalf("%+v", w)
	}
}

func TestTalking(t *testing.T) {
	voice, music := []float64{}, []float64{}
	for i := range 500 {
		v := 0.2 + 0.1*rand.Float64()
		if i%14 > 9 { // between a syllable and the next
			v = 0.01
		}
		voice = append(voice, v)
		music = append(music, 0.2+0.08*math.Sin(float64(i)/8)+0.02*rand.Float64())
	}
	if !talking(voice) || talking(music) {
		t.Fatal(talking(voice), talking(music))
	}
}

func TestBestMoments(t *testing.T) {
	var p []Phrase
	at := 0.
	say := func(n int, music bool, end string) {
		x := Phrase{From: at, Music: music}
		for range n {
			x.Words = append(x.Words, video.Word{From: at, To: at + 0.35, Text: "word"})
			at += 0.4
		}
		x.To, x.Text = at, strings.TrimSpace(strings.Repeat("word ", n))+end
		p = append(p, x)
		at += 0.3
	}
	for range 12 {
		say(10, false, ".")
	}
	for range 8 {
		say(10, true, ".")
	}
	at += 5
	for range 12 {
		say(9, false, "?")
	}
	list := bestMoments(p)
	if len(list) < 2 {
		t.Fatal(list)
	}
	for i, m := range list {
		long := p[m.To].To - p[m.From].From
		if long < 14 || long > 62 {
			t.Fatal(m, long)
		}
		for j := m.From; j <= m.To; j++ {
			if p[j].Music {
				t.Fatal("there is music in", m)
			}
		}
		if i > 0 && m.From <= list[i-1].To {
			t.Fatal("they overlap", list)
		}
	}
	if bestMoments(nil) == nil {
		t.Fatal("the browser wants a list")
	}
}

func TestTighten(t *testing.T) {
	w := func(from, to float64, text string) video.Word { return video.Word{From: from, To: to, Text: text} }
	x := &Transcript{Length: 60, Phrases: []Phrase{
		{From: 1, To: 3, Words: []video.Word{w(1, 1.5, "after"), w(1.5, 3, "this.")}},            // the song begins under the last word
		{From: 31, To: 34, Words: []video.Word{w(31, 31.05, "Welcome"), w(31, 34, "back!")}},     // it is under the first ones
		{From: 34, To: 35, Words: []video.Word{w(34, 34.4, "We"), w(34.4, 35, "are")}},           // nothing around it
		{From: 35, To: 36, Words: []video.Word{w(35, 35.4, "here,"), w(35.4, 36, "everybody.")}}, // right as it is
	}}
	tighten(x)
	if p := x.Phrases[0]; p.From != 1 || p.To < 1.8 || p.To > 2.4 || p.Words[0].To != 1.5 {
		t.Error("before the song", p)
	}
	if p := x.Phrases[1]; p.To != 34 || p.From < 32 || p.From != p.Words[0].From || p.Words[0].To != p.Words[1].From {
		t.Error("after the song", p)
	}
	if p := x.Phrases[2]; p.From != 34 || p.To != 35 || p.Words[1].From != 34.4 {
		t.Error("in the middle", p)
	}
	if p := x.Phrases[3]; p.From != 35 || p.To != 36 {
		t.Error("the last one", p)
	}
}
