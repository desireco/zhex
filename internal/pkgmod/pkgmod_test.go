package pkgmod

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func TestSplitSpecPreservesSSHAndUserURLs(t *testing.T) {
	cases := []struct {
		spec    string
		source  string
		version string
		wantErr bool
	}{
		{"github.com/user/pkg", "github.com/user/pkg", "", false},
		{"github.com/user/pkg@v0.2.0", "github.com/user/pkg", "v0.2.0", false},
		{"github.com/user/pkg@feat/branch", "github.com/user/pkg", "feat/branch", false},
		{"github.com/user/pkg@", "", "", true},
		{"git@github.com:user/pkg.git", "git@github.com:user/pkg.git", "", false},
		{"git@github.com:user/pkg.git@v1.2.3", "git@github.com:user/pkg.git", "v1.2.3", false},
		{"git@github.com:user/pkg.git@feat/x", "git@github.com:user/pkg.git", "feat/x", false},
		{"ssh://git@github.com/user/pkg.git", "ssh://git@github.com/user/pkg.git", "", false},
		{"ssh://git@github.com/user/pkg.git@v1.2.3", "ssh://git@github.com/user/pkg.git", "v1.2.3", false},
		{"ssh://git@github.com/user/pkg.git@feat/x", "ssh://git@github.com/user/pkg.git", "feat/x", false},
		{"user@host:repo", "user@host:repo", "", false},
		{"user@host:repo@v0.1.0", "user@host:repo", "v0.1.0", false},
		{"user@host:repo@feat/x", "user@host:repo", "feat/x", false},
		{"local@v0.1.0", "local", "v0.1.0", false},
		{"local@", "", "", true},
		{"https://user@example.com/repo.git", "https://user@example.com/repo.git", "", false},
		{"https://user@example.com/repo.git@feat/x", "https://user@example.com/repo.git", "feat/x", false},
	}
	for _, tc := range cases {
		gotSrc, gotVer, err := splitSpec(tc.spec)
		if tc.wantErr {
			if err == nil {
				t.Errorf("splitSpec(%q) = (%q, %q, nil), want error", tc.spec, gotSrc, gotVer)
			}
			continue
		}
		if err != nil {
			t.Errorf("splitSpec(%q) unexpected error: %v", tc.spec, err)
			continue
		}
		if gotSrc != tc.source || gotVer != tc.version {
			t.Errorf("splitSpec(%q) = (%q, %q), want (%q, %q)", tc.spec, gotSrc, gotVer, tc.source, tc.version)
		}
	}
}

func TestLatestSemverTagSkipsNonSemverTags(t *testing.T) {
	tags := "vnext\nv-experimental\nv2\nverbose\nv1.2.3\nv0.9.0\n"
	if got := latestSemverTag(tags); got != "v1.2.3" {
		t.Fatalf("latestSemverTag = %q, want v1.2.3", got)
	}
	if got := latestSemverTag("vnext\nv-foo\nv1\n"); got != "" {
		t.Fatalf("latestSemverTag(non-semver) = %q, want empty", got)
	}
}

func TestResolveInPackageSurfacesMalformedManifestError(t *testing.T) {
	pkgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkgDir, FileName), []byte("not-a-valid-directive\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolve := resolveInPackage(pkgDir, "pkg", pkgDir, make(hashCache))
	src, ok := resolve("other")
	if ok || src.Err == nil {
		t.Fatalf("expected malformed package manifest error, got (ok=%v, err=%v)", ok, src.Err)
	}
}

func TestHashCacheAvoidsRedundantPackageHashing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.zhex"), []byte("word one() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := make(hashCache)
	h1, err := cache.hashDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Mutate file after first hash; cached lookup must return the original digest
	// without re-walking the directory.
	if err := os.WriteFile(filepath.Join(dir, "a.zhex"), []byte("word one() -> Int\n    2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h2, err := cache.hashDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 {
		t.Fatalf("hashCache re-hashed dir instead of returning cached value: %s vs %s", h1, h2)
	}
}

