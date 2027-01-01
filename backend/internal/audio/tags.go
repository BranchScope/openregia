package audio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"openregia/internal/i18n"
)

// NoCover, in place of the picture, takes away the one that is in the file.
const NoCover = "-"

// WriteTags copies a file with other details, without compressing it again. What is empty leaves the file. art is the new cover:
// empty keeps the one that is there.
func WriteTags(src, dst string, tags map[string]string, art string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	before, err := Probe(src)
	if err != nil {
		return err
	}
	tags = maps.Clone(tags)
	if y := tags["date"]; y != "" && strings.HasPrefix(before.Tags["date"], y) { // the day is worth keeping, when it is there
		delete(tags, "date")
	}
	ext := strings.ToLower(filepath.Ext(src))
	words, lang := tags["lyrics"], "XXX"
	for k := range before.Tags { // the words of a song go by many names: one is enough
		if IsWords(k) && k != "lyrics" {
			tags[k] = ""
			if l, ok := strings.CutPrefix(k, "lyrics-"); ok && len(l) == 3 {
				lang = l
			}
		}
	}
	inStream := ext == ".ogg" || ext == ".oga" || ext == ".opus"
	a := append([]string{"-v", "error", "-y"}, In(src)...)
	withArt := art != "" && art != NoCover
	switch {
	case inStream && (withArt || before.HasArt && art == ""): // here a cover is a detail like the others, too long for a command
		pic := art
		if !withArt {
			pic = dst + ".cover"
			defer os.Remove(pic)
			if _, _, err := run(ctx, "ffmpeg", slices.Concat([]string{"-v", "error", "-y"}, In(src), []string{"-map", "0:" + strconv.Itoa(before.cover), "-c", "copy", "-frames:v", "1", "-f", "image2", arg(pic)})...); err != nil {
				return err
			}
		}
		list := dst + ".tags"
		defer os.Remove(list)
		if err := coverList(pic, list); err != nil {
			return err
		}
		a = append(a, "-f", "ffmetadata", "-i", arg(list), "-map", "0:a", "-map_metadata:s:a:0", "0:s:a:0", "-map_metadata:s:a:0", "1:g")
	case withArt && (ext == ".mp3" || ext == ".m4a" || ext == ".flac"):
		a = append(append(a, picture(art)...), "-map", "0:a", "-map", "1:v")
	case before.HasArt && (inStream || art == NoCover):
		withArt, a = false, append(a, "-map", "0:a")
	default:
		withArt, a = false, append(a, "-map", "0")
	}
	a = append(a, "-c", "copy", "-map_metadata", "0")
	if withArt && !inStream {
		a = append(a, "-disposition:v:0", "attached_pic", "-metadata:s:v", "title=Album cover", "-metadata:s:v", "comment=Cover (front)")
	}
	switch ext {
	case ".mp3":
		delete(tags, "lyrics") // ffmpeg writes them where nobody looks
		a = append(a, "-id3v2_version", "3", "-write_id3v1", "1")
	case ".aac", ".aif", ".aiff":
		a = append(a, "-write_id3v2", "1")
	}
	for k, v := range tags {
		if inStream {
			a = append(a, "-metadata:s:a:0", k+"="+v)
		} else {
			a = append(a, "-metadata", k+"="+v)
		}
	}
	if _, _, err := run(ctx, "ffmpeg", append(a, arg(dst))...); err != nil {
		return err
	}
	if ext == ".mp3" {
		if err := id3Words(dst, lang, words); err != nil {
			os.Remove(dst)
			return err
		}
	}
	if after, err := Probe(dst); err != nil || math.Abs(before.Duration-after.Duration) > 1 {
		os.Remove(dst)
		return i18n.Err("the_rewritten_file_is_damaged")
	}
	return nil
}

// IsWords says whether a detail holds the words of the song.
func IsWords(k string) bool {
	k = strings.ToLower(k)
	return strings.HasPrefix(k, "lyrics") || k == "unsyncedlyrics" || k == "uslt"
}

// coverList writes, for ffmpeg, a cover the way Ogg keeps it: a picture of FLAC, in letters.
func coverList(pic, dst string) error {
	b, err := os.ReadFile(pic)
	if err != nil {
		return err
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return err
	}
	var o bytes.Buffer
	num := func(n ...int) {
		for _, x := range n {
			_ = binary.Write(&o, binary.BigEndian, uint32(x))
		}
	}
	mime := http.DetectContentType(b)
	num(3, len(mime)) // 3: the front
	o.WriteString(mime)
	num(0, size.Width, size.Height, 24, 0, len(b))
	o.Write(b)
	return os.WriteFile(dst, []byte(";FFMETADATA1\nMETADATA_BLOCK_PICTURE="+strings.ReplaceAll(base64.StdEncoding.EncodeToString(o.Bytes()), "=", "\\=")+"\n"), 0o600)
}
