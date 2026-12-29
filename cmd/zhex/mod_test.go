package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIModInitGetAndRun(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	t.Setenv("ZHEX_MOD_CACHE", cache)

	// Create a local pure-Zhex git repo to install offline via `zhex get`.
	libDir := filepath.Join(root, "zhex-greet")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "greet.zhex"), []byte("word hello(who: String) -> String\n    \"hello, \" + who\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"add", "."},
		{"commit", "-q", "-m", "v0.1.0"},
		{"tag", "v0.1.0"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = libDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, string(out), err)
		}
	}

	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(appDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(appDir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var out, diag bytes.Buffer
	if code := run([]string{"mod", "init", "github.com/test/app"}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("mod init failed (%d): %s", code, diag.String())
	}
	out.Reset()
	diag.Reset()
	if code := run([]string{"get", libDir}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("get failed (%d): %s", code, diag.String())
	}
	if !strings.Contains(out.String(), "installed greet v0.1.0") || !strings.Contains(out.String(), "needs: nothing") {
		t.Fatalf("unexpected get output: %s", out.String())
	}

	// Subfolder module + installed package together.
	if err := os.WriteFile(filepath.Join(appDir, "ui", "line.zhex"), []byte("use greet\nword line(name: String) -> String\n    greet.hello(name) + \"!\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(appDir, "main.zhex")
	if err := os.WriteFile(mainPath, []byte("use ui/line\nprint(line.line(\"world\"))\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	diag.Reset()
	if code := run([]string{"run", mainPath}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("run failed (%d): %s", code, diag.String())
	}
	if out.String() != "hello, world!\n" {
		t.Fatalf("run output = %q, want %q", out.String(), "hello, world!\n")
	}

	// `zhex get` with no args verifies existing manifest cleanly.
	out.Reset()
	diag.Reset()
	if code := run([]string{"get"}, strings.NewReader(""), &out, &diag); code != 0 {
		t.Fatalf("get verify failed (%d): %s", code, diag.String())
	}
	if !strings.Contains(out.String(), "verified 1 package(s)") {
		t.Fatalf("unexpected verify output: %s", out.String())
	}
}
