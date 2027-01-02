// The carrier keeps the connections with the video platforms open while OpenRegia is updated: see internal/carry.
package main

import (
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"openregia/internal/carry"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "check" {
		if !carry.Apart() {
			os.Exit(1)
		}
		return
	}
	debug.SetGCPercent(40) // little memory matters more than speed here
	debug.SetMemoryLimit(carry.Ceiling)
	_ = os.Remove(carry.Socket) // of the one that was here before
	at, err := net.Listen("unix", carry.Socket)
	if err == nil {
		err = os.Chmod(carry.Socket, 0o666) // only the containers with this volume can reach it
	}
	if err != nil {
		slog.Error("the carrier can't start", "err", err)
		os.Exit(1)
	}
	s := &carry.Server{Porter: &carry.Porter{}}
	openDoors(s.Porter)
	end := make(chan os.Signal, 1)
	signal.Notify(end, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-end
		s.Porter.Bye()
		at.Close()
	}()
	slog.Info("the carrier is ready", "protocol", carry.Protocol)
	_ = s.Serve(at)
	s.Close()
}

// openDoors lets the listeners in. Without doors OpenRegia has its own, and the lives stay on air.
func openDoors(p *carry.Porter) {
	_ = os.Remove(carry.DoorSocket)
	at, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: carry.DoorSocket, Net: "unixpacket"})
	if err == nil {
		err = os.Chmod(carry.DoorSocket, 0o666)
	}
	if err != nil {
		slog.Error("the doors stay closed", "err", err)
		return
	}
	go func() { _ = p.Serve(at) }()
	for door, address := range carry.Addresses {
		l, err := net.Listen("tcp", address)
		if err != nil {
			slog.Error("a door stays closed", "address", address, "err", err)
			continue
		}
		go func() { _ = p.Answer(door, l) }()
	}
	go func() { // for the programs next to this one
		s := &http.Server{Addr: carry.BoothAddress, Handler: p.Voices(), ReadHeaderTimeout: 10 * time.Second}
		slog.Error("the sound of the calls has no door", "err", s.ListenAndServe())
	}()
}
