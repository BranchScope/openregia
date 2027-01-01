// Package paper writes a PDF: text in every alphabet of the interface, lines and a picture. Only the letters that are used go in the
// file, so it stays small and its text can be searched and copied.
package paper

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"strings"
	"unicode/utf16"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// An A4 sheet, in points. The origin is at the top left, as on a screen.
const (
	Width  = 595.28
	Height = 841.89
)

// Doc is a file that is being written. Not safe for concurrent use.
type Doc struct {
	title string
	fonts [2][]*typeface // normal, heavy: the first one that has a letter writes it
	pages []*bytes.Buffer
	pics  []image.Image
	buf   sfnt.Buffer
}

type typeface struct {
	file []byte
	font *sfnt.Font
	name string
	used map[sfnt.GlyphIndex]rune
}

// New begins a file with its first page. Files that are not fonts are left out.
func New(title string, normal, heavy [][]byte) *Doc {
	d := &Doc{title: title}
	for i, l := range [][][]byte{normal, heavy} {
		for _, b := range l {
			if f, err := sfnt.Parse(b); err == nil && readTables(b)["glyf"] != nil {
				d.fonts[i] = append(d.fonts[i], &typeface{file: b, font: f, name: fmt.Sprintf("F%d%d", i, len(d.fonts[i])), used: map[sfnt.GlyphIndex]rune{}})
			}
		}
	}
	d.Page()
	return d
}

// Page begins another page.
func (d *Doc) Page() { d.pages = append(d.pages, &bytes.Buffer{}) }

// Pages tells how many there are.
func (d *Doc) Pages() int { return len(d.pages) }

func (d *Doc) out() *bytes.Buffer { return d.pages[len(d.pages)-1] }

func pick(heavy bool) int {
	if heavy {
		return 1
	}
	return 0
}

// glyph finds who writes a letter, and how wide it is for every point of size.
func (d *Doc) glyph(r rune, heavy bool) (*typeface, sfnt.GlyphIndex, float64) {
	l := d.fonts[pick(heavy)]
	for _, f := range l {
		if g, err := f.font.GlyphIndex(&d.buf, r); err == nil && g != 0 {
			return f, g, d.advance(f, g)
		}
	}
	if r != '?' && len(l) > 0 {
		return d.glyph('?', heavy)
	}
	return nil, 0, 0
}

func (d *Doc) advance(f *typeface, g sfnt.GlyphIndex) float64 {
	w, err := f.font.GlyphAdvance(&d.buf, g, fixed.I(1000), font.HintingNone)
	if err != nil {
		return 0
	}
	return float64(w) / 64 / 1000
}

// Long is how much room a text takes.
func (d *Doc) Long(s string, size float64, heavy bool) (w float64) {
	for _, r := range s {
		_, _, a := d.glyph(r, heavy)
		w += a * size
	}
	return w
}

// Text writes on one line. y is where the letters stand.
func (d *Doc) Text(x, y, size float64, heavy bool, c color.Color, s string) {
	b := d.out()
	fmt.Fprintf(b, "BT %s rg 1 0 0 1 %.2f %.2f Tm", tint(c), x, Height-y)
	var now *typeface
	run := ""
	flush := func() {
		if run != "" {
			fmt.Fprintf(b, " /%s %.2f Tf <%s> Tj", now.name, size, run)
			run = ""
		}
	}
	for _, r := range s {
		f, g, _ := d.glyph(r, heavy)
		if f == nil {
			continue
		}
		if f != now {
			flush()
			now = f
		}
		if _, ok := f.used[g]; !ok {
			f.used[g] = r
		}
		run += fmt.Sprintf("%04X", uint16(g))
	}
	flush()
	b.WriteString(" ET\n")
}

// Wrap breaks a text into lines that fit. It keeps the ones that are already there.
func (d *Doc) Wrap(s string, size, room float64, heavy bool) (out []string) {
	for _, l := range strings.Split(s, "\n") {
		line := ""
		for _, w := range strings.Fields(l) {
			if next := strings.TrimSpace(line + " " + w); d.Long(next, size, heavy) <= room {
				line = next
				continue
			}
			if line != "" {
				out = append(out, line)
			}
			line = ""
			for _, r := range w { // a word longer than the line, or a language without spaces
				if d.Long(line+string(r), size, heavy) > room && line != "" {
					out = append(out, line)
					line = ""
				}
				line += string(r)
			}
		}
		out = append(out, line)
	}
	return out
}

// Box fills a rectangle. With a small height it is a line.
func (d *Doc) Box(x, y, w, h float64, c color.Color) {
	fmt.Fprintf(d.out(), "%s rg %.2f %.2f %.2f %.2f re f\n", tint(c), x, Height-y-h, w, h)
}

// Picture draws an image inside a rectangle, as large as it can be, against its left side.
func (d *Doc) Picture(img image.Image, x, y, w, h float64) {
	b := img.Bounds()
	if b.Empty() {
		return
	}
	k := min(w/float64(b.Dx()), h/float64(b.Dy()))
	w, h = float64(b.Dx())*k, float64(b.Dy())*k
	d.pics = append(d.pics, img)
	fmt.Fprintf(d.out(), "q %.2f 0 0 %.2f %.2f %.2f cm /P%d Do Q\n", w, h, x, Height-y-h, len(d.pics)-1)
}

