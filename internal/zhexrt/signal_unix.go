//go:build unix

package zhexrt

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const signalsSupported = true

// InstallSignals routes SIGINT and SIGTERM into c until the returned stop
// function runs. The first signal marks cancellation pending; a second while
// still pending restores the default disposition and re-delivers the signal so
// the process terminates with the conventional signal status. The stop
// function is idempotent, ignores late queued signals, and waits for the
// handler goroutine to exit.
func InstallSignals(c *Cancel) func() {
	if c == nil {
		return func() {}
	}
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case sig := <-ch:
				select {
				case <-done:
					return
				default:
				}
				if c.Signal() {
					forceExit(sig)
				}
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			signal.Stop(ch)
			close(done)
			<-stopped
		})
	}
}

func forceExit(sig os.Signal) {
	// Best-effort cooked mode before the default signal disposition returns.
	RestoreTerminalBestEffort()
	s, ok := sig.(syscall.Signal)
	if !ok {
		s = syscall.SIGINT
	}
	signal.Reset(s)
	if err := syscall.Kill(os.Getpid(), s); err != nil {
		os.Exit(128 + int(s))
	}
	// If the re-delivered signal is blocked for some reason, exit with the
	// shell's conventional 128+signal status rather than hanging.
	time.Sleep(100 * time.Millisecond)
	os.Exit(128 + int(s))
}
