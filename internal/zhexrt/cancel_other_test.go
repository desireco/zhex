//go:build !unix

package zhexrt

func sendSelfTerminate() error { return nil }

func unixSignalsAvailable() bool { return false }