func tint(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("%.3f %.3f %.3f", float64(r)/65535, float64(g)/65535, float64(b)/65535)
}

// ---------------------------------------------------------------- the file

type writer struct {
	bytes.Buffer
	at []int
}

// add writes an object and returns its number. more goes in its dictionary when it is a stream.
func (w *writer) add(body string) int { return w.put(len(w.at)+1, body) }

func (w *writer) put(n int, body string) int {
	for len(w.at) < n {
		w.at = append(w.at, 0)
	}
	w.at[n-1] = w.Len()
	fmt.Fprintf(w, "%d 0 obj\n%s\nendobj\n", n, body)
	return n
}

func (w *writer) stream(more string, data []byte) int {
	var z bytes.Buffer
	c := zlib.NewWriter(&z)
	_, _ = c.Write(data)
	_ = c.Close()
	return w.add(fmt.Sprintf("<< /Length %d /Filter /FlateDecode %s >>\nstream\n%s\nendstream", z.Len(), more, z.Bytes()))
}

// Bytes finishes the file.
func (d *Doc) Bytes() []byte {
	w := &writer{}
	w.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	const tree, catalog, info = 1, 2, 3
	w.at = make([]int, info)
	var fonts, pics, kids strings.Builder
	for _, l := range d.fonts {
		for _, f := range l {
			if len(f.used) > 0 {
				fmt.Fprintf(&fonts, "/%s %d 0 R ", f.name, d.writeFont(w, f))
			}
		}
	}
	for i, p := range d.pics {
		fmt.Fprintf(&pics, "/P%d %d 0 R ", i, writePicture(w, p))
	}
	for _, p := range d.pages {
		text := w.stream("", p.Bytes())
		fmt.Fprintf(&kids, "%d 0 R ", w.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.2f %.2f] /Contents %d 0 R /Resources << /Font << %s>> /XObject << %s>> >> >>", tree, Width, Height, text, fonts.String(), pics.String())))
	}
	w.put(tree, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), len(d.pages)))
	w.put(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R /ViewerPreferences << /DisplayDocTitle true >> >>", tree))
	w.put(info, fmt.Sprintf("<< /Title %s /Producer (OpenRegia) >>", wide(d.title)))
	xref := w.Len()
	fmt.Fprintf(w, "xref\n0 %d\n0000000000 65535 f \n", len(w.at)+1)
	for _, at := range w.at {
		fmt.Fprintf(w, "%010d 00000 n \n", at)
	}
	fmt.Fprintf(w, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(w.at)+1, catalog, info, xref)
	return w.Bytes()
}

// wide writes a text outside the pages, such as the title.
func wide(s string) string {
	out := "<FEFF"
	for _, u := range utf16.Encode([]rune(s)) {
		out += fmt.Sprintf("%04X", u)
	}
	return out + ">"
}

func writePicture(w *writer, img image.Image) int {
	b := img.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over) // what one sees through is white, as the paper
	rgb := make([]byte, 0, b.Dx()*b.Dy()*3)
	for i := 0; i < len(flat.Pix); i += 4 {
		rgb = append(rgb, flat.Pix[i:i+3]...)
	}
	return w.stream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8", b.Dx(), b.Dy()), rgb)
}

func (d *Doc) writeFont(w *writer, f *typeface) int {
	used := make([]sfnt.GlyphIndex, 0, len(f.used))
	for g := range f.used {
		used = append(used, g)
	}
	slices.Sort(used)
	var widths, names strings.Builder
	for _, g := range used {
		fmt.Fprintf(&widths, "%d [%.0f] ", g, d.advance(f, g)*1000)
	}
	for part := range slices.Chunk(used, 100) { // the most that one block may have
		fmt.Fprintf(&names, "%d beginbfchar\n", len(part))
		for _, g := range part {
			fmt.Fprintf(&names, "<%04X> <", g)
			for _, u := range utf16.Encode([]rune{f.used[g]}) {
				fmt.Fprintf(&names, "%04X", u)
			}
			names.WriteString(">\n")
		}
		names.WriteString("endbfchar\n")
	}
	small := subset(f.file, used)
	file := w.stream(fmt.Sprintf("/Length1 %d", len(small)), small)
	// The six letters before the name say that it is not the whole font.
	name := "OPENRG+" + f.name
	about := w.add(fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [-500 -300 1500 1100] /ItalicAngle 0 /Ascent 900 /Descent -250 /CapHeight 700 /StemV 80 /FontFile2 %d 0 R >>", name, file))
	letters := w.add(fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW 0 /W [%s] /CIDToGIDMap /Identity >>", name, about, widths.String()))
	text := w.stream("", []byte("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n"+names.String()+"endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n"))
	return w.add(fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", name, letters, text))
}
