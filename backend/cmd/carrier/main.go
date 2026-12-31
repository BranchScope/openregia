// The carrier keeps the connections with the video platforms open while OpenRegia is updated: see internal/carry.
package main

import (
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"openregia/internal/carry"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "check" {
		if !carry.Apart() {
			os.Exit(1)
		}
		return
	}
	_ = os.Remove(carry.Socket) // of the one that was here before
	at, err := net.Listen("unix", carry.Socket)
	if err == nil {
		err = os.Chmod(carry.Socket, 0o666) // only the containers with this volume can reach it
	}
	if err != nil {
		slog.Error("the carrier can't start", "err", err)
		os.Exit(1)
	}
	s := &carry.Server{}
	end := make(chan os.Signal, 1)
	signal.Notify(end, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-end
		at.Close()
	}()
	slog.Info("the carrier is ready", "protocol", carry.Protocol)
	_ = s.Serve(at)
	s.Close()
}
