package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
	"openregia/internal/schedule"
)

func night(from string, hours float64) *model.Event {
	rome, _ := time.LoadLocation("Europe/Rome")
	at, _ := time.ParseInLocation("2006-01-02 15:04", from, rome)
	return &model.Event{ID: 7, Title: "Jazz in the yard", StartsAt: at, EndsAt: at.Add(time.Duration(hours * float64(time.Hour))), OnAir: true, IsEnabled: true}
}

func TestCheckEvent(t *testing.T) {
	dj := uint(3)
	for name, c := range map[string]struct {
		change func(*model.Event)
		err    string
	}{
		"fine":              {func(*model.Event) {}, ""},
		"no title":          {func(v *model.Event) { v.Title = " \n " }, "give_the_event_a_title"},
		"no day":            {func(v *model.Event) { v.StartsAt = time.Time{} }, "when_does_the_event_start"},
		"backwards":         {func(v *model.Event) { v.EndsAt = v.StartsAt }, "the_event_ends_before_it_starts"},
		"two days on air":   {func(v *model.Event) { v.EndsAt = v.StartsAt.AddDate(0, 0, 2) }, "on_air_an_event_lasts_less_than_a_day"},
		"two days in town":  {func(v *model.Event) { v.EndsAt, v.OnAir = v.StartsAt.AddDate(0, 0, 2), false }, ""},
		"two months":        {func(v *model.Event) { v.EndsAt, v.OnAir = v.StartsAt.AddDate(0, 2, 0), false }, "an_event_lasts_at_most_a_month"},
		"a very long story": {func(v *model.Event) { v.Text = strings.Repeat("è", 5001) }, "the_text_is_too_long"},
	} {
		v := night("2030-06-01 21:00", 2)
		c.change(v)
		got := ""
		if m, ok := CheckEvent(v).(*i18n.Message); ok {
			got = m.ID
		}
		if got != c.err {
			t.Errorf("%s: %q, wanted %q", name, got, c.err)
		}
	}
	v := night("2030-06-01 21:00", 2)
	v.OnAir, v.StreamerID, v.RemindedAt, v.Remind = false, &dj, Ptr(time.Now()), 60
	if _ = CheckEvent(v); v.StreamerID != nil {
		t.Error("an event that is not on air keeps a DJ")
	}
	if v.RemindedAt != nil {
		t.Error("an event that was moved sends no reminder")
	}
}

func TestSlotOfAnEvent(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	dj := uint(3)
	for _, c := range []struct {
		from  string
		hours float64
	}{{"2030-06-01 21:00", 2}, {"2030-06-01 22:30", 4}, {"2030-06-01 00:00", 24 - 1.0/60}, {"2030-03-30 23:00", 6}} {
		v := night(c.from, c.hours)
		v.StreamerID = &dj
		v.StartsAt = v.StartsAt.UTC() // as the database gives it back
		got := schedule.Between([]model.ScheduleItem{*slotOf(v, rome)}, v.StartsAt.In(rome).AddDate(0, 0, -7), v.StartsAt.In(rome).AddDate(0, 0, 7))
		if len(got) != 1 || !got[0].Start.Equal(v.StartsAt) || !got[0].End.Equal(v.EndsAt) || got[0].Point {
			t.Errorf("%s for %g hours: %+v", c.from, c.hours, got)
		}
	}
}

func TestEventLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "en.json"), []byte(`{"texts":{"day_at_time":"{day}, {time}","today":"Today","tomorrow":"Tomorrow","saturday":"Saturday"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	i18n.Load(dir)
	v := night("2030-06-01 21:00", 2)
	v.Place = "Blue Room"
	loc := v.StartsAt.Location()
	for _, c := range []struct {
		before time.Duration
		want   string
	}{{time.Hour, "Today, 9:00 PM, Blue Room"}, {24 * time.Hour, "Tomorrow, 9:00 PM, Blue Room"}, {72 * time.Hour, "Saturday, 9:00 PM, Blue Room"}, {30 * 24 * time.Hour, "2030-06-01, 9:00 PM, Blue Room"}} {
		if got := EventLine(v, "en", loc, v.StartsAt.Add(-c.before)); got != c.want {
			t.Errorf("%v before: %q, wanted %q", c.before, got, c.want)
		}
	}
}

func TestEventICS(t *testing.T) {
	v := night("2030-06-01 21:00", 2)
	v.Title, v.Text, v.Place, v.Address = "Jazz; swing, and more", "First line\nEND:VEVENT\n"+strings.Repeat("perché no? ", 20), "Blue Room", "12 Example Street"
	b := string(EventICS(&model.Station{UUID: "u", Name: "Radio"}, v, "https://radio.example.com/r/event/7"))
	for _, l := range strings.Split(strings.TrimSuffix(b, "\r\n"), "\r\n") {
		if len(l) > 75 || strings.ContainsAny(l, "\r\n") {
			t.Errorf("a line of %d bytes: %q", len(l), l)
		}
	}
	whole := strings.ReplaceAll(b, "\r\n ", "")
	for _, s := range []string{"DTSTART:20300601T190000Z", "DTEND:20300601T210000Z", `SUMMARY:Jazz\; swing\, and more`, `DESCRIPTION:First line\nEND:VEVENT\nperché no?`, `LOCATION:Blue Room\, 12 Example Street`, "UID:u-7", "STATUS:CONFIRMED"} {
		if !strings.Contains(whole, s) {
			t.Errorf("%q is missing in %q", s, whole)
		}
	}
	if strings.Count(whole, "\r\nEND:VEVENT") != 1 {
		t.Error("the text of an event can close it")
	}
}
