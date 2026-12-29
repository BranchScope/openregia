package core

import "testing"

// Titles in different alphabets must not count as duplicates (AzuraCast #6499).
func TestSongID(t *testing.T) {
	if SongID("Кино", "Группа крови") == SongID("Кино", "Пачка сигарет") || SongID("椎名林檎", "丸ノ内") == SongID("椎名林檎", "本能") {
		t.Fatal("non-Latin tracks mixed up with each other")
	}
	if SongID("Però", "Città!") != SongID("PERÒ ", "città") {
		t.Fatal("case and punctuation must not matter")
	}
	if SongID("A", "???") == SongID("A", "!!!") && SongID("", "???") == SongID("", "!!!") {
		t.Fatal("titles made only of symbols mixed up")
	}
}

func TestNames(t *testing.T) {
	if s := Slug("Radio Però, la città!"); s != "radio-pero-la-citta" {
		t.Fatal(s)
	}
	if s := SafeName("../a/b:c.mp3"); s != "_a_b_c.mp3" {
		t.Fatal(s)
	}
}

func TestPassword(t *testing.T) {
	h := HashPassword("sample-1234")
	if !CheckPassword(h, "sample-1234") || CheckPassword(h, "sample-1235") || CheckPassword("", "") {
		t.Fatal("password check")
	}
}

func TestIPRules(t *testing.T) {
	r := []string{"10.0.0.0/8", "1.2.3.4", " 2001:db8::/32 "}
	for ip, want := range map[string]bool{"10.9.9.9": true, "1.2.3.4": true, "1.2.3.5": false, "2001:db8::1": true, "nonsense": false} {
		if matchIP(r, ip) != want {
			t.Errorf("%s", ip)
		}
	}
}
