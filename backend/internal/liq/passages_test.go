package liq

import (
	"os"
	"strings"
	"testing"

	"openregia/internal/model"
)

func TestPassages(t *testing.T) {
	dir := os.Getenv("LIQ_OUT")
	for _, cf := range []string{"none", "normal", "smart"} {
		for _, pr := range []string{"none", "radio", "ear"} {
			c := model.DefaultBroadcast()
			c.CrossfadeType, c.Processing = cf, pr
			s := Passages(c, []Passage{{[]string{`annotate:title="#{evil}":/a.mp3`, "/b.mp3"}, "/tmp/1.wav"}, {[]string{"/b.mp3", "/c.mp3"}, "/tmp/2.wav"}})
			if strings.Contains(s, "#{evil}") || strings.Count(s, "  joint(") != 2 || strings.Contains(s, "openregia_cross") != (cf != "none") || strings.Contains(s, "def openregia_ear(") != (pr == "ear") {
				t.Fatal(s)
			}
			if dir != "" {
				os.WriteFile(dir+"/joints_"+cf+"_"+pr+".liq", []byte(s), 0o644)
			}
		}
	}
}
