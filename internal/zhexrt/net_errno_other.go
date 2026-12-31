//go:build !unix && !windows && !js

package zhexrt

// connRefused is the port without a refusal errno to test; those platforms
// classify a refused connection as a connect failure.
func connRefused(error) bool { return false }
