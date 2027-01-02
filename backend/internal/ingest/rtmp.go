package ingest

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"net/url"
	"strings"
	"time"

	"openregia/internal/flv"
)

// Who decides whether a program may come in. It gives where to put what arrives, and what to do at the end.
type Door func(station, key string, c net.Conn) (to Feed, over func(), err error)

const (
	rtmpChunk = 60000    // bytes in each of our pieces: what we write is short
	mostBytes = 16 << 20 // of one message
	quiet     = 20 * time.Second
	ackEvery  = 1 << 20
)

// RTMP serves one program until it leaves.
func RTMP(c net.Conn, door Door) error {
	defer c.Close()
	r := &rtmp{c: c, r: bufio.NewReaderSize(c, 64<<10), size: 128, ours: 128, most: 64 << 10, streams: map[uint32]*chunks{}}
	_ = c.SetDeadline(time.Now().Add(quiet))
	if err := r.shake(); err != nil {
		return err
	}
	x := &tags{}
	app := ""
	var over func()
	defer func() {
		if over != nil {
			over()
		}
	}()
	for {
		_ = c.SetDeadline(time.Now().Add(quiet))
		m, err := r.read()
		if err != nil {
			return err
		}
		switch m.kind {
		case 1:
			if len(m.body) >= 4 {
				r.size = int(min(max(binary.BigEndian.Uint32(m.body)&0x7fffffff, 1), 1<<20))
			}
		case flv.Sound, flv.Picture:
			if x.to != nil && len(m.body) > 1 {
				x.put(tag(m.kind, m.at, m.body))
			}
		case flv.Facts:
			b := m.body
			if s, n := text(b); s == "@setDataFrame" { // the recording does not want this name
				b = b[n:]
			}
			if x.to != nil && len(b) > 0 {
				x.put(tag(flv.Facts, 0, b))
			}
		case 20, 17:
			b := m.body
			if m.kind == 17 && len(b) > 0 {
				b = b[1:]
			}
			v := values(b)
			if len(v) < 2 {
				continue
			}
			name, _ := v[0].(string)
			id, _ := v[1].(float64)
			switch name {
			case "connect":
				if o, ok := arg(v, 2).(map[string]any); ok {
					app, _ = o["app"].(string)
				}
				_ = r.control(5, 2500000)
				_ = r.write(6, 0, append(be32(2500000), 2))
				_ = r.control(1, rtmpChunk)
				err = r.say("_result", id, map[string]any{"fmsVer": "FMS/3,0,1,123", "capabilities": 31.}, map[string]any{"level": "status", "code": "NetConnection.Connect.Success", "description": "Connection succeeded.", "objectEncoding": 0.})
			case "createStream":
				err = r.say("_result", id, nil, 1.)
			case "publish":
				key, _ := arg(v, 3).(string)
				to, end, e := door(plain(app), plain(key), c)
				_ = c.SetDeadline(time.Now().Add(quiet)) // while the station starts the door waits longer than that
				if e != nil {
					_ = r.on(m.stream, "error", "NetStream.Publish.BadName", e.Error())
					time.Sleep(200 * time.Millisecond) // the reason must get there before the end
					return e
				}
				if over != nil {
					over()
				}
				x.to, over, r.most = to, end, mostBytes
				err = r.on(m.stream, "status", "NetStream.Publish.Start", "Go on")
			case "deleteStream", "FCUnpublish", "closeStream":
				if x.to != nil {
					return nil
				}
			}
			if err != nil {
				return err
			}
		}
	}
}

