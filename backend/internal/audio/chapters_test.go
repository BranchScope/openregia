package audio

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// readChapters asks ffprobe, which knows nothing of how they were written.
func readChapters(t *testing.T, b []byte) (out []Mark, title string, ok bool) {
	f := filepath.Join(t.TempDir(), "a.mp3")
	if err := os.WriteFile(f, b, 0o644); err != nil {
		t.Fatal(err)
	}
	j, err := exec.Command("ffprobe", "-v", "error", "-show_chapters", "-show_format", "-of", "json", f).Output()
	if err != nil {
		return nil, "", false
	}
	var r struct {
		Chapters []struct {
			Start float64 `json:"start"`
			Tags  struct{ Title string }
		}
		Format struct{ Tags struct{ Title string } }
	}
	if err := json.Unmarshal(j, &r); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Chapters {
		out = append(out, Mark{c.Start / 1000, c.Tags.Title})
	}
	return out, r.Format.Tags.Title, true
}

func TestWithChapters(t *testing.T) {
	sound := bytes.Repeat(append([]byte{0xff, 0xfb, 0x90, 0xc4}, make([]byte, 413)...), 400) // ten seconds of silence
	tag := func(version, flags byte, size uint32) []byte {
		return append([]byte{'I', 'D', '3', version, 0, flags}, byte(size>>21&127), byte(size>>14&127), byte(size>>7&127), byte(size&127))
	}
	title := []byte{'T', 'I', 'T', '2', 0, 0, 0, 5, 0, 0, 0, 'S', 'h', 'o', 'w'}
	old := append(append(tag(3, 0, 300), title...), make([]byte, 300-len(title))...) // with the empty space that programs leave
	marks := []Mark{{0, "Città e mare"}, {3.5, "音楽 🎵"}, {7, "End"}}
	for name, x := range map[string]struct {
		front []byte
		more  int64
	}{"no tags": {nil, 10}, "version 3": {old, 0}, "version 4": {append(append(tag(4, 0, 300), title...), make([]byte, 300-len(title))...), 0}} {
		file := append(bytes.Clone(x.front), sound...)
		r, err := WithChapters(bytes.NewReader(file), marks, 10.4)
		if err != nil {
			t.Fatal(name, err)
		}
		whole, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(name, err)
		}
		if int64(len(whole)) != int64(len(file))+ChapterBytes(marks, 10.4)+x.more || !bytes.HasSuffix(whole, sound) {
			t.Errorf("%s: %d bytes instead of %d", name, len(whole), int64(len(file))+ChapterBytes(marks, 10.4)+x.more)
		}
		if n, err := r.Seek(0, io.SeekEnd); err != nil || n != int64(len(whole)) {
			t.Errorf("%s: the end is at %d", name, n)
		}
		for _, at := range []int64{0, 7, 100, int64(len(whole) - len(sound) - 1), int64(len(whole) - 5)} { // pieces, from anywhere
			if _, err := r.Seek(at, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 64)
			n, _ := io.ReadFull(r, b)
			if !bytes.Equal(b[:n], whole[at:at+int64(n)]) {
				t.Errorf("%s: another sound from %d", name, at)
			}
		}
		got, said, ok := readChapters(t, whole)
		if !ok {
			t.Log("no ffprobe here")
			continue
		}
		if len(got) != 3 || got[0] != marks[0] || got[1] != marks[1] || got[2] != marks[2] || x.front != nil && said != "Show" {
			t.Errorf("%s: %v, %q", name, got, said)
		}
	}
	odd := append(append(tag(2, 0, 20), make([]byte, 20)...), sound...) // version 2 has no chapters
	r, err := WithChapters(bytes.NewReader(odd), marks, 10)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(r); !bytes.Equal(b, odd) {
		t.Error("a file that cannot have them changed")
	}
}
