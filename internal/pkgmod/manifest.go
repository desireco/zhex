package pkgmod

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FileName is the project package manifest file (#202).
const FileName = "zhex.mod"

// Dependency is one pinned external package entry in zhex.mod.
type Dependency struct {
	Name    string // local import name, e.g. "md"
	Source  string // repository location, e.g. "github.com/user/zhex-md" or local git path
	Version string // git tag ("v0.1.0") or pseudo-version ("v0.0.0-20261229-abcdef123456")
	Hash    string // SHA-256 hex digest of the package directory contents
}

// Manifest is the parsed content of a zhex.mod file.
type Manifest struct {
	Module string
	Uses   []Dependency
}

// FindRoot walks upward from startDir looking for a zhex.mod file.
func FindRoot(startDir string) (string, bool) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", false
	}
	for {
		if info, err := os.Stat(filepath.Join(dir, FileName)); err == nil && !info.IsDir() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// Load locates and parses the nearest zhex.mod above startDir.
// Returns (nil, "", nil) when no zhex.mod exists.
func Load(startDir string) (*Manifest, string, error) {
	root, ok := FindRoot(startDir)
	if !ok {
		return nil, "", nil
	}
	raw, err := os.ReadFile(filepath.Join(root, FileName))
	if err != nil {
		return nil, root, err
	}
	m, err := Parse(string(raw))
	if err != nil {
		return nil, root, fmt.Errorf("%s: %w", filepath.Join(root, FileName), err)
	}
	return m, root, nil
}

// Parse reads a line-oriented zhex.mod manifest.
func Parse(raw string) (*Manifest, error) {
	m := &Manifest{}
	seen := map[string]bool{}
	for idx, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		switch fields[0] {
		case "module":
			if len(fields) != 2 || m.Module != "" {
				return nil, fmt.Errorf("line %d: write `module <path>` once", lineNo)
			}
			m.Module = fields[1]
		case "use":
			if len(fields) != 5 {
				return nil, fmt.Errorf("line %d: write `use <name> <source> <version> <sha256>`", lineNo)
			}
			name, source, version, hash := fields[1], fields[2], fields[3], fields[4]
			if !validPackageName(name) {
				return nil, fmt.Errorf("line %d: invalid package name %q", lineNo, name)
			}
			if seen[name] {
				return nil, fmt.Errorf("line %d: duplicate package name %q", lineNo, name)
			}
			if len(hash) != 64 || !isHex(hash) {
				return nil, fmt.Errorf("line %d: invalid sha256 hash %q for %s", lineNo, hash, name)
			}
			seen[name] = true
			m.Uses = append(m.Uses, Dependency{
				Name:    name,
				Source:  source,
				Version: version,
				Hash:    hash,
			})
		default:
			return nil, fmt.Errorf("line %d: unknown directive %q (expected `module` or `use`)", lineNo, fields[0])
		}
	}
	if m.Module == "" {
		return nil, fmt.Errorf("missing `module <path>` line")
	}
	return m, nil
}

// Format renders a canonical zhex.mod file with sorted package entries.
func Format(m *Manifest) string {
	var b strings.Builder
	b.WriteString("module ")
	b.WriteString(m.Module)
	b.WriteByte('\n')
	if len(m.Uses) > 0 {
		uses := append([]Dependency(nil), m.Uses...)
		sort.Slice(uses, func(i, j int) bool { return uses[i].Name < uses[j].Name })
		b.WriteByte('\n')
		for _, dep := range uses {
			fmt.Fprintf(&b, "use %s %s %s %s\n", dep.Name, dep.Source, dep.Version, dep.Hash)
		}
	}
	return b.String()
}

// Save writes zhex.mod atomically into dir.
func Save(dir string, m *Manifest) error {
	target := filepath.Join(dir, FileName)
	tmp, err := os.CreateTemp(dir, FileName+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write([]byte(Format(m))); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpName, target)
}

// Upsert inserts or replaces a dependency by local package name.
func (m *Manifest) Upsert(dep Dependency) {
	for i := range m.Uses {
		if m.Uses[i].Name == dep.Name {
			m.Uses[i] = dep
			return
		}
	}
	m.Uses = append(m.Uses, dep)
}

// Find returns the dependency declared under name, if any.
func (m *Manifest) Find(name string) (Dependency, bool) {
	if m == nil {
		return Dependency{}, false
	}
	for _, dep := range m.Uses {
		if dep.Name == name {
			return dep, true
		}
	}
	return Dependency{}, false
}

func validPackageName(name string) bool {
	if name == "" || name == "std" || strings.ContainsAny(name, "/.\\") {
		return false
	}
	for i, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && ((r >= '0' && r <= '9') || r == '-' || r == '_'))
		if !ok {
			return false
		}
	}
	return true
}

func isHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}
