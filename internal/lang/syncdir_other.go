//go:build !unix && !windows

package lang

import "os"

// syncPathToDisk opens path (file or directory) and syncs it to durable
// storage. The browser engine build fences file.sync before this runs, so
// the plain open-and-sync stays.
func syncPathToDisk(path string) error {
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