// plain takes away what some programs add around a name.
func plain(s string) string {
	s, _, _ = strings.Cut(strings.Trim(s, "/ "), "?")
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

func tag(kind byte, at uint32, b []byte) flv.Tag {
	t := make(flv.Tag, 0, len(b)+15)
	t = append(t, kind, byte(len(b)>>16), byte(len(b)>>8), byte(len(b)), byte(at>>16), byte(at>>8), byte(at), byte(at>>24), 0, 0, 0)
	return append(append(t, b...), be32(uint32(len(b)+11))...)
}

func be32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

type rtmp struct {
	c       net.Conn
	r       *bufio.Reader
	size    int // bytes in each of their pieces
	ours    int // and in ours
	most    int // bytes of a message: few, until we know who they are
	streams map[uint32]*chunks
	got     int
	told    int
}

type chunks struct {
	at, delta uint32
	long      bool // the time does not fit in three bytes
	n         int
	kind      byte
	stream    uint32
	body      []byte
}

type message struct {
	kind   byte
	at     uint32
	stream uint32
	body   []byte
}

func (r *rtmp) shake() error {
	hello := make([]byte, 1537)
	if _, err := io.ReadFull(r.r, hello); err != nil {
		return err
	}
	if hello[0] != 3 {
		return errors.New("not RTMP")
	}
	out := make([]byte, 1537, 1537+1536)
	out[0] = 3
	_, _ = rand.Read(out[9:])
	if _, err := r.c.Write(append(out, hello[1:]...)); err != nil {
		return err
	}
	_, err := io.ReadFull(r.r, hello[1:])
	return err
}

func (r *rtmp) full(b []byte) error {
	n, err := io.ReadFull(r.r, b)
	if r.got += n; r.got-r.told > ackEvery {
		r.told = r.got
		_ = r.control(3, uint32(r.got))
	}
	return err
}

func (r *rtmp) read() (*message, error) {
	var h [11]byte
	for {
		if err := r.full(h[:1]); err != nil {
			return nil, err
		}
		how, id := h[0]>>6, uint32(h[0]&0x3f)
		if id < 2 {
			n := int(id) + 1
			if err := r.full(h[:n]); err != nil {
				return nil, err
			}
			if id = uint32(h[0]) + 64; n == 2 {
				id += uint32(h[1]) << 8
			}
		}
		x := r.streams[id]
		if x == nil {
			if len(r.streams) > 64 {
				return nil, errors.New("too many streams")
			}
			x = &chunks{}
			r.streams[id] = x
		}
		fresh := len(x.body) == 0
		if how < 3 {
			n := []int{11, 7, 3}[how]
			if err := r.full(h[:n]); err != nil {
				return nil, err
			}
			x.delta = uint32(h[0])<<16 | uint32(h[1])<<8 | uint32(h[2])
			x.long = x.delta == 0xffffff
			if how < 2 {
				if !fresh { // what it had begun would never end
					return nil, errors.New("a message started inside another one")
				}
				x.n, x.kind = int(h[3])<<16|int(h[4])<<8|int(h[5]), h[6]
			}
			if how == 0 {
				x.stream = binary.LittleEndian.Uint32(h[7:])
			}
		}
		if x.long {
			if err := r.full(h[:4]); err != nil {
				return nil, err
			}
			if how < 3 {
				x.delta = binary.BigEndian.Uint32(h[:4])
			}
		}
		if fresh {
			if how == 0 {
				x.at, x.delta = x.delta, 0
			} else {
				x.at += x.delta
			}
		}
		if x.n > r.most {
			return nil, errors.New("the message is too long")
		}
		n := min(r.size, x.n-len(x.body))
		from := len(x.body)
		x.body = append(x.body, make([]byte, n)...)
		if err := r.full(x.body[from:]); err != nil {
			return nil, err
		}
		if len(x.body) == x.n {
			m := &message{x.kind, x.at, x.stream, x.body}
			x.body = nil
			return m, nil
		}
	}
}

func (r *rtmp) write(kind byte, stream uint32, b []byte) error {
	id := byte(3)
	if kind < 7 {
		id = 2
	}
	h := []byte{id, 0, 0, 0, byte(len(b) >> 16), byte(len(b) >> 8), byte(len(b)), kind}
	h = binary.LittleEndian.AppendUint32(h, stream)
	for {
		n := min(r.ours, len(b))
		h = append(h, b[:n]...)
		if b = b[n:]; len(b) == 0 {
			break
		}
		h = append(h, 0xc0|id)
	}
	_, err := r.c.Write(h)
	return err
}

func (r *rtmp) control(kind byte, v uint32) error {
	err := r.write(kind, 0, be32(v))
	if kind == 1 {
		r.ours = int(v)
	}
	return err
}

func (r *rtmp) say(v ...any) error {
	var b []byte
	for _, x := range v {
		b = amf(b, x)
	}
	return r.write(20, 0, b)
}

func (r *rtmp) on(stream uint32, level, code, text string) error {
	var b []byte
	for _, x := range []any{"onStatus", 0., nil, map[string]any{"level": level, "code": code, "description": text}} {
		b = amf(b, x)
	}
	return r.write(20, stream, b)
}

func arg(v []any, i int) any {
	if i < len(v) {
		return v[i]
	}
	return nil
}

// ---------------------------------------------------------------- AMF0, the way RTMP writes values

func amf(b []byte, v any) []byte {
	word := func(s string) { b = append(append(b, byte(len(s)>>8), byte(len(s))), s...) }
	switch x := v.(type) {
	case float64:
		b = binary.BigEndian.AppendUint64(append(b, 0), math.Float64bits(x))
	case bool:
		b = append(b, 1, 0)
		if x {
			b[len(b)-1] = 1
		}
	case string:
		x = x[:min(len(x), 60000)]
		b = append(b, 2)
		word(x)
	case map[string]any:
		b = append(b, 3)
		for k, e := range x {
			word(k)
			b = amf(b, e)
		}
		b = append(b, 0, 0, 9)
	default:
		b = append(b, 5)
	}
	return b
}

func text(b []byte) (s string, n int) {
	if len(b) > 3 && b[0] == 2 {
		if n = 3 + int(binary.BigEndian.Uint16(b[1:])); n <= len(b) {
			return string(b[3:n]), n
		}
	}
	return "", 0
}

func values(b []byte) (out []any) {
	for len(b) > 0 && len(out) < 32 {
		v, rest, ok := value(b, 0)
		if !ok {
			break
		}
		out, b = append(out, v), rest
	}
	return out
}

func value(b []byte, deep int) (v any, rest []byte, ok bool) {
	if len(b) == 0 || deep > 8 {
		return nil, nil, false
	}
	kind := b[0]
	b = b[1:]
	switch kind {
	case 0:
		if len(b) < 8 {
			return nil, nil, false
		}
		return math.Float64frombits(binary.BigEndian.Uint64(b)), b[8:], true
	case 1:
		if len(b) < 1 {
			return nil, nil, false
		}
		return b[0] != 0, b[1:], true
	case 2:
		if len(b) < 2 || len(b) < 2+int(binary.BigEndian.Uint16(b)) {
			return nil, nil, false
		}
		n := 2 + int(binary.BigEndian.Uint16(b))
		return string(b[2:n]), b[n:], true
	case 3, 8:
		if kind == 8 {
			if len(b) < 4 {
				return nil, nil, false
			}
			b = b[4:]
		}
		o := map[string]any{}
		for {
			if len(b) < 3 {
				return nil, nil, false
			}
			n := int(binary.BigEndian.Uint16(b))
			if n == 0 && b[2] == 9 {
				return o, b[3:], true
			}
			if len(b) < 2+n || len(o) > 200 {
				return nil, nil, false
			}
			k := string(b[2 : 2+n])
			e, r, ok := value(b[2+n:], deep+1)
			if !ok {
				return nil, nil, false
			}
			o[k], b = e, r
		}
	case 5, 6:
		return nil, b, true
	}
	return nil, nil, false
}
