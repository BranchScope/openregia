package core

import (
	"errors"
	"testing"
	"time"
)

func TestKept(t *testing.T) {
	var k kept[int]
	n, broken := 0, false
	get := func(age time.Duration) int {
		return k.get(age, func() (int, error) {
			if n++; broken {
				return -1, errors.New("no database")
			}
			return n, nil
		})
	}
	if a, b := get(time.Hour), get(time.Hour); a != 1 || b != 1 {
		t.Fatalf("read twice: %d %d", a, b)
	}
	if k.forget(); get(time.Hour) != 2 {
		t.Fatal("a change was not noticed")
	}
	k.forget()
	if broken = true; get(time.Hour) != 2 || get(time.Hour) != 2 || n != 4 {
		t.Fatalf("while the database is down the last value stays, and every call tries: %d", n)
	}
	if broken = false; get(time.Hour) != 5 {
		t.Fatal("back, but the old value is still there")
	}
	if time.Sleep(2 * time.Millisecond); get(time.Millisecond) != 6 {
		t.Fatal("too old, but not read again")
	}
}
