package onpaper

import (
	"reflect"
	"strings"
)

// Change is a setting that is different in two texts.
type Change struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

// Diff tells what changes from one to the other.
func Diff(a, b Tree) []Change {
	var out []Change
	walk("", a, b, &out)
	return out
}

func walk(at string, a, b Tree, out *[]Change) {
	for _, p := range b {
		old := a.Get(p.Key)
		if reflect.DeepEqual(old, p.Value) {
			continue
		}
		x, xt := old.(Tree)
		y, yt := p.Value.(Tree)
		if xt && yt {
			walk(at+p.Key+".", x, y, out)
			continue
		}
		*out = append(*out, Change{at + p.Key, Show(old), Show(p.Value)})
	}
	for _, p := range a { // the lines that are not there any more: of what has no fixed names, like the hours of a clock
		if b.Get(p.Key) == nil && p.Value != nil {
			*out = append(*out, Change{at + p.Key, Show(p.Value), ""})
		}
	}
}

// Show puts a value in a line, or in one for each thing of a list.
func Show(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case Left:
		return "…"
	case Time:
		return string(x)
	case string:
		return x
	case Tree:
		var l []string
		for _, p := range x {
			if s := Show(p.Value); s != "" && s != "false" && s != "0" {
				l = append(l, p.Key+" "+s)
			}
		}
		return strings.Join(l, " · ")
	case []any:
		var l []string
		sep := ", "
		for _, y := range x {
			if _, ok := y.(Tree); ok {
				sep = "\n"
			}
			l = append(l, Show(y))
		}
		return strings.Join(l, sep)
	}
	return strings.TrimSpace(node(v, "").Value)
}
