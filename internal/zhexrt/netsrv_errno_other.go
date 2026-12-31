//go:build !unix && !windows && !js

package zhexrt

// Bind-failure classification for net.listen (#341) on builds without the
// errno constants (js/wasm never reach the server seam — fenced earlier).

func isAddrInUseErr(err error) bool { return false }

func isPermissionErr(err error) bool { return false }
