package onpaper

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"openregia/internal/i18n"
)

// Text is the whole text. left is what it says next to what is not told.
func (t Tree) Text(head, left string) ([]byte, error) {
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	n := node(t, left)
	n.HeadComment = head
	if err := e.Encode(n); err != nil {
		return nil, err
	}
	return b.Bytes(), e.Close()
}

func node(v any, left string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode}
	switch x := v.(type) {
	case Tree:
		n.Kind = yaml.MappingNode
		if len(x) == 0 {
			n.Style = yaml.FlowStyle
		}
		for _, p := range x {
			k := &yaml.Node{}
			k.SetString(p.Key)
			n.Content = append(n.Content, k, node(p.Value, left))
		}
	case []any:
		n.Kind = yaml.SequenceNode
		if !slices.ContainsFunc(x, func(y any) bool { s, ok := y.(string); _, tree := y.(Tree); return tree || ok && len(s) > 30 }) {
			n.Style = yaml.FlowStyle
		}
		for _, y := range x {
			n.Content = append(n.Content, node(y, left))
		}
	case Left:
		n.Tag, n.LineComment = "!!null", left
	case string:
		if n.SetString(x); x == "" || strings.TrimSpace(x) == "" {
			n.Style = yaml.DoubleQuotedStyle
		}
	case Time:
		n.Tag, n.Value, n.Style = "!!str", string(x), yaml.DoubleQuotedStyle
	case bool:
		n.Tag, n.Value = "!!bool", strconv.FormatBool(x)
	case int:
		n.Tag, n.Value = "!!int", strconv.Itoa(x)
	case float64:
		n.Tag, n.Value = "!!float", strconv.FormatFloat(x, 'f', -1, 64)
		if x == float64(int64(x)) {
			n.Tag = "!!int"
		}
	}
	return n
}

// Parse opens a text, and gives back its parts.
func Parse(b []byte) (*yaml.Node, error) {
	var n yaml.Node
	if err := yaml.Unmarshal(b, &n); err != nil {
		line := strings.TrimPrefix(err.Error(), "yaml: ")
		return nil, i18n.Err("the_file_has_a_mistake", "error", line)
	}
	if n.Kind != yaml.DocumentNode || len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode {
		return nil, i18n.Err("this_is_not_a_settings_file")
	}
	return n.Content[0], nil
}

// Child is what a part has under a name. nil: nothing.
func Child(n *yaml.Node, key string) *yaml.Node {
	for i := 0; n != nil && n.Kind == yaml.MappingNode && i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// Trouble is a line that could not be read.
type Trouble struct {
	Line int
	Text string // for the person who reads: see i18n.Note
}

var errType = errors.New("")

// Read takes back what Of wrote, as the API wants it: only what is in the text, so the rest stays as it is.
func Read(t reflect.Type, n *yaml.Node, b Book) (map[string]any, []Trouble) {
	r := &reader{b: b}
	return r.object(t, n), r.bad
}

type reader struct {
	b   Book
	bad []Trouble
}

func (r *reader) say(n *yaml.Node, text string) {
	r.bad = append(r.bad, Trouble{n.Line, text})
}

func (r *reader) object(t reflect.Type, n *yaml.Node) map[string]any {
	out := map[string]any{}
	if n.Kind != yaml.MappingNode {
		r.say(n, i18n.Note("this_line_is_not_understood"))
		return out
	}
	all := fields(t)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		j := slices.IndexFunc(all, func(f field) bool { return f.name == k.Value })
		if j < 0 {
			r.say(k, i18n.Note("the_setting_name_does_not_exist", "name", k.Value))
			continue
		}
		f := all[j]
		if v.Kind == yaml.ScalarNode && v.Tag == "!!null" || f.kind == "own" && !r.b.Same() {
			continue
		}
		kind := f.kind
		if kind == "step" {
			if do := Child(n, "do"); do != nil {
				kind = steps[do.Value]
			}
		}
		x, err := r.value(t.Field(f.i).Type, kind, v)
		if err != nil {
			r.say(v, i18n.Note("the_field_name_isnt_valid", "name", k.Value))
			continue
		}
		out[cmpName(f)] = x
	}
	return out
}

