package laws

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	embeddedlaws "zhex/laws"
)

// The runner owns this statement and checks its proof after importing the
// companion declaration. The assumption check follows imported dependencies.
//
//go:embed Verify.lean
var verifyLean []byte

// VerifyOptions controls artifact retention and report formatting.
type VerifyOptions struct {
	KeepArtifacts bool
	Report        string
}

// LawReport records the outcome of checking or exporting a single law.
type LawReport struct {
	Name      string   `json:"name,omitempty"`
	Target    string   `json:"target"`
	Toolchain string   `json:"toolchain,omitempty"`
	Status    string   `json:"status"`
	Axioms    []string `json:"axioms,omitempty"`
	Artifacts string   `json:"artifacts,omitempty"`
	Error     string   `json:"error,omitempty"`
}

func loadLibrary(library string) (toolchain string, semantics []byte, err error) {
	if library == "" {
		return strings.TrimSpace(embeddedlaws.Toolchain), embeddedlaws.Model, nil
	}
	pin, err := os.ReadFile(filepath.Join(library, "lean-toolchain"))
	if err != nil {
		return "", nil, err
	}
	semantics, err = os.ReadFile(filepath.Join(library, "Laws.lean"))
	if err != nil {
		return "", nil, err
	}
	return strings.TrimSpace(string(pin)), semantics, nil
}

// VerifyLaw checks a Lean proof file against an exported LawModel.
func VerifyLaw(library, proof, model, target string, opts VerifyOptions, output, diagnostics io.Writer) (LawReport, error) {
	rep := LawReport{Target: target, Status: "failed"}
	toolchain, semantics, err := loadLibrary(library)
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	rep.Toolchain = toolchain
	lean, err := PinnedLean(toolchain)
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	proofSource, err := os.ReadFile(proof)
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	work, err := os.MkdirTemp("", "zhex-law-")
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	if !opts.KeepArtifacts {
		defer os.RemoveAll(work)
	}
	lean, err = WorkingLean(lean, work, toolchain)
	if err != nil {
		_ = os.RemoveAll(work)
		rep.Error = err.Error()
		return rep, err
	}
	if opts.KeepArtifacts {
		rep.Artifacts = work
		fmt.Fprintf(diagnostics, "Lean artifacts: %s\n", work)
	}

	// Reuse a cached Laws.olean keyed by (toolchain, sha256(Laws.lean)) so
	// multi-law projects do not recompile Laws.lean from scratch per law.
	lawsOlean, err := cachedLawsOlean(lean, toolchain, semantics, diagnostics)
	if err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	if err := os.WriteFile(filepath.Join(work, "Laws.lean"), semantics, 0600); err != nil {
		rep.Error = err.Error()
		return rep, err
	}
	if err := os.WriteFile(filepath.Join(work, "Laws.olean"), lawsOlean, 0600); err != nil {
		rep.Error = err.Error()
		return rep, err
	}

	files := []struct {
		name string
		data []byte
	}{
		{"LawModel", []byte(model)},
		{"Proof", proofSource},
		{"Verify", verifyLean},
	}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(work, file.name+".lean"), file.data, 0600); err != nil {
			rep.Error = err.Error()
			return rep, err
		}
	}
	var verifyLog bytes.Buffer
	for _, file := range files {
		var sink io.Writer = diagnostics
		if file.name == "Verify" {
			sink = io.MultiWriter(diagnostics, &verifyLog)
		}
		if err := RunLean(lean, work, sink, "-o", file.name+".olean", file.name+".lean"); err != nil {
			err = fmt.Errorf("laws: checking %s.lean: %w", file.name, err)
			rep.Error = err.Error()
			return rep, err
		}
	}
	rep.Status = "verified"
	rep.Axioms = parseProofAxioms(verifyLog.String())
	if opts.Report == "json" {
		data, _ := json.Marshal(rep)
		_, err = fmt.Fprintln(output, string(data))
		return rep, err
	}
	_, err = fmt.Fprintf(output, "Verified %s (%s, signed 128-bit interpreter, top-level call)\n", target, toolchain)
	return rep, err
}

