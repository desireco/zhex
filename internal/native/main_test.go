package native

import (
	"os"
	"path/filepath"
	"testing"
)

// Most tests here run side by side: each builds and runs a program of its
// own, and a build leaves most cores idle. A test that changes the
// environment or the working folder, sends signals, or measures time stays
// without t.Parallel, so nothing runs beside it.
func TestMain(m *testing.M) {
	// examples/todo reads the list this names; without it, the one in the home
	// folder. It is set for the whole package, because t.Setenv and t.Parallel
	// exclude each other.
	dir, err := os.MkdirTemp("", "zhex-native")
	if err != nil {
		panic(err)
	}
	os.Setenv("TODO_FILE", filepath.Join(dir, "todo.txt"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
