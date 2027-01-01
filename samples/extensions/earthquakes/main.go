// Keeps the text of an announcement up to date with the earthquakes near the radio.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

var in = bufio.NewReaderSize(os.Stdin, 1<<16)

// read reads a line: the first is what has happened, the others are answers.
func read(v any) {
	line, err := in.ReadBytes('\n')
	if err == nil {
		err = json.Unmarshal(line, v)
	}
	if err != nil {
		stop("nothing to read:", err)
	}
}

// ask asks OpenRegia for something, and waits for the answer.
func ask(what map[string]any, body any) {
	b, _ := json.Marshal(what)
	fmt.Println(string(b))
	a := struct {
		Status int
		Error  string
		Body   json.RawMessage
	}{}
	read(&a)
	if a.Status != 200 {
		stop("no answer:", a.Status, a.Error, string(a.Body))
	}
	if body == nil {
		return
	}
	// What comes from outside is a text, even when there is a JSON in it.
	var s string
	if json.Unmarshal(a.Body, &s) == nil {
		a.Body = []byte(s)
	}
	if err := json.Unmarshal(a.Body, body); err != nil {
		stop("unexpected answer:", err)
	}
}

func stop(why ...any) {
	fmt.Println(why...)
	os.Exit(1)
}

func main() {
	event := struct {
		Settings struct {
			Latitude, Longitude, Km, Magnitude float64
			Announcement, Text                 string
		}
		Notes struct{ Last string }
	}{}
	read(&event)
	s := event.Settings

	found := struct {
		Features []struct {
			ID         string
			Properties struct {
				Mag   float64
				Place string
			}
		}
	}{}
	ask(map[string]any{"fetch": fmt.Sprintf(
		"https://earthquake.usgs.gov/fdsnws/event/1/query?format=geojson&orderby=magnitude&limit=1&latitude=%g&longitude=%g&maxradiuskm=%g&minmagnitude=%g&starttime=%s",
		s.Latitude, s.Longitude, s.Km, s.Magnitude, time.Now().Add(-24*time.Hour).UTC().Format("2006-01-02T15:04:05"))}, &found)

	last, text := "", ""
	if len(found.Features) > 0 {
		p := found.Features[0].Properties
		last = found.Features[0].ID
		text = strings.NewReplacer("{magnitude}", fmt.Sprintf("%.1f", p.Mag), "{place}", p.Place).Replace(s.Text)
	}
	if last == event.Notes.Last {
		return
	}
	if text == "" {
		fmt.Println("Nothing in the last day.")
	} else {
		fmt.Println(text)
	}
	if s.Announcement != "" {
		var all []map[string]any
		ask(map[string]any{"call": "GET /api/stations/{station}/announcements"}, &all)
		done := false
		for _, a := range all {
			if a["name"] == s.Announcement {
				change := map[string]any{"is_enabled": text != ""}
				if text != "" {
					change["text"] = text
				}
				ask(map[string]any{"call": fmt.Sprintf("PUT /api/stations/{station}/announcements/%v", a["id"]), "body": change}, nil)
				done = true
			}
		}
		if !done {
			stop("There is no announcement with the name", s.Announcement)
		}
	}
	ask(map[string]any{"remember": map[string]any{"last": last}}, nil)
}
