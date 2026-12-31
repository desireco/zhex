package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/pkgmod"
)

// writeProgram writes one .zhex file into a temp dir and returns its path.
func writeProgram(t *testing.T, name, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const unreadProgram = "word main()\n    let names = [\"a\"]\n    let count = list.length(names)\n    print(names[0])\n"

func TestCheckCommand(t *testing.T) {
	path := writeProgram(t, "app.zhex", unreadProgram)

	t.Run("warning text and status", func(t *testing.T) {
		code, _, diagnostics := runZhexTest(t, []string{"check", path})
		if code != 0 {
			t.Fatalf("status %d, stderr %q", code, diagnostics)
		}
		if !strings.Contains(diagnostics, path+":3:9: warning: count is never read\n") {
			t.Fatalf("missing warning line: %q", diagnostics)
		}
		if !strings.Contains(diagnostics, "hint: remove it, or begin its name with _ to keep it") {
			t.Fatalf("missing hint: %q", diagnostics)
		}
	})

	t.Run("strict turns a warning into status 1", func(t *testing.T) {
		code, _, diagnostics := runZhexTest(t, []string{"check", path, "--strict"})
		if code != 1 || !strings.Contains(diagnostics, "warning: count is never read") {
			t.Fatalf("status %d, stderr %q", code, diagnostics)
		}
	})

	t.Run("json report", func(t *testing.T) {
		code, _, diagnostics := runZhexTest(t, []string{"check", path, "--report=json"})
		if code != 0 {
			t.Fatalf("status %d, stderr %q", code, diagnostics)
		}
		var report map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(diagnostics)), &report); err != nil {
			t.Fatalf("stderr %q: %v", diagnostics, err)
		}
		if report["code"] != "unread-name" || report["severity"] != "warning" || report["line"] != float64(3) {
			t.Fatalf("unexpected report: %v", report)
		}
	})

	t.Run("clean file is quiet", func(t *testing.T) {
		clean := writeProgram(t, "clean.zhex", "word main()\n    print(1)\n")
		code, _, diagnostics := runZhexTest(t, []string{"check", clean})
		if code != 0 || diagnostics != "" {
			t.Fatalf("status %d, stderr %q", code, diagnostics)
		}
	})

	t.Run("an error keeps status 1 and no warnings follow it", func(t *testing.T) {
		broken := writeProgram(t, "broken.zhex", "print(missing)\n")
		code, _, diagnostics := runZhexTest(t, []string{"check", broken, path})
		if code != 1 || !strings.Contains(diagnostics, "unknown name") {
			t.Fatalf("status %d, stderr %q", code, diagnostics)
		}
	})

	t.Run("a folder without -r checks only its own files", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "app.zhex"), []byte(unreadProgram), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "nested"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "nested", "deep.zhex"), []byte(unreadProgram), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, diagnostics := runZhexTest(t, []string{"check", dir})
		if code != 0 || strings.Count(diagnostics, "warning:") != 1 {
			t.Fatalf("status %d, warnings: %q", code, diagnostics)
		}
		code, _, diagnostics = runZhexTest(t, []string{"check", dir, "-r"})
		if code != 0 || strings.Count(diagnostics, "warning:") != 2 {
			t.Fatalf("status %d, warnings: %q", code, diagnostics)
		}
	})

	t.Run("usage", func(t *testing.T) {
		for _, args := range [][]string{{"check"}, {"check", "--strict"}, {"check", "-q", "app.zhex"}} {
			if code, _, _ := runZhexTest(t, args); code != 2 {
				t.Fatalf("args %v: status %d", args, code)
			}
		}
	})
}

