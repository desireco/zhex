//go:build windows

package zhexrt

import (
	"errors"
	"syscall"
)

// connRefused reports a WSAECONNREFUSED failure on Windows.
func connRefused(err error) bool { return errors.Is(err, syscall.Errno(10061)) }
