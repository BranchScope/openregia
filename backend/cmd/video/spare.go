package main

import (
	"os"
	"runtime/debug"
	"time"

	"openregia/internal/video"
)

// spare makes the program give memory back to the computer as soon as it does not need it: usually it is the one somebody works on.
// A change of scene in 4K takes a hundred megabytes for a moment, and Go would keep them for minutes.
func spare() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(video.Cleaning)
	}
	wake := make(chan struct{}, 1)
	video.Spare = func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	go func() {
		for range wake {
			time.Sleep(time.Second) // what comes along in the meantime goes too
			select {
			case <-wake:
			default:
			}
			debug.FreeOSMemory()
		}
	}()
}
