package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"html/template"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// privacyRoutes: the privacy notice, and the data of who asks for theirs.
func (s *Server) privacyRoutes() {
	const pub = "/api/public/{station}/privacy"
	s.handle("GET", pub, "public", "the_privacy_notice_of_the_station", publicNotice)
	s.handle("POST", pub+"/code", "public", "a_code_to_ask_for_your_own_data", s.personCode)
	s.handle("GET", station+"/privacy", "station:profile", "the_privacy_notice_of_the_station", showNotice)
	s.handle("PUT", station+"/privacy", "station:profile", "change_the_privacy_notice", saveNotice)
	s.handle("POST", station+"/people/find", "station:privacy", "find_the_data_of_a_person", s.findPerson)
	s.handle("POST", station+"/people/export", "station:privacy", "download_the_data_of_a_person", s.exportPerson)
	s.handle("POST", station+"/people/delete", "station:privacy", "delete_the_data_of_a_person", s.forgetPerson)
}

// publicNotice is open also when the public page is not: who listens from a speaker has the same rights.
func publicNotice(c *Ctx) error {
	if !c.Station.Privacy.On {
		return errNotFound
	}
	return c.JSON(map[string]any{"station": c.Station.Name, "email": c.Station.Privacy.Email, "notice": c.App.PrivacyNotice(c.Station, "")})
}

// personCode gives a short code to who wants their data and never said who they are. The browser sends the codes it keeps, which open
// its own things: they arrive in the body, and only their hashes are kept.
func (s *Server) personCode(c *Ctx) error {
	if !c.Station.Privacy.On {
		return errNotFound
	}
	if !s.limit.Allow("person-code:"+c.Net(), 5, 10*time.Minute) {
		return errSlow
	}
	var in struct {
		Hearts, Room, Push string
		Going              []string
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if len(in.Going) > 200 || len(in.Push) > 2000 {
		return bad("invalid_data")
	}
	hash := func(k string) string {
		if k == "" {
			return ""
		}
		return core.HashToken(k)
	}
	p := core.Person{IP: c.IP(), Hearts: hash(in.Hearts), Room: hash(in.Room), Push: in.Push}
	for _, k := range in.Going {
		p.Going = append(p.Going, hash(k))
	}
	code, until, err := s.app.PersonCode(c.Station.ID, p)
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"code": code, "until": until})
}

func showNotice(c *Ctx) error {
	set := c.App.Settings()
	return c.JSON(map[string]any{"privacy": c.Station.Privacy, "notice": c.App.PrivacyNotice(c.Station, ""), "address": c.App.NoticeAddress(c.Station), "has_code": c.Station.Branding.PublicJS != "", "locale": set.Locale})
}

