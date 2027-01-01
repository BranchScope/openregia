package core

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode"

	"openregia/internal/audio"
	"openregia/internal/model"
	"openregia/internal/video"
)

// HookOf is where the piece of a track that people remember begins: see audio.Hook. The words help, when their times are known.
func (a *App) HookOf(ctx context.Context, m *model.Media, long float64) (float64, error) {
	d, err := a.Driver(m.StorageID)
	if err != nil {
		return 0, err
	}
	src, err := d.Local(m.Path)
	if err != nil {
		return 0, err
	}
	l := video.ParseLRC(m.Lyrics)
	if l == nil {
		l = video.ParseLRC(a.foundLyrics([]model.Media{*m})[m.ID])
	}
	return audio.Hook(ctx, src, long, refrains(l, m.Title, long))
}

// refrains gives each line its worth: how many times the words of the seconds from there come back later or came before, and
// whether the title is among them.
func refrains(l []video.Line, title string, long float64) []audio.Said {
	type piece struct {
		at    float64
		words []string
	}
	title, _, _ = strings.Cut(strings.ReplaceAll(title, "[", "("), "(") // without "(feat. somebody)"
	name := saidWords(title)
	lines, all := make([][]string, len(l)), []piece{}
	for i, x := range l {
		if !credits.MatchString(x.Text) {
			lines[i] = saidWords(x.Text)
		}
	}
	for i, x := range l {
		if len(lines[i]) == 0 {
			continue
		}
		p := piece{at: x.At}
		for j := i; j < len(l) && l[j].At < x.At+long-1; j++ {
			p.words = append(p.words, lines[j]...)
		}
		if len(p.words) > 5 {
			all = append(all, p)
		}
	}
	var out []audio.Said
	for _, p := range all {
		var times []audio.Said
		for _, q := range all {
			if math.Abs(p.at-q.at) >= long {
				if like := inCommon(p.words, q.words); like > 0.6 {
					times = append(times, audio.Said{At: q.at, Worth: like})
				}
			}
		}
		slices.SortStableFunc(times, func(x, y audio.Said) int { return int(math.Copysign(1, y.Worth-x.Worth)) })
		worth, n := 0.0, 0
		for i, t := range times {
			if n < 3 && !slices.ContainsFunc(times[:i], func(o audio.Said) bool { return math.Abs(o.At-t.At) < long }) {
				worth += t.Worth * [3]float64{0.5, 0.2, 0.1}[n]
				n++
			}
		}
		for i := range p.words {
			if len(name) > 0 && len(p.words)-i >= len(name) && slices.Equal(p.words[i:i+len(name)], name) {
				worth += 0.2
				break
			}
		}
		if worth > 0 {
			out = append(out, audio.Said{At: p.at, Worth: worth})
		}
	}
	return out
}

// saidWords are the words of a line, without what is written in different ways. Where words have no spaces between them, letters.
func saidWords(s string) []string {
	s = strings.Map(func(r rune) rune {
		if r == '\'' || r == '’' {
			return -1
		}
		return r
	}, strings.ToLower(s))
	var out []string
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) }) {
		if unicode.In([]rune(w)[0], unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai) {
			out = append(out, strings.Split(w, "")...)
		} else {
			out = append(out, w)
		}
	}
	return out
}

// inCommon tells how much of two lists of words is the same, in the same order: 1 all of them.
func inCommon(a, b []string) float64 {
	row := make([]int, len(b)+1)
	for _, x := range a {
		was := 0
		for j, y := range b {
			up := row[j+1]
			if x == y {
				row[j+1] = was + 1
			} else {
				row[j+1] = max(up, row[j])
			}
			was = up
		}
	}
	return 2 * float64(row[len(b)]) / float64(len(a)+len(b))
}
