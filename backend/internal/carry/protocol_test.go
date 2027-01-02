//go:build unix

package carry

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// What the two programs say to each other, by the number of the carrier. Replacing the carrier disconnects everybody, so its number
// changes only when it has to, and never by chance.
//
// If this fails, something that travels between OpenRegia and the carrier has changed. If a version with this number is out, raise
// Protocol and the name of the image in docker-compose.yml, and say in the news that this update disconnects who is listening: the
// release refuses a carrier with other code and the same number (.github/images.sh). If it is not out yet, write the new shape here.
var shapes = map[int]string{3: "2829d9d34abf8553"}

func shapeOf(all ...any) string {
	h := sha256.New()
	seen := map[reflect.Type]bool{}
	var write func(t reflect.Type)
	write = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map || t.Kind() == reflect.Array {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] || t.PkgPath() != reflect.TypeFor[Order]().PkgPath() {
			return
		}
		seen[t] = true
		for i := range t.NumField() {
			if f := t.Field(i); f.IsExported() {
				fmt.Fprintln(h, t.Name(), f.Name, f.Type, f.Tag)
				write(f.Type)
			}
		}
	}
	for _, x := range all {
		if t := reflect.TypeOf(x); t.Kind() == reflect.Struct {
			write(t)
		} else {
			fmt.Fprintln(h, x)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func TestTheNumberOfTheCarrierNeverChangesByChance(t *testing.T) {
	got := shapeOf(Order{}, Event{}, Stock{}, Spare{}, Notice{}, Listener{}, back{}, booking{}, Moment{},
		order, start, piece, card, bye, stockIn, stockOut, spareIn, spareOut, noticeIn, voiceIn, ahead, momentName, biggest)
	if want, ok := shapes[Protocol]; !ok || got != want {
		t.Errorf("carrier %d is now %q, and was %q: read above what to do", Protocol, got, want)
	}
	// The image is made from the packages that this one needs, and from those only: nobody else would notice that one is missing.
	for _, file := range []string{"carrier/Dockerfile", ".github/images.sh"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", file))
		if err != nil {
			continue
		}
		mine, _ := filepath.Glob("*.go")
		for _, name := range mine {
			code, _ := os.ReadFile(name)
			for _, m := range regexp.MustCompile(`"openregia/(internal/\w+)"`).FindAllSubmatch(code, -1) {
				if !strings.HasSuffix(name, "_test.go") && !strings.Contains(string(b), "backend/"+string(m[1])) {
					t.Errorf("%s does not know %s, which %s needs", file, m[1], name)
				}
			}
		}
	}
	// The image has the same number, and it is never lower than the last one that people have.
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docker-compose.yml"))
	if err != nil {
		t.Skip("docker-compose.yml is not here")
	}
	if m := regexp.MustCompile(`:carrier-(\d+)`).FindSubmatch(b); m == nil || string(m[1]) != fmt.Sprint(Protocol) {
		t.Errorf("docker-compose.yml has %s, and this is carrier %d", m, Protocol)
	}
}
