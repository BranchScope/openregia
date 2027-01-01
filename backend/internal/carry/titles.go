package carry

import "strings"

// TitleEvery is how many bytes of sound go between two titles, for the players that want them.
const TitleEvery = 16000

// Titles puts the titles in the sound, the way Shoutcast does.
type Titles struct {
	Left int    `json:"left"` // bytes to the next one
	Said string `json:"said"` // the last one
	Any  bool   `json:"any"`  // one went out
}

// Write hands the sound to w with the titles in it. It returns how many bytes of sound went.
func (t *Titles) Write(w func([]byte) (int, error), b []byte, title string) (total int, err error) {
	for len(b) > 0 {
		n := min(t.Left, len(b))
		k, err := w(b[:n])
		total += k
		if err != nil {
			return total, err
		}
		b = b[n:]
		if t.Left -= n; t.Left == 0 {
			if _, err := w(t.block(title)); err != nil {
				return total, err
			}
			t.Left = TitleEvery
		}
	}
	return total, nil
}

func (t *Titles) block(title string) []byte {
	if t.Any && title == t.Said {
		return []byte{0}
	}
	t.Any, t.Said = true, title
	return TitleBlock(title)
}

// TitleBlock is a title as the players expect it.
func TitleBlock(title string) []byte {
	s := "StreamTitle='" + strings.ReplaceAll(OneLine(title), "';", "’;") + "';"
	if len(s) > 255*16 {
		s = "StreamTitle='';"
	}
	n := (len(s) + 15) / 16
	b := make([]byte, 1+n*16)
	b[0] = byte(n)
	copy(b[1:], s)
	return b
}

// OneLine keeps a text from becoming another header.
func OneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 {
			return ' '
		}
		return r
	}, s)
}
