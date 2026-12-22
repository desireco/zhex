//go:build unix

package lang

import "os"

// syncPathToDisk opens path (file or directory) and syncs it to durable
// storage. Unix lets Sync flush directory entries too, so a renamed file's
// directory entry becomes durable with one call.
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
