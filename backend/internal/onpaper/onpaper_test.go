package onpaper

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"openregia/internal/model"
)

// names4 knows everybody by a number in letters.
type names4 struct{ same bool }

func (names4) Name(kind string, id uint) string {
	if id == 0 {
		return ""
	}
	return kind + " " + string(rune('a'+id))
}
func (names4) ID(kind, name string) uint {
	if s, ok := strings.CutPrefix(name, kind+" "); ok && len(s) == 1 {
		return uint(s[0] - 'a')
	}
	return 0
}
func (n names4) Same() bool { return n.same }

func there(t *testing.T, in, out any) (string, []Trouble) {
	t.Helper()
	text, err := Of(in, names4{}).Text("", "left out")
	if err != nil {
		t.Fatal(err)
	}
	n, err := Parse(text)
	if err != nil {
		t.Fatal(err, string(text))
	}
	m, bad := Read(reflect.TypeOf(in).Elem(), n, names4{})
	b, _ := json.Marshal(m)
	if err := json.Unmarshal(b, out); err != nil {
		t.Fatal(err)
	}
	return string(text), bad
}

func TestThereAndBack(t *testing.T) {
	in := &model.Playlist{ID: 7, Name: "07:30", Description: "two\nlines: # yes", IsEnabled: true, Weight: 3, RemoteBuffer: 2.5, Members: []model.GroupMember{{PlaylistID: 2, Count: 3}},
		Schedule: []model.ScheduleItem{{StartTime: 2200, EndTime: 30, Days: []int{6, 7}}, {StartTime: 730, EndTime: 900, StartDate: "2026-12-24"}}}
	var out model.Playlist
	text, bad := there(t, in, &out)
	if bad != nil {
		t.Error(bad)
	}
	want := *in
	want.ID = 0
	slices.Reverse(want.Schedule) // the order of the slots means nothing: in the text it is always the same one
	want.Schedule[0].Days = []int{}
	out.Folders, want.Folders, out.Smart.Rules, want.Smart.Rules = nil, nil, nil, nil
	if !reflect.DeepEqual(out, want) {
		t.Errorf("%+v\n%+v\n%s", out, want, text)
	}
	for _, line := range []string{`start_time: "07:30"`, "days: [sat, sun]", "playlist: playlist c"} {
		if !strings.Contains(text, line) {
			t.Errorf("no %q in\n%s", line, text)
		}
	}
	again, _ := Of(in, names4{}).Text("", "left out")
	if string(again) != text {
		t.Error("the same things are written in another way")
	}
}

func TestTimesInAList(t *testing.T) {
	in, out := &model.ShopSay{Name: "Lunch", What: "text", Places: []uint{2}, Days: []int{1}, At: []int{730, 1200}, From: 900, To: 1900}, model.ShopSay{}
	text, bad := there(t, in, &out)
	if bad != nil || !reflect.DeepEqual(out.At, in.At) || !reflect.DeepEqual(out.Places, in.Places) || !strings.Contains(text, `at: ["07:30", "12:00"]`) {
		t.Errorf("%v %+v\n%s", bad, out, text)
	}
}

func TestHours(t *testing.T) {
	l := []int{7, 8, 9, 14, 24, 167, 166}
	var out model.Clock
	text, _ := there(t, &model.Clock{Hours: l}, &out)
	if !strings.Contains(text, "mon: 7-9, 14\n") || !strings.Contains(text, "sun: 22-23\n") {
		t.Error(text)
	}
	slices.Sort(l)
	if !slices.Equal(out.Hours, l) {
		t.Error(out.Hours)
	}
	for _, s := range []string{"9-7", "24", "x", "1-2-3", "-1"} {
		if _, err := hoursOf(0, s); err == nil {
			t.Error("taken for good:", s)
		}
	}
}

func TestSteps(t *testing.T) {
	in := &model.Automation{Clock: 905, Then: []model.AutoStep{{Do: "playlist_on", ID: 3}, {Do: "live_off"}, {Do: "integration", ID: 4}}}
	var out model.Automation
	text, bad := there(t, in, &out)
	if bad != nil || !reflect.DeepEqual(out.Then, in.Then) || out.Clock != 905 || !strings.Contains(text, "what: playlist d") {
		t.Error(text, bad, out)
	}
}

func TestMistakes(t *testing.T) {
	read := func(s string) (map[string]any, []Trouble) {
		n, err := Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return Read(reflect.TypeFor[model.Playlist](), n, names4{})
	}
	m, bad := read("name: 1984\nwieght: 3\nweight: many\nis_jingle: yes\nmembers:\n  - playlist: nobody\n    count: 2\nremote_url: # private\n")
	if len(bad) != 4 && len(bad) != 3 || bad[0].Line != 2 || bad[1].Line != 3 {
		t.Error(bad)
	}
	if _, ok := m["remote_url"]; ok || m["name"] != "1984" || m["weight"] != nil {
		t.Error(m)
	}
	for _, s := range []string{"", "- a", "a: [", "x", "a: &a [*a]\nname: *a"} {
		if n, err := Parse([]byte(s)); err == nil {
			if m, bad := Read(reflect.TypeFor[model.Playlist](), n, names4{}); len(m) > 0 || len(bad) == 0 {
				t.Error("taken for good:", s, m)
			}
		}
	}
}

func TestOpen(t *testing.T) {
	for s, want := range map[string]bool{"": true, "https://example.com/live.mp3": true, "http://203.0.113.7:8000/stream": true, "https://example.com/a-very-long-name-of-a-news-page-2026": true,
		"http://ann:pw@example.com/x": false, "https://example.com/x?key=1": false, "http://192.168.1.4/x": false, "http://127.0.0.1:8000": false, "http://radio.local/x": false, "http://server:8000/x": false,
		"https://example.com/hooks/12345/aB3dE6fG9hJ2kL5mN8pQ1rS4": false, "http://[fd00::1]/": false} {
		if Open(s) != want {
			t.Error(s, "should be", want)
		}
	}
}

// What is added to the models one day must not end up in the file because nobody thought about it.
func TestNothingPrivate(t *testing.T) {
	private := regexp.MustCompile(`(?i)pass|secret|token|key|hash|path|host$|user$|login|mail|phone|(?-i:IPs?)$|session|storage|config|sign`)
	fine := []string{"PlaylistFolder.Path"}
	var look func(rt reflect.Type)
	seen := map[reflect.Type]bool{}
	look = func(rt reflect.Type) {
		for rt.Kind() == reflect.Slice || rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Map || rt.Kind() == reflect.Array {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct || seen[rt] {
			return
		}
		seen[rt] = true
		for _, f := range fields(rt) {
			x := rt.Field(f.i)
			if private.MatchString(x.Name) && !slices.Contains(fine, rt.Name()+"."+x.Name) && x.Type.Kind() != reflect.Struct {
				t.Errorf("%s.%s is in the file: is it for everybody? If not, file:\"-\"", rt.Name(), x.Name)
			}
			look(x.Type)
		}
	}
	for _, v := range []any{model.Station{}, model.Mount{}, model.HlsStream{}, model.Relay{}, model.Playlist{}, model.Streamer{}, model.Announcement{}, model.Clock{}, model.Podcast{}, model.Show{}, model.Campaign{}, model.Goal{}, model.Pad{}, model.Webhook{}, model.LiveVideo{}, model.Automation{}} {
		look(reflect.TypeOf(v))
	}
}
