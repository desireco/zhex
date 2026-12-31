package lang

import (
	"fmt"
	"path/filepath"
	"strings"
)

// module returns the module this file's use list binds under name. Each file
// resolves its own imports, so two files may bind the same local name to
// different origins (std/math and a sibling math).
func (c *checker) usedModule(name string) *module {
	if c.moduleScope != nil {
		return c.moduleScope[name]
	}
	return c.modules[name]
}

// moduleOfRecord finds the loaded module that declares record. A record's
// module field is its bound local name, which can repeat across origins, so
// identity comes from the declaration pointer.
func (c *checker) moduleOfRecord(record *recordType) *module {
	for _, m := range c.modules {
		for _, candidate := range m.recordOrder {
			if candidate == record {
				return m
			}
		}
	}
	return nil
}

// ModuleSource is one importable module file: its path, for diagnostics, and
// its source text. External marks a module loaded from a zhex.mod package
// (subject to default-deny capability checks). Resolve, when set, resolves
// `use` lines inside this module (for subfolder and package-local imports).
// Origin, when set, overrides the canonical origin key to keep identically
// named sibling files in different folders distinct.
type ModuleSource struct {
	Path     string
	Source   string
	Origin   string
	Package  string // package identity for external modules (e.g. "weather"); empty for local files
	External bool
	Err      error
	Resolve  func(name string) (ModuleSource, bool)
}

// module is one imported file: its use name, its path, and its word table.
type module struct {
	name        string
	originKey   string
	pkg         string
	path        string
	std         bool
	external    bool
	words       map[string]*word
	order       []*word // source order, so the first broken body reports first
	consts      map[string]*constDecl
	constOrder  []*constDecl
	recordOrder []*recordType
	uses        []use
	needs       *needsLimit
}

// key identifies a loaded module's import origin, matching use.key.
func (m *module) key() string {
	if m.originKey != "" {
		return m.originKey
	}
	if m.std {
		return "std/" + m.name
	}
	return m.name
}

// reservedModulePrefixes are the host operations' prefixes; a module named
// one of them would shadow every qualified host word.
var reservedModulePrefixes = []string{"text", "int", "buffer", "bytes", "encoding", "hash", "random", "net", "file", "console", "error", "list", "array", "map", "set", "json", "xml", "date", "time", "duration", "instant", "timezone", "zoned", "env", "check", "terminal", "proc"}

var reservedModulesMap = func() map[string]bool {
	set := make(map[string]bool, len(reservedModulePrefixes))
	for _, prefix := range reservedModulePrefixes {
		set[prefix] = true
	}
	return set
}()

func reservedModule(name string) bool {
	return reservedModulesMap[name]
}

// Compile parses and checks every word before the program can perform any I/O.
func Compile(file, source string) (*Program, error) {
	return CompileModules(file, source, nil)
}

// CompileModules compiles a multi-file program: the entry source plus every
// module its use directives name, loaded through resolve following the
// sibling <name>.zhex convention. A nil resolve rejects each use with
// use-missing. The compiler stays free of file I/O; callers own the disk.
func CompileModules(entryPath, entrySource string, resolve func(name string) (ModuleSource, bool)) (*Program, error) {
	p, err := parse(entryPath, entrySource)
	if err != nil {
		return nil, annotateSource(err, map[string]string{entryPath: entrySource})
	}
	return compileParsed(entryPath, entrySource, p, resolve)
}

