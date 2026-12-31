package pkgmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"zhex/internal/lang"
)

// CacheDir returns the local module cache directory: $ZHEX_MOD_CACHE when set,
// otherwise ~/.zhex/mod.
func CacheDir() string {
	if custom := strings.TrimSpace(os.Getenv("ZHEX_MOD_CACHE")); custom != "" {
		return custom
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "zhex-mod-cache")
	}
	return filepath.Join(home, ".zhex", "mod")
}

// PackageDir returns the on-disk cache path for one pinned source@version.
func PackageDir(cacheDir, source, version string) string {
	safe := sanitizeSource(source)
	ver := strings.ReplaceAll(version, "/", "_")
	return filepath.Join(cacheDir, safe+"@"+ver)
}

func sanitizeSource(source string) string {
	s := strings.TrimSuffix(source, ".git")
	for _, prefix := range []string{"https://", "http://", "file://", "ssh://"} {
		s = strings.TrimPrefix(s, prefix)
	}
	s = strings.TrimLeft(s, "/")
	parts := strings.Split(filepath.ToSlash(s), "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			continue
		}
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return "local"
	}
	return filepath.Join(clean...)
}

func safeImportPath(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// Resolver returns a lang module resolver rooted at startDir. It resolves:
//  1. Sibling or subfolder modules relative to the importing file (`<dir>/<name>.zhex`).
//  2. Project-root modules relative to the nearest `zhex.mod` (`<root>/<name>.zhex`, `<root>/src/<name>.zhex`).
//  3. Installed external packages declared in `zhex.mod`, verified against their SHA-256 hash
//     and marked External: true so capability checks default to `needs nothing`.
func Resolver(startDir string) func(name string) (lang.ModuleSource, bool) {
	manifest, modRoot, manifestErr := Load(startDir)
	return resolveInDir(startDir, modRoot, manifest, manifestErr, make(hashCache))
}

type hashCacheEntry struct {
	hash string
	err  error
}

type hashCache map[string]hashCacheEntry

func (c hashCache) hashDir(dir string) (string, error) {
	if c != nil {
		if entry, ok := c[dir]; ok {
			return entry.hash, entry.err
		}
	}
	h, err := HashDir(dir)
	if c != nil {
		c[dir] = hashCacheEntry{hash: h, err: err}
	}
	return h, err
}

func resolveInDir(curDir, modRoot string, manifest *Manifest, manifestErr error, hashes hashCache) func(string) (lang.ModuleSource, bool) {
	return func(name string) (lang.ModuleSource, bool) {
		if !safeImportPath(name) {
			return lang.ModuleSource{}, false
		}
		relFile := filepath.FromSlash(name) + ".zhex"
		// 1. Relative to the importing file's directory (supports sibling & subfolder modules).
		if src, ok := tryLocalFile(filepath.Join(curDir, relFile), modRoot, manifest, manifestErr, hashes); ok {
			return src, true
		}
		// 2. Relative to the project's zhex.mod root (and optional src/ subfolder).
		if modRoot != "" {
			for _, candidate := range []string{
				filepath.Join(modRoot, relFile),
				filepath.Join(modRoot, "src", relFile),
			} {
				if src, ok := tryLocalFile(candidate, modRoot, manifest, manifestErr, hashes); ok {
					return src, true
				}
			}
		}
		// 3. External packages declared in zhex.mod.
		if manifestErr != nil {
			return lang.ModuleSource{Err: manifestErr}, false
		}
		if manifest == nil {
			return lang.ModuleSource{}, false
		}
		pkgName, subPath, _ := strings.Cut(name, "/")
		dep, found := manifest.Find(pkgName)
		if !found {
			return lang.ModuleSource{}, false
		}
		return loadExternalPackage(dep, subPath, hashes)
	}
}

func isWithinRel(rel string) bool {
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func loadLocalManifest(dir string) (*Manifest, error) {
	manifestPath := filepath.Join(dir, FileName)
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s: %w", manifestPath, err)
	}
	m, err := Parse(string(raw))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", manifestPath, err)
	}
	return m, nil
}

func tryLocalFile(path, modRoot string, manifest *Manifest, manifestErr error, hashes hashCache) (lang.ModuleSource, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return lang.ModuleSource{}, false
	}
	origin := ""
	if modRoot != "" {
		if absPath, err := filepath.Abs(path); err == nil {
			if rel, err := filepath.Rel(modRoot, absPath); err == nil && isWithinRel(rel) {
				origin = strings.TrimSuffix(filepath.ToSlash(rel), ".zhex")
			}
		}
	}
	nextDir := filepath.Dir(path)
	return lang.ModuleSource{
		Path:    path,
		Source:  string(data),
		Origin:  origin,
		Resolve: resolveInDir(nextDir, modRoot, manifest, manifestErr, hashes),
	}, true
}

