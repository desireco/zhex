package pkgmod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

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

// Session caches zhex.mod root discovery, parsed manifests, verified package
// directory hashes, and (optionally) read-only local module file contents
// across multiple Resolver calls.
type Session struct {
	roots      map[string]rootCacheEntry
	manifests  map[string]manifestCacheEntry
	pkgLoads   manifestCache
	hashes     hashCache
	files      map[string]fileCacheEntry
	cacheFiles bool
}

type rootCacheEntry struct {
	root string
	ok   bool
}

type manifestStamp struct {
	modTime time.Time
	size    int64
}

type manifestCacheEntry struct {
	manifest *Manifest
	err      error
	stamp    manifestStamp
	hasStamp bool
}

type fileCacheEntry struct {
	data []byte
	err  error
}

// NewSession returns a fresh resolution cache without local file caching.
// Long-lived callers (such as the LSP server) should call Invalidate when
// files are saved; short-lived CLI commands can call EnableFileCache to avoid
// re-reading shared modules from disk.
func NewSession() *Session {
	return &Session{
		roots:     make(map[string]rootCacheEntry),
		manifests: make(map[string]manifestCacheEntry),
		pkgLoads:  make(manifestCache),
		hashes:    make(hashCache),
	}
}

// EnableFileCache enables caching of read-only disk file reads within this
// session. Only enable for a single command invocation where files do not
// change mid-run.
func (s *Session) EnableFileCache() {
	s.cacheFiles = true
	if s.files == nil {
		s.files = make(map[string]fileCacheEntry)
	}
}

// Invalidate clears all cached roots, manifests, verified package hashes, and
// cached file contents.
func (s *Session) Invalidate() {
	clear(s.roots)
	clear(s.manifests)
	clear(s.pkgLoads)
	clear(s.hashes)
	if s.files != nil {
		clear(s.files)
	}
}

// FindRoot returns the cached zhex.mod root for startDir, walking upward only
// on a cache miss.
func (s *Session) FindRoot(startDir string) (string, bool) {
	if s == nil {
		return FindRoot(startDir)
	}
	clean := filepath.Clean(startDir)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if entry, ok := s.roots[clean]; ok {
		return entry.root, entry.ok
	}
	root, ok := FindRoot(clean)
	s.roots[clean] = rootCacheEntry{root: root, ok: ok}
	return root, ok
}

// Load returns the nearest zhex.mod manifest above startDir, reusing the
// parsed manifest and verified package hashes while zhex.mod's mtime and size
// remain unchanged. If zhex.mod changes or disappears, manifest and hash
// caches are invalidated automatically.
func (s *Session) Load(startDir string) (*Manifest, string, error) {
	if s == nil {
		return Load(startDir)
	}
	root, ok := s.FindRoot(startDir)
	if !ok {
		return nil, "", nil
	}
	manifestPath := filepath.Join(root, FileName)
	info, statErr := os.Stat(manifestPath)
	if statErr != nil {
		// zhex.mod was removed or became unreadable; clear stale root/hash entries.
		if _, had := s.manifests[root]; had {
			s.Invalidate()
		}
		if os.IsNotExist(statErr) {
			delete(s.roots, filepath.Clean(startDir))
			if abs, err := filepath.Abs(startDir); err == nil {
				delete(s.roots, abs)
			}
			return nil, "", nil
		}
		return nil, root, statErr
	}
	stamp := manifestStamp{modTime: info.ModTime(), size: info.Size()}
	entry, had := s.manifests[root]
	if had && entry.hasStamp && entry.stamp == stamp {
		return entry.manifest, root, entry.err
	}
	if had {
		// This manifest changed on disk; drop verified package hashes so updates are re-checked.
		clear(s.hashes)
		clear(s.pkgLoads)
	}
	m, err := loadLocalManifest(root)
	s.manifests[root] = manifestCacheEntry{
		manifest: m,
		err:      err,
		stamp:    stamp,
		hasStamp: true,
	}
	return m, root, err
}

// ReadFile reads path, using the session's read-only cache when EnableFileCache
// has been called.
func (s *Session) ReadFile(path string) ([]byte, error) {
	if s == nil || !s.cacheFiles {
		return os.ReadFile(path)
	}
	clean := filepath.Clean(path)
	if entry, ok := s.files[clean]; ok {
		return entry.data, entry.err
	}
	data, err := os.ReadFile(clean)
	s.files[clean] = fileCacheEntry{data: data, err: err}
	return data, err
}

// Resolver returns a lang module resolver rooted at startDir backed by this
// session's root, manifest, hash, and optional file caches.
func (s *Session) Resolver(startDir string) func(name string) (lang.ModuleSource, bool) {
	if s == nil {
		return Resolver(startDir)
	}
	manifest, modRoot, manifestErr := s.Load(startDir)
	return resolveInDir(startDir, modRoot, manifest, manifestErr, s.hashes, s.pkgLoads, s.ReadFile)
}

