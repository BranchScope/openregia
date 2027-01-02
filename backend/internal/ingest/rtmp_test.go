package ingest

import (
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// clocked knows whether its time was renewed after somebody waited.
type clocked struct {
	one
	stale bool
	late  int // answers written with the time of before the wait
}

func (c *clocked) SetDeadline(time.Time) error { c.stale = false; return nil }
func (c *clocked) Write(b []byte) (int, error) {
	if c.stale {
		c.late++
	}
	return len(b), nil
}

// While the station starts the door may take longer than the time a connection has: the answer needs time of its own.
func TestRTMPAnswersAfterALongWait(t *testing.T) {
	publish := amf(amf(amf(amf(amf(nil, "publish"), 2.), nil), "key"), "live")
	said := append([]byte{3, 0, 0, 0, 0, 0, byte(len(publish)), 20, 1, 0, 0, 0}, publish...)
	for name, no := range map[string]error{"let in": nil, "refused": errors.New("the station is off")} {
		c := &clocked{one: one{r: io.MultiReader(bytes.NewReader(append([]byte{3}, make([]byte, 1536*2)...)), bytes.NewReader(said))}}
		asked := false
		_ = RTMP(c, func(string, string, net.Conn) (Feed, func(), error) {
			asked, c.stale = true, true
			return nobody{}, func() {}, no
		})
		if !asked || c.late > 0 {
			t.Errorf("%s: asked %v, %d answers with no time left", name, asked, c.late)
		}
	}
}
