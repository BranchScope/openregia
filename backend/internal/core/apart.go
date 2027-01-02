package core

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"openregia/internal/i18n"
)

// Long work that nobody is waiting for is done by another copy of this program, which gives way to everything else and can be
// stopped at any moment: the trial of the backups, the pretend listeners and the fire drill. One at a time, and never during a live show.

type apart struct {
	mu   sync.Mutex
	what string                  // trial, crowd, drill
	stop context.CancelCauseFunc // nil: nothing is running
	done chan struct{}
}

var (
	errStopped = i18n.Err("stopped_by_hand")
	errShow    = i18n.Err("a_live_show_has_begun")
	errLate    = i18n.Err("it_took_too_long")
	errLeaving = errors.New("the program is leaving")
)

// onShow tells whether somebody is live.
func (a *App) onShow() bool {
	for _, e := range a.Engines() {
		if e.Live() != nil {
			return true
		}
	}
	return false
}

// begin takes the place, if it is free. The context ends by itself when a show begins; the function returned leaves the place.
func (x *apart) begin(a *App, what string, most time.Duration) (context.Context, func(), error) {
	if a.Passive() {
		return nil, nil, i18n.Err("the_main_server_takes_care_of_it")
	}
	if a.onShow() {
		return nil, nil, i18n.Err("somebody_is_live_try_later")
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.stop != nil {
		return nil, nil, i18n.Err("another_test_is_running")
	}
	late, cancel := context.WithTimeoutCause(a.ctx, most, errLate)
	ctx, stop := context.WithCancelCause(late)
	done := make(chan struct{})
	x.what, x.stop, x.done = what, stop, done
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if a.onShow() {
					stop(errShow)
				}
			}
		}
	}()
	return ctx, func() {
		stop(nil)
		cancel()
		x.mu.Lock()
		x.stop = nil
		x.mu.Unlock()
		close(done)
	}, nil
}

// end stops what is running, or only that if it is given, and waits for it to be over.
func (x *apart) end(what string, why error) {
	x.mu.Lock()
	stop, done := x.stop, x.done
	if what != "" && what != x.what {
		stop = nil
	}
	x.mu.Unlock()
	if stop == nil {
		return
	}
	stop(why)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// StopTest ends a trial of the backups, a crowd or a drill, if it is there. StopTests is for when the program is about to leave.
func (a *App) StopTest(what string) { a.apart.end(what, errStopped) }
func (a *App) StopTests()           { a.apart.end("", errLeaving) }

// runApart runs this program again with a command of its own. It gets its orders from the standard input, where nobody can read
// them, and answers a line at a time.
func runApart(ctx context.Context, command string, orders io.Reader, line func([]byte)) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", self, command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	cmd.Stdin = orders
	var said lastWords
	cmd.Stderr = &said
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	for r := bufio.NewReader(out); ; {
		b, err := r.ReadBytes('\n')
		if len(b) > 0 {
			line(b)
		}
		if err != nil {
			break
		}
	}
	err = cmd.Wait()
	if why := context.Cause(ctx); why != nil {
		return why
	}
	if err != nil {
		slog.Error("a job on the side stopped", "command", command, "err", err, "said", said.String())
		return errors.New(cmp.Or(said.String(), err.Error()))
	}
	return nil
}

// lastWords keeps the end of what a program writes.
type lastWords struct{ b []byte }

func (w *lastWords) Write(b []byte) (int, error) {
	w.b = append(w.b, b...)
	w.b = w.b[max(0, len(w.b)-2000):]
	return len(b), nil
}

func (w *lastWords) String() string { return strings.TrimSpace(strings.ToValidUTF8(string(w.b), "")) }