func cachedLawsOlean(lean []string, toolchain string, semantics []byte, diagnostics io.Writer) ([]byte, error) {
	sum := sha256.Sum256(append([]byte(toolchain+"\n"), semantics...))
	cacheDir := filepath.Join(os.TempDir(), "zhex-laws-cache", hex.EncodeToString(sum[:16]))
	cachedPath := filepath.Join(cacheDir, "Laws.olean")
	if data, err := os.ReadFile(cachedPath); err == nil && len(data) > 0 {
		return data, nil
	}
	buildDir, err := os.MkdirTemp("", "zhex-law-base-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(buildDir)
	if err := os.WriteFile(filepath.Join(buildDir, "Laws.lean"), semantics, 0600); err != nil {
		return nil, err
	}
	if err := RunLean(lean, buildDir, diagnostics, "-o", "Laws.olean", "Laws.lean"); err != nil {
		return nil, fmt.Errorf("laws: checking Laws.lean: %w", err)
	}
	data, err := os.ReadFile(filepath.Join(buildDir, "Laws.olean"))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cacheDir, 0755); err == nil {
		tmp := cachedPath + ".tmp"
		if os.WriteFile(tmp, data, 0600) == nil {
			_ = os.Rename(tmp, cachedPath)
		}
	}
	return data, nil
}

func parseProofAxioms(log string) []string {
	for _, line := range strings.Split(log, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Proof axioms: ["); ok {
			rest = strings.TrimSuffix(rest, "]")
			if strings.TrimSpace(rest) == "" {
				return nil
			}
			parts := strings.Split(rest, ",")
			out := make([]string, 0, len(parts))
			for _, p := range parts {
				if trimmed := strings.TrimSpace(p); trimmed != "" {
					out = append(out, trimmed)
				}
			}
			return out
		}
	}
	return nil
}

// RunLean invokes Lean with LEAN_PATH set to directory.
func RunLean(lean []string, directory string, log io.Writer, args ...string) error {
	commandArgs := append(append([]string(nil), lean[1:]...), args...)
	cmd := exec.Command(lean[0], commandArgs...)
	cmd.Dir = directory
	cmd.Env = append(os.Environ(), "LEAN_PATH="+directory)
	cmd.Stdout, cmd.Stderr = log, log
	return cmd.Run()
}

// PinnedLean resolves the command to run the pinned Lean toolchain.
func PinnedLean(toolchain string) ([]string, error) {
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

// CheckLeanVersion verifies that lean reports the pinned toolchain version.
func CheckLeanVersion(lean []string, work, toolchain string) error {
	var output bytes.Buffer
	if err := RunLean(lean, work, &output, "--version"); err != nil {
		return fmt.Errorf("laws: cannot start pinned Lean %s: %w\n%s", toolchain, err, output.String())
	}
	version := strings.TrimPrefix(toolchain, "leanprover/lean4:v")
	if !strings.HasPrefix(output.String(), "Lean (version "+version+",") {
		return fmt.Errorf("laws: expected Lean %s, got %q", version, strings.TrimSpace(output.String()))
	}
	return nil
}

// WorkingLean confirms the preferred Lean command matches toolchain, falling back to a direct lean binary.
func WorkingLean(preferred []string, work, toolchain string) ([]string, error) {
	err := CheckLeanVersion(preferred, work, toolchain)
	if err == nil {
		return preferred, nil
	}
	// Elan may be installed alongside a standalone, matching Lean executable.
	// Check that executable under the same conditions before rejecting the pin.
	if len(preferred) > 1 {
		if direct, lookupErr := exec.LookPath("lean"); lookupErr == nil {
			if CheckLeanVersion([]string{direct}, work, toolchain) == nil {
				return []string{direct}, nil
			}
		}
	}
	return nil, err
}
