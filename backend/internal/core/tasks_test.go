package core

import (
	"os"
	"regexp"
	"testing"
)

// A job that is listed twice runs twice at the same moment.
func TestJobsOnce(t *testing.T) {
	b, err := os.ReadFile("tasks.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`guard\("([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
		if seen[m[1]] {
			t.Errorf("%q is there twice", m[1])
		}
		seen[m[1]] = true
	}
	if len(seen) < 40 {
		t.Errorf("only %d jobs were read", len(seen))
	}
}
