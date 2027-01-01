package api

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"openregia/internal/core"
	"openregia/internal/elsewhere"
	"openregia/internal/i18n"
)

func (s *Server) arrivalRoutes() {
	s.handle("POST", station+"/elsewhere", "station:playlists", "look_at_what_another_program_has", lookElsewhere)
	s.handle("POST", station+"/elsewhere/bring", "station:playlists", "bring_it_in", bringIn)
}

const (
	arrivalBytes = 1 << 30
	arrivalFiles = 500
)

// lookElsewhere receives the files of another program. They stay on the disk as long as it takes to read them.
func lookElsewhere(c *Ctx) error {
	c.R.Body = http.MaxBytesReader(c.W, c.R.Body, arrivalBytes)
	form, err := c.R.MultipartReader()
	if err != nil {
		return bad("choose_a_file")
	}
	dir, err := os.MkdirTemp(c.App.Path("tmp"), "elsewhere-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var files []elsewhere.File
	for {
		p, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return bad("upload_interrupted_or_file_too_large")
		}
		if p.FileName() == "" {
			continue
		}
		if len(files) >= arrivalFiles {
			return bad("too_many_files_at_once", "max", arrivalFiles)
		}
		to := filepath.Join(dir, strconv.Itoa(len(files))) // its own name is only a name
		if err := keepPart(p, to); err != nil {
			return bad("upload_interrupted_or_file_too_large")
		}
		files = append(files, elsewhere.File{Path: to, Name: p.FileName()})
	}
	if len(files) == 0 {
		return bad("choose_a_file")
	}
	r, err := c.App.Engine(c.Station.ID).ReadArrival(files)
	if e := (*i18n.Message)(nil); errors.As(err, &e) {
		return &Error{400, err, ""}
	}
	if err != nil {
		return err
	}
	return c.JSON(r)
}

func keepPart(p *multipart.Part, to string) error {
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, p)
	return errors.Join(err, f.Close())
}

func bringIn(c *Ctx) error {
	var in core.ArrivalChoice
	if err := c.Bind(&in); err != nil {
		return err
	}
	if in.Points && !core.CanStation(c.User, c.Station.ID, "media") {
		return &Error{403, i18n.Err("you_cannot_change_the_tracks"), ""}
	}
	lists, points, err := c.App.BringIn(c.Station, &in, palette)
	if errors.Is(err, core.ErrArrivalGone) {
		return bad("choose_the_files_again")
	}
	if err != nil {
		return err
	}
	c.Audit("create", "playlist", "", i18n.Note("n_playlists_from_another_program", "n", lists), nil)
	c.App.Engine(c.Station.ID).MarkDirty()
	return c.JSON(map[string]int{"playlists": lists, "points": points})
}