// cmpName is how the API calls it: what has no name there goes with its own.
func cmpName(f field) string {
	if f.json == "" || f.json == "-" {
		return f.name
	}
	return f.json
}

func (r *reader) value(t reflect.Type, kind string, n *yaml.Node) (any, error) {
	if slices.Contains(names, kind) {
		return r.named(t, kind, n)
	}
	list := t.Kind() == reflect.Slice || t.Kind() == reflect.Array
	if kind != "hours" && list != (n.Kind == yaml.SequenceNode) || n.Kind == yaml.AliasNode {
		return nil, errType
	}
	switch kind {
	case "time":
		if list {
			out := []any{}
			for _, x := range n.Content {
				v, err := r.value(t.Elem(), kind, x)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			}
			return out, nil
		}
		h, m, ok := strings.Cut(n.Value, ":")
		a, e1 := strconv.Atoi(h)
		b, e2 := strconv.Atoi(m)
		if !ok || e1 != nil || e2 != nil || a < 0 || a > 23 || b < 0 || b > 59 {
			return nil, errType
		}
		return a*100 + b, nil
	case "day":
		if !list {
			if n.Value == "" {
				return 0, nil
			}
			return dayOf(n)
		}
		out := []int{}
		for _, x := range n.Content {
			d, err := dayOf(x)
			if err != nil {
				return nil, err
			}
			out = append(out, d)
		}
		return out, nil
	case "hours":
		out := []int{}
		if n.Kind != yaml.MappingNode {
			return nil, errType
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			d := slices.Index(days, n.Content[i].Value)
			l, err := hoursOf(d, n.Content[i+1].Value)
			if d < 0 || err != nil {
				return nil, errType
			}
			out = append(out, l...)
		}
		return out, nil
	case "path":
		out := []any{}
		for _, x := range n.Content {
			out = append(out, map[string]any{"path": strings.Trim(x.Value, "/")})
		}
		return out, nil
	}
	switch t.Kind() {
	case reflect.Struct:
		return r.object(t, n), nil
	case reflect.Slice, reflect.Array:
		out := []any{}
		for _, x := range n.Content {
			v, err := r.value(t.Elem(), "", x)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case reflect.Map:
		if n.Kind != yaml.MappingNode {
			return nil, errType
		}
		out := map[string]any{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			v, err := r.value(t.Elem(), "", n.Content[i+1])
			if err != nil {
				return nil, err
			}
			out[n.Content[i].Value] = v
		}
		return out, nil
	}
	if n.Kind != yaml.ScalarNode {
		return nil, errType
	}
	switch t.Kind() {
	case reflect.Bool:
		var b bool
		err := n.Decode(&b)
		return b, err
	case reflect.Int, reflect.Int64, reflect.Uint:
		return strconv.Atoi(n.Value)
	case reflect.Float64:
		return strconv.ParseFloat(n.Value, 64)
	}
	return n.Value, nil
}

func dayOf(n *yaml.Node) (int, error) {
	i := slices.Index(days, strings.ToLower(n.Value))
	if i < 0 {
		return 0, errType
	}
	return i + 1, nil
}

func (r *reader) named(t reflect.Type, kind string, n *yaml.Node) (any, error) {
	find := func(x *yaml.Node) (uint, error) {
		if x.Kind != yaml.ScalarNode {
			return 0, errType
		}
		if x.Value == "" {
			return 0, nil
		}
		id := r.b.ID(kind, x.Value)
		if id == 0 {
			r.say(x, i18n.Note("name_is_not_in_this_station", "name", x.Value))
		}
		return id, nil
	}
	if t.Kind() == reflect.Slice {
		out := []uint{}
		if n.Kind != yaml.SequenceNode {
			return nil, errType
		}
		for _, x := range n.Content {
			id, err := find(x)
			if err != nil {
				return nil, err
			}
			if id > 0 {
				out = append(out, id)
			}
		}
		return out, nil
	}
	id, err := find(n)
	if t.Kind() == reflect.Pointer && id == 0 {
		return nil, err
	}
	return id, err
}
