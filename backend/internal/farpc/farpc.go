// Package farpc is what the server and the program on a computer share: how they find each other, and how messages travel.
package farpc

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"time"

	"github.com/coder/websocket"
)

const (
	Path   = "/api/computer"
	Header = "X-OpenRegia-Computer" // with the key of the computer
)

// Card is what the program needs to find its station.
type Card struct {
	Address string `json:"address"`
	Key     string `json:"key"`
	Eye     bool   `json:"eye,omitempty"` // it listens from outside, and makes no videos
}

var mark = []byte("\x00OpenRegia card\x00")

// Pack makes the card ready to be put at the end of a program: systems ignore what comes after it.
func (c Card) Pack() []byte {
	b, _ := json.Marshal(c)
	return append(binary.BigEndian.AppendUint32(b, uint32(len(b))), mark...)
}

// Unpack reads the card from the end of a program.
func Unpack(end []byte) (c Card, ok bool) {
	b, found := bytes.CutSuffix(end, mark)
	if !found || len(b) < 4 {
		return c, false
	}
	n := int(binary.BigEndian.Uint32(b[len(b)-4:]))
	if b = b[:len(b)-4]; n <= 0 || n > len(b) {
		return c, false
	}
	return c, json.Unmarshal(b[len(b)-n:], &c) == nil && c.Key != ""
}

// pipe carries the messages on a web socket.
type pipe struct{ ws *websocket.Conn }

const beat = 8 * time.Second

// Over uses a web socket. When the other side does not answer any more it calls gone.
func Over(ctx context.Context, gone func(), ws *websocket.Conn, most int64) pipe {
	ws.SetReadLimit(most)
	p := pipe{ws}
	go func() {
		t := time.NewTicker(beat)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				one, done := context.WithTimeout(ctx, 2*beat)
				ok := p.Alive(one)
				done()
				if !ok {
					gone()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return p
}

func (p pipe) Send(ctx context.Context, b []byte) error {
	ctx, done := context.WithTimeout(ctx, 15*time.Second)
	defer done()
	return p.ws.Write(ctx, websocket.MessageBinary, b)
}

func (p pipe) Receive(ctx context.Context) ([]byte, error) {
	kind, b, err := p.ws.Read(ctx)
	if err == nil && kind != websocket.MessageBinary {
		err = errors.New("not a message of this program")
	}
	return b, err
}

func (p pipe) Alive(ctx context.Context) bool { return p.ws.Ping(ctx) == nil }
