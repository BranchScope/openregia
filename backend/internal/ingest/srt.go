package ingest

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"time"

	srt "github.com/datarhei/gosrt"

	"openregia/internal/flv"
	"openregia/internal/guard"
)

// SRT serves the programs that send this way, on an address inside this computer: see gate.UDP. Until the first one comes
// it does nothing.
func SRT(addr string, door Door) (stop func(), err error) {
	conf := srt.DefaultConfig()
	conf.ReceiverLatency, conf.PeerLatency, conf.PeerIdleTimeout, conf.ConnectionTimeout = 200*time.Millisecond, 0, 10*time.Second, 5*time.Second
	ln, err := srt.Listen("srt", addr, conf)
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			req, err := ln.Accept2()
			if err != nil {
				return
			}
			if req == nil {
				continue
			}
			go func() {
				defer guard.Catch("SRT")
				serveSRT(req, door)
			}()
		}
	}()
	return ln.Close, nil
}

// address reads the name of the station and the key: "station/key", "publish:station/key" or "#!::r=station/key,m=publish".
func address(id string) (station, key string) {
	if u, err := url.PathUnescape(id); err == nil {
		id = u
	}
	if s, ok := strings.CutPrefix(id, "#!::"); ok {
		for p := range strings.SplitSeq(s, ",") {
			if v, ok := strings.CutPrefix(p, "r="); ok {
				id = v
			}
		}
	}
	id = strings.Trim(strings.TrimPrefix(id, "publish:"), "/ ")
	station, key, _ = strings.Cut(id, "/")
	return station, key
}

// srtConn is a connection as the door wants to see it.
type srtConn struct {
	net.Conn
	from net.Addr
}

func (c srtConn) RemoteAddr() net.Addr { return c.from }

func serveSRT(req srt.ConnRequest, door Door) {
	station, key := address(req.StreamId())
	if req.IsEncrypted() && req.SetPassphrase(key) != nil { // whoever wants it sealed uses the key as the password
		req.Reject(srt.REJ_BADSECRET)
		return
	}
	c, err := req.Accept()
	if err != nil {
		return
	}
	defer c.Close()
	to, over, err := door(station, key, srtConn{c, req.RemoteAddr()})
	if err != nil {
		return
	}
	defer over()
	if err := unpack(c, to); err != nil {
		slog.Info("SRT", "station", station, "err", err)
	}
}

// unpack turns what comes (MPEG-TS) into the pieces of a feed, without encoding it again.
func unpack(r io.Reader, to Feed) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-fflags", "+nobuffer+genpts", "-probesize", "1M", "-analyzeduration", "3000000", "-f", "mpegts", "-format_whitelist", "mpegts", "-i", "pipe:0", "-map", "0:v:0?", "-map", "0:a:0?", "-c", "copy", "-flvflags", "no_duration_filesize", "-flush_packets", "1", "-f", "flv", "pipe:1")
	var said bytes.Buffer
	cmd.Stderr = &said
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_, _ = io.Copy(in, r)
		in.Close()
		time.AfterFunc(2*time.Second, cancel)
	}()
	defer func() { _ = cmd.Wait() }()
	b := bufio.NewReaderSize(out, 256<<10)
	if _, err := b.Discard(len(flv.Opening)); err != nil {
		_ = cmd.Wait()
		return fmt.Errorf("%w: %.300s", err, said.String())
	}
	x := &tags{to: to}
	for {
		t, err := flv.Read(b)
		if err != nil {
			return nil
		}
		x.put(t)
	}
}
