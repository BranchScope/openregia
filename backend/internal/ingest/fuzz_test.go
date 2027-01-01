package ingest

import (
	"bytes"
	"io"
	"net"
	"testing"
	"time"

	"openregia/internal/flv"
)

type nobody struct{}

func (nobody) Head([]byte, string) {}
func (nobody) Sound([]byte)        {}
func (nobody) Piece(Piece)         {}

func FuzzValues(f *testing.F) {
	f.Add(amf(amf(nil, "connect"), map[string]any{"app": "live", "n": 3.5, "no": nil, "yes": true}))
	f.Add([]byte{8, 0, 0, 0, 1, 0, 1, 'a', 10, 0, 0, 0, 2, 5, 5, 0, 0, 9})
	f.Fuzz(func(_ *testing.T, b []byte) { values(b) })
}

func FuzzPieces(f *testing.F) {
	f.Add([]byte{0xaf, 0, 0x12, 0x10}, []byte{0xaf, 1, 1, 2, 3}, []byte{0x17, 0, 0, 0, 0, 1, 2, 3, 4})
	f.Add([]byte{0x90, 'h', 'v', 'c', '1', 1, 2}, []byte{0x91, 'a', 'v', '0', '1', 1, 2}, []byte{0x1c, 1, 0})
	f.Fuzz(func(_ *testing.T, a, b, c []byte) {
		x := &tags{to: nobody{}}
		for _, p := range [][]byte{a, b, c} {
			for _, k := range []byte{flv.Sound, flv.Picture, flv.Facts} {
				if len(p) > 1 && len(p) < 1<<20 {
					x.put(tag(k, 5, p))
				}
			}
		}
		look(a)
		mkvHead(b)
	})
}

// one is a line on which somebody has already said everything.
type one struct {
	net.Conn
	r io.Reader
}

func (o one) Read(b []byte) (int, error) { return o.r.Read(b) }
func (one) Write(b []byte) (int, error)  { return len(b), nil }
func (one) SetDeadline(time.Time) error  { return nil }
func (one) Close() error                 { return nil }

func FuzzRTMP(f *testing.F) {
	shake := append([]byte{3}, make([]byte, 1536*2)...)
	call := amf(amf(amf(nil, "connect"), 1.), map[string]any{"app": "live"})
	publish := amf(amf(amf(amf(amf(nil, "publish"), 2.), nil), "key"), "live")
	said := append([]byte{3, 0, 0, 0, 0, 0, byte(len(call)), 20, 0, 0, 0, 0}, call...)
	f.Add(append(append(said, 3, 0, 0, 0, 0, 0, byte(len(publish)), 20, 1, 0, 0, 0), publish...))
	f.Add([]byte{2, 0, 0, 0, 0, 0, 4, 1, 0, 0, 0, 0, 0, 0, 0, 9, 0x43, 0xff, 0xff, 0xff, 0, 0, 1, 9, 0, 0, 0, 5, 1})
	f.Fuzz(func(_ *testing.T, b []byte) {
		_ = RTMP(one{r: io.MultiReader(bytes.NewReader(shake), bytes.NewReader(b))}, func(string, string, net.Conn) (Feed, func(), error) { return nobody{}, func() {}, nil })
	})
}
