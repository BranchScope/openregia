package core

import (
	"strings"
	"testing"
)

func TestOnlySQL(t *testing.T) {
	long := strings.Repeat("x", 1<<17) + "\\unrestrict stays: it is in the middle of a line"
	var b strings.Builder
	if err := onlySQL(&b, strings.NewReader("-- dump\n\\restrict abc\nSELECT 1;\n"+long+"\n\\unrestrict abc\n\\! touch /tmp/no\nlast"), nil); err != nil {
		t.Fatal(err)
	}
	first, rest, _ := strings.Cut(b.String(), "\n")
	rest, ok := strings.CutPrefix(rest, "DROP FUNCTION IF EXISTS public.openregia_changed() CASCADE;\nDROP FUNCTION IF EXISTS public.openregia_remember() CASCADE; DROP TABLE IF EXISTS public.openregia_undo;\n"+dropAll+"\n")
	if !ok {
		t.Error("the changes of the continuous backup are not taken away")
	}
	if key, ok := strings.CutPrefix(first, "\\restrict "); !ok || len(key) < 32 || strings.ContainsAny(key, "-_ ") {
		t.Errorf("it doesn't start with the lock: %q", first)
	}
	if want := "-- dump\nSELECT 1;\n" + long + "\n\\! touch /tmp/no\nlast"; rest != want {
		t.Errorf("the rest changed: %.200q", rest)
	}
}
