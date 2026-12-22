//go:build windows

package zhexrt

import (
	"errors"
	"syscall"
)

// Bind-failure classification for net.listen (#341) over the build-tagged
// errno pattern: address-in-use and permission-denied are the classified
// reasons; everything else is other. Go's Windows syscall package maps
// the WSA codes onto these portable Errno values.

func isAddrInUseErr(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}

func isPermissionErr(err error) bool {
	return errors.Is(err, syscall.EACCES)
}
