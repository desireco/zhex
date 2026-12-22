//go:build windows

package lang

import "os"

// syncPathToDisk syncs a regular file's bytes to durable storage. A
// directory sync is a documented no-op (the #290 portability contract), so
// the 4-line durable commit works identically on Windows. The file opens
// read-write because Windows requires write access for FlushFileBuffers.
func syncPathToDisk(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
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
