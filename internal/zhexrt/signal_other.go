//go:build !unix && !windows && !js

package zhexrt

const signalsSupported = false

// InstallSignals is a no-op on platforms without the Unix or Windows signal
// support, keeping those builds compiling with blocking read-line.
func InstallSignals(c *Cancel) func() {
	return func() {}
}
