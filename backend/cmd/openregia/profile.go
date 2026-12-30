//go:build profile

package main

import (
	"net/http"
	_ "net/http/pprof"
)

// A build made with -tags profile tells where the time goes, from inside its container only:
//
//	curl -s 'http://127.0.0.1:6060/debug/pprof/profile?seconds=20' > cpu.pb
//	go tool pprof -top cpu.pb
func init() { go func() { _ = http.ListenAndServe("127.0.0.1:6060", nil) }() }