func loadExternalPackage(dep Dependency, subPath string, hashes hashCache) (lang.ModuleSource, bool) {
	pkgDir := PackageDir(CacheDir(), dep.Source, dep.Version)
	if _, err := os.Stat(pkgDir); err != nil {
		return lang.ModuleSource{
			Err: fmt.Errorf("package %q (%s@%s) is not cached; run `zhex get`", dep.Name, dep.Source, dep.Version),
		}, false
	}
	gotHash, err := hashes.hashDir(pkgDir)
	if err != nil {
		return lang.ModuleSource{Err: fmt.Errorf("package %q: %v", dep.Name, err)}, false
	}
	if gotHash != dep.Hash {
		return lang.ModuleSource{
			Err: fmt.Errorf("package %q hash mismatch (got %s, want %s); run `zhex get` to restore", dep.Name, gotHash[:12], dep.Hash[:12]),
		}, false
	}
	entryPath, ok := findPackageFile(pkgDir, dep.Name, DefaultName(dep.Source), subPath)
	if !ok {
		return lang.ModuleSource{}, false
	}
	data, err := os.ReadFile(entryPath)
	if err != nil {
		return lang.ModuleSource{Err: err}, false
	}
	origin := "pkg:" + dep.Name
	if subPath != "" {
		origin += "/" + subPath
	}
	return lang.ModuleSource{
		Path:     entryPath,
		Source:   string(data),
		Origin:   origin,
		Package:  dep.Name,
		External: true,
		Resolve:  resolveInPackage(pkgDir, dep.Name, filepath.Dir(entryPath), hashes),
	}, true
}

func resolveInPackage(pkgDir, pkgName, curDir string, hashes hashCache) func(string) (lang.ModuleSource, bool) {
	// Read only the package's own zhex.mod; never walk up into ancestor
	// directories above the cache entry.
	pkgManifest, pkgManifestErr := loadLocalManifest(pkgDir)
	return func(name string) (lang.ModuleSource, bool) {
		if !safeImportPath(name) {
			return lang.ModuleSource{}, false
		}
		relFile := filepath.FromSlash(name) + ".zhex"
		// Check inside the package first (relative to curDir, then pkgDir, then pkgDir/src).
		for _, candidate := range []string{
			filepath.Join(curDir, relFile),
			filepath.Join(pkgDir, relFile),
			filepath.Join(pkgDir, "src", relFile),
		} {
			absCand, err := filepath.Abs(candidate)
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(pkgDir, absCand)
			if err != nil || !isWithinRel(rel) {
				continue
			}
			data, err := os.ReadFile(absCand)
			if err != nil {
				continue
			}
			origin := "pkg:" + pkgName + "/" + strings.TrimSuffix(filepath.ToSlash(rel), ".zhex")
			return lang.ModuleSource{
				Path:     absCand,
				Source:   string(data),
				Origin:   origin,
				Package:  pkgName,
				External: true,
				Resolve:  resolveInPackage(pkgDir, pkgName, filepath.Dir(absCand), hashes),
			}, true
		}
		// Transitive external packages declared in the package's own zhex.mod.
		if pkgManifestErr != nil {
			return lang.ModuleSource{Err: pkgManifestErr}, false
		}
		if pkgManifest != nil {
			depName, sub, _ := strings.Cut(name, "/")
			if dep, ok := pkgManifest.Find(depName); ok {
				return loadExternalPackage(dep, sub, hashes)
			}
		}
		return lang.ModuleSource{}, false
	}
}

func findPackageFile(pkgDir, pkgName, repoBase, subPath string) (string, bool) {
	var candidates []string
	if subPath != "" {
		rel := filepath.FromSlash(subPath) + ".zhex"
		candidates = []string{
			filepath.Join(pkgDir, rel),
			filepath.Join(pkgDir, "src", rel),
		}
	} else {
		candidates = []string{
			filepath.Join(pkgDir, pkgName+".zhex"),
			filepath.Join(pkgDir, "src", pkgName+".zhex"),
			filepath.Join(pkgDir, repoBase+".zhex"),
			filepath.Join(pkgDir, "src", repoBase+".zhex"),
			filepath.Join(pkgDir, "mod.zhex"),
			filepath.Join(pkgDir, "src", "mod.zhex"),
		}
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, true
		}
	}
	return "", false
}