func compileParsed(entryPath, entrySource string, p *Program, resolve func(name string) (ModuleSource, bool)) (*Program, error) {
	sources := map[string]string{entryPath: entrySource}
	modules, order, err := loadModules(p.uses, nil, entryPath, resolve, useMissing, sources)
	if err != nil {
		return nil, annotateSource(err, sources)
	}
	if err := inferModuleParameters(p, modules, order, nil); err != nil {
		return nil, annotateSource(err, sources)
	}
	allRecords := collectRecords(modules)
	for _, record := range p.records {
		allRecords[record.id()] = record
	}
	c := &checker{words: make(map[string]*word), modules: modules, types: namedTypeRegistry{all: allRecords}}
	// Modules check in load order — dependencies first — and the entry last.
	for _, m := range order {
		c.module, c.words, c.consts, c.uses = m.key(), m.words, make(map[string]*constDecl), useNames(m.uses)
		c.moduleScope = moduleScope(modules, m.uses)
		c.types.visible = c.importedRecords(c.uses)
		if err := c.registerRecords(m.recordOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.registerConsts(m.constOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.checkWordNames(m.order); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.checkConsts(m.constOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		c.keepMade = func(made []*word) { m.order = append(m.order, made...) }
		if err := c.checkWords(m.order); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := checkConstWords(m.constOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := c.checkRecordDefaults(m.recordOrder); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := checkNeeds(m.needs, m.fileNodes()); err != nil {
			return nil, annotateSource(err, sources)
		}
		if err := checkUseNeeds(m.pkg, m.external, m.uses, modules); err != nil {
			return nil, annotateSource(err, sources)
		}
	}
	c.module, c.words, c.consts, c.uses = "", make(map[string]*word), make(map[string]*constDecl), useNames(p.uses)
	c.moduleScope = moduleScope(modules, p.uses)
	c.types.visible = c.importedRecords(c.uses)
	if err = c.registerRecords(p.records); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = c.register(p.words); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = c.checkWordNames(p.words); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = c.registerConsts(p.consts); err != nil {
		return nil, annotateSource(err, sources)
	}
	if len(p.body) == 0 {
		if err = checkEntryMain(p.words); err != nil {
			return nil, annotateSource(err, sources)
		}
	}
	if err = c.checkConsts(p.consts); err != nil {
		return nil, annotateSource(err, sources)
	}
	c.inferenceBody, c.inferenceScope = p.body, newScope(nil)
	c.keepMade = func(made []*word) { p.words = append(p.words, made...) }
	if err = c.checkWords(p.words); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = checkConstWords(p.consts); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = c.checkRecordDefaults(p.records); err != nil {
		return nil, annotateSource(err, sources)
	}
	entryReads := entryPath == "repl" // a REPL entry echoes its last value
	p.slotCount = 0
	c.slotCount = &p.slotCount
	_, err = c.block(p.body, newScope(nil), entryReads)
	c.slotCount = nil
	if err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = c.unusedValueError(); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = checkNeeds(p.needs, p.fileNodes()); err != nil {
		return nil, annotateSource(err, sources)
	}
	if err = checkUseNeeds("", false, p.uses, modules); err != nil {
		return nil, annotateSource(err, sources)
	}
	p.sources = sources
	p.modules = modules
	return p, nil
}

// checkEntryMain enforces the reserved entry word (#134): when the entry
// file's top level has no statements, word main is the entry point zhex run
// and zhex compile invoke with no arguments. Beside top-level statements, and
// in the REPL (whose entries never auto-invoke), main stays an ordinary word.
func checkEntryMain(words []*word) error {
	for _, w := range words {
		if w.name != "main" || len(w.params) == 0 {
			continue
		}
		end := w.pos
		end.column += len("main")
		return withSpanRange(withHint(
			errorAt(w.pos, CodeMainParameters, "main takes no parameters"),
			"remove the parameter list from word main, or rename the word — zhex run and zhex compile call main with no arguments"),
			w.pos, end)
	}
	return nil
}

func useNames(uses []use) []string {
	names := make([]string, len(uses))
	for i, u := range uses {
		names[i] = u.name
	}
	return names
}

// moduleScope maps a file's bound local names to the modules its own use
// directives select. Modules are stored by import origin (use.key), so each
// file resolves its own origin when two files share a bound name.
func moduleScope(modules map[string]*module, uses []use) map[string]*module {
	scope := make(map[string]*module, len(uses))
	for _, u := range uses {
		if m := modules[u.key()]; m != nil {
			scope[u.name] = m
		}
	}
	return scope
}

// moduleNamed returns the module the entry file binds under bound, falling
// back to a unique loaded module with that bound name for qualified names
// outside the entry's own imports.
func (p *Program) moduleNamed(bound string) *module {
	for _, u := range p.uses {
		if u.name == bound {
			return p.modules[u.key()]
		}
	}
	var found *module
	for _, m := range p.modules {
		if m.name == bound {
			if found != nil {
				return nil
			}
			found = m
		}
	}
	return found
}

// duplicateModuleError reports two origins bound to the same local name in
// one file (or REPL session).
func duplicateModuleError(u use, boundBy string) error {
	return withSpanRange(withHint(errorAt(u.pos, CodeDuplicateName,
		"module name %q is already bound by use %s", u.name, boundBy),
		fmt.Sprintf("import it once — use std/<name> and use <name> both bind the name %s", u.name)), u.pos, u.end)
}

// loadModules resolves the use graph depth-first, dependencies before the
// files that use them, and returns the modules in that order — the order
// they check in, keyed by import origin (use.key). known seeds already-loaded
// modules, so a repeat use is a no-op; missing builds the use-missing
// diagnostic for the importing context. sources collects every loaded file's
// text so a diagnostic can be annotated against the file it points into.
func loadModules(uses []use, known map[string]*module, importingPath string, resolve func(name string) (ModuleSource, bool), missing func(u use, importingPath string) error, sources map[string]string) (map[string]*module, []*module, error) {
	byKey := make(map[string]*module, len(known))
	for key, m := range known {
		byKey[key] = m
	}
	var order []*module
	var stack []string // import origins being loaded, for cycle chains
	var paths []string
	if importingPath != "" {
		paths = append(paths, importingPath)
	}
	var load func(uses []use, path string, importingStd bool, importingKey string, curResolve func(string) (ModuleSource, bool)) error
	load = func(uses []use, path string, importingStd bool, importingKey string, curResolve func(string) (ModuleSource, bool)) error {
		seen := make(map[string]use, len(uses))
		for idx := range uses {
			u := uses[idx]
			if !u.std && importingStd {
				return withSpanRange(withHint(errorAt(u.pos, CodeUseMissing,
					"standard module %q cannot import plain module %q", importingKey, u.target()),
					"standard modules import only from the embedded standard library; write use std/<name>"), u.pos, u.end)
			}
			if reservedModule(u.name) {
				if u.std {
					return withSpanRange(withHint(errorAt(u.pos, CodeUseReserved,
						"standard module %q cannot use reserved host namespace %q", "std/"+u.name, u.name),
						"rename the standard module — a standard module cannot use a built-in namespace such as text, json, date, time, or duration"), u.pos, u.end)
				}
				return withSpanRange(withHint(errorAt(u.pos, CodeUseReserved, "module name %q is reserved", u.name),
					"rename the module file — a module cannot use a built-in namespace such as text, json, date, time, or duration"), u.pos, u.end)
			}
			if prior, dup := seen[u.name]; dup {
				if prior.target() == u.target() {
					uses[idx].resolvedKey = prior.resolvedKey
					continue
				}
				return duplicateModuleError(u, prior.target())
			}
			src, ok := resolveUse(u, curResolve)
			if !ok {
				if src.Err != nil {
					return withSpanRange(errorAt(u.pos, CodeUseMissing, "%s", src.Err.Error()), u.pos, u.end)
				}
				if u.std {
					return missingStdModule(u)
				}
				return missing(u, path)
			}
			key := u.target()
			if !u.std && src.Origin != "" {
				key = src.Origin
			}
			uses[idx].resolvedKey = key
			u.resolvedKey = key
			seen[u.name] = u
			if existing := byKey[key]; existing != nil {
				for i, active := range stack {
					if active != key {
						continue
					}
					chain := make([]string, 0, len(stack)-i+1)
					for _, n := range stack[i:] {
						chain = append(chain, byKey[n].path)
					}
					return withSpanRange(errorAt(u.pos, CodeUseCycle, "module cycle: %s", strings.Join(append(chain, byKey[key].path), " -> ")), u.pos, u.end)
				}
				continue // already loaded; a duplicate use is a no-op
			}
			for i, active := range paths {
				if filepath.Clean(src.Path) == filepath.Clean(active) {
					chain := append(append([]string{}, paths[i:]...), src.Path)
					return withSpanRange(errorAt(u.pos, CodeUseCycle, "module cycle: %s", strings.Join(chain, " -> ")), u.pos, u.end)
				}
			}
			sources[src.Path] = src.Source
			mp, err := parse(src.Path, src.Source)
			if err != nil {
				return err
			}
			if len(mp.body) > 0 {
				end := mp.body[0].pos
				if mp.body[0].expr != nil {
					end = mp.body[0].expr.end
				}
				return withSpanRange(withHint(errorAt(mp.body[0].pos, CodeModuleBody,
					"imported files declare words only; move the statements into the file you run"),
					"move the run logic into a zero-argument word main in the file you run — zhex run and zhex compile invoke it as the entry point"), mp.body[0].pos, end)
			}
			modName := u.baseName()
			m := &module{name: modName, originKey: key, pkg: src.Package, path: src.Path, std: u.std, external: src.External, needs: mp.needs, words: make(map[string]*word), consts: make(map[string]*constDecl)}
			for _, record := range mp.records {
				record.module = modName
				record.std = m.std
				record.originKey = key
				m.recordOrder = append(m.recordOrder, record)
			}
			for _, cd := range mp.consts {
				if m.consts[cd.name] != nil {
					return errorAt(cd.pos, CodeDuplicateName, "constant %q is already defined", cd.name)
				}
				cd.module = modName
				cd.std = u.std
				cd.originKey = key
				m.consts[cd.name] = cd
				m.constOrder = append(m.constOrder, cd)
			}
			for _, w := range mp.words {
				if m.words[w.name] != nil || HostWord(w.name) {
					return errorAt(w.pos, CodeDuplicateWord, "word %q is already defined", w.name)
				}
				w.module = modName
				w.std = u.std
				w.originKey = key
				m.words[w.name] = w
				m.order = append(m.order, w)
			}
			m.uses = append(m.uses, mp.uses...)
			byKey[key] = m
			stack = append(stack, key)
			paths = append(paths, src.Path)
			nextResolve := curResolve
			if src.Resolve != nil {
				nextResolve = src.Resolve
			}
			if err := load(m.uses, src.Path, u.std, key, nextResolve); err != nil {
				return err
			}
			stack = stack[:len(stack)-1]
			paths = paths[:len(paths)-1]
			order = append(order, m) // post-order: dependencies check first
		}
		return nil
	}
	if err := load(uses, importingPath, false, "", resolve); err != nil {
		return nil, nil, err
	}
	return byKey, order, nil
}

// useMissing reports a use no resolver could supply; the searched path is the
// sibling <name>.zhex next to the importing file.
func useMissing(u use, importingPath string) error {
	target := u.target()
	searched := filepath.Join(filepath.Dir(importingPath), filepath.FromSlash(target)+".zhex")
	return withSpanRange(withHint(errorAt(u.pos, CodeUseMissing, "module %q not found; searched %s", target, searched),
		missingModuleHint(target, fmt.Sprintf("create %s next to %s, or fix the module name", searched, importingPath))), u.pos, u.end)
}

// annotateSource attaches the excerpt from the file a diagnostic points into;
// Run annotates against the entry source only, so module files carry their own.
func annotateSource(err error, sources map[string]string) error {
	if d, ok := err.(*diagnostic); ok {
		if d.pos.source != nil {
			return annotate(err, *d.pos.source)
		}
		if source, found := sources[d.pos.file]; found {
			return annotate(err, source)
		}
	}
	return err
}
