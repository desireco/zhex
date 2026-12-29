package lang

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Embedded pure-Zhex standard modules live in std/<name>.zhex and are
// compiled into the binary, so every consumer of this package gets the
// standard library without disk I/O.
//
//go:embed std/*.zhex
var stdFS embed.FS

// stdSources is the embedded standard library filesystem. Tests may swap it
// with an in-memory FS to pin transitive, cycle, and diagnostic cases without
// shipping fake modules.
var stdSources fs.FS = stdFS

// StdModuleNames returns the sorted base names of the shipped standard
// modules, with the .zhex suffix stripped.
func StdModuleNames() []string {
	entries, err := fs.ReadDir(stdSources, "std")
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".zhex") {
			continue
		}
		names = append(names, strings.TrimSuffix(entry.Name(), ".zhex"))
	}
	sort.Strings(names)
	return names
}

// StdModule returns the embedded source for standard module name with its
// canonical virtual path std/<name>.zhex.
func StdModule(name string) (ModuleSource, bool) {
	if name == "" || strings.ContainsAny(name, "/\\") {
		return ModuleSource{}, false
	}
	path := "std/" + name + ".zhex"
	data, err := fs.ReadFile(stdSources, path)
	if err != nil {
		return ModuleSource{}, false
	}
	return ModuleSource{Path: path, Source: string(data)}, true
}

// StdSourceByPath returns the embedded source for the canonical virtual path
// std/<name>.zhex, for the LSP to compute definition ranges.
func StdSourceByPath(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "std/")
	if !ok {
		return "", false
	}
	name, ok := strings.CutSuffix(rest, ".zhex")
	if !ok || name == "" || strings.ContainsAny(name, "/\\") {
		return "", false
	}
	ms, ok := StdModule(name)
	if !ok {
		return "", false
	}
	return ms.Source, true
}

// inStdModule reports whether pos lies in a shipped standard module. A parsed
// position carries its source, so a user's file that merely sits under a
// folder named std is not one; a host word's failure carries only the path.
// Only failure paths ask (#401).
func inStdModule(pos position) bool {
	if !strings.HasPrefix(pos.file, "std/") {
		return false
	}
	source, ok := StdSourceByPath(pos.file)
	return ok && (pos.source == nil || source == *pos.source)
}

// called names at as the caller of an error leaving a standard module: a
// copy, set once, so the first caller stays. It leaves alone every error not
// positioned in a standard module, and every boundary inside one.
func called(at position, err error) error {
	d, ok := err.(*diagnostic)
	if !ok || d.caller != nil || !inStdModule(d.pos) || inStdModule(at) {
		return err
	}
	named := *d
	pos := at
	named.caller = &pos
	return &named
}

// SetStandardModulesForTest swaps the embedded standard library for another
// tree of std/<name>.zhex files and returns the restore. It is for tests
// outside this package, which the native compiler's are.
func SetStandardModulesForTest(files fs.FS) (restore func()) {
	previous := stdSources
	stdSources = files
	return func() { stdSources = previous }
}

// resolveUse loads the module a use directive names: std/<name> from the
// embedded standard library, or <name> through the caller's resolver. The
// standard library never falls back to the resolver and never touches disk.
func resolveUse(u use, resolve func(string) (ModuleSource, bool)) (ModuleSource, bool) {
	if u.std {
		return StdModule(u.baseName())
	}
	if resolve == nil {
		return ModuleSource{}, false
	}
	return resolve(u.target())
}

// missingModuleHint prefers the std/ spelling over creating a file when a
// plain use names a shipped standard module.
func missingModuleHint(name, create string) string {
	if _, ok := StdModule(name); ok {
		return fmt.Sprintf("`%s` is a shipped standard module; write `use std/%s`", name, name)
	}
	return create
}

// missingStdModule reports a use std/<name> that names no shipped standard
// module, suggesting the closest shipped name or listing the shipped names.
func missingStdModule(u use) error {
	message, hint := StdModuleMissing(u.name)
	return withSpanRange(withHint(errorAt(u.pos, CodeUseMissing, "%s", message), hint), u.pos, u.end)
}

// StdModuleMissing is the message and hint for a std/<name> that names no
// shipped standard module.
func StdModuleMissing(name string) (message, hint string) {
	shipped := StdModuleNames()
	candidates := make([]string, len(shipped))
	for i, name := range shipped {
		candidates[i] = "std/" + name
	}
	hint = suggestHint("std/"+name, candidates)
	if hint == "" {
		if len(candidates) == 0 {
			hint = "no standard modules are shipped"
		} else {
			hint = "shipped standard modules: " + strings.Join(candidates, ", ")
		}
	}
	return fmt.Sprintf("standard module %q is not a shipped standard module", "std/"+name), hint
}
