package laws

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	embeddedlaws "zhex/laws"
)

// Check.lean is the trusted checker: a program of our own that imports the
// compiled proof without the proof file's syntax extensions, replays the
// proof module's declarations through Lean's kernel with the statement
// `ZhexLaw.Goal` attached, and reads the axioms only after the kernel
// accepted it. A proof file cannot redefine what is being checked — a macro
// or notation it declares is never loaded, and `debug.skipKernelTC` only
// skips the kernel where the proof was compiled, not where it is replayed.
//
//go:embed Check.lean
var checkLean []byte

// leanTimeout bounds one Lean invocation. Proving is unbounded by nature; a
// checker that waits forever is no checker. A test shortens it.
var leanTimeout = 10 * time.Minute

// VerifyOptions controls artifact retention and report formatting.
type VerifyOptions struct {
	KeepArtifacts bool
	Report        string
}

// LawReport records the outcome of checking or exporting a single law.
// Status is "verified" (the proof checked), "rejected" (the proof pipeline
// ran and the proof did not check), "exported" (model printed, no proof
// given), or "failed" (the law could not run to a verdict). Expect and
// Mismatch are filled only in project mode, from the manifest's "expect".
// Example is "passed" or "failed" when the manifest gave the law an input to
// replay, and Note is advice that does not fail the run.
type LawReport struct {
	Name      string   `json:"name,omitempty"`
	Target    string   `json:"target"`
	Toolchain string   `json:"toolchain,omitempty"`
	Status    string   `json:"status"`
	Expect    string   `json:"expect,omitempty"`
	Mismatch  bool     `json:"mismatch,omitempty"`
	Example   string   `json:"example,omitempty"`
	Note      string   `json:"note,omitempty"`
	Axioms    []string `json:"axioms,omitempty"`
	Artifacts string   `json:"artifacts,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// metExpectation reports whether a law's outcome satisfies the manifest's
// expectation. "verified" and "rejected" are verdicts; any other status is
// a tool failure no expectation can cover.
func metExpectation(status, expect string) bool {
	switch status {
	case "verified":
		return expect == "holds"
	case "rejected":
		return expect == "rejected"
	default:
		return false
	}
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

	for _, file := range []struct {
		name string
		data []byte
	}{
		{"LawModel", []byte(model)},
		{"Proof", proofSource},
		{"Check", checkLean},
	} {
		if err := os.WriteFile(filepath.Join(work, file.name+".lean"), file.data, 0600); err != nil {
			rep.Error = err.Error()
			return rep, err
		}
	}
	for _, name := range []string{"LawModel", "Proof"} {
		if err := RunLean(lean, work, diagnostics, "-o", name+".olean", name+".lean"); err != nil {
			err = fmt.Errorf("laws: checking %s.lean: %w", name, err)
			rep.Error = err.Error()
			// A proof that does not compile has not checked; the model is
			// generated from checked source, so its failure is the tool's.
			if name == "Proof" {
				rep.Status = "rejected"
			}
			return rep, err
		}
	}
	// The checker is a program, not another module compiled beside the
	// proof: its own source is elaborated with Lean's extensions alone.
	var checkLog bytes.Buffer
	if err := RunLean(lean, work, io.MultiWriter(diagnostics, &checkLog), "--run", "Check.lean"); err != nil {
		err = fmt.Errorf("laws: checking proof: %w\n%s", err, strings.TrimSpace(checkLog.String()))
		rep.Status = "rejected"
		rep.Error = err.Error()
		return rep, err
	}
	axioms, reported := parseProofAxioms(checkLog.String())
	if !reported {
		err = errors.New("laws: checking proof: the checker accepted the proof without reporting its axioms")
		rep.Error = err.Error()
		return rep, err
	}
	rep.Status = "verified"
	rep.Axioms = axioms
	if opts.Report == "json" {
		data, _ := json.Marshal(rep)
		_, err = fmt.Fprintln(output, string(data))
		return rep, err
	}
	_, err = fmt.Fprintf(output, "Verified %s (%s, signed 128-bit interpreter, top-level call)\n", target, toolchain)
	return rep, err
}

// lawsCacheDir returns the directory holding compiled Laws.olean caches, or
// false where the platform has no user cache directory (then nothing is
// cached). The directory is private to the user: every proof is checked
// against the cached module, so another account must not be able to plant one.
func lawsCacheDir() (string, bool) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", false
	}
	return filepath.Join(base, "zhex", "laws"), true
}

func cachedLawsOlean(lean []string, toolchain string, semantics []byte, diagnostics io.Writer) ([]byte, error) {
	sum := sha256.Sum256(append([]byte(toolchain+"\n"), semantics...))
	key := hex.EncodeToString(sum[:16])
	if cache, ok := lawsCacheDir(); ok {
		if data, err := os.ReadFile(filepath.Join(cache, key, "Laws.olean")); err == nil && len(data) > 0 {
			return data, nil
		}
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
	if cache, ok := lawsCacheDir(); ok {
		storeOlean(filepath.Join(cache, key), data)
	}
	return data, nil
}

// storeOlean keeps one compiled Laws.olean under dir, written to a private
// temporary file first: concurrent verifications each write a whole file and
// rename it into place, so a reader never sees a half-written module.
func storeOlean(dir string, data []byte) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "Laws-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	_ = os.Rename(tmp.Name(), filepath.Join(dir, "Laws.olean"))
}

// parseProofAxioms reads the checker's report line. The second result is
// false when the log carries no report: a checker that said nothing has not
// verified anything.
func parseProofAxioms(log string) ([]string, bool) {
	for _, line := range strings.Split(log, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Proof axioms: [")
		if !ok {
			continue
		}
		rest, ok = strings.CutSuffix(rest, "]")
		if !ok {
			return nil, false
		}
		if strings.TrimSpace(rest) == "" {
			return nil, true
		}
		parts := strings.Split(rest, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if trimmed := strings.TrimSpace(p); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out, true
	}
	return nil, false
}

// RunLean invokes Lean with LEAN_PATH set to directory, bounded by
// leanTimeout.
func RunLean(lean []string, directory string, log io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), leanTimeout)
	defer cancel()
	return RunLeanContext(ctx, lean, directory, log, args...)
}

// RunLeanContext invokes Lean with LEAN_PATH set to directory until context
// is done. Elan execs the toolchain's lean, so cancelling takes down the one
// process doing the work.
func RunLeanContext(ctx context.Context, lean []string, directory string, log io.Writer, args ...string) error {
	commandArgs := append(append([]string(nil), lean[1:]...), args...)
	cmd := exec.CommandContext(ctx, lean[0], commandArgs...)
	cmd.Dir = directory
	cmd.Env = append(os.Environ(), "LEAN_PATH="+directory)
	cmd.Stdout, cmd.Stderr = log, log
	// A finished Lean leaves nothing behind; should anything else hold the
	// output pipes, Wait still returns.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("lean %s: %w", strings.Join(args, " "), ctx.Err())
	case errors.As(err, &exit):
		return fmt.Errorf("lean %s: %w", strings.Join(args, " "), err)
	default:
		return fmt.Errorf("lean %s: %w", strings.Join(args, " "), err)
	}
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
