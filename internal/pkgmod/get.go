package pkgmod

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"zhex/internal/lang"
)

// InstallResult describes one package installed by Get.
type InstallResult struct {
	Dep         Dependency
	Dir         string
	Needs       []string
	NeedsErr    error
	ProcWarning bool
}

var semverTagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$`)

// splitSpec splits `<source>[@<version>]` while preserving user@ prefixes in
// URLs (`ssh://user@host/repo.git`) and SCP-style remotes
// (`git@github.com:user/repo.git`), allowing branch/ref names containing `/`
// after `@`, and rejecting a trailing empty `@`.
func splitSpec(spec string) (source, version string, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", "", nil
	}
	if _, statErr := os.Stat(spec); statErr == nil {
		return spec, "", nil
	}
	pathStart := 0
	if idx := strings.Index(spec, "://"); idx >= 0 {
		slash := strings.Index(spec[idx+3:], "/")
		if slash < 0 {
			return spec, "", nil
		}
		pathStart = idx + 3 + slash + 1
	} else if colon := strings.Index(spec, ":"); colon >= 0 && !strings.Contains(spec[:colon], "/") {
		pathStart = colon + 1
	}
	relAt := strings.LastIndex(spec[pathStart:], "@")
	if relAt < 0 {
		return spec, "", nil
	}
	at := pathStart + relAt
	if at == 0 {
		return spec, "", nil
	}
	ver := spec[at+1:]
	if ver == "" {
		return "", "", fmt.Errorf("missing version after '@' in %q", spec)
	}
	return spec[:at], ver, nil
}

// DefaultName derives a valid local module name from a repository source.
func DefaultName(source string) string {
	s := strings.TrimSuffix(strings.TrimRight(source, "/"), ".git")
	base := filepath.Base(filepath.FromSlash(s))
	base = strings.TrimPrefix(base, "zhex-")
	if validPackageName(base) {
		return base
	}
	raw := filepath.Base(filepath.FromSlash(s))
	if validPackageName(raw) {
		return raw
	}
	return "pkg"
}

// GitURL normalizes a package source into a git clone URL. Local paths and
// explicit URLs are kept as-is; bare host/owner/repo paths (such as
// github.com/user/pkg) become https://<source>.git.
func GitURL(source string) string {
	if strings.HasPrefix(source, "https://") ||
		strings.HasPrefix(source, "http://") ||
		strings.HasPrefix(source, "file://") ||
		strings.HasPrefix(source, "ssh://") ||
		strings.HasPrefix(source, "git@") ||
		strings.HasPrefix(source, "/") ||
		strings.HasPrefix(source, "./") ||
		strings.HasPrefix(source, "../") {
		return source
	}
	if _, err := os.Stat(source); err == nil {
		if abs, err := filepath.Abs(source); err == nil {
			return abs
		}
		return source
	}
	if strings.HasSuffix(source, ".git") {
		return "https://" + source
	}
	return "https://" + source + ".git"
}

// Init writes a new zhex.mod in dir with the given module path.
func Init(dir, modulePath string) (string, error) {
	modulePath = strings.TrimSpace(modulePath)
	if modulePath == "" {
		return "", fmt.Errorf("write `zhex mod init <module-path>`, such as github.com/you/app")
	}
	target := filepath.Join(dir, FileName)
	if _, err := os.Stat(target); err == nil {
		return "", fmt.Errorf("%s already exists", target)
	}
	m := &Manifest{Module: modulePath}
	if err := Save(dir, m); err != nil {
		return "", err
	}
	return target, nil
}

// Get installs a package from spec (`<source>[@<version>]`) into the local
// module cache, verifies pure-Zhex contents and SHA-256 digest, inspects its
// required capabilities, and updates zhex.mod in projectDir.
func Get(projectDir, spec, alias string) (*InstallResult, error) {
	source, reqVer, err := splitSpec(spec)
	if err != nil {
		return nil, err
	}
	if source == "" {
		return nil, fmt.Errorf("missing package source; write `zhex get github.com/user/pkg`")
	}
	if strings.HasPrefix(reqVer, "-") {
		return nil, fmt.Errorf("invalid version %q", reqVer)
	}
	name := strings.TrimSpace(alias)
	if name == "" {
		name = DefaultName(source)
	}
	if !validPackageName(name) {
		return nil, fmt.Errorf("invalid package name %q; pass `as <name>` with a simple module name", name)
	}

	dep, pkgDir, err := fetchToCache(source, reqVer, name, "")
	if err != nil {
		return nil, err
	}

	// Update or create zhex.mod.
	m, modRoot, err := Load(projectDir)
	if err != nil {
		return nil, err
	}
	if m == nil {
		modRoot = projectDir
		m = &Manifest{Module: filepath.Base(absOrSelf(projectDir))}
	}
	m.Upsert(dep)
	if err := Save(modRoot, m); err != nil {
		return nil, err
	}

	// Inspect capabilities of the installed package so the owner sees them up front.
	var needs []string
	var needsErr error
	if entryPath, ok := findPackageFile(pkgDir, dep.Name, DefaultName(dep.Source), ""); ok {
		data, readErr := os.ReadFile(entryPath)
		if readErr != nil {
			needsErr = readErr
		} else {
			found, err := lang.ProgramNeeds(entryPath, string(data), resolveInPackage(pkgDir, dep.Name, filepath.Dir(entryPath), make(hashCache)))
			if err != nil {
				needsErr = err
			} else {
				needs = found
			}
		}
	} else {
		needsErr = fmt.Errorf("could not find entry file for package %q", dep.Name)
	}
	return &InstallResult{
		Dep:         dep,
		Dir:         pkgDir,
		Needs:       needs,
		NeedsErr:    needsErr,
		ProcWarning: slices.Contains(needs, "proc"),
	}, nil
}

