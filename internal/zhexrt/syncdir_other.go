//go:build !unix && !windows

package zhexrt

import "os"

// syncToDisk opens path (file or directory) and syncs it to durable
// storage. The plain open-and-sync stays for the remaining platforms.
func syncToDisk(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