func saveNotice(c *Ctx) error {
	var in struct {
		model.Privacy
		Seen bool `json:"seen"` // the parts there are now have been read
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if err := c.App.SaveNotice(c.Station, in.Privacy, in.Seen); err != nil {
		return err
	}
	c.Audit("update", "station", c.Station.ID, c.Station.Name, map[string]any{"privacy": in.On})
	return showNotice(c)
}

// asked reads who is looked for. It comes in the body: addresses end up in the logs, and a name must not.
func (c *Ctx) asked(in any, q *string) (*core.Person, bool, error) {
	if err := c.Bind(in); err != nil {
		return nil, false, err
	}
	p, err := c.S.app.Person(c.Station.ID, *q)
	return p, core.CanGlobal(c.User, "users"), err
}

const peopleShown = 200 // rows of each table, in the page

func (s *Server) findPerson(c *Ctx) error {
	var in struct{ Q string }
	p, all, err := c.asked(&in, &in.Q)
	if err != nil {
		return err
	}
	l, err := s.app.FindPerson(c.Station.ID, p, all, peopleShown)
	if err != nil {
		return err
	}
	say := func(ids ...*string) {
		for _, id := range ids {
			if *id != "" {
				*id = i18n.T(c.Lang(), *id)
			}
		}
	}
	for i := range l {
		say(&l[i].What, &l[i].Ask)
		for j := range l[i].Cols {
			say(&l[i].Cols[j][1])
		}
	}
	apart := s.app.PeopleApart()
	for i := range apart {
		say(&apart[i][0], &apart[i][1])
	}
	c.W.Header().Set("Cache-Control", "no-store")
	return c.JSON(map[string]any{"found": l, "apart": apart, "users": all})
}

func (s *Server) forgetPerson(c *Ctx) error {
	var in struct {
		Q    string
		Pick map[string][]string // of each table the rows, or none for all of them
	}
	p, all, err := c.asked(&in, &in.Q)
	if err != nil {
		return err
	}
	if len(in.Pick) == 0 {
		return bad("choose_what_to_delete")
	}
	gone, err := s.app.ForgetPerson(c.Station.ID, p, all, in.Pick)
	if len(gone) > 0 { // the log says how much was deleted, never of whom
		c.Audit("delete", "person", "", "", map[string]any{"deleted": gone})
	}
	if err != nil {
		return err
	}
	return c.JSON(map[string]any{"deleted": gone})
}

var personPage = template.Must(template.New("").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>{{.Title}}</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:70rem;margin:2rem auto;padding:0 1rem;color:#1b1b1b;background:#fff}h2{margin-top:2.5rem}div{overflow-x:auto}table{border-collapse:collapse;width:100%}th,td{text-align:left;vertical-align:top;padding:.4rem .8rem .4rem 0;border-bottom:1px solid #ccc}</style>
<h1>{{.Title}}</h1><p>{{.Intro}}</p>
{{range .Tables}}<h2>{{.What}}</h2><div tabindex="0"><table><tr>{{range .Cols}}<th scope="col">{{.}}</th>{{end}}</tr>
{{range .Rows}}<tr>{{range .}}<td>{{if .File}}<a href="{{.File}}">{{.Text}}</a>{{else}}{{.Text}}{{end}}</td>{{end}}</tr>
{{end}}</table></div>
{{end}}</html>
`))

type personCell struct{ Text, File string }

// exportPerson makes the file to give to who asked: a page to read, the same data for a computer, and their voice.
func (s *Server) exportPerson(c *Ctx) error {
	var in struct{ Q string }
	p, all, err := c.asked(&in, &in.Q)
	if err != nil {
		return err
	}
	l, err := s.app.FindPerson(c.Station.ID, p, all, 1_000_000)
	if err != nil {
		return err
	}
	if len(l) == 0 {
		return bad("nothing_found_about_this_person")
	}
	lang := s.app.NoticeLang(c.Station)
	loc := s.app.Engine(c.Station.ID).Loc()
	type table struct {
		What string
		Cols []string
		Rows [][]personCell
	}
	page := struct {
		Lang, Title, Intro string
		Tables             []table
	}{lang, i18n.T(lang, "people_file_title", "station", c.Station.Name), i18n.T(lang, "people_file_intro", "station", c.Station.Name, "date", time.Now().In(loc).Format(time.DateOnly)), nil}
	data := map[string][]core.FoundRow{}
	voices := map[string]string{}
	for _, f := range l {
		data[f.Table] = f.Rows
		t := table{What: i18n.T(lang, f.What)}
		for _, n := range f.Cols {
			if n[1] != "" {
				n[0] = i18n.T(lang, n[1])
			}
			t.Cols = append(t.Cols, n[0])
		}
		file := s.app.PersonFile(f.Table)
		if file != nil {
			t.Cols = append(t.Cols, i18n.T(lang, "people_voice"))
		}
		for _, r := range f.Rows {
			var v map[string]any
			if err := json.Unmarshal(r.Row, &v); err != nil {
				return err
			}
			line := []personCell{}
			for _, n := range f.Cols {
				line = append(line, personCell{Text: plainly(v[n[0]], loc)})
			}
			if file != nil {
				cell := personCell{}
				if from := file(r.Key); from != "" {
					cell = personCell{r.Key + ".mp3", f.Table + "/" + r.Key + ".mp3"}
					voices[cell.File] = from
				}
				line = append(line, cell)
			}
			t.Rows = append(t.Rows, line)
		}
		page.Tables = append(page.Tables, t)
	}
	var html, raw bytes.Buffer
	if err := personPage.Execute(&html, page); err != nil {
		return err
	}
	enc := json.NewEncoder(&raw)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"station": c.Station.Name, "made_at": time.Now(), "data": data}); err != nil {
		return err
	}
	c.Audit("action", "person", "", "", map[string]any{"downloaded": len(l)})
	h := c.W.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", contentDisposition("your-data-"+c.Station.ShortName+".zip"))
	h.Set("Cache-Control", "private, no-store")
	z := zip.NewWriter(c.W)
	for _, f := range []struct {
		name string
		b    *bytes.Buffer
	}{{"your-data.html", &html}, {"your-data.json", &raw}} {
		w, err := z.Create(f.name)
		if err == nil {
			_, err = f.b.WriteTo(w)
		}
		if err != nil {
			return nil // the answer has begun: who downloads sees a broken file
		}
	}
	for _, name := range slices.Sorted(maps.Keys(voices)) {
		if err := addFile(z, name, voices[name]); err != nil {
			return nil
		}
	}
	_ = z.Close()
	return nil
}

func addFile(z *zip.Writer, name, from string) error {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}

// plainly writes a value for people.
func plainly(v any, loc *time.Location) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if at, err := time.Parse(time.RFC3339Nano, x); err == nil {
			return at.In(loc).Format("2006-01-02 15:04")
		}
		return x
	case []any:
		l := make([]string, len(x))
		for i := range x {
			l[i] = plainly(x[i], loc)
		}
		return strings.Join(l, ", ")
	}
	b, _ := json.Marshal(v)
	return string(b)
}
