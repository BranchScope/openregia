package liq

import (
	"os"
	"strings"
	"testing"

	"openregia/internal/model"
)

// A station that does not use it has the same script as before, and only the numbers can change without starting again.
func TestEar(t *testing.T) {
	p := sample()
	if s := Generate(p); strings.Contains(s, "openregia_ear") || strings.Contains(s, "own_auto") || strings.Contains(s, "openregia_untouched") {
		t.Fatal("something of a sound that nobody asked for")
	}
	p.Mounts[5].Sound = "plain"
	if s := Generate(p); strings.Contains(s, "openregia_untouched") {
		t.Fatal("where nothing changes the music there is nothing to leave out")
	}
	write := func(name string) string {
		s := Generate(p)
		if dir := os.Getenv("LIQ_OUT"); dir != "" {
			os.WriteFile(dir+"/"+name+".liq", []byte(s), 0o644)
			if !strings.HasPrefix(name, "sleeping") {
				os.WriteFile(dir+"/"+name+"_stock.liq", []byte(Stock(p.Station.Broadcast, []string{"/m/a.mp3"}, "/tmp/o.pcm", 60)), 0o644)
				os.WriteFile(dir+"/"+name+"_try.liq", []byte(Try(p.Station.Broadcast, []string{"/m/a.mp3"}, &Own{}, &Own{ID: "x", Ear: EarStarts[0].Ear}, "/tmp/try.sock", "/tmp/a", "/tmp/b")), 0o644)
			}
		}
		return s
	}
	b := &p.Station.Broadcast
	b.Processing, b.Ear = "ear", EarStarts[1].Ear
	one := write("ear")
	if !strings.Contains(one, `mount="/pero/flac", encoding="UTF-8", send_icy_metadata=false, public=false, sound_6)`) || !strings.Contains(one, "sound_6 = (openregia_untouched:source)") {
		t.Fatal("the FLAC is not left as it is")
	}
	p.Mounts[0].Sound, p.Mounts[0].Ear = "ear", EarStarts[2].Ear
	b.HLSSound, b.HLSEar = "ear", EarStarts[3].Ear
	two := write("ear_and_more")
	if strings.Contains(two, "own_1_on") || !strings.Contains(two, "own_auto_on") {
		t.Fatal("only what OpenRegia encodes rests")
	}
	p.Mounts[0].Ear.EQ[0], b.Ear.Louder, b.HLSEar.Even = 5, 2, false
	three := Generate(p)
	if two == three || Settled(two) != Settled(three) || Settled(one) == Settled(two) {
		t.Fatal("moving a slider must not ask to start again, and a new sound must")
	}
	b.EncodeOnDemand, b.Processing = true, "radio"
	if s := write("sleeping"); !strings.Contains(s, "own_1_on") || strings.Contains(s, `id="mount_1"`) || !strings.Contains(s, "sound_6") {
		t.Fatal("an address that sleeps has a sound that sleeps")
	}
	// Going from the sound of the station to another is at the same sample: what delays one delays both.
	for how, late := range map[string]bool{"none": false, "soft": true, "radio": true, "voice": false, "ear": false} {
		b.Processing = how
		if s := Generate(p); strings.Contains(s, "normalize(id=") != late || strings.Contains(s, "openregia_untouched = (delay_line({0.}, radio):source)") != late {
			t.Fatal(how, "does not wait as long as the others")
		}
	}
}

func TestEarValues(t *testing.T) {
	c := model.DefaultBroadcast()
	v := earValues(model.Ear{}, &c)
	for i := range 3 {
		if v[9+3*i] != 1 || v[10+3*i] != 0 {
			t.Fatal("without compression nothing must change", v)
		}
	}
	if len(v) != 20 || v[6] != 0 || v[19] != 0 {
		t.Fatal(v)
	}
	x := model.Ear{EQ: [6]float64{99}, Squeeze: [3]float64{-1, 99}, Speed: 50, Louder: 50}
	if x.Kept(); x.EQ[0] != 12 || x.Squeeze[0] != 0 || x.Squeeze[1] != 10 || x.Speed != 10 || x.Louder != 8 {
		t.Fatal(x)
	}
	if s := EarCommand("5", x, &c); !strings.HasPrefix(s, "openregia.ear 5 12.000 ") || len(strings.Fields(s)) != 22 {
		t.Fatal(s)
	}
}