// A plain run stays quiet even with warnings; --report=json carries them.
func TestRunWarningsQuietUnlessJSON(t *testing.T) {
	path := writeProgram(t, "app.zhex", unreadProgram)
	code, out, diagnostics := runZhexTest(t, []string{"run", path})
	if code != 0 || out != "a\n" || diagnostics != "" {
		t.Fatalf("status %d, output %q, stderr %q", code, out, diagnostics)
	}
	code, out, diagnostics = runZhexTest(t, []string{"run", path, "--report=json"})
	if code != 0 || out != "a\n" {
		t.Fatalf("status %d, output %q", code, out)
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(diagnostics)), &report); err != nil {
		t.Fatalf("stderr %q: %v", diagnostics, err)
	}
	if report["code"] != "unread-name" || report["severity"] != "warning" {
		t.Fatalf("unexpected report: %v", report)
	}
}

// zhex test shows the warnings before its summary without changing the status.
func TestTestCommandWarnings(t *testing.T) {
	path := writeProgram(t, "app.test.zhex", "word _helper() -> Int\n    1\n\nword test-hello()\n    check.equal(1, 1)\n")
	code, out, diagnostics := runZhexTest(t, []string{"test", path})
	if code != 0 {
		t.Fatalf("status %d, output %q, stderr %q", code, out, diagnostics)
	}
	if !strings.Contains(diagnostics, "warning: _helper is never read") {
		t.Fatalf("missing warning: %q", diagnostics)
	}
	if !strings.Contains(out, "1 passed") {
		t.Fatalf("missing summary: %q", out)
	}
	// The counts stay the last line on a terminal, where both streams meet.
	var both strings.Builder
	testCommand([]string{path}, strings.NewReader(""), &both, &both)
	lines := strings.Split(strings.TrimSpace(both.String()), "\n")
	if !strings.Contains(both.String(), "warning:") || !strings.Contains(lines[len(lines)-1], "1 passed") {
		t.Fatalf("the summary is not last: %q", both.String())
	}
	// Under --report=json the warning is one JSON line and the status stays 0.
	code, _, diagnostics = runZhexTest(t, []string{"test", path, "--report=json"})
	if code != 0 {
		t.Fatalf("status %d, stderr %q", code, diagnostics)
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(diagnostics)), &report); err != nil {
		t.Fatalf("stderr %q: %v", diagnostics, err)
	}
	if report["code"] != "unread-name" || report["severity"] != "warning" {
		t.Fatalf("unexpected report: %v", report)
	}
}

func TestCheckSharesSessionAndPreservesNeedsIsolation(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	t.Setenv("ZHEX_MOD_CACHE", cache)

	pkgDir := pkgmod.PackageDir(cache, "github.com/test/zhex-cfg", "v0.1.0")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "cfg.zhex"), []byte("word mode() -> String\n    env.get(\"APP_MODE\") catch \"dev\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := pkgmod.HashDir(pkgDir)
	if err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := pkgmod.Save(appDir, &pkgmod.Manifest{
		Module: "github.com/test/app",
		Uses:   []pkgmod.Dependency{{Name: "cfg", Source: "github.com/test/zhex-cfg", Version: "v0.1.0", Hash: hash}},
	}); err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(appDir, "a_allowed.zhex")
	blocked := filepath.Join(appDir, "b_blocked.zhex")
	if err := os.WriteFile(allowed, []byte("use cfg needs env\nprint(cfg.mode())\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("use cfg\nprint(cfg.mode())\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Allowed alone passes cleanly.
	if code, _, diagnostics := runZhexTest(t, []string{"check", allowed}); code != 0 || diagnostics != "" {
		t.Fatalf("allowed alone: code=%d stderr=%q", code, diagnostics)
	}
	// Checking allowed then blocked shares the session and still isolates needs per file.
	code, _, diagnostics := runZhexTest(t, []string{"check", allowed, blocked})
	if code != 1 {
		t.Fatalf("expected exit 1 because b_blocked lacks `needs env`, got %d (stderr=%q)", code, diagnostics)
	}
	if strings.Count(diagnostics, "allows nothing by default") != 1 || !strings.Contains(diagnostics, "env.get needs env") {
		t.Fatalf("expected single needs-limit error for b_blocked, got %q", diagnostics)
	}
}
