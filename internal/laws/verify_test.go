package laws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMetExpectation(t *testing.T) {
	for _, tc := range []struct {
		status, expect string
		met            bool
	}{
		{"verified", "holds", true},
		{"verified", "rejected", false},
		{"rejected", "rejected", true},
		{"rejected", "holds", false},
		{"failed", "holds", false},
		{"failed", "rejected", false},
		{"exported", "holds", false},
	} {
		if got := metExpectation(tc.status, tc.expect); got != tc.met {
			t.Fatalf("metExpectation(%q, %q) = %v, want %v", tc.status, tc.expect, got, tc.met)
		}
	}
}

func TestParseProofAxioms(t *testing.T) {
	for _, tc := range []struct {
		name, log string
		want      []string
		reported  bool
	}{
		{"honest proof", "Proof axioms: [propext, Quot.sound]\n", []string{"propext", "Quot.sound"}, true},
		{"no axioms", "Proof axioms: []\n", nil, true},
		{"one axiom", "Proof axioms: [sorryAx]\n", []string{"sorryAx"}, true},
		{"after other output", "some warning\nProof axioms: [propext]\n", []string{"propext"}, true},
		{"silent checker", "some warning\n", nil, false},
		{"truncated report", "Proof axioms: [propext\n", nil, false},
		{"empty log", "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reported := parseProofAxioms(tc.log)
			if reported != tc.reported || strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("parseProofAxioms(%q) = %q, %v; want %q, %v", tc.log, got, reported, tc.want, tc.reported)
			}
		})
	}
}

// fakeLean is a shell command standing in for the Lean toolchain.
func fakeLean(t *testing.T, script string) []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	return []string{"sh", "-c", script}
}

func TestRunLeanReportsExitStatus(t *testing.T) {
	var log bytes.Buffer
	err := RunLean(fakeLean(t, "echo boom >&2; exit 3"), t.TempDir(), &log, "-o", "X.olean")
	if err == nil || !strings.HasPrefix(err.Error(), "lean -o X.olean: ") || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("error = %v, want the exit status under the arguments", err)
	}
	if log.String() != "boom\n" {
		t.Fatalf("log = %q, want the process's output", log.String())
	}
	if err := RunLean(fakeLean(t, "printf ok"), t.TempDir(), &log); err != nil || log.String() != "boom\nok" {
		t.Fatalf("a succeeding run: err = %v, log = %q", err, log.String())
	}
}

func TestRunLeanSetsSearchPath(t *testing.T) {
	dir, err := os.MkdirTemp("", "zhex-runlean-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	var log bytes.Buffer
	if err := RunLean(fakeLean(t, `printf '%s %s' "$LEAN_PATH" "$PWD"`), dir, &log); err != nil {
		t.Fatal(err)
	}
	if log.String() != dir+" "+dir {
		t.Fatalf("LEAN_PATH and the working directory = %q, want %q", log.String(), dir+" "+dir)
	}
}

// Elaborating a proof takes as long as the proof's author likes; one Lean
// invocation is bounded, and the bound takes the process down.
func TestRunLeanTimesOut(t *testing.T) {
	saved := leanTimeout
	leanTimeout = 200 * time.Millisecond
	t.Cleanup(func() { leanTimeout = saved })
	started := time.Now()
	err := RunLean(fakeLean(t, "sleep 30"), t.TempDir(), io.Discard, "--run", "Check.lean")
	if !errors.Is(err, context.DeadlineExceeded) || !strings.HasPrefix(err.Error(), "lean --run Check.lean: ") {
		t.Fatalf("error = %v, want the deadline under the arguments", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("the run took %s past its limit", elapsed)
	}
}

func TestRunLeanContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := RunLeanContext(ctx, fakeLean(t, "sleep 30"), t.TempDir(), io.Discard)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want the caller's cancellation", err)
	}
}

func TestRunProjectPopulatesMismatchedInJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.zhex"), []byte("word broken( -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Proof.lean"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "laws.json")
	if err := os.WriteFile(manifest, []byte(`{"laws":[{"name":"b","source":"broken.zhex","word":"broken","requires":"r","expects":"e","proof":"Proof.lean"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	err := RunProject(manifest, "", VerifyOptions{Report: "json"}, &out, &diag)
	if err == nil {
		t.Fatal("expected RunProject to fail on broken source")
	}
	var report ProjectReport
	if jerr := json.Unmarshal(out.Bytes(), &report); jerr != nil {
		t.Fatalf("failed to parse JSON report %q: %v", out.String(), jerr)
	}
	if report.Failed != 1 || report.Mismatched != 1 {
		t.Fatalf("report = %+v, want Failed=1 and Mismatched=1", report)
	}
}

func TestCompileLawResolvesSubfolderTransitiveImports(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "helper.zhex"), []byte("word one() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "a.zhex"), []byte("use helper\nword two() -> Int\n    helper.one() + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lawFile := filepath.Join(dir, "law.zhex")
	if err := os.WriteFile(lawFile, []byte("use sub/a\nword answer() -> Int\n    a.two()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := compileLaw(lawFile); err != nil {
		t.Fatalf("compileLaw failed on transitive subfolder import: %v", err)
	}
}

// privateCache points the user cache at a fresh directory for one test and
// returns the directory the compiled modules are stored in.
func privateCache(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("sets the POSIX and macOS variables only")
	}
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("HOME", t.TempDir())
	return filepath.Join(cache, "zhex", "laws")
}

// The compiled Laws.olean is built once per toolchain and semantics and
// reused afterwards, stored under the user's own cache directory only.
func TestCachedLawsOleanBuildsOnceAndStoresPrivately(t *testing.T) {
	cache := privateCache(t)
	builds := filepath.Join(t.TempDir(), "builds")
	t.Setenv("BUILDS", builds)
	lean := fakeLean(t, `echo build >> "$BUILDS"; printf built > Laws.olean`)
	semantics := []byte("namespace Laws\n")
	first, err := cachedLawsOlean(lean, "leanprover/lean4:v4.36.0", semantics, io.Discard)
	if err != nil || string(first) != "built" {
		t.Fatalf("first build: %q, %v", first, err)
	}
	// Whatever the cache holds afterwards is what the next run reads.
	cached, err := filepath.Glob(filepath.Join(cache, "*", "Laws.olean"))
	if err != nil || len(cached) != 1 {
		t.Fatalf("cached modules = %v, %v; want exactly one", cached, err)
	}
	if err := os.WriteFile(cached[0], []byte("stored"), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := cachedLawsOlean(lean, "leanprover/lean4:v4.36.0", semantics, io.Discard)
	if err != nil || string(second) != "stored" {
		t.Fatalf("the same semantics must read the cache: %q, %v", second, err)
	}
	changed, err := cachedLawsOlean(lean, "leanprover/lean4:v4.36.0", []byte("namespace Laws\ndef changed := 1\n"), io.Discard)
	if err != nil || string(changed) != "built" {
		t.Fatalf("changed semantics must rebuild: %q, %v", changed, err)
	}
	if count, err := os.ReadFile(builds); err != nil || len(bytes.Fields(count)) != 2 {
		t.Fatalf("builds = %q, %v; want one per distinct semantics", count, err)
	}
	err = filepath.WalkDir(cache, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if info.Mode().Perm() != 0700 {
				t.Errorf("%s is %v, want a private directory", path, info.Mode().Perm())
			}
			return nil
		}
		if entry.Name() != "Laws.olean" {
			t.Errorf("stray file left in the cache: %s", path)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("%s is %v, want a private file", path, info.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Where the platform has no user cache directory the module is still built
// for the run, and nothing is stored.
func TestCachedLawsOleanWithoutCacheDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unsets the POSIX and macOS variables only")
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	if dir, ok := lawsCacheDir(); ok {
		t.Fatalf("lawsCacheDir = %q without a home", dir)
	}
	lean := fakeLean(t, `printf built > Laws.olean`)
	data, err := cachedLawsOlean(lean, "leanprover/lean4:v4.36.0", []byte("namespace Laws\n"), io.Discard)
	if err != nil || string(data) != "built" {
		t.Fatalf("build without a cache: %q, %v", data, err)
	}
}

// Each store writes a whole file and renames it into place, so a reader
// never sees a half-written module and no temporary file is left behind.
func TestStoreOleanReplacesAtomically(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache", "key")
	storeOlean(dir, []byte("first"))
	storeOlean(dir, []byte("second"))
	data, err := os.ReadFile(filepath.Join(dir, "Laws.olean"))
	if err != nil || string(data) != "second" {
		t.Fatalf("stored = %q, %v; want the last write", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache entries = %d, %v; want only Laws.olean", len(entries), err)
	}
}
