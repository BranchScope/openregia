package audio

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// frames are some pieces of an MP3 at 128 kbps, 44100 Hz: only how they begin matters here.
func frames(n int) []byte {
	return bytes.Repeat(append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 413)...), n)
}

func tag(size int) []byte {
	return append([]byte{'I', 'D', '3', 3, 0, 0, byte(size >> 21 & 0x7f), byte(size >> 14 & 0x7f), byte(size >> 7 & 0x7f), byte(size & 0x7f)}, make([]byte, size)...)
}

// What a file is comes from how it begins, never from its name.
func TestKindOf(t *testing.T) {
	wav, flac := "RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00", "fLaC\x00\x00\x00\x22\x10\x00\x10\x00\x00\x00"
	for name, x := range map[string]struct{ in, want string }{
		"wav": {wav, "wav"}, "a large wav": {strings.Replace(wav, "RIFF", "RF64", 1), "wav"}, "flac": {flac, "flac"}, "mp3": {string(frames(4)), "mp3"},
		"an mp3 after a tag": {string(tag(300)) + string(frames(4)), "mp3"}, "after two": {string(tag(20)) + string(tag(300)) + string(frames(4)), "mp3"}, "after some zeros": {strings.Repeat("\x00", 900) + string(frames(4)), "mp3"},
		"a flac after a tag": {string(tag(300)) + flac, "flac"}, "a tag larger than the file": {string(tag(300))[:200], ""},
		"a wav after a tag is no wav": {string(tag(300)) + wav, ""}, "two frames": {string(frames(2)), ""}, "one frame and something else": {string(frames(1)) + strings.Repeat("hello", 300), ""},
		"avi": {"RIFF\x24\x00\x00\x00AVI LIST", ""}, "ogg": {"OggS\x00\x02" + strings.Repeat("\x00", 60), ""}, "mp4": {"\x00\x00\x00\x20ftypisom" + strings.Repeat("\x00", 60), ""}, "a list": {"#EXTM3U\nfile:///etc/passwd\n", ""},
		"a list for ffmpeg": {"ffconcat version 1.0\nfile x\n", ""}, "a page": {"<html><body>hello</body></html>", ""}, "almost nothing": {"fLaC", ""}, "nothing": {"", ""},
	} {
		if got := KindOf(strings.NewReader(x.in)); got != x.want {
			t.Errorf("%s: %q, not %q", name, got, x.want)
		}
	}
}

func TestMP3Frame(t *testing.T) {
	for head, want := range map[string]int{"\xff\xfb\x90\x00": 417, "\xff\xfb\x92\x00": 418, "\xff\xf3\x80\x00": 208, "\xff\xfb\xf0\x00": 0, "\xff\xfb\x00\x00": 0, "\xff\xfb\x9c\x00": 0, "\xff\xfd\x90\x00": 0, "\xff\xeb\x90\x00": 0, "\xff\x00\x90\x00": 0} {
		if got := mp3Frame([]byte(head)); got != want {
			t.Errorf("% x: %d, not %d", head, got, want)
		}
	}
}

func TestReceiveRefuses(t *testing.T) { // before any other program sees the file
	p := t.TempDir() + "/song.wav"
	_ = os.WriteFile(p, []byte("#EXTM3U\nfile:///etc/passwd\n"), 0o600)
	if _, err := Receive(t.Context(), p, t.TempDir()+"/1", 60); err != errNoMusic {
		t.Error(err)
	}
}
