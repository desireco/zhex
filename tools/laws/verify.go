package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The runner owns this statement and checks its proof after importing the
// companion declaration. The assumption check follows imported dependencies.
//
//go:embed Verify.lean
var verifyLean []byte

func verifyLaw(library, proof, model, target string, output, diagnostics io.Writer) error {
	pin, err := os.ReadFile(filepath.Join(library, "lean-toolchain"))
	if err != nil {
		return err
	}
	toolchain := strings.TrimSpace(string(pin))
	lean, err := pinnedLean(toolchain)
	if err != nil {
		return err
	}
	semantics, err := os.ReadFile(filepath.Join(library, "Laws.lean"))
	if err != nil {
		return err
	}
	proofSource, err := os.ReadFile(proof)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "zhex-law-")
	if err != nil {
		return err
	}
	lean, err = workingLean(lean, work, toolchain)
	if err != nil {
		_ = os.Remove(work)
		return err
	}
	fmt.Fprintf(diagnostics, "Lean artifacts: %s\n", work)
	files := []struct {
		name string
		data []byte
	}{
		{"Laws", semantics},
		{"LawModel", []byte(model)},
		{"Proof", proofSource},
		{"Verify", verifyLean},
	}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(work, file.name+".lean"), file.data, 0600); err != nil {
			return err
		}
	}
	for _, file := range files {
		if err := runLean(lean, work, diagnostics, "-o", file.name+".olean", file.name+".lean"); err != nil {
			return fmt.Errorf("laws: checking %s.lean: %w", file.name, err)
		}
	}
	_, err = fmt.Fprintf(output, "Verified %s (%s, signed 128-bit interpreter, top-level call)\n", target, toolchain)
	return err
}

func runLean(lean []string, directory string, log io.Writer, args ...string) error {
	commandArgs := append(append([]string(nil), lean[1:]...), args...)
	cmd := exec.Command(lean[0], commandArgs...)
	cmd.Dir = directory
	cmd.Env = append(os.Environ(), "LEAN_PATH="+directory)
	cmd.Stdout, cmd.Stderr = log, log
	return cmd.Run()
}

func pinnedLean(toolchain string) ([]string, error) {
	version, ok := strings.CutPrefix(toolchain, "leanprover/lean4:v")
	if !ok || version == "" || strings.ContainsAny(version, " \r\n\t") {
		return nil, fmt.Errorf("laws: invalid Lean toolchain %q", toolchain)
	}
	if elan, err := exec.LookPath("elan"); err == nil {
		return []string{elan, "run", toolchain, "lean"}, nil
	}
	if lean, err := exec.LookPath("lean"); err == nil {
		return []string{lean}, nil
	}
	return nil, fmt.Errorf("laws: Lean %s is required for proof checking; install %s with Elan", version, toolchain)
}

func checkLeanVersion(lean []string, work, toolchain string) error {
	var output bytes.Buffer
	if err := runLean(lean, work, &output, "--version"); err != nil {
		return fmt.Errorf("laws: cannot start pinned Lean %s: %w\n%s", toolchain, err, output.String())
	}
	version := strings.TrimPrefix(toolchain, "leanprover/lean4:v")
	if !strings.HasPrefix(output.String(), "Lean (version "+version+",") {
		return fmt.Errorf("laws: expected Lean %s, got %q", version, strings.TrimSpace(output.String()))
	}
	return nil
}

func workingLean(preferred []string, work, toolchain string) ([]string, error) {
	err := checkLeanVersion(preferred, work, toolchain)
	if err == nil {
		return preferred, nil
	}
	// Elan may be installed alongside a standalone, matching Lean executable.
	// Check that executable under the same conditions before rejecting the pin.
	if len(preferred) > 1 {
		if direct, lookupErr := exec.LookPath("lean"); lookupErr == nil {
			if checkLeanVersion([]string{direct}, work, toolchain) == nil {
				return []string{direct}, nil
			}
		}
	}
	return nil, err
}
