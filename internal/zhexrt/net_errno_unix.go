//go:build unix

package zhexrt

import (
	"errors"
	"syscall"
)

// connRefused reports an ECONNREFUSED failure on a Unix-like system.
func connRefused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }
