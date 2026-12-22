//go:build js

package zhexrt

const signalsSupported = false

// InstallSignals is a no-op on JavaScript and WASI builds: there is no OS
// signal API there, so cancellation never becomes pending and read-line keeps
// its blocking behavior.
func InstallSignals(c *Cancel) func() {
	return func() {}
}