// Resolver returns a lang module resolver rooted at startDir. It resolves:
//  1. Sibling or subfolder modules relative to the importing file (`<dir>/<name>.zhex`).
//  2. Project-root modules relative to the nearest `zhex.mod` (`<root>/<name>.zhex`, `<root>/src/<name>.zhex`).
//  3. Installed external packages declared in `zhex.mod`, verified against their SHA-256 hash
//     and marked External: true so capability checks default to `needs nothing`.
func Resolver(startDir string) func(name string) (lang.ModuleSource, bool) {
	manifest, modRoot, manifestErr := Load(startDir)
	return resolveInDir(startDir, modRoot, manifest, manifestErr, make(hashCache), make(manifestCache), os.ReadFile)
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

type localManifestEntry struct {
	manifest *Manifest
	err      error
}

type manifestCache map[string]localManifestEntry

func (c manifestCache) loadLocal(dir string) (*Manifest, error) {
	clean := filepath.Clean(dir)
	if c != nil {
		if entry, ok := c[clean]; ok {
			return entry.manifest, entry.err
		}
	}
	m, err := loadLocalManifest(clean)
	if c != nil {
		c[clean] = localManifestEntry{manifest: m, err: err}
	}
	return m, err
}

type fileReader func(path string) ([]byte, error)

func resolveInDir(curDir, modRoot string, manifest *Manifest, manifestErr error, hashes hashCache, pkgLoads manifestCache, readFile fileReader) func(string) (lang.ModuleSource, bool) {
	if readFile == nil {
		readFile = os.ReadFile
	}
	return func(name string) (lang.ModuleSource, bool) {
		if !safeImportPath(name) {
			return lang.ModuleSource{}, false
		}
		relFile := filepath.FromSlash(name) + ".zhex"
		// 1. Relative to the importing file's directory (supports sibling & subfolder modules).
		if src, ok := tryLocalFile(filepath.Join(curDir, relFile), modRoot, manifest, manifestErr, hashes, pkgLoads, readFile); ok {
			return src, true
		}
		// 2. Relative to the project's zhex.mod root (and optional src/ subfolder).
		if modRoot != "" {
			for _, candidate := range []string{
				filepath.Join(modRoot, relFile),
				filepath.Join(modRoot, "src", relFile),
			} {
				if src, ok := tryLocalFile(candidate, modRoot, manifest, manifestErr, hashes, pkgLoads, readFile); ok {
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
		return loadExternalPackage(dep, subPath, hashes, pkgLoads, readFile)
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

func tryLocalFile(path, modRoot string, manifest *Manifest, manifestErr error, hashes hashCache, pkgLoads manifestCache, readFile fileReader) (lang.ModuleSource, bool) {
	data, err := readFile(path)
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
		Resolve: resolveInDir(nextDir, modRoot, manifest, manifestErr, hashes, pkgLoads, readFile),
	}, true
}

func loadExternalPackage(dep Dependency, subPath string, hashes hashCache, pkgLoads manifestCache, readFile fileReader) (lang.ModuleSource, bool) {
	if readFile == nil {
		readFile = os.ReadFile
	}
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
	data, err := readFile(entryPath)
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
		Resolve:  resolveInPackageWithCache(pkgDir, dep.Name, filepath.Dir(entryPath), hashes, pkgLoads, readFile),
	}, true
}

func resolveInPackage(pkgDir, pkgName, curDir string, hashes hashCache) func(string) (lang.ModuleSource, bool) {
	return resolveInPackageWithCache(pkgDir, pkgName, curDir, hashes, make(manifestCache), os.ReadFile)
}

func resolveInPackageWithCache(pkgDir, pkgName, curDir string, hashes hashCache, pkgLoads manifestCache, readFile fileReader) func(string) (lang.ModuleSource, bool) {
	if readFile == nil {
		readFile = os.ReadFile
	}
	// Read only the package's own zhex.mod (cached per Resolver/Session); never
	// walk up into ancestor directories above the cache entry.
	pkgManifest, pkgManifestErr := pkgLoads.loadLocal(pkgDir)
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
			data, err := readFile(absCand)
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
				Resolve:  resolveInPackageWithCache(pkgDir, pkgName, filepath.Dir(absCand), hashes, pkgLoads, readFile),
			}, true
		}
		// Transitive external packages declared in the package's own zhex.mod.
		if pkgManifestErr != nil {
			return lang.ModuleSource{Err: pkgManifestErr}, false
		}
		if pkgManifest != nil {
			depName, sub, _ := strings.Cut(name, "/")
			if dep, ok := pkgManifest.Find(depName); ok {
				return loadExternalPackage(dep, sub, hashes, pkgLoads, readFile)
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
