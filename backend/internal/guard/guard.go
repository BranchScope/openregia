// Package guard keeps the mistake of one visitor away from everybody else.
package guard

import (
	"io"
	"log/slog"
	"runtime/debug"
)

// Catch goes after defer, in what serves somebody from outside: if something unexpected happens only they are left out, and the
// station goes on. What belonged to them is closed.
func Catch(where string, theirs ...io.Closer) {
	if r := recover(); r != nil {
		slog.Error("internal error", "where", where, "err", r, "stack", string(debug.Stack()))
		for _, c := range theirs {
			_ = c.Close()
		}
	}
}