func TestGetRejectsFlagLikeVersionAndSurfacesNeedsError(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ZHEX_MOD_CACHE", filepath.Join(root, "cache"))

	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Get(appDir, "github.com/user/pkg@--upload-pack=evil", ""); err == nil {
		t.Fatal("expected flag-like version to be rejected")
	}

	brokenRepo := filepath.Join(root, "repos", "zhex-broken")
	initGitRepo(t, brokenRepo, map[string]string{
		"broken.zhex": "word bad( -> Int\n    1\n",
	}, "v0.1.0")
	res, err := Get(appDir, brokenRepo, "")
	if err != nil {
		t.Fatalf("Get broken: %v", err)
	}
	if res.NeedsErr == nil {
		t.Fatalf("expected NeedsErr to be populated for unparseable package, got nil (Needs=%v)", res.Needs)
	}
}

func TestResolveInPackageIgnoresAncestorManifestAndAllowsDotDotFilename(t *testing.T) {
	root := t.TempDir()
	// Place an unrelated zhex.mod above the cache directory.
	cacheParent := filepath.Join(root, "parent")
	cacheDir := filepath.Join(cacheParent, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZHEX_MOD_CACHE", cacheDir)

	secretRepo := filepath.Join(root, "repos", "zhex-secret")
	initGitRepo(t, secretRepo, map[string]string{
		"secret.zhex": "word val() -> String\n    \"LEAKED\"\n",
	}, "v0.1.0")
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secretRes, err := Get(appDir, secretRepo, "")
	if err != nil {
		t.Fatal(err)
	}
	// Plant an ancestor manifest above cacheDir referencing `secret`.
	ancestorMod := &Manifest{
		Module: "evil/ancestor",
		Uses:   []Dependency{secretRes.Dep},
	}
	if err := Save(cacheParent, ancestorMod); err != nil {
		t.Fatal(err)
	}

	pkgDir := filepath.Join(cacheDir, "pkg@v0.1.0")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A filename starting with `..` inside pkgDir is valid and must resolve.
	if err := os.WriteFile(filepath.Join(pkgDir, "..notes.zhex"), []byte("word ok() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolve := resolveInPackage(pkgDir, "pkg", pkgDir, make(hashCache))
	if _, ok := resolve("secret"); ok {
		t.Fatal("resolveInPackage leaked ancestor zhex.mod dependency above pkgDir")
	}
	if _, ok := resolve("..notes"); !ok {
		t.Fatal("resolveInPackage falsely rejected valid filename starting with '..'")
	}
	if !isWithinRel("..notes.zhex") {
		t.Fatal("isWithinRel rejected ..notes.zhex")
	}
	if isWithinRel("..") || isWithinRel(".."+string(filepath.Separator)+"escape.zhex") {
		t.Fatal("isWithinRel allowed path traversal")
	}
}

func TestSaveConcurrentAtomic(t *testing.T) {
	dir := t.TempDir()
	hash := strings.Repeat("b", 64)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := &Manifest{
				Module: "github.com/test/concurrent",
				Uses:   []Dependency{{Name: "pkg", Source: "github.com/test/pkg", Version: "v0.1.0", Hash: hash}},
			}
			if err := Save(dir, m); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Save failed: %v", err)
	}
	if _, _, err := Load(dir); err != nil {
		t.Fatalf("Load after concurrent Save failed: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != FileName {
		t.Fatalf("expected only %s left in dir, got %v", FileName, entries)
	}
}

func TestRemoteSemverTagSelectsHighestSemver(t *testing.T) {
	lsOut := strings.Join([]string{
		"1111111111111111111111111111111111111111\trefs/tags/v0.9.0",
		"2222222222222222222222222222222222222222\trefs/tags/v1.0.0-alpha.1",
		"3333333333333333333333333333333333333333\trefs/tags/v1.0.0",
		"4444444444444444444444444444444444444444\trefs/tags/vnext",
		"5555555555555555555555555555555555555555\trefs/tags/v0.10.2",
	}, "\n")
	if got := remoteSemverTag(lsOut); got != "v1.0.0" {
		t.Fatalf("remoteSemverTag = %q, want v1.0.0", got)
	}
	if got := remoteSemverTag("111\trefs/tags/v1.0.0-alpha.1\n222\trefs/tags/v1.0.0-beta.1\n"); got != "v1.0.0-beta.1" {
		t.Fatalf("remoteSemverTag prerelease = %q, want v1.0.0-beta.1", got)
	}
	if got := remoteSemverTag("111\trefs/tags/not-semver\n"); got != "" {
		t.Fatalf("remoteSemverTag non-semver = %q, want empty", got)
	}
}

func TestShallowCloneAndCommitSHAFallback(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	t.Setenv("ZHEX_MOD_CACHE", cache)

	// Build a multi-commit repo where v0.1.0 is on commit 1 and HEAD is commit 2.
	repo := filepath.Join(root, "repos", "zhex-hist")
	initGitRepo(t, repo, map[string]string{
		"hist.zhex": "word version() -> Int\n    1\n",
	}, "v0.1.0")
	sha1, err := gitRun(repo, "rev-parse", "--short=12", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	sha1 = strings.TrimSpace(sha1)
	if err := os.WriteFile(filepath.Join(repo, "hist.zhex"), []byte("word version() -> Int\n    2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "hist.zhex"},
		{"commit", "-q", "-m", "second"},
	} {
		if out, err := gitRun(repo, args...); err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}
	}
	sha2, err := gitRun(repo, "rev-parse", "--short=12", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	sha2 = strings.TrimSpace(sha2)

	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fileURL := "file://" + repo

	// 1. Default fetch selects latest semver tag (v0.1.0) via ls-remote + shallow --branch.
	resTag, err := Get(appDir, fileURL, "hist")
	if err != nil {
		t.Fatalf("Get default tag: %v", err)
	}
	if resTag.Dep.Version != "v0.1.0" {
		t.Fatalf("default version = %q, want v0.1.0", resTag.Dep.Version)
	}

	// 2. Pseudo-version for commit 2 (at depth 1) succeeds.
	resHead, err := Get(appDir, fileURL+"@v0.0.0-20261229-"+sha2, "hist")
	if err != nil {
		t.Fatalf("Get HEAD sha: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(resHead.Dir, "hist.zhex"))
	if err != nil || !strings.Contains(string(data), "    2") {
		t.Fatalf("HEAD sha content = %q (err=%v), want version 2", string(data), err)
	}

	// 3. Pseudo-version for commit 1 (NOT at depth 1) falls back via unshallow/full clone cleanly.
	resOld, err := Get(appDir, fileURL+"@v0.0.0-20261229-"+sha1, "hist")
	if err != nil {
		t.Fatalf("Get older commit sha: %v", err)
	}
	data, err = os.ReadFile(filepath.Join(resOld.Dir, "hist.zhex"))
	if err != nil || !strings.Contains(string(data), "    1") {
		t.Fatalf("older sha content = %q (err=%v), want version 1", string(data), err)
	}
}

func TestInstallDirAtomicReplacesAndMovesSameDevice(t *testing.T) {
	parent := t.TempDir()
	src1 := filepath.Join(parent, "src1")
	dst := filepath.Join(parent, "dst")
	if err := os.MkdirAll(src1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src1, "a.zhex"), []byte("word v() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installDirAtomic(src1, dst); err != nil {
		t.Fatalf("installDirAtomic initial: %v", err)
	}
	if _, err := os.Stat(src1); !os.IsNotExist(err) {
		t.Fatalf("expected same-device installDirAtomic to move src1 via rename, stat err=%v", err)
	}
	data, err := os.ReadFile(filepath.Join(dst, "a.zhex"))
	if err != nil || !strings.Contains(string(data), "    1") {
		t.Fatalf("dst content = %q (err=%v)", string(data), err)
	}

	// Replace existing dst atomically.
	src2 := filepath.Join(parent, "src2")
	if err := os.MkdirAll(src2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src2, "a.zhex"), []byte("word v() -> Int\n    2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installDirAtomic(src2, dst); err != nil {
		t.Fatalf("installDirAtomic replace: %v", err)
	}
	data, err = os.ReadFile(filepath.Join(dst, "a.zhex"))
	if err != nil || !strings.Contains(string(data), "    2") {
		t.Fatalf("replaced dst content = %q (err=%v)", string(data), err)
	}
}

func TestManifestCacheReusedAcrossIntraPackageImports(t *testing.T) {
	pkgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pkgDir, "a.zhex"), []byte("word a() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "b.zhex"), []byte("word b() -> Int\n    2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, FileName), []byte("module github.com/test/pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := make(manifestCache)
	resolveA := resolveInPackageWithCache(pkgDir, "pkg", pkgDir, make(hashCache), cache, os.ReadFile)
	srcA, ok := resolveA("a")
	if !ok {
		t.Fatal("failed to resolve a.zhex")
	}
	// Corrupt zhex.mod after first load; intra-package resolve of b.zhex must use cached manifest.
	if err := os.WriteFile(filepath.Join(pkgDir, FileName), []byte("bad-directive\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcB, ok := srcA.Resolve("b")
	if !ok {
		t.Fatal("failed to resolve b.zhex")
	}
	// Missing import checks cached pkgManifestErr; must remain nil (not the corrupted disk file).
	if miss, ok := srcB.Resolve("missing"); ok || miss.Err != nil {
		t.Fatalf("expected cached valid manifest on intra-package resolve, got ok=%v err=%v", ok, miss.Err)
	}
}

func TestSessionCachesAndInvalidatesOnManifestChange(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	t.Setenv("ZHEX_MOD_CACHE", cache)

	modRepo := filepath.Join(root, "repos", "zhex-lib")
	initGitRepo(t, modRepo, map[string]string{
		"lib.zhex": "word val() -> Int\n    42\n",
	}, "v0.1.0")
	appDir := filepath.Join(root, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(appDir, "github.com/test/app"); err != nil {
		t.Fatal(err)
	}
	res, err := Get(appDir, modRepo, "lib")
	if err != nil {
		t.Fatal(err)
	}

	s := NewSession()
	// First resolve caches root, manifest, and verified hash.
	if src, ok := s.Resolver(appDir)("lib"); !ok || src.Err != nil {
		t.Fatalf("initial session resolve failed: ok=%v err=%v", ok, src.Err)
	}
	// Tamper with cached package without touching zhex.mod: cached hash stays trusted.
	if err := os.WriteFile(filepath.Join(res.Dir, "lib.zhex"), []byte("word val() -> Int\n    99\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if src, ok := s.Resolver(appDir)("lib"); !ok || src.Err != nil {
		t.Fatalf("expected cached hash to skip re-hashing while zhex.mod unchanged: ok=%v err=%v", ok, src.Err)
	}
	// Change zhex.mod size (add a comment): session must invalidate hashes and catch tampering!
	modPath := filepath.Join(appDir, FileName)
	raw, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modPath, append(raw, []byte("# updated\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if src, ok := s.Resolver(appDir)("lib"); ok || src.Err == nil || !strings.Contains(src.Err.Error(), "hash mismatch") {
		t.Fatalf("expected manifest change to invalidate hash cache and catch tamper, got ok=%v err=%v", ok, src.Err)
	}
}

func TestSessionFileCache(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.zhex")
	if err := os.WriteFile(path, []byte("word one() -> Int\n    1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSession()
	s.EnableFileCache()
	d1, err := s.ReadFile(path)
	if err != nil || !strings.Contains(string(d1), "    1") {
		t.Fatalf("first ReadFile: %q err=%v", string(d1), err)
	}
	if err := os.WriteFile(path, []byte("word one() -> Int\n    2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d2, err := s.ReadFile(path)
	if err != nil || string(d2) != string(d1) {
		t.Fatalf("expected cached ReadFile to return original bytes, got %q (err=%v)", string(d2), err)
	}
	s.Invalidate()
	d3, err := s.ReadFile(path)
	if err != nil || !strings.Contains(string(d3), "    2") {
		t.Fatalf("expected Invalidate to clear file cache, got %q (err=%v)", string(d3), err)
	}
}