// DownloadAll ensures every dependency in zhex.mod is cached and hash-verified.
func DownloadAll(projectDir string) ([]Dependency, error) {
	m, _, err := Load(projectDir)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("no %s found in %s or any parent folder", FileName, projectDir)
	}
	for _, dep := range m.Uses {
		pkgDir := PackageDir(CacheDir(), dep.Source, dep.Version)
		if _, statErr := os.Stat(pkgDir); statErr == nil {
			if h, hashErr := HashDir(pkgDir); hashErr == nil && h == dep.Hash {
				continue
			}
		}
		if _, _, err := fetchToCache(dep.Source, dep.Version, dep.Name, dep.Hash); err != nil {
			return nil, fmt.Errorf("%s: %w", dep.Name, err)
		}
	}
	return m.Uses, nil
}

func fetchToCache(source, reqVer, name, expectedHash string) (Dependency, string, error) {
	tmp, err := os.MkdirTemp("", "zhex-get-*")
	if err != nil {
		return Dependency{}, "", err
	}
	defer os.RemoveAll(tmp)

	cloneDir := filepath.Join(tmp, "repo")
	url := GitURL(source)
	if out, err := gitRun("", "clone", "--quiet", "--", url, cloneDir); err != nil {
		return Dependency{}, "", fmt.Errorf("git clone %s: %s", source, strings.TrimSpace(out))
	}

	version := reqVer
	if version != "" {
		checkoutRef := version
		// Support pseudo-version checkout (`v0.0.0-YYYYMMDD-<sha>`) by extracting the SHA suffix.
		if strings.HasPrefix(version, "v0.0.0-") {
			parts := strings.Split(version, "-")
			if len(parts) == 3 && len(parts[2]) >= 7 {
				checkoutRef = parts[2]
			}
		}
		if strings.HasPrefix(checkoutRef, "-") {
			return Dependency{}, "", fmt.Errorf("invalid version %q", version)
		}
		if out, err := gitRun(cloneDir, "checkout", "--quiet", checkoutRef, "--"); err != nil {
			return Dependency{}, "", fmt.Errorf("git checkout %s: %s", version, strings.TrimSpace(out))
		}
	} else {
		// Pick latest semver tag if present, otherwise HEAD with pseudo-version.
		if tagsOut, err := gitRun(cloneDir, "tag", "--list", "v*", "--sort=-v:refname"); err == nil {
			version = latestSemverTag(tagsOut)
		}
		if version != "" {
			if strings.HasPrefix(version, "-") {
				return Dependency{}, "", fmt.Errorf("invalid version %q", version)
			}
			if out, err := gitRun(cloneDir, "checkout", "--quiet", version, "--"); err != nil {
				return Dependency{}, "", fmt.Errorf("git checkout %s: %s", version, strings.TrimSpace(out))
			}
		} else {
			sha, err := gitRun(cloneDir, "rev-parse", "--short=12", "HEAD")
			if err != nil {
				return Dependency{}, "", fmt.Errorf("git rev-parse HEAD: %v", err)
			}
			day, err := gitRun(cloneDir, "show", "-s", "--format=%cd", "--date=format:%Y%m%d", "HEAD")
			if err != nil {
				return Dependency{}, "", fmt.Errorf("git show date: %v", err)
			}
			version = fmt.Sprintf("v0.0.0-%s-%s", strings.TrimSpace(day), strings.TrimSpace(sha))
		}
	}

	// Remove .git metadata before pure-Zhex verification and content hashing.
	if err := os.RemoveAll(filepath.Join(cloneDir, ".git")); err != nil {
		return Dependency{}, "", err
	}
	if err := VerifyPureZhex(cloneDir); err != nil {
		return Dependency{}, "", err
	}
	hash, err := HashDir(cloneDir)
	if err != nil {
		return Dependency{}, "", err
	}
	if expectedHash != "" && hash != expectedHash {
		return Dependency{}, "", fmt.Errorf("hash mismatch for %s@%s (got %s, want %s)", source, version, hash[:12], expectedHash[:12])
	}

	dest := PackageDir(CacheDir(), source, version)
	if err := installDirAtomic(cloneDir, dest); err != nil {
		return Dependency{}, "", err
	}
	return Dependency{
		Name:    name,
		Source:  source,
		Version: version,
		Hash:    hash,
	}, dest, nil
}

// installDirAtomic copies src into a sibling temp directory under dst's parent
// and swaps it into place, keeping any previous cached copy intact on failure.
func installDirAtomic(src, dst string) error {
	parent := filepath.Dir(dst)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".zhex-pkg-*.tmp")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := copyDir(src, stage); err != nil {
		return err
	}
	backup := stage + ".old"
	hadOld := false
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, backup); err != nil {
			return err
		}
		hadOld = true
	}
	if err := os.Rename(stage, dst); err != nil {
		if hadOld {
			_ = os.Rename(backup, dst)
		}
		return err
	}
	if hadOld {
		_ = os.RemoveAll(backup)
	}
	return nil
}

func latestSemverTag(tagsOut string) string {
	for _, tag := range strings.Split(strings.TrimSpace(tagsOut), "\n") {
		tag = strings.TrimSpace(tag)
		if semverTagPattern.MatchString(tag) {
			return tag
		}
	}
	return ""
}

func gitRun(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func absOrSelf(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}
