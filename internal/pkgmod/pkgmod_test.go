package pkgmod

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zhex/internal/lang"
)

func initGitRepo(t *testing.T, dir string, files map[string]string, tag string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"add", "."},
		{"commit", "-q", "-m", "initial"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, string(out), err)
		}
	}
	if tag != "" {
		cmd := exec.Command("git", "tag", tag)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git tag %s: %s (%v)", tag, string(out), err)
		}
	}
}

func TestManifestRoundTripAndValidation(t *testing.T) {
	hash := strings.Repeat("a", 64)
	m := &Manifest{
		Module: "github.com/owner/app",
		Uses: []Dependency{
			{Name: "weather", Source: "github.com/owner/zhex-weather", Version: "v0.2.0", Hash: hash},
			{Name: "md", Source: "github.com/owner/zhex-md", Version: "v0.1.0", Hash: hash},
		},
	}
	formatted := Format(m)
	parsed, err := Parse(formatted)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if parsed.Module != m.Module || len(parsed.Uses) != 2 || parsed.Uses[0].Name != "md" || parsed.Uses[1].Name != "weather" {
		t.Fatalf("round-trip mismatch: %+v", parsed)
	}
	for _, bad := range []string{
		"use md github.com/a/b v0.1.0 " + hash,
		"module app\nuse std github.com/a/b v0.1.0 " + hash,
		"module app\nuse md github.com/a/b v0.1.0 badhash",
	} {
		if _, err := Parse(bad); err == nil {
			t.Fatalf("expected Parse(%q) to fail", bad)
		}
	}
}

func TestGetResolveCapabilitiesAndTamperCheck(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	t.Setenv("ZHEX_MOD_CACHE", cache)

	// 1. Pure Zhex package with a tag (v0.1.0) and an internal helper module.
	mdRepo := filepath.Join(root, "repos", "zhex-md")
	initGitRepo(t, mdRepo, map[string]string{
		"md.zhex":   "use wrap\nword bold(s: String) -> String\n    wrap.both(s, \"**\")\n",
		"wrap.zhex": "word both(s: String, mark: String) -> String\n    mark + s + mark\n",
		"README.md": "# md\n",
	}, "v0.1.0")

	// 2. Package that reads an env var (untagged -> gets pseudo-version).
	cfgRepo := filepath.Join(root, "repos", "zhex-cfg")
	initGitRepo(t, cfgRepo, map[string]string{
		"src/cfg.zhex": "word mode() -> String\n    env.get(\"APP_MODE\") catch \"dev\"\n",
	}, "")

	// 3. Non-pure package containing a shell script -> must be rejected by VerifyPureZhex.
	impureRepo := filepath.Join(root, "repos", "zhex-impure")
	initGitRepo(t, impureRepo, map[string]string{
		"impure.zhex": "word ok() -> Int\n    1\n",
		"build.sh":    "#!/bin/sh\necho nope\n",
	}, "v0.1.0")

	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(appDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(appDir, "github.com/test/app"); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Reject impure package.
	if _, err := Get(appDir, impureRepo, ""); err == nil || !strings.Contains(err.Error(), "non-Zhex") {
		t.Fatalf("expected impure package rejection, got %v", err)
	}

	// Install pure tagged package.
	mdRes, err := Get(appDir, mdRepo, "")
	if err != nil {
		t.Fatalf("Get md: %v", err)
	}
	if mdRes.Dep.Name != "md" || mdRes.Dep.Version != "v0.1.0" || len(mdRes.Needs) != 0 {
		t.Fatalf("unexpected md install: %+v", mdRes)
	}

	// Install untagged env-reading package -> gets pseudo-version and reports needs: env.
	cfgRes, err := Get(appDir, cfgRepo, "")
	if err != nil {
		t.Fatalf("Get cfg: %v", err)
	}
	if !strings.HasPrefix(cfgRes.Dep.Version, "v0.0.0-") || len(cfgRes.Needs) != 1 || cfgRes.Needs[0] != "env" {
		t.Fatalf("unexpected cfg install: %+v", cfgRes)
	}

	// Local subfolder module inside app/ui/banner.zhex importing package `md`.
	if err := os.WriteFile(filepath.Join(appDir, "ui", "banner.zhex"), []byte("use md\nword show(s: String) -> String\n    md.bold(s)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// App using `cfg` WITHOUT `needs env` must be blocked by default!
	blockedEntry := "use ui/banner\nuse cfg\nprint(banner.show(cfg.mode()))\n"
	if _, err := lang.CompileModules(filepath.Join(appDir, "main.zhex"), blockedEntry, Resolver(appDir)); err == nil {
		t.Fatal("expected external package cfg to be blocked by default without `needs env`")
	}

	// App granting `use cfg needs env` runs cleanly!
	allowedEntry := "use ui/banner\nuse cfg needs env\nprint(banner.show(cfg.mode()))\n"
	var out bytes.Buffer
	if err := lang.RunWithModules(filepath.Join(appDir, "main.zhex"), allowedEntry, strings.NewReader(""), &out, nil, nil, Resolver(appDir)); err != nil {
		t.Fatalf("RunWithModules failed: %v", err)
	}
	if out.String() != "**dev**\n" {
		t.Fatalf("got %q, want %q", out.String(), "**dev**\n")
	}

	// Tampering with cached package must fail SHA-256 verification!
	if err := os.WriteFile(filepath.Join(mdRes.Dir, "md.zhex"), []byte("word bold(s: String) -> String\n    \"HACKED\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := lang.CompileModules(filepath.Join(appDir, "main.zhex"), allowedEntry, Resolver(appDir)); err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("expected hash mismatch after tampering, got %v", err)
	}

	// DownloadAll restores tampered cache cleanly.
	if _, err := DownloadAll(appDir); err != nil {
		t.Fatalf("DownloadAll restore failed: %v", err)
	}
	out.Reset()
	if err := lang.RunWithModules(filepath.Join(appDir, "main.zhex"), allowedEntry, strings.NewReader(""), &out, nil, nil, Resolver(appDir)); err != nil {
		t.Fatalf("RunWithModules after restore failed: %v", err)
	}
	if out.String() != "**dev**\n" {
		t.Fatalf("after restore got %q, want %q", out.String(), "**dev**\n")
	}
}
