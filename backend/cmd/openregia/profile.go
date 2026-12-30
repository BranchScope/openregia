//go:build profile

package main

import (
	"net/http"
	_ "net/http/pprof"
)

// A build made with -tags profile tells where the time goes: http://127.0.0.1:6060/debug/pprof, from inside the container.
// backend/livetest/profile.sh reads it.
func init() { go func() { _ = http.ListenAndServe("127.0.0.1:6060", nil) }() }
