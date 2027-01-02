package video

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openregia/internal/carry"
)

// The list of the page goes on from one encoder to the next, and from one OpenRegia to the next: no piece is there twice, none is missing.
func TestShelf(t *testing.T) {
	dir := t.TempDir()
	zero := time.Now().Add(-30 * time.Second)
	// An encoder that begins a piece every second, from a second of the broadcast on. Each is ready when the next one begins.
	make := func(s *Shelf, from, to int, count uint64) {
		run, n := s.open(dir)
		for i := from; i < to; i++ {
			s.begin(int64(i-from)*1000, carry.Moment{At: time.Duration(i) * time.Second, Of: count}, zero.Add(time.Duration(i)*time.Second))
			if err := os.WriteFile(filepath.Join(dir, run+"_"+itoa(n+i-from)+".ts"), []byte(itoa(i)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	seen := func(s *Shelf) (list string, what []string) {
		list = string(s.File("video.m3u8"))
		for _, l := range strings.Split(list, "\n") {
			if strings.HasSuffix(l, ".ts") {
				b := s.File(l)
				if b == nil {
					b, _ = os.ReadFile(filepath.Join(dir, l))
				}
				what = append(what, string(b))
			}
		}
		return
	}
	one := &Shelf{}
	make(one, 0, 20, 7)
	if l, got := seen(one); strings.Join(got, " ") != "7 8 9 10 11 12 13 14 15 16 17 18" || !strings.Contains(l, "SEQUENCE:7\n") || strings.Contains(l, "DISCONTINUITY") {
		t.Fatal(got, l)
	}
	// It starts again a little before, as it does to have its sound in reserve: what people have is not there twice.
	make(one, 17, 24, 7)
	if l, got := seen(one); strings.Join(got, " ") != "11 12 13 14 15 16 17 18 19 20 21 22" || !strings.Contains(l, "MEDIA-SEQUENCE:11\n") || strings.Count(l, "#EXT-X-DISCONTINUITY\n") != 1 {
		t.Fatal(got, l)
	}
	// It runs ahead, and another program goes on.
	for i := 24; i < 50; i++ {
		run := one.run
		one.begin(int64(i-17)*1000, carry.Moment{At: time.Duration(i) * time.Second, Of: 7}, zero.Add(time.Duration(i)*time.Second))
		_ = os.WriteFile(filepath.Join(dir, run+"_"+itoa(one.next-1)+".ts"), []byte(itoa(i)), 0o600)
	}
	if _, got := seen(one); got[len(got)-1] != "29" {
		t.Fatal("something is there before its moment:", got)
	}
	left, files := one.Leave(time.Now(), "/hls/x/")
	lists, last := 0, time.Duration(-1)
	for _, f := range files {
		if strings.HasSuffix(f.Path, ".m3u8") {
			if lists++; last >= 0 && f.From != last {
				t.Errorf("between two lists: from %v to %v", last, f.From)
			}
			last = f.Until
		}
	}
	if lists < 18 || lists > 21 || last != 0 {
		t.Errorf("%d lists, the last one until %v", lists, last)
	}
	two := Restore(left, func(name string) []byte {
		for _, f := range files {
			if f.Path == "/hls/x/"+name {
				return f.Data
			}
		}
		return nil
	})
	zero = zero.Add(-8 * time.Second) // it took eight seconds
	for i := range two.list {
		two.list[i].Due = two.list[i].Due.Add(-8 * time.Second)
	}
	before, _ := seen(two)
	make(two, 36, 42, 7)
	l, got := seen(two)
	if strings.Join(got, " ") != "26 27 28 29 30 31 32 33 34 35 36 37" && strings.Join(got, " ") != "27 28 29 30 31 32 33 34 35 36 37 38" {
		t.Error(got)
	}
	if !strings.Contains(before, "MEDIA-SEQUENCE:26\n") || !strings.Contains(l, "SEQUENCE:26\n") && !strings.Contains(l, "SEQUENCE:27\n") || !strings.Contains(l, "DISCONTINUITY-SEQUENCE:1\n") {
		t.Error(before, l)
	}
	// Somebody who counts from another moment: after the last one that people have.
	n := strings.Count(l, ".ts")
	make(two, 5, 50, 8)
	if l, _ := seen(two); strings.Count(l, ".ts") != n {
		t.Error(l)
	}
}
