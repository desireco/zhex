// Package native orchestrates Zhex → Go-native compilation: Go emission
// lives in internal/lang (CompileNativeSource) and this package writes the
// self-contained program directory (main.go, go.mod, the zhexrt runtime
// sources) and builds it with the Go toolchain (#185, the Option 1
// report's M1 seam).
package native

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"zhex/internal/lang"
	"zhex/internal/zhexrt"
)

// generatedModule names every generated program's Go module. One shared
// name keeps the Go build cache warm across programs: the zhexrt sources
// compile once.
const generatedModule = "zhexprog"

// emittedGo is the go directive of every generated program's go.mod — the
// repository's own floor. The zhexrt sources are copied from a module that
// builds under that Go and no gate runs them on an older one, so a lower
// directive would promise a toolchain nothing tests.
// TestEmittedGoModFollowsTheRepositoryFloor pins it to go.mod: raise both
// together.
const emittedGo = "1.26.0"

// MissingToolError reports that the Go toolchain is absent: the program
// sources and go.mod are written, and the message names the build.
type MissingToolError struct{ Dir string }

func (e *MissingToolError) Error() string {
	return fmt.Sprintf("go is not installed; the program source is in %s — build it with: (cd %s && go build)", e.Dir, e.Dir)
}

// Compile checks the source, emits the Go program under outDir, and
// builds the binary named after outDir (.exe on a Windows target) with
// `go build`. Checker errors pass through unchanged so the CLI renders
// them exactly as run does; without go on PATH the sources are still
// written and the returned MissingToolError names the build.
// Cross-compilation follows GOOS/GOARCH, which the toolchain reads from
// the environment.
func Compile(path, source, outDir string, resolve func(string) (lang.ModuleSource, bool)) error {
	mainGo, err := lang.CompileNativeSource(path, source, resolve)
	if err != nil {
		return err
	}
	if err := checkFolder(outDir); err != nil {
		return err
	}
	// rewrite the runtime directory from scratch: a file left by an
	// earlier run must never join this build
	if err := os.RemoveAll(filepath.Join(outDir, "zhexrt")); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(outDir, "zhexrt"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "main.go"), []byte(mainGo), 0o644); err != nil {
		return err
	}
	goMod := fmt.Sprintf("module %s\n\ngo %s\n", generatedModule, emittedGo)
	if err := os.WriteFile(filepath.Join(outDir, "go.mod"), []byte(goMod), 0o644); err != nil {
		return err
	}
	for name, text := range zhexrt.Files() {
		if err := os.WriteFile(filepath.Join(outDir, "zhexrt", name), []byte(text), 0o644); err != nil {
			return err
		}
	}
	tool, err := exec.LookPath("go")
	if err != nil {
		return &MissingToolError{Dir: outDir}
	}
	binary := binaryName(outDir)
	// The emitted program lives outside any repository, and go's VCS stamping
	// fails outright there under git 2.56+ ("error obtaining VCS status"); a
	// generated program has no revision to stamp anyway. -trimpath keeps the
	// output directory out of the build cache keys, so the runtime packages
	// compile once rather than once per program directory.
	build := exec.Command(tool, "build", "-buildvcs=false", "-trimpath", "-o", binary, ".")
	build.Dir = outDir
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("go build failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// checkFolder refuses an output folder where the build would replace a file
// that no earlier compile wrote. The go.mod of a generated program tells
// them apart: it names generatedModule.
func checkFolder(outDir string) error {
	info, err := os.Stat(outDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is a file, and a native program needs a folder\nhint: name a folder with -o", outDir)
	}
	goMod, err := os.ReadFile(filepath.Join(outDir, "go.mod"))
	if err == nil && strings.HasPrefix(string(goMod), "module "+generatedModule+"\n") {
		return nil
	}
	for _, name := range []string{"main.go", "go.mod", "zhexrt", binaryName(outDir)} {
		path := filepath.Join(outDir, name)
		_, err := os.Lstat(path)
		if err == nil {
			return fmt.Errorf("%s was not written by zhex compile, and the program would replace it\nhint: name another folder with -o", path)
		}
		if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// buildTarget answers the GOOS the toolchain will build for: the
// environment's GOOS when cross-compiling, else this process's.
func buildTarget() string {
	if goos := os.Getenv("GOOS"); goos != "" {
		return goos
	}
	return runtime.GOOS
}

// binaryName is the built artifact's file name — outDir's base (resolved via
// Abs so "." uses the folder's real name), plus .exe for a Windows target so
// the file runs there.
func binaryName(outDir string) string {
	clean := filepath.Clean(outDir)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	name := filepath.Base(clean)
	if buildTarget() == "windows" {
		return name + ".exe"
	}
	return name
}
