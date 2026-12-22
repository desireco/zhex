//go:build windows

package zhexrt

import (
	"os"
	"os/signal"
	"sync"
)

const signalsSupported = true

// InstallSignals routes Ctrl-C (os.Interrupt) into c until the returned stop
// function runs. Windows does not deliver SIGTERM to console programs; a
// second signal while cancellation is pending exits with status 130, the
// conventional Ctrl-C status.
func InstallSignals(c *Cancel) func() {
	if c == nil {
		return func() {}
	}
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt)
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
	RestoreTerminalBestEffort()
	signal.Reset(sig)
	os.Exit(130)
}
