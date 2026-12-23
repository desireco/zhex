package zhexrt

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A platform opener may run the browser in the foreground; proc.open-url must
// not wait for the browser to close, and still reports an early failure.
func TestRunOpenerDoesNotWaitForTheBrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	running := filepath.Join(t.TempDir(), "running")
	if err := os.WriteFile(running, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(running) }) // ends the stand-in browser
	done := make(chan error, 1)
	go func() {
		done <- runOpener("sh", []string{"-c", `while [ -e "$0" ]; do sleep 0.05; done`, running})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("waited for the browser to exit")
	}
	if err := runOpener("sh", []string{"-c", "exit 3"}); err == nil {
		t.Fatal("a failing opener reported success")
	}
}
