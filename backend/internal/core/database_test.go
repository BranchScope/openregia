package core

import (
	"maps"
	"slices"
	"testing"
)

func TestWishes(t *testing.T) {
	for _, x := range []struct {
		memory  int
		size    int
		small   bool
		buffers string
		work    string
	}{{985, 9000, true, "32MB", "4MB"}, {985, 9000, false, "123MB", "4MB"}, {3900, 9000, false, "487MB", "15MB"}, {16000, 20, false, "128MB", "32MB"}, {16000, 300, false, "512MB", "32MB"}, {16000, 9000, false, "2000MB", "32MB"}, {128000, 9000, false, "2048MB", "32MB"}} {
		if w := wishes(x.memory, x.size, x.small); w["shared_buffers"] != x.buffers || w["work_mem"] != x.work {
			t.Errorf("%d MB for %d: %v", x.memory, x.size, w)
		}
	}
}

func TestTheirs(t *testing.T) {
	const conf, auto = "/var/lib/postgresql/data/postgresql.conf", "/var/lib/postgresql/data/postgresql.auto.conf"
	names := []string{"shared_buffers", "work_mem", "maintenance_work_mem"}
	for _, x := range []struct {
		name    string
		lines   []written
		command string
		own     map[string]string
		want    []string
	}{
		{"as it comes", []written{{"shared_buffers", "128MB", conf}}, "postgres", nil, nil},
		{"written in the file", []written{{"shared_buffers", "1GB", conf}, {"work_mem", "8MB", conf}}, "postgres", nil, []string{"shared_buffers", "work_mem"}},
		{"ours", []written{{"shared_buffers", "128MB", conf}, {"shared_buffers", "500MB", auto}}, "postgres", map[string]string{"shared_buffers": "500MB"}, nil},
		{"changed after us", []written{{"shared_buffers", "600MB", auto}}, "postgres", map[string]string{"shared_buffers": "500MB"}, []string{"shared_buffers"}},
		{"on the command line", nil, `/usr/local/bin/postgres "-c" "work-mem=64MB"`, nil, []string{"work_mem"}},
		{"another one with a longer name", nil, `postgres "-c" "maintenance_work_mem=64MB"`, nil, []string{"maintenance_work_mem"}},
		{"of the user", []written{{"work_mem", "", "role"}}, "postgres", nil, []string{"work_mem"}},
	} {
		got := theirs(x.lines, x.command, x.own, names)
		maps.DeleteFunc(got, func(_ string, v bool) bool { return !v })
		if l := slices.Sorted(maps.Keys(got)); !slices.Equal(l, slices.Sorted(slices.Values(x.want))) {
			t.Errorf("%s: %v", x.name, l)
		}
	}
}

func TestDBMemory(t *testing.T) {
	const info = "MemTotal:        2015000 kB\nMemFree: 1 kB\n"
	if dbMemory(info, "max\n") != 1967 || dbMemory(info, "1073741824\n") != 1024 || dbMemory(info, "99999999999999\n") != 1967 || dbMemory("", "") != 0 {
		t.Error("the memory of the database")
	}
}

func TestGrown(t *testing.T) {
	const mb = 1 << 20
	for _, x := range []struct {
		name string
		i    bigIndex
		per  map[string]float64
		want bool
	}{
		{"small", bigIndex{Name: "a", Kind: "btree", Size: 40 * mb, Rows: 10, Width: 8}, nil, false},
		{"as it should be", bigIndex{Name: "a", Kind: "btree", Size: 300 * mb, Rows: 10e6, Width: 8}, nil, false},
		{"three times as much", bigIndex{Name: "a", Kind: "btree", Size: 900 * mb, Rows: 10e6, Width: 8}, nil, true},
		{"of an empty table", bigIndex{Name: "a", Kind: "btree", Size: 90 * mb, Width: 8}, nil, true},
		{"never counted", bigIndex{Name: "a", Kind: "btree", Size: 90 * mb, Rows: -1, Width: 8}, nil, false},
		{"it has always been like that", bigIndex{Name: "a", Kind: "gist", Size: 900 * mb, Rows: 10e6, Width: 8}, map[string]float64{"a": 80}, false},
	} {
		if x.i.grown(x.per) != x.want {
			t.Error(x.name)
		}
	}
}
