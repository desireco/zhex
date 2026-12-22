//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly && !windows

package zhexrt

import "time"

// Platforms without terminal syscalls (plan9, js, wasip1, and the other
// ports): TTY detection is false, the fallible terminal words report reason
// other, leave-raw is a no-op, and nothing polls.
const terminalSupported = false

type savedTerminalState struct{}

func platformIsTTY(int) bool { return false }

func platformSize(int) (int, int, error) { return 0, 0, errTerminalUnsupported }

func platformEnterRaw(int) (savedTerminalState, error) {
	return savedTerminalState{}, errTerminalUnsupported
}

func platformLeaveRaw(int, savedTerminalState) error { return nil }

func waitReadable(int, time.Duration) bool { return false }

func stdinPollSupported() bool { return false }

func platformConsoleSource() KeySource { return nil }
