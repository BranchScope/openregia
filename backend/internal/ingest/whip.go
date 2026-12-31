package ingest

import (
	"bytes"
	"encoding/binary"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4/pkg/media/oggwriter"
)

// WebRTC writes the pieces that arrive this way. It is a rtc.Sink: sound and pictures come from two places at once.
type WebRTC struct {
	to    Feed
	do    chan func()
	ogg   *oggwriter.OggWriter
	page  bytes.Buffer
	conf  []byte
	begun bool
	first time.Duration
}

func NewWebRTC(to Feed, gone <-chan struct{}) *WebRTC {
	w := &WebRTC{to: to, do: make(chan func(), 256)}
	go func() {
		for {
			select {
			case f := <-w.do:
				f()
			case <-gone:
				return
			}
		}
	}()
	return w
}

func (w *WebRTC) put(f func()) {
	select {
	case w.do <- f:
	default: // whoever receives is stuck: better a hole than a growing delay
	}
}

func (w *WebRTC) at(t time.Duration) int64 {
	if !w.begun {
		w.begun, w.first = true, t
	}
	return max(0, (t - w.first).Milliseconds())
}

func (w *WebRTC) Opus(at time.Duration, b []byte, p *rtp.Packet) {
	w.put(func() {
		if w.ogg == nil {
			w.ogg, _ = oggwriter.NewWith(&w.page, 48000, 2)
			w.to.Head(mkvHead(w.conf), "audio/ogg")
		}
		_ = w.ogg.WriteRTP(p)
		w.to.Sound(bytes.Clone(w.page.Bytes()))
		w.page.Reset()
		w.to.Piece(Piece{At: w.at(at), Data: mkvBlock(false, false, w.at(at), b)})
	})
}

func (w *WebRTC) Picture(at time.Duration, b []byte) {
	w.put(func() {
		conf, key := look(b)
		if conf != nil && !bytes.Equal(conf, w.conf) {
			w.conf = conf
			if w.ogg != nil {
				w.to.Head(mkvHead(conf), "audio/ogg")
			}
		}
		if w.conf != nil {
			w.to.Piece(Piece{At: w.at(at), Video: true, Key: key, Data: mkvBlock(true, key, w.at(at), b)})
		}
	})
}

// look reads the parts of an H.264 picture: how to read the ones that follow, and whether it is complete.
func look(b []byte) (conf []byte, key bool) {
	var sps, pps []byte
	for len(b) > 4 {
		n := int(binary.BigEndian.Uint32(b))
		if n <= 0 || n > len(b)-4 {
			break
		}
		nal := b[4 : 4+n]
		switch nal[0] & 0x1f {
		case 5:
			key = true
		case 7:
			sps = nal
		case 8:
			pps = nal
		}
		b = b[4+n:]
	}
	if len(sps) < 4 || pps == nil {
		return nil, key
	}
	conf = append(conf, 1, sps[1], sps[2], sps[3], 0xff, 0xe1)
	conf = append(binary.BigEndian.AppendUint16(conf, uint16(len(sps))), sps...)
	return append(binary.BigEndian.AppendUint16(append(conf, 1), uint16(len(pps))), pps...), key
}
