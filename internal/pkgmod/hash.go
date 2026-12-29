package pkgmod

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var forbiddenExts = map[string]bool{
	".go": true, ".c": true, ".cc": true, ".cpp": true, ".cxx": true, ".h": true, ".hpp": true,
	".rs": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true,
	".py": true, ".rb": true, ".pl": true, ".sh": true, ".bash": true, ".zsh": true, ".bat": true, ".ps1": true,
	".so": true, ".dylib": true, ".dll": true, ".exe": true, ".o": true, ".a": true, ".wasm": true,
}

var forbiddenNames = map[string]bool{
	"Makefile": true, "GNUmakefile": true, "CMakeLists.txt": true,
	"go.mod": true, "Cargo.toml": true, "package.json": true, "pyproject.toml": true,
}

// VerifyPureZhex upholds Zhex's dependency-free pure-Zhex package law (#202):
// a package must contain at least one .zhex file and no native code, foreign
// scripts, build files, or executable binaries.
func VerifyPureZhex(dir string) error {
	hasZhex := false
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("pure-Zhex package cannot contain symlinks (%s)", rel)
		}
		base := filepath.Base(rel)
		if forbiddenNames[base] {
			return fmt.Errorf("pure-Zhex package cannot contain foreign build file %q", rel)
		}
		ext := strings.ToLower(filepath.Ext(base))
		if forbiddenExts[ext] {
			return fmt.Errorf("pure-Zhex package cannot contain non-Zhex code or binary %q", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&0o111 != 0 {
			return fmt.Errorf("pure-Zhex package cannot contain executable file %q", rel)
		}
		if ext == ".zhex" {
			hasZhex = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !hasZhex {
		return fmt.Errorf("package contains no .zhex files")
	}
	return nil
}

// HashDir computes a deterministic SHA-256 hex digest over all files in dir
// (ignoring .git), sorted by slash-normalized relative path.
func HashDir(dir string) (string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	h := sha256.New()
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		h.Write([]byte(rel))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
