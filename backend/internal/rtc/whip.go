package rtc

import (
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/samplebuilder"
)

// Sink receives the sound and the pictures of a program, whole and in order.
type Sink interface {
	Opus(at time.Duration, b []byte, p *rtp.Packet)
	Picture(at time.Duration, b []byte) // H.264, each part with its length in front
}

// clock gives a moment to the packets of a track. Both tracks count from the same beginning.
type clock struct {
	rate   float64
	begun  bool
	first  uint32
	last   uint32
	passed int64 // from the first to the last: the number in the packets starts again from zero every few hours
	offset time.Duration
	report time.Time // when the first packet was made, by the clock of the program
}

func (c *clock) at(ts uint32) time.Duration {
	c.passed += int64(int32(ts - c.last))
	c.last = ts
	return c.offset + time.Duration(float64(c.passed)/c.rate*float64(time.Second))
}

// Take receives what a program sends (WHIP) until it leaves.
func (s *Server) Take(offer string, where []string, to Sink, over func()) (answer string, leave func(), err error) {
	pc, err := s.program.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return "", nil, err
	}
	var once sync.Once
	leave = func() { once.Do(func() { go func() { _ = pc.Close(); over() }() }) }
	born := time.Now()
	var mu sync.Mutex
	var sound, view clock
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			leave()
		}
	})
	time.AfterFunc(20*time.Second, func() {
		if pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
			leave()
		}
	})
	pc.OnTrack(func(t *webrtc.TrackRemote, r *webrtc.RTPReceiver) {
		c := &view
		if t.Kind() == webrtc.RTPCodecTypeAudio {
			c = &sound
		}
		mu.Lock()
		c.rate = float64(t.Codec().ClockRate)
		mu.Unlock()
		go func() { // the program says when it made each track: so voice and lips stay together
			for {
				list, _, err := r.ReadRTCP()
				if err != nil {
					return
				}
				for _, p := range list {
					sr, ok := p.(*rtcp.SenderReport)
					if !ok {
						continue
					}
					mu.Lock()
					if c.begun && c.report.IsZero() {
						c.report = ntp(sr.NTPTime).Add(-time.Duration(float64(int32(sr.RTPTime-c.first)) / c.rate * float64(time.Second)))
						if d := view.report.Sub(sound.report); !view.report.IsZero() && !sound.report.IsZero() && d.Abs() < 5*time.Second {
							view.offset = sound.offset + d
						}
					}
					mu.Unlock()
				}
			}
		}()
		first := func(ts uint32) {
			mu.Lock()
			if !c.begun {
				c.begun, c.first, c.last, c.offset = true, ts, ts, time.Since(born)
			}
			mu.Unlock()
		}
		at := func(ts uint32) time.Duration { mu.Lock(); defer mu.Unlock(); return c.at(ts) }
		if c == &sound {
			for {
				p, _, err := t.ReadRTP()
				if err != nil {
					leave()
					return
				}
				if len(p.Payload) > 0 {
					first(p.Timestamp)
					to.Opus(at(p.Timestamp), p.Payload, p)
				}
			}
		}
		b := samplebuilder.New(1024, &codecs.H264Packet{IsAVC: true}, 90000)
		for {
			p, _, err := t.ReadRTP()
			if err != nil {
				leave()
				return
			}
			first(p.Timestamp)
			b.Push(p)
			for x := b.Pop(); x != nil; x = b.Pop() {
				to.Picture(at(x.PacketTimestamp), x.Data)
			}
		}
	})
	if answer, err = s.Answer(pc, offer, where); err != nil {
		leave()
	}
	return answer, leave, err
}

// ntp reads a moment written as seconds since 1900, with a fraction.
func ntp(v uint64) time.Time {
	return time.Unix(int64(v>>32)-2208988800, int64(float64(v&0xffffffff)/(1<<32)*1e9))
}
