// Package wasm orchestrates Zhex → WebAssembly compilation: WAT emission
// lives in internal/lang (CompileWat) and this package assembles the text
// into a binary artifact with the external wasm-tools assembler.
package wasm

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"zhex/internal/lang"
)

// missingToolMessage is the D6 missing-tool diagnostic, pinned verbatim in
// internal/wasm/DESIGN.md §8: a factual first line naming the tool and its
// code, then a one-line install hint per platform.
const missingToolMessage = "wasm-tools is not installed; zhex compile needs it to assemble the WebAssembly module (code: missing-tool)\n" +
	"hint: install it — cargo install wasm-tools (rustup), pacman -S wasm-tools (Arch), or brew install wasm-tools (macOS)"

// MissingToolError reports that wasm-tools is not on PATH.
type MissingToolError struct{}

func (e *MissingToolError) Error() string { return missingToolMessage }

// CompileOptions configures optional post-assembly transforms for CompileWithOptions.
type CompileOptions struct {
	// Strip removes custom sections including `name` (`wasm-tools strip -a`).
	Strip bool
}

// Compile checks the source, emits WAT (lang.CompileWat), and assembles it
// into outPath; a nil return means the artifact is written. The skin selects
// the host layer (DESIGN-M3 §1c): browser by default, WASI for wasmtime.
// Checker errors pass through unchanged so the CLI renders them exactly as
// run does.
func Compile(path, source, outPath string, resolve func(string) (lang.ModuleSource, bool), skin lang.WatSkin) error {
	return CompileWithOptions(path, source, outPath, resolve, skin, CompileOptions{})
}

// CompileWithOptions checks the source, emits WAT (lang.CompileWat), assembles
// it into outPath, applies opts, and validates the final binary.
func CompileWithOptions(path, source, outPath string, resolve func(string) (lang.ModuleSource, bool), skin lang.WatSkin, opts CompileOptions) error {
	wat, err := lang.CompileWat(path, source, resolve, skin)
	if err != nil {
		return err
	}
	return assembleWithOptions(wat, outPath, opts.Strip)
}

func assemble(wat, outPath string) error {
	return assembleWithOptions(wat, outPath, false)
}

// assembleWithOptions pipes wat to `wasm-tools parse - -o <out.wasm>`,
// optionally strips custom sections (including `name`), then validates the
// final result — parse assembles without checking types (DESIGN.md, Surprises
// 1), so the validate step is what catches emitter bugs. wabt's wat2wasm
// cannot assemble WasmGC instructions, so wasm-tools is the only supported
// assembler.
func assembleWithOptions(wat, outPath string, strip bool) error {
	tool, err := exec.LookPath("wasm-tools")
	if err != nil {
		return &MissingToolError{}
	}
	stage, err := os.CreateTemp(filepath.Dir(outPath), ".zhex-*.wasm")
	if err != nil {
		return err
	}
	stagePath := stage.Name()
	if err := stage.Close(); err != nil {
		os.Remove(stagePath)
		return err
	}
	renamed := false
	defer func() {
		if !renamed {
			os.Remove(stagePath)
		}
	}()
	var stderr bytes.Buffer
	cmd := exec.Command(tool, "parse", "-", "-o", stagePath)
	cmd.Stdin = strings.NewReader(wat)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return toolFailure(stderr.String())
	}
	if strip {
		stripped, err := os.CreateTemp(filepath.Dir(outPath), ".zhex-strip-*.wasm")
		if err != nil {
			return err
		}
		strippedPath := stripped.Name()
		if err := stripped.Close(); err != nil {
			os.Remove(strippedPath)
			return err
		}
		stderr.Reset()
		stripCmd := exec.Command(tool, "strip", "-a", stagePath, "-o", strippedPath)
		stripCmd.Stderr = &stderr
		if err := stripCmd.Run(); err != nil {
			os.Remove(strippedPath)
			return toolFailure(stderr.String())
		}
		os.Remove(stagePath)
		stagePath = strippedPath
	}
	stderr.Reset()
	validate := exec.Command(tool, "validate", stagePath)
	validate.Stderr = &stderr
	if err := validate.Run(); err != nil {
		return toolFailure(stderr.String())
	}
	_ = os.Chmod(stagePath, 0o644)
	if err := os.Rename(stagePath, outPath); err != nil {
		return err
	}
	renamed = true
	return nil
}

// toolFailure renders a failed wasm-tools invocation; the tool's own stderr
// is the only detail available, so it is always included.
func toolFailure(stderr string) error {
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		detail = "(no output)"
	}
	return fmt.Errorf("wasm-tools failed: %s", detail)
}
