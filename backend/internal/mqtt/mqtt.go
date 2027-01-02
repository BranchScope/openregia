// Package mqtt is as much of MQTT 3.1.1 as a station needs to talk to a smart home: it tells how things are, and hears the buttons.
// Nothing is sent twice: what is told stays written in the broker, and the next time it is told again.
// https://docs.oasis-open.org/mqtt/mqtt/v3.1.1/mqtt-v3.1.1.html
package mqtt

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	alive   = 30 * time.Second // between a sign of life and the next
	patient = 10 * time.Second // for an answer, and for a message to leave
	most    = 64 << 10         // of a message that arrives: the buttons send a few letters
)

// The reasons a broker gives to say no.
var (
	ErrPassword = errors.New("wrong user or password")
	ErrRefused  = errors.New("the broker refused the connection")
	ErrNotMQTT  = errors.New("the answer is not MQTT")
)

// Hello is how one introduces oneself.
type Hello struct {
	ID       string
	User     string
	Password string
	Topic    string // where the broker writes Last, retained, if we disappear
	Last     string
}

// Message is what somebody wrote in a topic we follow.
type Message struct {
	Topic    string
	Text     string
	Retained bool // it was there before: nobody is pressing anything now
}

// Client is an open connection.
type Client struct {
	c    net.Conn
	mu   sync.Mutex // who writes
	id   uint16
	got  func(Message)
	done chan struct{}
	err  error
}

// Dial greets the broker at the other end of a connection. Messages arrive in got, one at a time: it must not wait.
func Dial(c net.Conn, h Hello, got func(Message)) (*Client, error) {
	flags, body := byte(2), text(nil, "MQTT") // a clean session: what was missed while away is old
	if h.Topic != "" {
		flags |= 4 | 32
	}
	if h.User != "" {
		flags |= 128
		if h.Password != "" {
			flags |= 64
		}
	}
	body = append(body, 4, flags)
	body = binary.BigEndian.AppendUint16(body, uint16(alive/time.Second*3/2))
	body = text(body, h.ID)
	if h.Topic != "" {
		body = text(text(body, h.Topic), h.Last)
	}
	if h.User != "" {
		if body = text(body, h.User); h.Password != "" {
			body = text(body, h.Password)
		}
	}
	x := &Client{c: c, got: got, done: make(chan struct{})}
	if err := x.send(0x10, body); err != nil {
		return nil, err
	}
	_ = c.SetReadDeadline(time.Now().Add(patient))
	in := bufio.NewReader(c)
	if b, err := in.Peek(1); err == nil && b[0]>>4 != 2 { // a web server, perhaps: what follows is not a length
		return nil, ErrNotMQTT
	}
	_, b, err := packet(in)
	if err != nil {
		return nil, err
	}
	if len(b) != 2 {
		return nil, ErrNotMQTT
	}
	switch b[1] {
	case 0:
	case 4, 5:
		return nil, ErrPassword
	default:
		return nil, fmt.Errorf("%w (%d)", ErrRefused, b[1])
	}
	go x.read(in)
	go x.beat()
	return x, nil
}

func text(b []byte, s string) []byte {
	s = s[:min(len(s), 65535)]
	return append(binary.BigEndian.AppendUint16(b, uint16(len(s))), s...)
}

func (x *Client) send(kind byte, body []byte) error {
	b := []byte{kind}
	for n := len(body); ; {
		d := byte(n & 127)
		if n >>= 7; n > 0 {
			b = append(b, d|128)
			continue
		}
		b = append(b, d)
		break
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	_ = x.c.SetWriteDeadline(time.Now().Add(patient))
	_, err := x.c.Write(append(b, body...))
	return err
}

func packet(r *bufio.Reader) (kind byte, body []byte, err error) {
	if kind, err = r.ReadByte(); err != nil {
		return
	}
	n := 0
	for i := 0; ; i++ {
		d, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		if i > 3 {
			return 0, nil, ErrNotMQTT
		}
		n |= int(d&127) << (7 * i)
		if d < 128 {
			break
		}
	}
	if n > most {
		return 0, nil, ErrNotMQTT
	}
	body = make([]byte, n)
	_, err = io.ReadFull(r, body)
	return kind, body, err
}

func (x *Client) read(in *bufio.Reader) {
	defer close(x.done)
	defer x.c.Close()
	for {
		_ = x.c.SetReadDeadline(time.Now().Add(alive + patient)) // at least the answer to beat
		kind, b, err := packet(in)
		if err != nil {
			x.err = err
			return
		}
		if kind>>4 != 3 || len(b) < 2 {
			continue
		}
		n := 2 + int(binary.BigEndian.Uint16(b))
		if n > len(b) {
			x.err = ErrNotMQTT
			return
		}
		m := Message{Topic: string(b[2:n]), Retained: kind&1 != 0}
		if kind&6 != 0 { // we only ask for the simplest way, but there would be a number here
			n += 2
		}
		if n <= len(b) {
			m.Text = string(b[n:])
			x.got(m)
		}
	}
}

func (x *Client) beat() {
	t := time.NewTicker(alive)
	defer t.Stop()
	for {
		select {
		case <-x.done:
			return
		case <-t.C:
			if x.send(0xC0, nil) != nil {
				x.c.Close()
				return
			}
		}
	}
}

// Publish writes something in a topic. Kept: who arrives later finds it there. Empty and kept: the topic goes away.
func (x *Client) Publish(topic, s string, kept bool) error {
	kind := byte(0x30)
	if kept {
		kind |= 1
	}
	return x.send(kind, append(text(nil, topic), s...))
}

// Subscribe asks for what is written in some topics.
func (x *Client) Subscribe(topics ...string) error {
	x.id++
	b := binary.BigEndian.AppendUint16(nil, max(x.id, 1))
	for _, t := range topics {
		b = append(text(b, t), 0)
	}
	return x.send(0x82, b)
}

// Wait ends with the connection, and says why.
func (x *Client) Wait(ctx context.Context) error {
	select {
	case <-x.done:
		return x.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Done is closed with the connection.
func (x *Client) Done() <-chan struct{} { return x.done }

// Close says goodbye: the broker does not write the last words.
func (x *Client) Close() {
	_ = x.send(0xE0, nil)
	x.c.Close()
	<-x.done
}
