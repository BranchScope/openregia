package api

import "testing"

// Nothing written is the top folder, not a folder called "untitled".
func TestCleanDir(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", " ": "", "Rock": "Rock", "/Rock/ Old /": "Rock/Old", "../Rock//a:b": "Rock/a_b", "Rock/ /Old": "Rock/Old", "Rock/...": "Rock/untitled"} {
		if got := cleanDir(in); got != want {
			t.Errorf("%q: %q instead of %q", in, got, want)
		}
	}
}
