package paper

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/sfnt"

	"openregia/internal/video"
)

func TestFile(t *testing.T) {
	d := New("Prova – 試し", video.FontFiles(false), video.FontFiles(true))
	d.Box(40, 40, 200, 2, color.RGBA{228, 87, 46, 255})
	d.Picture(image.NewNRGBA(image.Rect(0, 0, 30, 10)), 40, 50, 90, 90)
	d.Text(40, 120, 20, true, color.Black, "Città perché €1.250,00")
	d.Text(40, 150, 11, false, color.Black, "Łódź şğı ñ – “ok”")
	d.Page()
	d.Text(40, 120, 11, false, color.Black, "second")
	b := d.Bytes()
	if out := os.Getenv("PAPER_OUT"); out != "" {
		_ = os.WriteFile(out, b, 0o644)
	}
	if !bytes.HasPrefix(b, []byte("%PDF-1.7\n")) || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		t.Fatal("not a file")
	}
	// Every object is where the index says.
	at, _ := strconv.Atoi(string(regexp.MustCompile(`startxref\n(\d+)`).FindSubmatch(b)[1]))
	rows := strings.Split(string(b[at:]), "\n")
	n, _ := strconv.Atoi(strings.Fields(rows[1])[1])
	for i := 1; i < n; i++ {
		from, _ := strconv.Atoi(strings.Fields(rows[2+i])[0])
		if want := fmt.Sprintf("%d 0 obj\n", i); !bytes.HasPrefix(b[from:], []byte(want)) {
			t.Errorf("object %d is not at %d", i, from)
		}
	}
	all := ""
	for _, m := range regexp.MustCompile(`(?s)/Length (\d+) /Filter.*?stream\n`).FindAllSubmatchIndex(b, -1) {
		size, _ := strconv.Atoi(string(b[m[2]:m[3]]))
		z, err := zlib.NewReader(bytes.NewReader(b[m[1] : m[1]+size]))
		if err != nil {
			t.Fatal(err)
		}
		x, err := io.ReadAll(z)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.HasPrefix(x, []byte{0, 1, 0, 0}) { // a font: what is left can still be drawn
			if _, err := sfnt.Parse(append(x, 0)); err != nil && !strings.Contains(err.Error(), "cmap") && !strings.Contains(err.Error(), "required") {
				t.Errorf("the small font: %v", err)
			}
			continue
		}
		all += string(x)
	}
	for _, r := range []rune{'à', '€', 'Ł', 'ş'} { // it can be copied
		if !strings.Contains(all, fmt.Sprintf("<%04X>", r)) {
			t.Errorf("%c cannot be copied", r)
		}
	}
	if len(b) > 200_000 {
		t.Errorf("%d bytes", len(b))
	}
}

func TestWrap(t *testing.T) {
	d := New("", video.FontFiles(false), video.FontFiles(true))
	for _, s := range []string{"one two three four five six seven eight nine ten", strings.Repeat("x", 200), "first\n\nsecond"} {
		l := d.Wrap(s, 10, 100, false)
		for _, x := range l {
			if d.Long(x, 10, false) > 100 {
				t.Errorf("%q does not fit", x)
			}
		}
		if got, want := strings.Join(strings.Fields(strings.Join(l, " ")), ""), strings.Join(strings.Fields(s), ""); got != want {
			t.Errorf("%q became %q", s, l)
		}
	}
}
