package lang

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"zhex/internal/zhexrt"
)

type scope struct {
	parent   *scope
	bindings map[string]*binding
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent, bindings: make(map[string]*binding)}
}
func (s *scope) find(name string) *binding {
	for current := s; current != nil; current = current.parent {
		if b := current.bindings[name]; b != nil {
			return b
		}
	}
	return nil
}
func (s *scope) has(name string) bool { return s.find(name) != nil }
func (s *scope) names() []string {
	var out []string
	for current := s; current != nil; current = current.parent {
		for name := range current.bindings {
			out = append(out, name)
		}
	}
	return out
}
func (s *scope) define(pos, namePos position, name string, typ valueType, mutable bool) (*binding, error) {
	if s.bindings[name] != nil {
		return nil, errorAt(pos, CodeDuplicateName, "name %q is already defined in this scope", name)
	}
	b := &binding{name: name, pos: pos, namePos: namePos, typ: typ, mutable: mutable}
	s.bindings[name] = b
	return b, nil
}

// checker holds one file's view while checking it: its own words, the
// modules it uses, and every loaded module. words, uses, and module swap
// per file; modules stays for the whole compile. session.go builds the same
// view from the REPL's accumulated words and modules.
type checker struct {
	words          map[string]*word
	consts         map[string]*constDecl
	made           []*word       // words made of constructors, not yet checked (#541)
	names          *scope        // where the names of `is` in a condition go (#547)
	constWords     []constWord   // words held by the constant that is being worked out (#542)
	keepMade       func([]*word) // adds them to the file they belong to
	types          namedTypeRegistry
	modules        map[string]*module // every loaded module, keyed by import origin
	moduleScope    map[string]*module // this file's bound name -> module
	uses           []string
	module         string // the module being checked; "" for the entry file and the REPL
	wordResult     valueType
	word           *word // the word whose body is being checked; nil at the top level
	blockDepth     int
	loopDepth      int // enclosing while/for count; break and continue need one
	inDefer        int // enclosing defer count; return/break/continue/try cannot escape one
	inCollect      int // enclosing collect count; return cannot leave a word from inside one
	inOneLineIf    int // enclosing one-line if value count; fail cannot leave a word from one
	expected       valueType
	blockExpected  valueType
	flowExpected   valueType
	valueReads     bool // the statement or expression being checked feeds a reader
	inferenceBody  []*statement
	inferenceScope *scope
	unused         []error // unused-value diagnostics, returned after other errors
}

var hostWords = []string{
	"date.new", "date.parse", "date.to-string", "date.add-days", "date.today", "time.new", "time.parse", "time.to-string", "duration.new", "duration.parse", "duration.to-string", "duration.between", "duration.to-milliseconds", "duration.from-milliseconds", "duration.sleep",
	"instant.now", "instant.parse", "instant.to-string", "instant.add-duration", "timezone.load", "timezone.system", "timezone.name", "zoned.new", "zoned.to-string", "zoned.instant", "zoned.in-zone", "zoned.add-days", "zoned.add-duration",
	"json.decode", "json.encode", "json.parse", "xml.decode",
	"json.field", "json.at", "json.text", "json.int", "json.bool", "json.list", "json.object",
	"map.length", "map.contains", "map.get", "map.remove", "map.put", "map.merge", "map.keys", "map.values",
	"set.new", "set.add", "set.remove", "set.contains", "set.length", "set.values",
	"list.new", "list.length", "list.is-empty", "list.append", "list.concat", "list.append-all", "list.reverse", "list.remove-at", "list.unique", "list.map", "list.filter", "list.fold", "list.find", "list.any", "list.all", "list.try-map", "list.map-indexed", "list.zip-with", "list.contains", "list.sort", "list.sort-by", "list.sort-with", "list.insert", "list.first", "list.last", "list.slice", "array.new", "array.resize", "array.shape", "array.rank", "array.length", "array.select", "ok", "err", "fail", "error.new", "error.wrap", "error.cause", "error.code", "error.message", "error.operation", "error.file", "error.line", "error.column", "error.detail", "print", "int.to-string", "int.mod-floor", "int.and", "int.or", "int.xor", "int.shift-left", "int.shift-right", "int.popcount", "int.count-trailing-zeros", "text.reverse", "text.to-int", "read-line", "range",
	"text.length", "text.line-count", "text.word-count", "text.upper", "text.lower",
	"text.trim", "text.contains", "text.index-of", "text.code-at", "text.slice", "text.replace", "text.replace-once", "text.between", "text.split", "text.lines", "text.join", "text.to-code-points", "text.from-code-points", "text.starts-with", "text.ends-with", "text.repeat", "text.pad-left", "text.pad-right", "text.wrap", "text.insert", "text.remove", "text.sentences",
	"buffer.new", "buffer.add-line", "buffer.line-count", "buffer.line", "buffer.set-line", "buffer.to-text",
	"buffer.append", "buffer.append-bytes", "buffer.clear", "buffer.byte-length", "buffer.to-bytes", "buffer.to-text-lossy",
	"bytes.empty", "bytes.from-list", "bytes.to-list", "bytes.length", "bytes.at", "bytes.slice", "bytes.concat", "bytes.from-utf8", "bytes.to-utf8", "bytes.to-utf8-lossy",
	"encoding.base64-encode", "encoding.base64-decode", "encoding.base64url-encode", "encoding.base64url-decode", "encoding.hex-encode", "encoding.hex-decode", "encoding.url-encode", "encoding.url-decode", "encoding.form-encode", "encoding.form-decode",
	"hash.sha256", "hash.hmac-sha256",
	"random.secure-bytes", "random.secure-int", "random.uuid",
	"file.read", "file.read-bytes", "file.read-lossy", "file.open", "file.open-bytes", "file.read-line", "file.read-chunk", "file.close", "file.write", "file.write-bytes", "file.stream", "file.list", "file.exists", "file.size", "file.modified", "file.free-space",
	"file.join", "file.base", "file.extension", "file.directory-of",
	"file.make-folder", "file.make-temp-folder", "file.delete", "file.delete-tree", "file.move", "file.sync",
	"file.set-mode", "file.write-private", "file.make-folder-private", "file.lock", "file.unlock",
	"console.arg", "console.args", "console.args-count", "console.options", "console.usage", "console.lines", "console.read-all", "console.exit", "console.fail", "console.err", "console.write", "console.err-write",
	"terminal.stdin-is-tty", "terminal.stdout-is-tty", "terminal.stderr-is-tty", "terminal.enter-raw", "terminal.leave-raw", "terminal.read-key", "terminal.size",
	"net.fetch", "net.status", "net.status-text", "net.url", "net.headers", "net.response-stream", "net.close-response",
	"net.read-line", "net.read-chunk", "net.used", "net.close",
	"env.get", "env.load", "env.all",
	"proc.run", "proc.open-url",
	"net.listen", "net.port", "net.accept", "net.method", "net.request-url", "net.request-headers", "net.request-stream", "net.respond", "net.respond-stream", "net.write-chunk", "net.finish-response", "net.close-request", "net.close-listener",
	"proc.spawn", "proc.write-line", "proc.write-bytes", "proc.close-stdin", "proc.read-line", "proc.wait", "proc.ended", "proc.kill",
	"check.equal", "check.not-equal", "check.true", "check.false", "check.fail", "check.clock", "check.files", "check.fail-next-write",
	"value.show",
}

// builtinTrailingDefaults names the built-in words whose trailing parameters
// carry constant defaults: the word's full arity and the constants the call
// dispatch appends when a caller omits the tail. The checker lowers the
// word's required minimum by the same count, so direct calls and deferred
// partial invocations follow one rule. kind is the type of every constant
// in values — a value struct cannot tell an Int 0 from Bool false, so each
// emitter renders a default by its kind, never by inspecting the value.
// shortcut: constant defaults only, upgrade when a built-in needs computed defaults
var builtinTrailingDefaults = map[string]builtinDefault{
	"file.write":               {arity: 3, values: []value{{boolean: false}}, kind: boolType},
	"file.write-bytes":         {arity: 3, values: []value{{boolean: false}}, kind: boolType},
	"file.make-folder":         {arity: 2, values: []value{{boolean: false}}, kind: boolType},
	"file.move":                {arity: 3, values: []value{{boolean: false}}, kind: boolType},
	"file.make-folder-private": {arity: 2, values: []value{{boolean: false}}, kind: boolType},
	"file.lock":                {arity: 3, values: []value{{boolean: false}, {boolean: false}}, kind: boolType},
	// #396: the first collection default, an empty details map. The words
	// copy the map they are given, so this one value is never written.
	"error.new":  {arity: 3, values: []value{{mapping: &mapValue{keyType: stringType}}}, kind: errorDetailsType},
	"error.wrap": {arity: 4, values: []value{{mapping: &mapValue{keyType: stringType}}}, kind: errorDetailsType},
	// #335: the first Int defaults — file.read-bytes' 64 MiB bound and
	// file.read-chunk's 64 KiB chunk.
	"file.read-bytes":       {arity: 2, values: []value{{number: zhexrt.I64(zhexrt.MaxBytes)}}, kind: intType},
	"file.read-chunk":       {arity: 2, values: []value{{number: zhexrt.I64(zhexrt.DefaultReadChunkBytes)}}, kind: intType},
	"env.load":              {arity: 1, values: []value{{text: ".env"}}, kind: stringType},
	"file.make-temp-folder": {arity: 1, values: []value{{text: "zhex-"}}, kind: stringType},
	"text.pad-left":         {arity: 3, values: []value{{text: " "}}, kind: stringType},
	"text.pad-right":        {arity: 3, values: []value{{text: " "}}, kind: stringType},
	"check.equal":           {arity: 3, values: []value{{text: ""}}, kind: stringType},
	"check.not-equal":       {arity: 3, values: []value{{text: ""}}, kind: stringType},
	"check.true":            {arity: 2, values: []value{{text: ""}}, kind: stringType},
	"check.false":           {arity: 2, values: []value{{text: ""}}, kind: stringType},
	"check.fail-next-write": {arity: 1, values: []value{{text: "other"}}, kind: stringType},
	"terminal.read-key":     {arity: 1, values: []value{{number: zhexrt.I64(0)}}, kind: intType},
	// #331: net.fetch's request timeout in milliseconds.
	"net.fetch": {arity: 5, values: []value{{number: zhexrt.I64(300000)}}, kind: intType},
	// #341: net.accept's wait timeout in milliseconds.
	"net.accept": {arity: 2, values: []value{{number: zhexrt.I64(0)}}, kind: intType},
	// #352: proc.read-line's idle timeout and byte cap, proc.wait's
	// wait-forever zero.
	"proc.read-line": {arity: 3, values: []value{{number: zhexrt.I64(300000)}, {number: zhexrt.I64(1048576)}}, kind: intType},
	"proc.wait":      {arity: 2, values: []value{{number: zhexrt.I64(0)}}, kind: intType},
	// #332: the streaming readers' stall-watchdog timeout and size caps,
	// both with the timeout first.
	"net.read-line":  {arity: 3, values: []value{{number: zhexrt.I64(300000)}, {number: zhexrt.I64(1048576)}}, kind: intType},
	"net.read-chunk": {arity: 3, values: []value{{number: zhexrt.I64(300000)}, {number: zhexrt.I64(65536)}}, kind: intType}}

// errorDetailsType is the type of the details argument of error.new and
// error.wrap.
const errorDetailsType = valueType("Map<String, String>")

type builtinDefault struct {
	arity  int
	values []value
	kind   valueType
}

var hostWordsMap = func() map[string]bool {
	set := make(map[string]bool, len(hostWords))
	for _, word := range hostWords {
		set[word] = true
	}
	return set
}()

// HostWord reports whether name is a word provided by the host, not the program.
func HostWord(name string) bool {
	return hostWordsMap[name]
}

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

// wordNames lists the words visible in the current file: the host words,
// its own words, and its used modules' importable words qualified. The
// suggestion hints draw from this list.
func (c *checker) wordNames() []string {
	names := append([]string{}, hostWords...)
	for name, w := range c.words {
		if w.field == "" {
			names = append(names, name)
		}
	}
	for name, record := range c.types.visible {
		if !record.alias {
			names = append(names, name)
		}
	}
	for _, use := range c.uses {
		if m := c.usedModule(use); m != nil {
			for _, w := range m.order {
				if !strings.HasPrefix(w.name, "_") {
					names = append(names, m.name+"."+w.name)
				}
			}
		}
	}
	return names
}

// unknownNameHint keeps callable suggestions consistent across checking passes.
func (c *checker) unknownNameHint(name string, names []string) string {
	candidates := append(append(append([]string{}, names...), c.constNames()...), c.wordNames()...)
	hint := nameHint(name, candidates)
	if suggestHint(name, candidates) == "" {
		local := func(module string) bool { return slices.Contains(names, module) }
		if missing := c.stdUseHint(name, local); missing != "" {
			hint = missing
		}
	}
	if word, private := c.resolveWord(name); word != nil && private == nil {
		args := "..."
		if len(word.params) == 0 {
			args = ""
		}
		return fmt.Sprintf("call %s(%s)", name, args)
	}
	if HostWord(name) && name != "print" && name != "range" && name != "file.stream" && name != "console.lines" {
		args := "..."
		if name == "buffer.new" || name == "bytes.empty" || name == "list.new" || name == "set.new" || name == "console.args" || name == "console.args-count" || name == "env.all" || name == "instant.now" || name == "random.uuid" {
			args = ""
		}
		return fmt.Sprintf("call %s(%s)", name, args)
	}
	return hint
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
	if _, err = c.block(p.body, newScope(nil), entryReads); err != nil {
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

// checkWordDefaults checks omitted-argument expressions in the declaration's
// module scope, before any user code executes.
func (c *checker) checkWordDefaults(words []*word) error {
	previousResult, previousExpected := c.wordResult, c.blockExpected
	c.wordResult, c.blockExpected = "", ""
	defer func() { c.wordResult, c.blockExpected = previousResult, previousExpected }()
	for _, w := range words {
		for _, param := range w.params {
			if param.defaultExpr == nil {
				continue
			}
			effects := map[string]bool{}
			c.effectExpr(param.defaultExpr, map[string]string{}, nil, effects)
			if len(effects) != 0 {
				return errorAt(param.pos, CodeTryInput, "word default cannot propagate a Result")
			}
			typ, err := c.expressionExpected(param.defaultExpr, newScope(nil), param.typ)
			if err != nil {
				return err
			}
			if typ != param.typ && typ != neverType {
				return errorAt(param.pos, CodeArgumentType, "default for %s requires %s, found %s", param.name, param.typ, typ)
			}
		}
	}
	return nil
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

// checkProgram type-checks one REPL entry against the session's accumulated
// words and top-level scope, returning the entry's result type. The session
// replaces redefined words instead of rejecting them, so adoption collisions
// were resolved before this runs; word bodies never see the top-level scope.
func (c *checker) checkProgram(p *Program, top *scope) (valueType, error) {
	c.unused = nil
	if err := c.registerRecords(p.records); err != nil {
		return "", err
	}
	if err := c.register(p.words); err != nil {
		return "", err
	}
	for _, cd := range p.consts {
		if top != nil && top.find(cd.name) != nil {
			return "", errorAt(cd.pos, CodeDuplicateName, "constant %q conflicts with an existing name", cd.name)
		}
	}
	if err := c.registerConsts(p.consts); err != nil {
		return "", err
	}
	if err := c.checkConsts(p.consts); err != nil {
		return "", err
	}
	c.inferenceBody, c.inferenceScope = p.body, top
	c.keepMade = func(made []*word) { p.words = append(p.words, made...) }
	if err := c.checkWords(p.words); err != nil {
		return "", err
	}
	if err := checkConstWords(p.consts); err != nil {
		return "", err
	}
	if err := c.checkRecordDefaults(p.records); err != nil {
		return "", err
	}
	typ, err := c.block(p.body, top, true)
	if err != nil {
		return "", err
	}
	if err := c.unusedValueError(); err != nil {
		return "", err
	}
	return typ, nil
}

// define binds a local name in s, rejecting shadowing of any module constant.
func (c *checker) define(s *scope, pos, namePos position, name string, typ valueType, mutable bool) (*binding, error) {
	if c.consts[name] != nil {
		return nil, errorAt(pos, CodeDuplicateName, "name %q is already defined as a constant", name)
	}
	return s.define(pos, namePos, name, typ, mutable)
}

// register adds a file's own words to the current view, rejecting
// duplicates and host collisions.
func (c *checker) register(words []*word) error {
	for _, w := range words {
		if w.field != "" {
			c.words[w.name] = w
			continue
		}
		variant, _ := c.resolveVariant(w.name)
		if c.words[w.name] != nil || c.consts[w.name] != nil || c.types.visible[w.name] != nil || variant != nil || HostWord(w.name) {
			return errorAt(w.pos, CodeDuplicateWord, "word %q is already defined", w.name)
		}
		c.words[w.name] = w
	}
	return nil
}

// checkWords type-checks word bodies against the current file's view.
func (c *checker) checkWords(words []*word) error {
	// With-step names qualify first, against this view, so inference,
	// effects, and checking read the same final spelling. c.inferenceBody
	// is this view's top level everywhere checkWords is called.
	for _, w := range words {
		c.rewriteWithSteps(w.body)
	}
	c.rewriteWithSteps(c.inferenceBody)
	hasOmitted := c.needsFunctionInference(words) || blockHasFunction(c.inferenceBody)
	hasOmittedParam := false
	for _, w := range words {
		if w.result == "" {
			hasOmitted = true
		}
		if w.result != "" && w.module != "" && !strings.HasPrefix(w.name, "_") && c.rawPrivateType(w.result, w.origin()) {
			return privateTypeLeak(w.pos, w.result)
		}
		if w.result != "" {
			typ, ok := c.normalizeType(w.result)
			if w.inferredReturnType {
				typ, ok = c.normalizeInferredType(w.result)
			}
			if !ok {
				return c.typeError(w.pos, w.result)
			}
			w.result = typ
		}
		if w.result != "" && w.module != "" && !strings.HasPrefix(w.name, "_") && privateTypeInModule(w.result, w.origin()) {
			return privateTypeLeak(w.pos, w.result)
		}
		for i := range w.params {
			param := &w.params[i]
			if param.typ == "" {
				hasOmitted, hasOmittedParam = true, true
				continue
			}
			if w.module != "" && !strings.HasPrefix(w.name, "_") && c.rawPrivateType(param.typ, w.origin()) {
				return privateTypeLeak(param.pos, param.typ)
			}
			typ, ok := c.normalizeType(param.typ)
			if param.inferredType {
				typ, ok = c.normalizeInferredType(param.typ)
			}
			if !ok {
				return c.typeError(param.pos, param.typ)
			}
			if containsResultType(typ) {
				return errorAt(param.pos, CodeUnhandledResult, "a Result cannot be passed as a word parameter")
			}
			param.typ = typ
			if w.module != "" && !strings.HasPrefix(w.name, "_") && privateTypeInModule(typ, w.origin()) {
				return privateTypeLeak(param.pos, typ)
			}
		}
	}
	if err := c.passWords(words, c.inferenceBody, c.inferenceScope); err != nil {
		return err
	}
	for _, w := range c.takeMade() {
		words = append(words[:len(words):len(words)], w)
		hasOmitted, hasOmittedParam = true, true
	}
	hasOmitted = hasOmitted || c.needsFunctionInference(words) || blockHasFunction(c.inferenceBody)
	if hasOmitted {
		inference := &returnInference{checker: c, results: map[*word]*typeConstraint{}, params: map[*word][]*typeConstraint{}}
		for _, w := range words {
			for _, param := range w.params {
				if param.typ == "" {
					inference.params[w] = append(inference.params[w], freshType())
				} else {
					inference.params[w] = append(inference.params[w], termFromType(param.typ))
				}
			}
			switch {
			case w.result == "":
				inference.results[w] = freshType()
			case w.inferred:
				// The pass over all modules has found this word fallible: its
				// body still gives the success type.
				inference.results[w] = termFromType(w.success)
			default:
				inference.results[w] = termFromType(w.result)
			}
		}
		inference.prepareEffects(words)
		if hasOmittedParam || blockHasFunction(c.inferenceBody) {
			inference.entry = c.inferenceBody
			inference.entryScope = c.inferenceScope
		}
		if err := inference.infer(words); err != nil {
			return err
		}
	}
	if err := c.inferWordEffects(words); err != nil {
		return err
	}
	if err := c.checkWordDefaults(words); err != nil {
		return err
	}
	for _, w := range words {
		expectedResult := w.result
		if w.inferred {
			expectedResult = w.success
		}
		c.wordResult = w.result
		c.word = w
		c.blockExpected = expectedResult
		env := newScope(nil)
		for i := range w.params {
			param := &w.params[i]
			binding, err := c.define(env, param.pos, param.pos, param.name, param.typ, false)
			if err != nil {
				return err
			}
			param.binding = binding
		}
		// A Unit word reads nothing, so every line of its body — the last
		// one included — is an ordinary line (#226).
		result, err := c.block(w.body, env, expectedResult != unitType)
		if err != nil {
			return err
		}
		w.hasDefer = statementsHaveDefer(w.body)
		if result == errorType && blockReturnsConcreteError(w.body) {
			return errorAt(w.pos, CodeWordResult, "convert the concrete error explicitly with error.wrap before returning Error")
		}
		if expectedResult != unitType && result != expectedResult && result != neverType {
			err := errorAt(w.pos, CodeWordResult, "word %q return type is %s; declared %s", w.name, result, expectedResult)
			if isSuccessOf(result, expectedResult) {
				return withHint(err, successValueHint(result))
			}
			if result == unitType && endsInPass(w.body) {
				return withHint(err, passHint(expectedResult))
			}
			if result == unitType && len(w.body) > 0 && endsInLoop(w.body[len(w.body)-1]) && statementsHaveReturn(w.body) {
				return withHint(err, "the last line is the word's result; end the word with a value after the loop")
			}
			return err
		}
	}
	c.wordResult = ""
	c.word = nil
	c.blockExpected = ""
	return nil
}

// checkWordNames rejects a dotted word name in a file, entry or module: a
// dot qualifies a word or constant of a used module, and a file declares
// its words under one name — another file calls them qualified. The one
// spelling with a more specific diagnostic is a used module's public word
// or constant, which is already defined. A session entry is exempt: the
// REPL spells an adopted word by its qualified name and replaces it under
// that name. It runs after register, so a collision with a reserved
// constructor or host word keeps its own diagnostic.
func (c *checker) checkWordNames(words []*word) error {
	for _, w := range words {
		if w.field != "" || !strings.Contains(w.name, ".") {
			continue
		}
		if c.adopted(w.name) {
			return errorAt(w.pos, CodeDuplicateWord, "word %q is already defined", w.name)
		}
		return withHint(errorAt(w.pos, CodeExpectedName, "word name %q cannot contain dots", w.name),
			"a dot qualifies a word or constant of a used module; declare the word under one name, and other files call it qualified")
	}
	return nil
}

// adopted reports whether a module this file uses declares the public word
// or constant spelled name.
func (c *checker) adopted(name string) bool {
	prefix, local, ok := strings.Cut(name, ".")
	if !ok || !c.used(prefix) {
		return false
	}
	m := c.usedModule(prefix)
	if m == nil {
		return false
	}
	for _, w := range m.order {
		if w.name == local && !strings.HasPrefix(w.name, "_") {
			return true
		}
	}
	for _, cd := range m.constOrder {
		if cd.name == local && !strings.HasPrefix(cd.name, "_") {
			return true
		}
	}
	return false
}

// resolveWord resolves a call name in the current file's view: its own
// words, bare or as written, then — for a qualified name whose module this
// file uses — the module's table. A word from another module whose name
// starts with an underscore comes back with its module for private-use.
func (c *checker) resolveWord(name string) (*word, *module) {
	if w := c.words[name]; w != nil {
		return w, nil
	}
	owner, rest, qualified := strings.Cut(name, ".")
	if !qualified || !c.used(owner) {
		return nil, nil
	}
	m := c.usedModule(owner)
	if m == nil {
		return nil, nil
	}
	w := m.words[rest]
	if w == nil {
		return nil, nil
	}
	if strings.HasPrefix(w.name, "_") && w.origin() != c.module {
		return w, m
	}
	return w, nil
}

func (c *checker) used(name string) bool {
	for _, use := range c.uses {
		if use == name {
			return true
		}
	}
	return false
}

// qualifyWithStep rewrites a with-block step name namespace-first: a bare
// name whose namespace-qualified spelling resolves (append under with list
// becomes list.append) takes precedence; any other name keeps flow's
// ordinary seeding rule. Idempotent, so the inference and checking passes
// can both run it.
func (c *checker) qualifyWithStep(step *expression, namespace string) {
	if name := namespace + "." + step.text; c.stepNameResolves(name) {
		step.text = name
	}
}

// stepNameResolves reports whether name answers as a word or constructor in
// the current file's view.
func (c *checker) stepNameResolves(name string) bool {
	if HostWord(name) {
		return true
	}
	if w, private := c.resolveWord(name); w != nil && private == nil {
		return true
	}
	if choice, _ := c.resolveVariant(name); choice != nil {
		return true
	}
	return c.types.visible[name] != nil
}

// withStepError narrates a with step that resolved nowhere: both the
// namespace-qualified try and the bare name.
func (c *checker) withStepError(step *expression, namespace string) error {
	return errorAt(step.pos, CodeWithStep, "with step %q resolves neither as %q nor as a word in scope", step.text, namespace+"."+step.text)
}

// checkWithStep is the with-step resolution rule in one place: qualify the
// step namespace-first, then fail with-step when the name answers neither
// as a word/constructor nor in the caller's scope. The inference and
// checking passes share it; each passes its own scope probe because they
// keep different scope shapes.
func (c *checker) checkWithStep(step *expression, namespace string, inScope func(string) bool) error {
	c.qualifyWithStep(step, namespace)
	if !c.stepNameResolves(step.text) && !inScope(step.text) {
		return c.withStepError(step, namespace)
	}
	return nil
}

// rewriteWithSteps qualifies every with-block step name ahead of the passes
// that read step names — inference, effect collection, and body checking —
// so they all see the same final spelling. Rewrite-only: the neither-place
// error stays with the checking passes, which can also see scope bindings.
func (c *checker) rewriteWithSteps(body []*statement) {
	for _, s := range body {
		if s.with != "" {
			for _, step := range s.steps {
				c.qualifyWithStep(step, s.with)
			}
		}
		c.rewriteWithSteps(s.body)
		c.rewriteWithSteps(s.otherwise)
		c.rewriteWithExpr(s.expr)
		c.rewriteWithExpr(s.end)
		c.rewriteWithExpr(s.step)
		for _, step := range s.steps {
			c.rewriteWithExpr(step)
		}
	}
}

func (c *checker) rewriteWithExpr(x *expression) {
	if x == nil {
		return
	}
	if x.statement != nil {
		c.rewriteWithSteps([]*statement{x.statement})
	}
	c.rewriteWithExpr(x.left)
	c.rewriteWithExpr(x.right)
	for _, arg := range x.args {
		c.rewriteWithExpr(arg)
	}
	c.rewriteWithSteps(x.handler)
	for _, arm := range x.arms {
		c.rewriteWithSteps(arm.body)
	}
	c.rewriteWithCollectEntries(x.entries)
}

func (c *checker) rewriteWithCollectEntries(entries []*collectEntry) {
	for _, e := range entries {
		c.rewriteWithExpr(e.expr)
		c.rewriteWithExpr(e.rangeEnd)
		c.rewriteWithExpr(e.rangeStep)
		c.rewriteWithCollectEntries(e.body)
		c.rewriteWithCollectEntries(e.otherwise)
	}
}

// An Error-valued continuation must not erase a concrete catch family.
func blockReturnsConcreteError(body []*statement) bool {
	if len(body) == 0 {
		return false
	}
	last := body[len(body)-1]
	if last.kind == "if" {
		return blockReturnsConcreteError(last.body) || blockReturnsConcreteError(last.otherwise)
	}
	if last.kind != "expression" || last.expr == nil {
		return false
	}
	return expressionReturnsConcreteError(last.expr)
}

func expressionReturnsConcreteError(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "match" {
		for _, arm := range x.arms {
			if blockReturnsConcreteError(arm.body) {
				return true
			}
		}
	}
	if x.kind == "catch" {
		return blockReturnsConcreteError(x.handler)
	}
	if x.kind == "statement-value" && x.statement.kind == "if" {
		return blockReturnsConcreteError(x.statement.body) || blockReturnsConcreteError(x.statement.otherwise)
	}
	b := x.binding
	return b != nil && b.errorFamily != "" && b.errorFamily != "Error"
}

// readsValue is the one definition of an ordinary line, shared by the
// checking pass and return inference (#226): a statement's value is read
// only when it is the last statement of a block whose own value a reader
// consumes; let, var, assign, and return right-hand sides are always read.
// Every other line is ordinary — its value drops, so an if or match may
// end its arms with any type.
func readsValue(body []*statement, i int, blockReads bool) bool {
	switch body[i].kind {
	case "let", "let-pattern", "var", "assign", "return":
		return true
	}
	return blockReads && i == len(body)-1
}

// wordBodyReads reports whether a word body's value is read: a word whose
// result is Unit drops every line including its last (#226); every other
// word — declared, or still to infer — returns a value its caller reads.
func wordBodyReads(w *word) bool {
	return !wordReturnsUnit(w)
}

func (c *checker) block(body []*statement, env *scope, reads bool) (valueType, error) {
	c.blockDepth++
	defer func() { c.blockDepth-- }()
	typ := unitType
	for i, s := range body {
		previous := c.expected
		if i == len(body)-1 && s.kind == "expression" {
			c.expected = c.blockExpected
		} else {
			c.expected = ""
		}
		previousReads := c.valueReads
		c.valueReads = readsValue(body, i, reads)
		previousFlow := c.flowExpected
		c.flowExpected = ""
		if i == len(body)-1 && s.kind == "flow" {
			c.flowExpected = c.blockExpected
		}
		var err error
		typ, err = c.statement(s, env)
		c.flowExpected = previousFlow
		c.expected = previous
		c.valueReads = previousReads
		if err != nil {
			return "", err
		}
		if s.kind == "return" && s.expr != nil && isResult(s.expr.typ) {
			directConstructor := s.expr.kind == "call" && (s.expr.text == "ok" || s.expr.text == "err")
			flowConstructor := s.expr.kind == "statement-value" && s.expr.statement.kind == "flow" && len(s.expr.statement.steps) > 0 && (s.expr.statement.steps[len(s.expr.statement.steps)-1].text == "ok" || s.expr.statement.steps[len(s.expr.statement.steps)-1].text == "err")
			if !directConstructor && !flowConstructor {
				return "", errorAt(s.pos, CodeUnhandledResult, "return must construct a Result with ok or err")
			}
		}
		if isResult(typ) {
			constructor := s.kind == "expression" && s.expr.kind == "call" && (s.expr.text == "ok" || s.expr.text == "err")
			flowConstructor := s.kind == "flow" && len(s.steps) > 0 && s.steps[len(s.steps)-1].text == "ok"
			matchConstructor := s.kind == "expression" && s.expr.kind == "match"
			if i != len(body)-1 || !isResult(c.wordResult) || !(constructor || flowConstructor || matchConstructor || s.kind == "if") {
				return "", withHint(errorAt(s.pos, CodeUnhandledResult, "Result must be handled or propagated"), "use try or catch")
			}
		}
	}
	return typ, nil
}

// checkDefer types one deferred call (#348): a single call expression,
// optionally wrapped in a catch whose handler may read enclosing bindings —
// recorded on the statement so every target snapshots their values when the
// defer executes. The call's result must be plain (or handled by the catch):
// a Result or a try anywhere inside fails defer-result; non-call shapes,
// partials, and constructors fail defer-location.
func (c *checker) checkDefer(s *statement, env *scope) (valueType, error) {
	if c.inDefer > 0 {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer cannot be nested inside another defer"),
			"give the nested cleanup its own defer line in the enclosing word")
	}
	// Snapshot the bindings visible at the defer: any of them the catch
	// handler reads is captured at defer time, like Go's deferred closure.
	enclosing := map[*binding]bool{}
	for current := env; current != nil; current = current.parent {
		for _, b := range current.bindings {
			enclosing[b] = true
		}
	}
	call := s.expr
	if call != nil && call.kind == "catch" {
		call = call.left
	}
	savedLoopDepth := c.loopDepth
	c.loopDepth = 0
	c.inDefer++
	typ, err := c.expressionExpected(s.expr, env, "")
	c.inDefer--
	c.loopDepth = savedLoopDepth
	if err != nil {
		return "", err
	}
	if call == nil || call.kind != "call" {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer takes one call, such as defer file.close(f)"),
			"write the cleanup as a call; use one defer per cleanup or a helper word")
	}
	if call.partial {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer cannot schedule a partial"),
			"supply every argument in the deferred call")
	}
	if call.record != nil {
		return "", withHint(errorAt(s.pos, CodeDeferLocation, "defer takes a call, not a constructor"),
			"defer a cleanup word or built-in call instead")
	}
	if isResult(typ) {
		return "", withHint(errorAt(s.pos, CodeDeferResult, "deferred call yields %s", typ),
			"handle the failure with catch inside the defer, or call a helper word returning Unit")
	}
	if s.expr.kind == "catch" {
		s.deferCaptures = deferHandlerCaptures(s.expr.handler, enclosing)
	}
	return unitType, nil
}

// deferHandlerCaptures lists the enclosing bindings a defer's catch handler
// reads, in source order. Bindings the handler itself defines sit in inner
// scopes, so they never match the snapshot taken before the defer.
func deferHandlerCaptures(body []*statement, enclosing map[*binding]bool) []*binding {
	var out []*binding
	seen := map[*binding]bool{}
	add := func(b *binding) {
		if b != nil && enclosing[b] && !seen[b] {
			seen[b] = true
			out = append(out, b)
		}
	}
	var walkExpr func(x *expression)
	var walkEntries func(entries []*collectEntry)
	var walkBlock func(stmts []*statement)
	walkBlock = func(stmts []*statement) {
		for _, s := range stmts {
			if s == nil {
				continue
			}
			if s.kind == "assign" {
				add(s.binding)
			}
			walkExpr(s.expr)
			walkExpr(s.end)
			walkExpr(s.step)
			walkBlock(s.body)
			walkBlock(s.otherwise)
			for _, step := range s.steps {
				walkExpr(step)
			}
		}
	}
	walkEntries = func(entries []*collectEntry) {
		for _, e := range entries {
			if e == nil {
				continue
			}
			walkExpr(e.expr)
			walkExpr(e.rangeEnd)
			walkExpr(e.rangeStep)
			walkEntries(e.body)
			walkEntries(e.otherwise)
		}
	}
	walkExpr = func(x *expression) {
		if x == nil {
			return
		}
		add(x.binding)
		walkExpr(x.left)
		walkExpr(x.right)
		for _, arg := range x.args {
			walkExpr(arg)
		}
		for i := range x.arms {
			walkBlock(x.arms[i].body)
		}
		walkBlock(x.handler)
		if x.statement != nil {
			walkBlock([]*statement{x.statement})
		}
		walkEntries(x.entries)
	}
	walkBlock(body)
	return out
}

// statementsHaveDefer reports whether any statement in body is a defer,
// descending into branches, match arms, catch handlers, and block-valued
// expressions — the fast-path flag eval and both compilers key on.
func statementsHaveDefer(body []*statement) bool {
	for _, s := range body {
		if statementHasDefer(s) {
			return true
		}
	}
	return false
}

func statementHasDefer(s *statement) bool {
	if s == nil {
		return false
	}
	if s.kind == "defer" {
		return true
	}
	if statementsHaveDefer(s.body) || statementsHaveDefer(s.otherwise) {
		return true
	}
	for _, step := range s.steps {
		if exprHasDefer(step) {
			return true
		}
	}
	return exprHasDefer(s.expr) || exprHasDefer(s.end) || exprHasDefer(s.step)
}

func exprHasDefer(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "statement-value" && statementHasDefer(x.statement) {
		return true
	}
	if x.kind == "catch" && statementsHaveDefer(x.handler) {
		return true
	}
	if exprHasDefer(x.left) || exprHasDefer(x.right) {
		return true
	}
	for _, arg := range x.args {
		if exprHasDefer(arg) {
			return true
		}
	}
	for i := range x.arms {
		if statementsHaveDefer(x.arms[i].body) {
			return true
		}
	}
	for _, entry := range x.entries {
		if collectEntryHasDefer(entry) {
			return true
		}
	}
	return false
}

func collectEntryHasDefer(entry *collectEntry) bool {
	if entry == nil {
		return false
	}
	if exprHasDefer(entry.expr) || exprHasDefer(entry.rangeEnd) || exprHasDefer(entry.rangeStep) {
		return true
	}
	for _, inner := range entry.body {
		if collectEntryHasDefer(inner) {
			return true
		}
	}
	for _, inner := range entry.otherwise {
		if collectEntryHasDefer(inner) {
			return true
		}
	}
	return false
}

// checkLineLoop checks the body of a loop whose source gives one String line
// per pass: file.stream and console.lines.
func (c *checker) checkLineLoop(s *statement, env *scope) (valueType, error) {
	inner := newScope(env)
	var err error
	s.binding, err = c.define(inner, s.pos, s.namePos, s.name, stringType, false)
	if err != nil {
		return "", err
	}
	c.loopDepth++
	bodyType, err := c.block(s.body, inner, false)
	c.loopDepth--
	if err == nil && isResult(bodyType) {
		return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
	}
	return unitType, err
}

func (c *checker) statement(s *statement, env *scope) (valueType, error) {
	if s.annotation != "" {
		typ, ok := c.normalizeType(s.annotation)
		if !ok {
			return "", c.typeError(s.pos, s.annotation)
		}
		s.annotation = typ
	}
	expected := s.annotation
	if expected == "" && s.kind == "assign" {
		if binding := env.find(s.name); binding != nil {
			expected = binding.typ
		}
	}
	if expected == "" && s.kind != "return" {
		expected = c.expected
	}
	if s.kind == "let-pattern" {
		expected = ""
	}
	if s.kind == "defer" {
		return c.checkDefer(s, env)
	}
	if s.kind == "pass" {
		return unitType, nil
	}
	if s.kind == "return" {
		return c.checkReturn(s, env)
	}
	if s.kind == "break" || s.kind == "continue" {
		if c.loopDepth == 0 {
			if c.inDefer > 0 {
				return "", withHint(errorAt(s.pos, CodeDeferLocation, "%s is not allowed inside a defer", s.kind),
					"let the deferred call finish normally; move the loop control out of the catch handler")
			}
			word := "break"
			if s.kind == "continue" {
				word = "continue"
			}
			return "", withHint(errorAt(s.pos, CodeLoopControl, "%s is only allowed inside a while or for loop", word),
				"move it into the loop body, or drop it")
		}
		return neverType, nil
	}
	if s.kind == "for-console" {
		return c.checkLineLoop(s, env)
	}
	holds := env
	if s.kind == "if" || s.kind == "while" {
		holds = newScope(env)
		c.names = holds
	}
	typ, err := c.expressionExpected(s.expr, holds, expected)
	c.names = nil
	if err != nil {
		return "", err
	}
	switch s.kind {
	case "expression":
		if !c.valueReads && typ != unitType && unusedExpressionShape(s.expr) {
			c.recordUnused(unusedExpressionStart(s.expr), unusedExpressionEnd(s.expr), typ)
		}
		return typ, nil
	case "let-pattern":
		if err := c.checkLetPattern(s, typ, env); err != nil {
			return "", err
		}
		return unitType, nil
	case "let", "var":
		if isResult(typ) {
			return "", withHint(withSpan(errorAt(s.pos, CodeUnhandledResult, "binding %s cannot hold a Result", s.name), s.expr),
				"handle it where it is bound: add try or catch to the right side")
		}
		if s.annotation != "" && typ != neverType && s.annotation != typ {
			err := withSpan(errorAt(s.pos, CodeAssignmentType, "binding %s has type %s; declared %s", s.name, typ, s.annotation), s.expr)
			if typ == unitType && exprEndsInPass(s.expr) {
				return "", withHint(err, passHint(s.annotation))
			}
			return "", err
		}
		bindType := typ
		if typ == neverType && s.annotation != "" {
			bindType = s.annotation
		}
		s.binding, err = c.define(env, s.pos, s.namePos, s.name, bindType, s.kind == "var")
		if err == nil {
			s.binding.origin = originOf(s.expr)
			if bindType == errorType && s.expr.binding != nil {
				s.binding.errorFamily = s.expr.binding.errorFamily
			}
			if bindType == errorType && s.kind == "var" {
				return "", errorAt(s.pos, CodeAssignmentType, "Error bindings must be immutable")
			}
		}
		return unitType, err
	case "assign":
		s.binding = env.find(s.name)
		if s.binding == nil {
			if cd, fields, priv := c.resolveConst(s.name); cd != nil {
				if priv != nil {
					return "", withHint(errorAt(s.pos, CodePrivateUse, "%q is private to module %q", cd.name, priv.name), fmt.Sprintf("remove the leading underscore in %s to export it", priv.path))
				}
				if len(fields) == 0 {
					return "", errorAt(s.pos, CodeImmutableName, "cannot assign to constant %q", s.name)
				}
			}
			return "", withHint(errorAt(s.pos, CodeUnknownName, "unknown name %q", s.name), nameHint(s.name, append(append(env.names(), c.constNames()...), c.wordNames()...)))
		}
		if !s.binding.mutable {
			return "", errorAt(s.pos, CodeImmutableName, "cannot assign to immutable name %q", s.name)
		}
		if typ != neverType && typ != s.binding.typ {
			err := errorAt(s.pos, CodeAssignmentType, "%s", narrated(fmt.Sprintf("assignment type %s does not match %s", typ, s.binding.typ), narrate(s.expr)))
			return "", withSpanRange(err, s.pos, s.expr.end)
		}
		// Narration must track the current value, not the defining one.
		s.binding.origin = originOf(s.expr)
		return unitType, nil
	case "if":
		if typ != boolType {
			err := withHint(errorAt(s.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(s.expr))), tryHint(typ))
			return "", withSpan(err, s.expr)
		}
		reads := c.valueReads
		if s.oneLine {
			c.inOneLineIf++
		}
		left, err := c.block(s.body, newScope(holds), reads)
		if err != nil {
			if s.oneLine {
				c.inOneLineIf--
			}
			return "", err
		}
		right, err := c.block(s.otherwise, newScope(env), reads)
		if s.oneLine {
			c.inOneLineIf--
		}
		if err != nil {
			return "", err
		}
		if !reads {
			// An ordinary line: the arms' values drop, so they may end
			// with any type (#226). A bare Result still never drops
			// silently — hand its type to the enclosing guards.
			if isResult(left) {
				return left, nil
			}
			if isResult(right) {
				return right, nil
			}
			return unitType, nil
		}
		if left == neverType {
			return right, nil
		}
		if right == neverType {
			return left, nil
		}
		if left != right {
			hint := branchMismatchHint
			if left == unitType && endsInPass(s.body) {
				hint = passHint(right)
			} else if right == unitType && endsInPass(s.otherwise) {
				hint = passHint(left)
			}
			return "", withHint(errorAt(s.pos, CodeBranchType, "branch result types must match: %s and %s", left, right), hint)
		}
		return left, nil
	case "for":
		end, err := c.expression(s.end, env)
		if err != nil {
			return "", err
		}
		step := intType
		if s.step != nil {
			step, err = c.expression(s.step, env)
			if err != nil {
				return "", err
			}
			if literalZeroRangeStep(s.step) {
				return "", rangeStepError(s.step)
			}
		}
		if typ != intType || end != intType || step != intType {
			return "", errorAt(s.pos, CodeRangeType, "range bounds and step must have type Int")
		}
		inner := newScope(env)
		s.binding, err = c.define(inner, s.pos, s.namePos, s.name, intType, false)
		if err != nil {
			return "", err
		}
		c.loopDepth++
		bodyType, err := c.block(s.body, inner, false)
		c.loopDepth--
		if err == nil && isResult(bodyType) {
			return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
		}
		return unitType, err
	case "for-collection":
		kind, element, ok := collectionInner(typ)
		mapKey, mapValue, isMap := mapTypes(typ)
		if isMap {
			kind = "Map"
			element = mapValue
			ok = true
		}
		if !ok {
			return "", errorAt(s.pos, CodeRangeType, "collection loop requires a List, Array, or Map")
		}
		readsConstant(s.expr)
		inner := newScope(env)
		first := element
		if s.secondName != "" {
			if kind == "List" {
				first = intType
			} else if kind == "Map" {
				first = mapKey
			} else {
				first = "List<Int>"
			}
		}
		s.binding, err = c.define(inner, s.pos, s.namePos, s.name, first, false)
		if err != nil {
			return "", err
		}
		if s.secondName != "" {
			s.secondBinding, err = c.define(inner, s.pos, s.secondNamePos, s.secondName, element, false)
			if err != nil {
				return "", err
			}
		}
		c.loopDepth++
		bodyType, err := c.block(s.body, inner, false)
		c.loopDepth--
		if err == nil && isResult(bodyType) {
			return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
		}
		return unitType, err
	case "for-lines":
		if typ != stringType {
			return "", errorAt(s.pos, CodeRangeType, "file.stream path must have type String")
		}
		return c.checkLineLoop(s, env)
	case "while":
		if typ != boolType {
			err := withHint(errorAt(s.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(s.expr))), tryHint(typ))
			return "", withSpan(err, s.expr)
		}
		c.loopDepth++
		bodyType, err := c.block(s.body, newScope(holds), false)
		c.loopDepth--
		if err == nil && isResult(bodyType) {
			return "", errorAt(s.pos, CodeUnhandledResult, "loop body cannot discard a Result")
		}
		if err == nil && whileNeverEnds(s) {
			return neverType, nil
		}
		return unitType, err
	case "flow":
		if isResult(typ) {
			return "", errorAt(s.pos, CodeUnhandledResult, "flow seed Result must be handled with try or catch")
		}
		seed := typ
		if s.with != "" {
			if seed == unitType && len(s.steps) > 0 {
				return "", withHint(errorAt(s.steps[0].pos, CodeWithSeed, "with steps cannot receive a Unit seed"),
					fmt.Sprintf("the seed expression on line %d produces Unit; give with a value-producing line", s.expr.pos.line))
			}
		}
		result := typ
		for index, step := range s.steps {
			if s.with != "" {
				if err := c.checkWithStep(step, s.with, func(name string) bool { return env.find(name) != nil }); err != nil {
					return "", err
				}
			}
			env, err := c.called(step, env)
			if err != nil {
				return "", err
			}
			if err := c.normalizeFlowStep(step, func(name string) bool {
				b := env.find(name)
				if b == nil {
					return false
				}
				_, _, ok := functionTypeParts(b.typ)
				return ok
			}); err != nil {
				return "", err
			}
			if step.propagate && c.inDefer > 0 {
				return "", withHint(errorAt(step.pos, CodeDeferResult, "try cannot escape a deferred call"),
					"handle the failure with catch inside the defer, or call a helper word returning Unit")
			}
			if step.propagate && isCheckedCollectionOperation(step.text) {
				step.checkedCollection = true
			}
			if typ == errorType {
				w, _ := c.resolveWord(step.text)
				choice, _ := c.resolveVariant(step.text)
				callable := false
				if binding := env.find(step.text); binding != nil {
					_, _, callable = functionTypeParts(binding.typ)
				}
				if w != nil || callable || choice != nil || c.types.visible[step.text] != nil {
					return "", errorAt(step.pos, CodeArgumentType, "use a direct user-word call or constructor instead of an Error-valued flow step")
				}
			}
			if step.text == "err" || step.text == "ok" && typ == errorType {
				return "", errorAt(step.pos, CodeArgumentType, "construct Error Results with a direct call")
			}
			if step.normalized && len(step.args) > 0 && step.args[0].kind == "flow-value" {
				step.args[0].typ = typ
			} else {
				step.args = append([]*expression{{kind: "flow-value", pos: step.pos, end: step.end, typ: typ}}, step.args...)
			}
			expected := valueType("")
			if index == len(s.steps)-1 {
				expected = c.flowExpected
			}
			stepTyp, err := c.expressionExpected(step, env, expected)
			if err != nil {
				return "", err
			}
			if index == 0 {
				if err := constantFlow(s, step); err != nil {
					return "", err
				}
			}
			inner, fallible := resultInner(stepTyp)
			if fallible && step.text == "ok" && index == len(s.steps)-1 && stepTyp == c.wordResult && !step.propagate {
				result = stepTyp
				continue
			}
			if fallible && !step.propagate {
				return "", withHint(errorAt(step.pos, CodeTryInput, "fallible flow step %s requires try", step.text), "add postfix try to propagate the failure")
			}
			if !fallible && step.propagate {
				return "", errorAt(step.pos, CodeTryInput, "try requires a Result, found %s", stepTyp)
			}
			if fallible {
				if c.wordResult != "" && !isResult(c.wordResult) {
					return "", errorAt(step.pos, CodeTryInput, "try propagates an error; enclosing word must return a Result")
				}
				stepTyp = inner
			}
			if s.with == "" {
				typ = stepTyp
			}
			result = stepTyp
		}
		if !c.valueReads && len(s.steps) > 0 {
			last := s.steps[len(s.steps)-1]
			if result != unitType && unusedExpressionShape(last) {
				c.recordUnused(s.pos, unusedExpressionEnd(last), result)
			}
		}
		return result, nil
	}
	return "", errorAt(s.pos, CodeUnsupportedCode, "unsupported statement %q", s.kind)
}

func (c *checker) expressionExpected(x *expression, env *scope, expected valueType) (valueType, error) {
	previous := c.expected
	c.expected = expected
	defer func() { c.expected = previous }()
	typ, err := c.expression(x, env)
	if err == nil && !typeWithinDepth(typ, 256) {
		return "", errorAt(x.pos, CodeNestingLimit, "type nesting limit exceeded")
	}
	return typ, err
}

func (c *checker) expression(x *expression, env *scope) (valueType, error) {
	names := c.names
	defer func() { c.names = names }()
	switch {
	case x.kind == "is":
		c.names = nil
		typ, err := c.checkIs(x, env, names)
		x.typ = typ
		return typ, err
	case x.kind == "binary" && x.text == "and":
		if names == nil {
			env = newScope(env)
			c.names = env
		}
	default:
		c.names = nil
	}
	typ, err := c.expressionKind(x, env)
	if err == nil && x.kind == "call" {
		if err := constantCall(x); err != nil {
			return "", err
		}
	}
	return typ, err
}

func (c *checker) expressionKind(x *expression, env *scope) (valueType, error) {
	var typ valueType
	switch x.kind {
	case "statement-value":
		oldBlock, oldFlow, oldExpected := c.blockExpected, c.flowExpected, c.expected
		c.blockExpected, c.flowExpected, c.expected = c.expected, c.expected, ""
		oldReads := c.valueReads
		c.valueReads = true // a binding or assignment right-hand side is read
		var err error
		typ, err = c.statement(x.statement, env)
		c.valueReads = oldReads
		c.blockExpected, c.flowExpected, c.expected = oldBlock, oldFlow, oldExpected
		if err != nil {
			return "", err
		}
		if typ == errorType && expressionReturnsConcreteError(x) {
			return "", errorAt(x.pos, CodeBranchType, "convert the concrete error explicitly with error.wrap before using it as Error")
		}
	case "flow-value":
		typ = x.typ
	case "collect":
		collectType, err := c.checkCollect(x, env)
		if err != nil {
			return "", err
		}
		typ = collectType
	case "map":
		keyType, element, contextual := mapTypes(c.expected)
		if !contextual {
			keyType = ""
			element = ""
		}
		if len(x.args) == 0 && !contextual {
			return "", errorAt(x.pos, CodeArgumentType, "empty map requires an expected Map type")
		}
		seen := map[string]bool{}
		for i := 0; i < len(x.args); i += 2 {
			key, item := x.args[i], x.args[i+1]
			if key.kind != "int" && key.kind != "string" && key.kind != "bool" {
				return "", errorAt(key.pos, CodeArgumentType, "map literal keys must be constants")
			}
			kt, err := c.expressionExpected(key, env, keyType)
			if err != nil {
				return "", err
			}
			if kt != intType && kt != stringType && kt != boolType {
				return "", errorAt(key.pos, CodeArgumentType, "map key must be String, Int, or Bool")
			}
			if keyType == "" {
				keyType = kt
			} else if keyType != kt {
				return "", errorAt(key.pos, CodeArgumentType, "map keys must have one type")
			}
			identity := fmt.Sprintf("%s:%s:%s", kt, zhexrt.Str(key.number), key.text)
			if seen[identity] {
				return "", errorAt(key.pos, CodeDuplicateName, "duplicate map key")
			}
			seen[identity] = true
			it, err := c.expressionExpected(item, env, element)
			if err != nil {
				return "", err
			}
			if containsResultType(it) {
				return "", errorAt(item.pos, CodeUnhandledResult, "a Result cannot be stored in a map")
			}
			if it == errorType && item.binding != nil && item.binding.errorFamily != "" && item.binding.errorFamily != "Error" {
				return "", errorAt(item.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			if element == "" {
				element = it
			} else if element != it {
				return "", errorAt(item.pos, CodeArgumentType, "map values must have one type")
			}
		}
		typ = valueType("Map<" + string(keyType) + ", " + string(element) + ">")
	case "list":
		if len(x.args) > maxCollectionElements {
			return "", errorAt(x.pos, CodeCollectionLimit, "list exceeds %d elements", maxCollectionElements)
		}
		kind, element, contextual := collectionInner(c.expected)
		if !contextual || kind != "List" {
			element = ""
		}
		if len(x.args) == 0 && element == "" {
			return "", errorAt(x.pos, CodeArgumentType, "empty list requires an expected List type")
		}
		for _, item := range x.args {
			itemType, err := c.expressionExpected(item, env, element)
			if err != nil {
				return "", err
			}
			if isResult(itemType) {
				return "", errorAt(item.pos, CodeUnhandledResult, "a Result cannot be stored in a list")
			}
			if itemType == errorType && item.binding != nil && item.binding.errorFamily != "" && item.binding.errorFamily != "Error" {
				return "", errorAt(item.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			if element == "" {
				element = itemType
			} else if itemType != element {
				return "", errorAt(item.pos, CodeArgumentType, "list element has type %s; expected %s", itemType, element)
			}
		}
		typ = valueType("List<" + string(element) + ">")
	case "index":
		receiver, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		readsConstant(x.left)
		if receiver == bytesType {
			if len(x.args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "Bytes indexing requires one index")
			}
			index, err := c.expressionExpected(x.args[0], env, intType)
			if err != nil {
				return "", err
			}
			if index != intType {
				return "", errorAt(x.args[0].pos, CodeArgumentType, "index must have type Int")
			}
			if x.checkedIndex {
				typ = intResultType
			} else {
				typ = intType
			}
			break
		}
		mapKey, mapValue, isMap := mapTypes(receiver)
		if isMap {
			if len(x.args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "Map indexing requires one key")
			}
			key, err := c.expressionExpected(x.args[0], env, mapKey)
			if err != nil {
				return "", err
			}
			if key != mapKey {
				return "", errorAt(x.args[0].pos, CodeArgumentType, "map key requires %s, found %s", mapKey, key)
			}
			typ = valueType("Option<" + string(mapValue) + ">")
			break
		}
		kind, element, ok := collectionInner(receiver)
		if !ok {
			return "", errorAt(x.pos, CodeArgumentType, "indexing requires a List, Array, or Map")
		}
		if kind == "List" && len(x.args) != 1 {
			return "", errorAt(x.pos, CodeArgumentCount, "List indexing requires one index")
		}
		for _, arg := range x.args {
			index, err := c.expressionExpected(arg, env, intType)
			if err != nil {
				return "", err
			}
			if index != intType {
				return "", errorAt(arg.pos, CodeArgumentType, "index must have type Int")
			}
		}
		if x.checkedIndex {
			typ = valueType("Result<" + string(element) + ", Error>")
		} else {
			typ = element
		}
	case "slice":
		receiver, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		readsConstant(x.left)
		if receiver != bytesType {
			kind, _, ok := collectionInner(receiver)
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "slicing requires a List or Bytes")
			}
		}
		for _, arg := range x.args {
			if arg == nil {
				continue
			}
			bound, err := c.expressionExpected(arg, env, intType)
			if err != nil {
				return "", err
			}
			if bound != intType {
				return "", errorAt(arg.pos, CodeArgumentType, "slice bound must have type Int")
			}
		}
		typ = receiver
	case "field":
		base, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		typ = base
		// The postfix field chain resolves exactly like the dotted-name path:
		// each part walks one record field, checked in declaration order.
		for _, part := range strings.Split(x.text, ".") {
			index, fieldType, names, ok := c.lookupField(typ, part)
			if !ok {
				return "", unknownFieldError(x.pos, typ, part, names)
			}
			x.fields = append(x.fields, index)
			typ = fieldType
		}
	case "record-with":
		receiver, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		_, inline := inlineRecordFields(receiver)
		record := c.types.all[string(receiver)]
		if !inline && (record == nil || record.choice || record.alias) {
			return "", withOnNonRecord(x.left.pos, string(receiver))
		}
		x.argFields = make([]int, 0, len(x.args))
		for i, arg := range x.args {
			name := x.argNames[i]
			index, fieldType, names, ok := c.lookupField(receiver, name)
			if !ok {
				return "", unknownFieldError(x.argNamePos[i], receiver, name, names)
			}
			valueType, err := c.expressionExpected(arg, env, fieldType)
			if err != nil {
				return "", err
			}
			if valueType != fieldType {
				return "", withFieldType(arg, name, fieldType, valueType)
			}
			x.argFields = append(x.argFields, index)
		}
		x.typ = receiver
		typ = receiver
	case "index-write":
		x.left.checkedIndex = true
		indexed, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		if err := constantChange(x.left.left); err != nil {
			return "", err
		}
		if x.left.left.typ == bytesType {
			return "", withHint(errorAt(x.left.pos, CodeArgumentType, "Bytes is immutable and cannot be assigned by index"), "build a new Bytes with bytes.concat or bytes.slice")
		}
		inner, _ := resultInner(indexed)
		_, mapValue, isMap := mapTypes(x.left.left.typ)
		if isMap {
			inner = mapValue
		}
		oldReads := c.valueReads
		c.valueReads = true // an assignment right side is read, a name's too
		valueType, err := c.expressionExpected(x.right, env, inner)
		c.valueReads = oldReads
		if err != nil {
			return "", err
		}
		if valueType != inner {
			return "", errorAt(x.right.pos, CodeArgumentType, "list write requires %s, found %s", inner, valueType)
		}
		if valueType == errorType && x.right.binding != nil && x.right.binding.errorFamily != "" && x.right.binding.errorFamily != "Error" {
			return "", errorAt(x.right.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
		}
		typ = unitType
	case "inline-record":
		inlineType, err := c.checkInlineRecordLiteral(x, env)
		if err != nil {
			return "", err
		}
		typ = inlineType
	case "int":
		typ = intType
	case "bool":
		typ = boolType
	case "string":
		typ = stringType
	case "name":
		if choice, module := c.privateVariant(x.text); choice != nil {
			return "", errorAt(x.pos, CodePrivateUse, "%q is private to module %q", choice.name, module.name)
		}
		if choice, variant := c.resolveVariant(x.text); choice != nil {
			if len(choice.variants[variant].fields) != 0 {
				return "", errorAt(x.pos, CodeArgumentCount, "%s requires payload arguments", x.text)
			}
			x.record, x.variant = choice, variant
			typ = valueType(choice.id())
			if choice.typeParam != "" {
				x.typeArg = choiceTypeArg(choice, c.expected)
				if x.typeArg == "" {
					return "", errorAt(x.pos, CodeArgumentType, "%s requires an expected %s type", x.text, choice.name)
				}
				typ = valueType(choice.id() + "<" + string(x.typeArg) + ">")
			}
			break
		}
		x.binding = env.find(x.text)
		if x.binding == nil {
			parts := strings.Split(x.text, ".")
			if len(parts) > 1 {
				x.binding = env.find(parts[0])
				if x.binding != nil {
					typ := x.binding.typ
					for _, part := range parts[1:] {
						index, fieldType, names, ok := c.lookupField(typ, part)
						if !ok {
							return "", c.hiddenWordHint(unknownFieldError(x.pos, typ, part, names), x.text)
						}
						x.fields = append(x.fields, index)
						typ = fieldType
					}
					x.typ = typ
					return typ, nil
				}
			}
		}
		if x.binding == nil {
			if cd, fields, priv := c.resolveConst(x.text); cd != nil {
				if priv != nil {
					return "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", cd.name, priv.name), fmt.Sprintf("remove the leading underscore in %s to export it", priv.path))
				}
				typ := cd.typ
				x.constDecl = cd
				x.fields = nil
				for _, part := range fields {
					index, fieldType, names, ok := c.lookupField(typ, part)
					if !ok {
						return "", unknownFieldError(x.pos, typ, part, names)
					}
					x.fields = append(x.fields, index)
					typ = fieldType
				}
				x.typ = typ
				return typ, nil
			}
		}
		if x.binding == nil {
			hint := c.unknownNameHint(x.text, env.names())
			return "", withSpan(withHint(errorAt(x.pos, CodeUnknownName, "unknown name %q", x.text), hint), x)
		}
		typ = x.binding.typ
	case "call":
		env, err := c.called(x, env)
		if err != nil {
			return "", err
		}
		if err := c.normalizeCall(x, func(name string) bool {
			b := env.find(name)
			if b == nil {
				return false
			}
			_, _, ok := functionTypeParts(b.typ)
			return ok
		}); err != nil {
			return "", err
		}
		if typ, handled, err := c.checkFunctionCall(x, env); handled {
			return typ, err
		}
		if typ, handled, err := c.checkBuiltinPartial(x, env); handled {
			return typ, err
		}
		if len(x.argNames) != 0 {
			if err := c.prepareNamedRecordArguments(x); err != nil {
				return "", err
			}
		}
		var params []valueType
		if w, _ := c.resolveWord(x.text); w != nil {
			for _, param := range w.params {
				params = append(params, param.typ)
			}
		}
		if choice, variant := c.resolveVariant(x.text); choice != nil {
			for _, field := range choice.variants[variant].fields {
				params = append(params, field.typ)
			}
		}
		if record := c.types.visible[x.text]; record != nil {
			if len(x.argNames) != 0 {
				for _, index := range x.argFields {
					params = append(params, record.fields[index].typ)
				}
			} else {
				for _, field := range record.fields {
					params = append(params, field.typ)
				}
			}
		}
		if x.text == "ok" {
			if inner, ok := resultInner(c.wordResult); ok {
				params = []valueType{inner}
			}
		}
		genericChoice, genericVariant := c.resolveVariant(x.text)
		if genericChoice != nil && genericChoice.typeParam != "" {
			x.typeArg = choiceTypeArg(genericChoice, c.expected)
		}
		args := make([]valueType, len(x.args))
		for i, arg := range x.args {
			expected := valueType("")
			if i < len(params) {
				expected = params[i]
			}
			if genericChoice != nil && genericChoice.typeParam != "" && i < len(genericChoice.variants[genericVariant].fields) {
				pattern := genericChoice.variants[genericVariant].fields[i].typ
				if x.typeArg != "" {
					expected = substituteType(pattern, genericChoice.typeParam, x.typeArg)
				} else if typeContainsParam(pattern, genericChoice.typeParam) {
					expected = ""
				}
			}
			if (x.text == "json.decode" || x.text == "xml.decode") && i == 1 {
				expected = c.expected
				if inner, ok := resultInner(expected); ok {
					expected = inner
				}
			}
			if x.text == "console.options" && i == 0 {
				expected = listOfStrings
			}
			if (x.text == "set.add" || x.text == "set.contains" || x.text == "set.remove") && i == 1 && len(args) > 0 {
				if elem, ok := setTypes(args[0]); ok {
					expected = elem
				}
			}
			if (x.text == "map.put" || x.text == "map.get" || x.text == "map.contains" || x.text == "map.remove") && i > 0 && len(args) > 0 {
				key, val, ok := mapTypes(args[0])
				if ok {
					if i == 1 {
						expected = key
					} else if i == 2 {
						expected = val
					}
				}
			}
			if x.text == "json.at" && i == 1 {
				expected = "List<String>"
			}
			if x.text == "map.merge" && i == 1 && len(args) > 0 {
				if _, _, ok := mapTypes(args[0]); ok {
					expected = args[0]
				}
			}
			if x.text == "map.merge" && i == 0 && len(x.args) > 1 && x.args[1].kind == "name" {
				if b := env.find(x.args[1].text); b != nil {
					if _, _, ok := mapTypes(b.typ); ok {
						expected = b.typ
					}
				}
			}
			if (x.text == "array.new" && i == 0) || (x.text == "array.resize" && i == 1) {
				expected = "List<Int>"
			}
			if x.text == "array.resize" && i == 2 && len(args) > 0 {
				_, expected, _ = collectionInner(args[0])
			}
			if x.text == "array.new" && i == 1 {
				kind, inner, ok := collectionInner(c.expected)
				if ok && kind == "Array" {
					expected = inner
				}
			}
			if x.text == "list.append" && i == 1 && len(args) > 0 {
				_, expected, _ = collectionInner(args[0])
			}
			if x.text == "list.insert" && i == 2 && len(args) > 0 {
				_, expected, _ = collectionInner(args[0])
			}
			if (x.text == "list.filter" || x.text == "list.find" || x.text == "list.any" || x.text == "list.all") && i == 1 && len(args) > 0 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{inner}, boolType)
				}
			}
			if x.text == "list.concat" && i == 0 {
				if kind, _, ok := collectionInner(c.expected); ok && kind == "List" {
					expected = valueType("List<" + string(c.expected) + ">")
				}
			}
			if x.text == "list.append-all" && i == 1 && len(args) > 0 {
				expected = args[0]
			}
			if x.text == "list.sort-with" && i == 1 && len(args) > 0 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{inner, inner}, intType)
				}
			}
			if x.text == "array.select" && i == 1 && len(args) > 0 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{valueType("List<" + string(inner) + ">")}, boolType)
				}
			}
			if x.text == "list.fold" && i == 2 && len(args) > 1 {
				if _, inner, ok := collectionInner(args[0]); ok {
					expected = functionType([]valueType{args[1], inner}, args[1])
				}
			}
			if x.text == "text.join" && i == 0 {
				expected = "List<String>"
			}
			if x.text == "text.from-code-points" && i == 0 {
				expected = "List<Int>"
			}
			if x.text == "file.write-bytes" && i == 0 {
				expected = bytesType
			}
			if (x.text == "net.respond" || x.text == "net.respond-stream") && i == 3 {
				expected = netHeadersType // {} needs the header-map type
			}
			if x.text == "error.new" && i == 2 || x.text == "error.wrap" && i == 3 {
				expected = errorDetailsType
			}
			if x.text == "bytes.from-list" && i == 0 {
				expected = "List<Int>"
			}
			if x.text == "bytes.concat" && i == 0 {
				expected = "List<Bytes>"
			}
			if (x.text == "check.equal" || x.text == "check.not-equal") && len(x.args) >= 2 {
				if i == 0 && needsExpectedType(arg) && !needsExpectedType(x.args[1]) {
					t1, err := c.expressionExpected(x.args[1], env, "")
					if err != nil {
						return "", err
					}
					args[1] = t1
					expected = t1
				} else if i == 1 && args[1] != "" {
					continue
				} else if i == 1 && args[0] != "" {
					expected = args[0]
				}
			}
			if arg.kind == "default" {
				typ := arg.typ
				if typ == "" {
					typ = expected
				}
				if typ == "" && i < len(params) {
					typ = params[i]
				}
				if typ == "" {
					if x.word != nil && i < len(x.word.params) {
						typ = x.word.params[i].typ
					} else if record := c.types.visible[x.text]; record != nil && i < len(record.fields) {
						typ = record.fields[i].typ
					}
				}
				arg.typ = typ
				args[i] = typ
				continue
			}
			var err error
			args[i], err = c.expressionExpected(arg, env, expected)
			if err != nil {
				return "", err
			}
			if genericChoice != nil && genericChoice.typeParam != "" && i < len(genericChoice.variants[genericVariant].fields) {
				if !inferTypeArgument(genericChoice.variants[genericVariant].fields[i].typ, args[i], genericChoice.typeParam, &x.typeArg) {
					return "", errorAt(arg.pos, CodeArgumentType, "inconsistent choice payload type")
				}
			}
		}
		return c.call(x, args, env)
	case "match":
		matchReads := c.valueReads
		armResult := valueType("")
		subject, err := c.expressionExpected(x.left, env, "")
		if err != nil {
			return "", err
		}
		baseType, typeArgs, applied := typeApplication(subject)
		lookup := string(subject)
		if applied {
			lookup = baseType
		}
		choice := c.types.all[lookup]
		mode := ""
		switch {
		case subject == stringType:
			mode = "text"
		case subject == intType:
			mode = "number"
		case subject == boolType:
			mode = "bool"
		case choice != nil && choice.choice:
			mode = "choice"
		default:
			return "", errorAt(x.pos, CodeArgumentType, "match requires a choice, String, Int, or Bool value")
		}
		covered := make([]matchPattern, 0, 4)
		hasDefault := false
		branchType := valueType("")
		passArm := false
		for i := range x.arms {
			arm := &x.arms[i]
			scope := newScope(env)
			arm.variant = -1
			arm.bindings = nil
			for pi := range arm.patterns {
				pattern := &arm.patterns[pi]
				if pattern.kind == "wildcard" {
					if _, open := c.missingForm(subject, covered); !open || len(arm.patterns) > 1 || hasDefault || i != len(x.arms)-1 {
						return "", withHint(errorAt(pattern.pos, CodeArgumentType, "default case must be last and reachable"), "remove the default case")
					}
					hasDefault = true
					continue
				}
				if err := c.checkPattern(pattern, subject, typeArgs, scope, len(arm.patterns) > 1, arm); err != nil {
					return "", err
				}
				if !c.adds([]valueType{subject}, coveredRows(covered), []matchPattern{*pattern}) {
					if q := subsumingPattern(pattern, covered); q != nil && q.equal(pattern) {
						return "", errorAt(pattern.pos, CodeDuplicateName, "duplicate case %s", pattern.spelling())
					}
					return "", withHint(errorAt(pattern.pos, CodeArgumentType, "case can never be reached: the cases before it already match these values"), "remove this case, or move it up")
				}
				if pattern.variant >= 0 && arm.variant < 0 {
					arm.variant = pattern.variant
				}
				covered = append(covered, *pattern)
			}
			passArm = passArm || endsInPass(arm.body)
			previousExpected := c.blockExpected
			c.blockExpected = c.expected
			result, err := c.block(arm.body, scope, matchReads)
			c.blockExpected = previousExpected
			if err != nil {
				return "", err
			}
			if result == errorType && blockReturnsConcreteError(arm.body) {
				return "", errorAt(arm.pos, CodeArgumentType, "convert concrete errors with error.wrap before returning them from match")
			}
			if result != neverType && matchReads {
				if branchType == "" {
					branchType = result
				} else if branchType != result {
					hint := branchMismatchHint
					if result == unitType && endsInPass(arm.body) {
						hint = passHint(branchType)
					} else if branchType == unitType && passArm {
						hint = passHint(result)
					}
					return "", withHint(errorAt(arm.pos, CodeBranchType, "match case result types must match: %s and %s", branchType, result), hint)
				}
			}
			if result != neverType && isResult(result) {
				armResult = result
			}
		}
		if !hasDefault {
			switch mode {
			case "text":
				return "", errorAt(x.pos, CodeArgumentType, "match on String must have a default case")
			case "number":
				return "", errorAt(x.pos, CodeArgumentType, "match on Int must have a default case")
			case "bool":
				if form, ok := c.missingForm(subject, covered); ok {
					return "", errorAt(x.pos, CodeArgumentType, "match on Bool must have a default case: no case matches %s", form)
				}
			case "choice":
				if form, ok := c.missingForm(subject, covered); ok {
					return "", errorAt(x.pos, CodeArgumentType, "match must cover every variant or have a default case: no case matches %s", form)
				}
			}
		}
		if !matchReads {
			// An ordinary line: the arms' values drop, so they may end
			// with any type (#226). A bare Result still never drops
			// silently — hand its type to the enclosing guards.
			if armResult != "" {
				typ = armResult
			} else {
				typ = unitType
			}
			break
		}
		if branchType == "" {
			branchType = neverType
		}
		typ = branchType
	case "try":
		if c.inDefer > 0 {
			return "", withHint(errorAt(x.pos, CodeDeferResult, "try cannot escape a deferred call"),
				"handle the failure with catch inside the defer, or call a helper word returning Unit")
		}
		if x.left.kind == "index" {
			x.left.checkedIndex = true
		}
		if x.left.kind == "call" && isCheckedCollectionOperation(x.left.text) {
			x.left.checkedCollection = true
		}
		inner, err := c.expression(x.left, env)
		if err != nil {
			return "", err
		}
		unwrapped, ok := resultInner(inner)
		if !ok {
			return "", withSpan(tryInputError(x.pos, "try", inner), x)
		}
		if c.wordResult != "" && (!isResult(c.wordResult) || resultFamily(inner) != resultFamily(c.wordResult)) {
			return "", withSpan(errorAt(x.pos, CodeTryInput, "try propagates %s; enclosing word must return the same error type", resultFamily(inner)), x)
		}
		typ = unwrapped
	case "catch":
		if x.left.kind == "index" {
			x.left.checkedIndex = true
		}
		if x.left.kind == "call" && isCheckedCollectionOperation(x.left.text) {
			x.left.checkedCollection = true
		}
		result, err := c.expression(x.left, env)
		if err != nil {
			return "", err
		}
		inner, isOption := optionInner(result)
		if !isOption {
			var ok bool
			if inner, ok = resultInner(result); !ok {
				return "", withSpan(tryInputError(x.pos, "catch", result), x)
			}
		}
		handler := newScope(env)
		if x.text != "" {
			if isOption {
				return "", withHint(errorAt(x.pos, CodeTryInput, "an Option has no error to name, only nothing"),
					fmt.Sprintf("leave %s out; for a fallback on the same line write catch (%s)", x.text, x.text))
			}
			x.binding, err = c.define(handler, x.pos, x.namePos, x.text, errorType, false)
			if err != nil {
				return "", err
			}
			x.binding.errorFamily = resultFamily(result)
		}
		oldExpected := c.blockExpected
		c.blockExpected = inner
		// A handler for a Unit Result gives no value: its last line is an
		// ordinary line like the rest of its body.
		fallback, err := c.block(x.handler, handler, inner != unitType)
		c.blockExpected = oldExpected
		if err != nil {
			return "", err
		}
		if inner != unitType {
			if fallback == errorType && blockReturnsConcreteError(x.handler) {
				return "", errorAt(x.pos, CodeBranchType, "convert the concrete error explicitly with error.wrap before using it as Error")
			}
			if fallback != inner && fallback != neverType {
				err := errorAt(x.pos, CodeBranchType, "catch fallback must have type %s, found %s", inner, fallback)
				if fallback == unitType && endsInPass(x.handler) {
					return "", withHint(err, passHint(inner))
				}
				return "", err
			}
		}
		typ = inner
	case "unary":
		inner, err := c.expression(x.left, env)
		if err != nil {
			return "", err
		}
		typ = intType
		if x.text == "not" {
			typ = boolType
		}
		if inner != typ {
			return "", valueError(x.pos, x, CodeUnaryType, fmt.Sprintf("operator %q requires type %s, found %s", x.text, typ, inner), tryHint(inner), x.left)
		}
	case "binary":
		var left, right valueType
		var err error
		if x.text == "==" || x.text == "!=" {
			left, right, err = equalityOperands(x, func(operand *expression, expected valueType) (valueType, error) {
				if expected == "" {
					return c.expression(operand, env)
				}
				return c.expressionExpected(operand, env, expected)
			})
		} else if left, err = c.expression(x.left, env); err == nil {
			right, err = c.expression(x.right, env)
		}
		if err != nil {
			return "", err
		}
		// The string-context Int exception: "+" concatenates when exactly one
		// operand is Int and the other is String; Int + Int stays numeric.
		mixedConcat := x.text == "+" && left != right && (left == intType || left == stringType) && (right == intType || right == stringType)
		if err := textValueError(x, left, right); err != nil {
			return "", err
		}
		if left != right && !mixedConcat {
			// Narrate the result-typed operand first: it is the surprising one.
			nLeft, nRight := x.left, x.right
			if isResult(right) && !isResult(left) {
				nLeft, nRight = x.right, x.left
			}
			return "", valueError(x.pos, x, CodeOperandTypes, fmt.Sprintf("operator %q has incompatible operand types %s and %s", x.text, left, right), operandHint(x, left, right), nLeft, nRight)
		}
		typ = left
		if mixedConcat {
			typ = stringType
		}
		switch x.text {
		case "and", "or":
			if left != boolType {
				return "", valueError(x.pos, x, CodeBoolOperand, fmt.Sprintf("operator %q requires type Bool", x.text), tryHint(left), x.left, x.right)
			}
		case "==", "!=":
			if err := c.checkEqualityType(x, left); err != nil {
				return "", err
			}
			readsConstant(x.left)
			readsConstant(x.right)
			typ = boolType
		case "<", "<=", ">", ">=":
			if left != intType {
				return "", valueError(x.pos, x, CodeOrderingType, "ordering requires type Int", tryHint(left), x.left, x.right)
			}
			typ = boolType
		case "+":
			if left != intType && left != stringType {
				hint := tryHint(left)
				if hint == "" && strings.HasPrefix(string(left), "List<") {
					hint = "lists are joined with list.concat([a, b])"
				}
				return "", valueError(x.pos, x, CodeAdditionType, "addition requires type Int or String", hint, x.left, x.right)
			}
		default:
			if left != intType {
				return "", valueError(x.pos, x, CodeArithmeticType, "arithmetic requires type Int", tryHint(left), x.left, x.right)
			}
		}
	default:
		return "", errorAt(x.pos, CodeUnsupportedCode, "unsupported expression %q", x.kind)
	}
	x.typ = typ
	return typ, nil
}

func (c *checker) checkCollect(x *expression, env *scope) (valueType, error) {
	element := valueType("")
	if kind, inner, ok := collectionInner(c.expected); ok && kind == "List" {
		element = inner
	}
	c.inCollect++
	err := c.checkCollectEntries(x.entries, env, &element)
	c.inCollect--
	if err != nil {
		return "", err
	}
	if element == "" {
		return "", errorAt(x.pos, CodeArgumentType, "collect requires an expected List type")
	}
	return valueType("List<" + string(element) + ">"), nil
}

func (c *checker) checkCollectEntries(entries []*collectEntry, env *scope, element *valueType) error {
	for _, e := range entries {
		switch e.kind {
		case "expression":
			expected := *element
			typ, err := c.expressionExpected(e.expr, env, expected)
			if err != nil {
				return err
			}
			if isResult(typ) {
				return errorAt(e.expr.pos, CodeUnhandledResult, "a Result cannot be an entry in collect")
			}
			if typ == neverType {
				continue
			}
			if typ == errorType && e.expr.binding != nil && e.expr.binding.errorFamily != "" && e.expr.binding.errorFamily != "Error" {
				return errorAt(e.expr.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			if *element == "" {
				*element = typ
			} else if typ != *element {
				return errorAt(e.expr.pos, CodeArgumentType, "collect entry has type %s; expected %s", typ, *element)
			}
		case "splice":
			expected := valueType("")
			if *element != "" && needsExpectedType(e.expr) {
				expected = valueType("List<" + string(*element) + ">")
			}
			typ, err := c.expressionExpected(e.expr, env, expected)
			if err != nil {
				return err
			}
			if isResult(typ) {
				return errorAt(e.expr.pos, CodeUnhandledResult, "a Result cannot be an entry in collect")
			}
			if typ == neverType {
				continue
			}
			readsConstant(e.expr)
			kind, inner, ok := collectionInner(typ)
			if !ok || kind != "List" {
				if *element != "" {
					return errorAt(e.expr.pos, CodeArgumentType, "collect splice requires List<%s>, found %s", *element, typ)
				}
				return errorAt(e.expr.pos, CodeArgumentType, "collect splice requires a List, found %s", typ)
			}
			if *element == "" {
				*element = inner
			} else if inner != *element {
				return errorAt(e.expr.pos, CodeArgumentType, "collect splice has element type %s; expected %s", inner, *element)
			}
		case "if":
			holds := newScope(env)
			c.names = holds
			cond, err := c.expressionExpected(e.expr, holds, "")
			c.names = nil
			if err != nil {
				return err
			}
			if cond != boolType {
				err := withHint(errorAt(e.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", cond), narrate(e.expr))), tryHint(cond))
				return withSpan(err, e.expr)
			}
			if err := c.checkCollectEntries(e.body, newScope(holds), element); err != nil {
				return err
			}
			if len(e.otherwise) > 0 {
				if err := c.checkCollectEntries(e.otherwise, newScope(env), element); err != nil {
					return err
				}
			}
		case "for":
			source, err := c.expressionExpected(e.expr, env, "")
			if err != nil {
				return err
			}
			if e.rangeEnd != nil {
				end, err := c.expressionExpected(e.rangeEnd, env, "")
				if err != nil {
					return err
				}
				step := intType
				if e.rangeStep != nil {
					step, err = c.expressionExpected(e.rangeStep, env, "")
					if err != nil {
						return err
					}
					if literalZeroRangeStep(e.rangeStep) {
						return rangeStepError(e.rangeStep)
					}
				}
				if source != intType || end != intType || step != intType {
					return errorAt(e.pos, CodeRangeType, "range bounds and step must have type Int")
				}
				innerScope := newScope(env)
				e.binding, err = c.define(innerScope, e.pos, e.namePos, e.name, intType, false)
				if err != nil {
					return err
				}
				if err := c.checkCollectEntries(e.body, innerScope, element); err != nil {
					return err
				}
				continue
			}
			readsConstant(e.expr)
			kind, inner, ok := collectionInner(source)
			mapKey, mapValue, isMap := mapTypes(source)
			if isMap {
				kind, inner, ok = "Map", mapValue, true
			}
			if !ok {
				return errorAt(e.pos, CodeRangeType, "collection loop requires a List, Array, or Map")
			}
			innerScope := newScope(env)
			first := inner
			if e.secondName != "" {
				switch kind {
				case "List":
					first = intType
				case "Map":
					first = mapKey
				default:
					first = "List<Int>"
				}
			}
			e.binding, err = c.define(innerScope, e.pos, e.namePos, e.name, first, false)
			if err != nil {
				return err
			}
			if e.secondName != "" {
				e.secondBinding, err = c.define(innerScope, e.pos, e.secondNamePos, e.secondName, inner, false)
				if err != nil {
					return err
				}
			}
			if err := c.checkCollectEntries(e.body, innerScope, element); err != nil {
				return err
			}
		default:
			return errorAt(e.pos, CodeUnsupportedCode, "unsupported collect entry %q", e.kind)
		}
	}
	return nil
}

// literalZeroRangeStep reports a step written as the literal 0 (or -0):
// it fails at check time, before anything runs. Any other zero step is a
// runtime range-step diagnostic.
func literalZeroRangeStep(x *expression) bool {
	if x == nil {
		return false
	}
	switch x.kind {
	case "int":
		return zhexrt.Cmp(x.number, zhexrt.I64(0)) == 0
	case "unary":
		return x.text == "-" && literalZeroRangeStep(x.left)
	}
	return false
}

func rangeStepError(step *expression) error {
	return withHint(withSpan(errorAt(step.pos, CodeRangeStep, "range step must not be 0"), step),
		"give range a non-zero step, such as range(0, 3, 1) or range(3, 0, -1)")
}

// call types a call of a word or built-in; env names the values in scope at
// the call, for the unknown-word hint.
func (c *checker) call(x *expression, args []valueType, env *scope) (valueType, error) {
	var params []valueType
	var result valueType
	if choice, module := c.privateVariant(x.text); choice != nil {
		return "", errorAt(x.pos, CodePrivateUse, "%q is private to module %q", choice.name, module.name)
	}
	if record, module := c.privateRecord(x.text); record != nil {
		return "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", record.name, module.name), fmt.Sprintf("remove the leading underscore in %s to export it", module.path))
	}
	if choice, index := c.resolveVariant(x.text); choice != nil {
		fields := choice.variants[index].fields
		if len(fields) == 0 {
			return "", errorAt(x.pos, CodeArgumentCount, "nullary variant %s is a value, not a call", x.text)
		}
		x.record, x.variant = choice, index
		result = valueType(choice.id())
		if choice.typeParam != "" {
			if x.typeArg == "" {
				return "", errorAt(x.pos, CodeArgumentType, "cannot infer type argument for %s", x.text)
			}
			if containsResultType(x.typeArg) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be stored in a choice")
			}
			result = valueType(choice.id() + "<" + string(x.typeArg) + ">")
		}
		for i, field := range fields {
			if choice.typeParam != "" {
				field.typ = substituteType(field.typ, choice.typeParam, x.typeArg)
			}
			params = append(params, field.typ)
			if i < len(x.args) && field.typ == errorType && x.args[i].binding != nil && x.args[i].binding.errorFamily != "" && x.args[i].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
		}
	} else if record := c.types.visible[x.text]; record != nil {
		if record.alias {
			return "", errorAt(x.pos, CodeArgumentType, "type alias %s is not a constructor", x.text)
		}
		if record.choice {
			return "", errorAt(x.pos, CodeArgumentType, "construct a variant of %s", x.text)
		}
		for i, arg := range x.args {
			field := i
			if len(x.argNames) != 0 {
				field = x.argFields[i]
			}
			if field < len(record.fields) && record.fields[field].typ == errorType && arg.binding != nil && arg.binding.errorFamily != "" && arg.binding.errorFamily != "Error" {
				return "", errorAt(arg.pos, CodeArgumentType, "convert %s explicitly with error.wrap before storing it as Error", arg.binding.errorFamily)
			}
		}
		x.record = record
		result = valueType(record.id())
		if len(x.argNames) != 0 {
			for _, index := range x.argFields {
				params = append(params, record.fields[index].typ)
			}
		} else {
			for _, field := range record.fields {
				params = append(params, field.typ)
			}
		}
	} else if w, m := c.resolveWord(x.text); w != nil {
		if m != nil {
			return "", withHint(withSpan(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", w.name, m.name), x),
				fmt.Sprintf("remove the leading underscore in %s to export it", m.path))
		}
		x.word = w
		result = w.result
		for _, p := range w.params {
			params = append(params, p.typ)
		}
	} else {
		switch x.text {
		case "json.field":
			params = []valueType{jsonType, stringType}
			result = valueType("Option<Json>")
		case "json.at":
			params = []valueType{jsonType, "List<String>"}
			result = valueType("Option<Json>")
		case "json.text", "json.int", "json.bool", "json.list", "json.object":
			params = []valueType{jsonType, stringType}
			result = jsonFieldWords[x.text].result
		case "json.parse":
			params = []valueType{stringType}
			result = valueType("Result<Json, Error>")
		case "json.decode", "json.encode", "xml.decode":
			count := 1
			if x.text != "json.encode" {
				count = 2
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			target := args[0]
			if count == 2 {
				label := "JSON"
				if x.text == "xml.decode" {
					label = "XML"
				}
				if args[0] != stringType {
					return "", errorAt(x.pos, CodeArgumentType, "%s requires %s text as its first argument", x.text, label)
				}
				target = args[1]
			}
			if x.text == "json.encode" && target == jsonType {
				params = args
				result = valueType("Result<String, Error>")
				break
			}
			schema, err := c.makeJSONSchema(target, map[valueType]bool{}, x.text != "json.encode")
			if err != nil {
				return "", withSpan(errorAt(x.pos, CodeArgumentType, "%s does not support type %s", x.text, target), x)
			}
			x.jsonSchema = schema
			params = args
			if x.text != "json.encode" {
				result = valueType("Result<" + string(target) + ", Error>")
			} else {
				result = valueType("Result<String, Error>")
			}
		case "map.length", "map.contains", "map.get", "map.remove", "map.put", "map.merge", "map.keys", "map.values":
			count := 1
			if x.text == "map.contains" || x.text == "map.remove" || x.text == "map.merge" {
				count = 2
			}
			if x.text == "map.put" || x.text == "map.get" {
				count = 3
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			key, element, ok := mapTypes(args[0])
			if !ok {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a Map", x.text)
			}
			switch x.text {
			case "map.length":
				result = intType
			case "map.contains":
				if args[1] != key {
					return "", errorAt(x.pos, CodeArgumentType, "map.contains key requires %s", key)
				}
				result = boolType
			case "map.get":
				if args[1] != key {
					return "", errorAt(x.pos, CodeArgumentType, "map.get key requires %s", key)
				}
				if args[2] != element {
					return "", errorAt(x.pos, CodeArgumentType, "map.get requires a matching key and fallback")
				}
				result = element
			case "map.remove":
				if args[1] != key {
					return "", errorAt(x.pos, CodeArgumentType, "map.remove key requires %s", key)
				}
				result = args[0]
			case "map.put":
				if args[1] != key || args[2] != element {
					return "", errorAt(x.pos, CodeArgumentType, "map.put requires a matching key and value")
				}
				if element == errorType && x.args[2].binding != nil && x.args[2].binding.errorFamily != "" && x.args[2].binding.errorFamily != "Error" {
					return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
				}
				result = args[0]
			case "map.merge":
				if args[1] != args[0] {
					return "", errorAt(x.pos, CodeArgumentType, "map.merge requires matching maps")
				}
				result = args[0]
			case "map.keys":
				result = valueType("List<" + string(key) + ">")
			case "map.values":
				result = valueType("List<" + string(element) + ">")
			}
			params = args
		case "set.new", "set.add", "set.remove", "set.contains", "set.length", "set.values":
			if x.text == "set.new" {
				if len(args) != 0 {
					return "", errorAt(x.pos, CodeArgumentCount, "set.new requires 0 arguments")
				}
				_, ok := setTypes(c.expected)
				if !ok {
					return "", errorAt(x.pos, CodeArgumentType, "set.new requires an expected Set type")
				}
				result = c.expected
				params = nil
				break
			}
			count := 1
			if x.text == "set.add" || x.text == "set.remove" || x.text == "set.contains" {
				count = 2
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			elem, ok := setTypes(args[0])
			if !ok {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a Set", x.text)
			}
			if (x.text == "set.add" || x.text == "set.remove" || x.text == "set.contains") && args[1] != elem {
				return "", errorAt(x.pos, CodeArgumentType, "%s item requires %s", x.text, elem)
			}
			params = args
			switch x.text {
			case "set.add", "set.remove":
				result = args[0]
			case "set.contains":
				result = boolType
			case "set.length":
				result = intType
			case "set.values":
				result = valueType("List<" + string(elem) + ">")
			}
		case "date.new", "time.new":
			params = []valueType{intType, intType, intType}
			result = dateType
			if x.text == "time.new" {
				result = timeType
			}
		case "date.parse", "time.parse", "duration.parse":
			params = []valueType{stringType}
			result = "Result<Date, Error>"
			if x.text == "time.parse" {
				result = "Result<Time, Error>"
			}
			if x.text == "duration.parse" {
				result = "Result<Duration, Error>"
			}
		case "date.to-string", "time.to-string", "duration.to-string":
			params, result = []valueType{dateType}, stringType
			if x.text == "time.to-string" {
				params[0] = timeType
			}
			if x.text == "duration.to-string" {
				params[0] = durationType
			}
		case "date.add-days":
			params, result = []valueType{dateType, intType}, dateType
		case "date.today":
			params, result = []valueType{timezoneType}, dateType
		case "duration.new", "duration.from-milliseconds":
			params, result = []valueType{intType}, durationType
		case "duration.between":
			params, result = []valueType{instantType, instantType}, durationType
		case "duration.to-milliseconds":
			params, result = []valueType{durationType}, intType
		case "duration.sleep":
			params, result = []valueType{durationType}, valueTypeResultUnitError
		case "instant.now":
			params, result = nil, instantType
		case "instant.parse":
			params, result = []valueType{stringType}, "Result<Instant, Error>"
		case "timezone.load":
			params, result = []valueType{stringType}, "Result<TimeZone, Error>"
		case "timezone.system":
			params, result = nil, "Result<TimeZone, Error>"
		case "instant.to-string":
			params, result = []valueType{instantType}, stringType
		case "instant.add-duration":
			params, result = []valueType{instantType, durationType}, instantType
		case "timezone.name":
			params, result = []valueType{timezoneType}, stringType
		case "zoned.new":
			params, result = []valueType{dateType, timeType, timezoneType}, zonedType
		case "zoned.to-string":
			params, result = []valueType{zonedType}, stringType
		case "zoned.instant":
			params, result = []valueType{zonedType}, instantType
		case "zoned.in-zone":
			params, result = []valueType{zonedType, timezoneType}, zonedType
		case "zoned.add-days":
			params, result = []valueType{zonedType, intType}, zonedType
		case "zoned.add-duration":
			params, result = []valueType{zonedType, durationType}, zonedType
		case "array.new", "array.resize", "array.shape", "array.rank", "array.length":
			count := 1
			if x.text == "array.new" {
				count = 2
			}
			if x.text == "array.resize" {
				count = 3
			}
			if len(args) != count {
				return "", argumentCountError(x, count, count, len(args), false)
			}
			if x.text == "array.new" {
				if args[0] != "List<Int>" || isResult(args[1]) {
					return "", errorAt(x.pos, CodeArgumentType, "array.new requires dimensions and a value")
				}
				if args[1] == errorType && x.args[1].binding != nil && x.args[1].binding.errorFamily != "" && x.args[1].binding.errorFamily != "Error" {
					return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
				}
				result = valueType("Result<Array<" + string(args[1]) + ">, Error>")
			} else {
				kind, inner, ok := collectionInner(args[0])
				if !ok || kind != "Array" {
					return "", errorAt(x.pos, CodeArgumentType, "%s requires an Array", x.text)
				}
				switch x.text {
				case "array.resize":
					if args[1] != "List<Int>" || args[2] != inner {
						return "", errorAt(x.pos, CodeArgumentType, "array.resize requires dimensions and matching fill")
					}
					if args[2] == errorType && x.args[2].binding != nil && x.args[2].binding.errorFamily != "" && x.args[2].binding.errorFamily != "Error" {
						return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
					}
					result = valueType("Result<" + string(args[0]) + ", Error>")
				case "array.shape":
					result = "List<Int>"
				default:
					result = intType
				}
			}
			params = args
		case "array.select":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "array.select requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "Array" {
				return "", errorAt(x.pos, CodeArgumentType, "array.select requires an Array")
			}
			predicate := functionType([]valueType{valueType("List<" + string(inner) + ">")}, boolType)
			params, result = []valueType{args[0], predicate}, args[0]
		case "list.new":
			kind, _, ok := collectionInner(c.expected)
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.new requires an expected List type")
			}
			result = c.expected
		case "list.append":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.append requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || args[1] != inner {
				return "", errorAt(x.pos, CodeArgumentType, "list.append requires a List and a matching element")
			}
			if args[1] == errorType && x.args[1].binding != nil && x.args[1].binding.errorFamily != "" && x.args[1].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.length":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.length requires 1 argument, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.length requires a List")
			}
			params, result = args, intType
		case "list.is-empty":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.is-empty requires 1 argument, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.is-empty requires a List")
			}
			params, result = args, boolType
		case "list.concat":
			if len(args) != 1 {
				return "", withHint(errorAt(x.pos, CodeArgumentCount, "list.concat requires 1 argument, found %d", len(args)),
					"list.concat takes one list of lists, as in list.concat([a, b])")
			}
			kind, outer, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", withHint(errorAt(x.pos, CodeArgumentType, "list.concat requires a List of Lists"),
					"list.concat takes one list of lists, as in list.concat([a, b])")
			}
			innerKind, element, ok := collectionInner(outer)
			if !ok || innerKind != "List" {
				return "", withHint(errorAt(x.pos, CodeArgumentType, "list.concat requires a List of Lists"),
					"list.concat takes one list of lists, as in list.concat([a, b])")
			}
			params, result = args, valueType("Result<List<"+string(element)+">, Error>")
		case "list.append-all":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.append-all requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			kind2, inner2, ok2 := collectionInner(args[1])
			if !ok || kind != "List" || !ok2 || kind2 != "List" || inner != inner2 {
				return "", errorAt(x.pos, CodeArgumentType, "list.append-all requires two Lists with the same element type")
			}
			if inner == errorType && x.args[1].binding != nil && x.args[1].binding.errorFamily != "" && x.args[1].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.reverse":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.reverse requires 1 argument, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.reverse requires a List")
			}
			params, result = args, args[0]
		case "list.remove-at":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.remove-at requires 2 arguments, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" || args[1] != intType {
				return "", errorAt(x.pos, CodeArgumentType, "list.remove-at requires a List and an Int index")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.unique":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.unique requires 1 argument, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || (inner != intType && inner != stringType) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("list.unique requires a List<Int> or List<String>, found %s", args[0]), "test other element types with list.any and a predicate, or use a set", x.args[0])
			}
			params, result = args, args[0]
		case "list.map", "list.filter", "list.fold", "list.find", "list.any", "list.all":
			count := 2
			if x.text == "list.fold" {
				count = 3
			}
			if len(args) != count {
				return "", errorAt(x.pos, CodeArgumentCount, "%s requires %d arguments, found %d", x.text, count, len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a List", x.text)
			}
			switch x.text {
			case "list.map":
				// The transform's result U is unknown before checking, so it
				// gets no contextual function type; only its parameter is fixed.
				callbackArgs, callbackResult, callable := functionTypeParts(args[1])
				if !callable || len(callbackArgs) != 1 || callbackArgs[0] != inner {
					return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.map requires a transform from %s, found %s", inner, args[1]), "", x.args[1])
				}
				if isResult(callbackResult) {
					return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
				}
				params, result = args, valueType("List<"+string(callbackResult)+">")
			case "list.filter", "list.find", "list.any", "list.all":
				predicate := functionType([]valueType{inner}, boolType)
				params = []valueType{args[0], predicate}
				switch x.text {
				case "list.filter":
					result = args[0]
				case "list.find":
					result = valueType("Option<" + string(inner) + ">")
				default:
					result = boolType
				}
			default:
				if isResult(args[1]) {
					return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
				}
				params = []valueType{args[0], args[1], functionType([]valueType{args[1], inner}, args[1])}
				result = args[1]
			}
		case "list.map-indexed":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.map-indexed requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.map-indexed requires a List")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 2 || callbackArgs[0] != intType || callbackArgs[1] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.map-indexed requires a transform from (Int, %s), found %s", inner, args[1]), "", x.args[1])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			params, result = args, valueType("List<"+string(callbackResult)+">")
		case "list.zip-with":
			if len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.zip-with requires 3 arguments, found %d", len(args))
			}
			kindA, innerA, okA := collectionInner(args[0])
			kindB, innerB, okB := collectionInner(args[1])
			if !okA || kindA != "List" || !okB || kindB != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.zip-with requires two Lists and a combiner")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[2])
			if !callable || len(callbackArgs) != 2 || callbackArgs[0] != innerA || callbackArgs[1] != innerB {
				return "", valueError(x.pos, x.args[2], CodeArgumentType, fmt.Sprintf("argument 3 of list.zip-with requires a combiner from (%s, %s), found %s", innerA, innerB, args[2]), "", x.args[2])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			params, result = args, valueType("List<"+string(callbackResult)+">")
		case "list.try-map":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.try-map requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.try-map requires a List")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 1 || callbackArgs[0] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.try-map requires a transform from %s, found %s", inner, args[1]), "", x.args[1])
			}
			mapped, family, isRes := resultParts(callbackResult)
			if !isRes || family != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "list.try-map requires a transform returning Result<U, Error>, found %s", callbackResult)
			}
			params, result = args, valueType("Result<List<"+string(mapped)+">, Error>")
		case "list.contains":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.contains requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || (inner != intType && inner != stringType) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("list.contains requires a List<Int> or List<String>, found %s", args[0]), "test other element types with list.any and a predicate", x.args[0])
			}
			params, result = []valueType{args[0], inner}, boolType
		case "list.insert":
			if len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.insert requires 3 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || args[1] != intType || args[2] != inner {
				return "", errorAt(x.pos, CodeArgumentType, "list.insert requires a List, an Int index, and a matching element")
			}
			if args[2] == errorType && x.args[2].binding != nil && x.args[2].binding.errorFamily != "" && x.args[2].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			params, result = args, valueType("Result<"+string(args[0])+", Error>")
		case "list.first", "list.last":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "%s requires 1 argument, found %d", x.text, len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a List", x.text)
			}
			// plain reads of the ends; both stay checked collection
			// operations, so the plain call unwraps to the element and
			// try/catch select Result<element, Error>.
			params, result = args, valueType("Result<"+string(inner)+", Error>")
		case "list.slice":
			if len(args) != 2 && len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.slice requires 2 or 3 arguments, found %d", len(args))
			}
			kind, _, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.slice requires a List")
			}
			if args[1] != intType || (len(args) == 3 && args[2] != intType) {
				return "", errorAt(x.pos, CodeArgumentType, "list.slice bounds must have type Int")
			}
			params, result = args, args[0]
		case "list.sort":
			if len(args) != 1 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.sort requires 1 argument, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" || (inner != intType && inner != stringType) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("list.sort requires a List<Int> or List<String>, found %s", args[0]), "sort Int or String values, or rank other values with list.sort-by and a key", x.args[0])
			}
			params, result = args, args[0]
		case "list.sort-by":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.sort-by requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "%s requires a List", x.text)
			}
			// The key's result is open between Int and String before checking,
			// so it gets no contextual function type; only its parameter is fixed.
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 1 || callbackArgs[0] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("list.sort-by requires a key function, found %s", args[1]), "", x.args[1])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			if callbackResult != intType && callbackResult != stringType {
				return "", errorAt(x.pos, CodeArgumentType, "list.sort-by key must return Int or String, found %s", callbackResult)
			}
			params, result = args, args[0]
		case "list.sort-with":
			if len(args) != 2 {
				return "", errorAt(x.pos, CodeArgumentCount, "list.sort-with requires 2 arguments, found %d", len(args))
			}
			kind, inner, ok := collectionInner(args[0])
			if !ok || kind != "List" {
				return "", errorAt(x.pos, CodeArgumentType, "list.sort-with requires a List")
			}
			callbackArgs, callbackResult, callable := functionTypeParts(args[1])
			if !callable || len(callbackArgs) != 2 || callbackArgs[0] != inner || callbackArgs[1] != inner {
				return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("list.sort-with requires a comparator from (%s, %s), found %s", inner, inner, args[1]), "", x.args[1])
			}
			if isResult(callbackResult) {
				return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
			}
			if callbackResult != intType {
				return "", errorAt(x.pos, CodeArgumentType, "list.sort-with comparator must return Int, found %s", callbackResult)
			}
			params, result = args, args[0]
		case "fail":
			// fail(code, message) is return err(error.new(code, message)):
			// it leaves the enclosing word, so it cannot stand in a defer
			// or a collect, exactly as return cannot (#521).
			if c.inDefer > 0 {
				return "", withHint(errorAt(x.pos, CodeDeferLocation, "fail is not allowed inside a defer"),
					"let the deferred call finish normally")
			}
			if c.inCollect > 0 {
				return "", withHint(errorAt(x.pos, CodeExpectedExpression, "fail cannot leave a word from inside collect"),
					"handle the failure with a value here, or move the fail out of the collect block")
			}
			if c.inOneLineIf > 0 {
				return "", withHint(errorAt(x.pos, CodeIfLocation, "fail cannot leave a word from a one-line if value"),
					"write the block form to leave the word, or handle the failure with a value here")
			}
			params = []valueType{stringType, stringType}
			result = neverType
		case "ok":
			inner, ok := resultInner(c.wordResult)
			if !ok {
				return "", errorAt(x.pos, CodeWordResult, "ok requires a Result-returning word")
			}
			params = []valueType{inner}
			result = c.wordResult
			// ok() is success without a value, for Result<Unit, Error> only.
			if len(x.args) == 0 {
				if inner != unitType {
					name := ""
					if c.word != nil {
						name = c.word.name
					}
					return "", withHint(errorAt(x.pos, CodeArgumentCount, "ok() has no value; word %q returns %s", name, c.wordResult),
						fmt.Sprintf("pass the success value, as in ok(value) with a value of type %s", inner))
				}
				params = nil
			}
			if inner == errorType && len(x.args) == 1 && x.args[0].binding != nil && x.args[0].binding.errorFamily != "" && x.args[0].binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert %s explicitly with error.wrap before returning it as Error", x.args[0].binding.errorFamily)
			}
		case "err":
			if !isResult(c.wordResult) {
				return "", errorAt(x.pos, CodeWordResult, "err requires a Result-returning word")
			}
			params = []valueType{errorType}
			result = c.wordResult
			if len(x.args) == 1 && len(args) == 1 && args[0] == errorType {
				family := "Error"
				if x.args[0].binding != nil && x.args[0].binding.errorFamily != "" {
					family = x.args[0].binding.errorFamily
				}
				if family != resultFamily(result) {
					return "", errorAt(x.pos, CodeWordResult, "err carries %s; declared error type is %s", family, resultFamily(result))
				}
			}
		case "error.new":
			params = []valueType{stringType, stringType, errorDetailsType}
			result = errorType
		case "error.wrap":
			params = []valueType{stringType, stringType, errorType, errorDetailsType}
			result = errorType
		case "error.cause":
			params = []valueType{errorType}
			result = valueType("Option<Error>")
		case "error.code", "error.message", "error.operation", "error.file":
			params = []valueType{errorType}
			result = stringType
		case "error.line", "error.column":
			params = []valueType{errorType}
			result = intType
		case "error.detail":
			params = []valueType{errorType, stringType}
			result = stringType
		case "print":
			if len(args) != 1 {
				return "", withSpan(errorAt(x.pos, CodeArgumentCount, "print requires 1 argument, found %d", len(args)), x)
			}
			if path, bad, ok := c.printable(args[0], ""); !ok {
				var span *expression
				if len(x.args) > 0 {
					span = x.args[0]
				}
				hint := printHint(args[0])
				if open, _, ok := functionTypeParts(args[0]); ok && span != nil && span.kind == "name" {
					hint = "to print what it gives, call it: " + strings.TrimPrefix(callHint(span.text, len(open)), "call ")
				}
				if path != "" {
					hint = fmt.Sprintf("field %q has type %s; convert it to text with value.show first", path, bad)
				}
				return "", valueError(x.pos, span, CodePrintType, fmt.Sprintf("print does not support type %s", args[0]), hint, x.args...)
			}
			params = args
			result = unitType
		case "value.show":
			if len(args) != 1 {
				return "", argumentCountError(x, 1, 1, len(args), false)
			}
			if args[0] == neverType {
				return "", errorAt(x.pos, CodeArgumentType, "value.show does not support type %s", args[0])
			}
			if isResult(args[0]) {
				return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("value.show does not support Result type %s", args[0]), "handle the Result with try or catch first", x.args[0])
			}
			params = args
			result = stringType
		case "int.to-string":
			params = []valueType{intType}
			result = stringType
		case "int.mod-floor":
			params = []valueType{intType, intType}
			result = intType
		case "int.and", "int.or", "int.xor", "int.shift-left", "int.shift-right":
			params = []valueType{intType, intType}
			result = intType
		case "int.popcount", "int.count-trailing-zeros":
			params = []valueType{intType}
			result = intType
		case "text.reverse":
			params = []valueType{stringType}
			result = stringType
		case "text.to-int":
			params = []valueType{stringType}
			result = intParseResultType
		case "text.length", "text.line-count", "text.word-count":
			params = []valueType{stringType}
			result = intType
		case "text.lines":
			params, result = []valueType{stringType}, "List<String>"
		case "text.upper", "text.lower", "text.trim":
			params = []valueType{stringType}
			result = stringType
		case "text.contains":
			params = []valueType{stringType, stringType}
			result = boolType
		case "text.index-of":
			params = []valueType{stringType, stringType}
			result = intType
		case "text.code-at":
			params = []valueType{stringType, intType}
			result = intType
		case "text.slice":
			if len(args) != 2 && len(args) != 3 {
				return "", errorAt(x.pos, CodeArgumentCount, "text.slice requires 2 or 3 arguments, found %d", len(args))
			}
			params = []valueType{stringType, intType, intType}[:len(args)]
			result = stringType
		case "text.replace":
			params = []valueType{stringType, stringType, stringType}
			result = stringType
		case "text.replace-once":
			params = []valueType{stringType, stringType, stringType}
			result = stringResultType
		case "text.between":
			params = []valueType{stringType, stringType, stringType}
			result = valueType("Option<String>")
		case "text.split":
			params = []valueType{stringType, stringType}
			result = "List<String>"
		case "text.join":
			params = []valueType{"List<String>", stringType}
			result = stringType
		case "text.to-code-points":
			params = []valueType{stringType}
			result = "List<Int>"
		case "text.from-code-points":
			params = []valueType{"List<Int>"}
			result = stringType
		case "text.starts-with", "text.ends-with":
			params = []valueType{stringType, stringType}
			result = boolType
		case "text.repeat":
			params = []valueType{stringType, intType}
			result = stringType
		case "text.pad-left", "text.pad-right":
			params = []valueType{stringType, intType, stringType}
			result = stringType
		case "text.wrap":
			params = []valueType{stringType, intType}
			result = "List<String>"
		case "text.insert":
			params = []valueType{stringType, intType, stringType}
			result = stringType
		case "text.remove":
			params = []valueType{stringType, intType, intType}
			result = stringType
		case "text.sentences":
			params = []valueType{stringType}
			result = "List<String>"
		case "bytes.empty":
			result = bytesType
		case "bytes.from-list":
			params = []valueType{"List<Int>"}
			result = bytesResultType
		case "bytes.to-list":
			params = []valueType{bytesType}
			result = "List<Int>"
		case "bytes.length":
			params = []valueType{bytesType}
			result = intType
		case "bytes.at":
			params = []valueType{bytesType, intType}
			result = intResultType
		case "bytes.slice":
			params = []valueType{bytesType, intType, intType}
			result = bytesType
		case "bytes.concat":
			params = []valueType{"List<Bytes>"}
			result = bytesResultType
		case "bytes.from-utf8":
			params = []valueType{stringType}
			result = bytesType
		case "bytes.to-utf8":
			params = []valueType{bytesType}
			result = bytesStringResultType
		case "bytes.to-utf8-lossy":
			params = []valueType{bytesType}
			result = stringType
		case "encoding.base64-encode", "encoding.base64url-encode", "encoding.hex-encode":
			params = []valueType{bytesType}
			result = stringType
		case "encoding.base64-decode", "encoding.base64url-decode", "encoding.hex-decode":
			params = []valueType{stringType}
			result = bytesResultType
		case "encoding.url-encode", "encoding.form-encode":
			params = []valueType{stringType}
			result = stringType
		case "encoding.url-decode", "encoding.form-decode":
			params = []valueType{stringType}
			result = stringResultType
		case "hash.sha256":
			params = []valueType{bytesType}
			result = bytesType
		case "hash.hmac-sha256":
			params = []valueType{bytesType, bytesType}
			result = bytesType
		case "random.secure-bytes":
			params = []valueType{intType}
			result = bytesResultType
		case "random.secure-int":
			params = []valueType{intType, intType}
			result = intResultType
		case "random.uuid":
			params, result = nil, stringResultType
		case "buffer.new":
			result = bufferType
		case "buffer.add-line":
			params = []valueType{bufferType, stringType}
			result = bufferType
		case "buffer.line-count":
			params = []valueType{bufferType}
			result = intType
		case "buffer.line":
			params = []valueType{bufferType, intType}
			result = stringBufferResultType
		case "buffer.set-line":
			params = []valueType{bufferType, intType, stringType}
			result = bufferBufferResultType
		case "buffer.to-text":
			params = []valueType{bufferType}
			result = stringBufferResultType
		case "buffer.append":
			params = []valueType{bufferType, stringType}
			result = bufferType
		case "buffer.append-bytes":
			params = []valueType{bufferType, bytesType}
			result = bufferType
		case "buffer.clear":
			params = []valueType{bufferType}
			result = bufferType
		case "buffer.byte-length":
			params = []valueType{bufferType}
			result = intType
		case "buffer.to-bytes":
			params = []valueType{bufferType}
			result = bytesType
		case "buffer.to-text-lossy":
			params = []valueType{bufferType}
			result = stringType
		case "file.read":
			params = []valueType{stringType}
			result = stringFileResultType
		case "file.read-bytes":
			params = []valueType{stringType, intType}
			result = bytesResultType
		case "file.read-lossy":
			params = []valueType{stringType}
			result = stringFileResultType
		case "file.read-line":
			params = []valueType{fileType}
			result = terminalReadKeyResultType
		case "file.read-chunk":
			params = []valueType{fileType, intType}
			result = optionBytesFileResultType
		case "file.open":
			params = []valueType{stringType}
			result = fileResultType
		case "file.open-bytes":
			params = []valueType{stringType}
			result = fileResultType
		case "file.close":
			params = []valueType{fileType}
			result = unitType
		case "file.write":
			params = []valueType{stringType, stringType, boolType}
			result = unitFileResultType
		case "file.write-bytes":
			params = []valueType{bytesType, stringType, boolType}
			result = unitFileResultType
		case "file.list":
			params = []valueType{stringType}
			result = stringListFileResultType
		case "file.exists":
			params = []valueType{stringType}
			result = boolFileResultType
		case "file.size", "file.free-space":
			params = []valueType{stringType}
			result = intFileResultType
		case "file.modified":
			params = []valueType{stringType}
			result = instantFileResultType
		case "file.join":
			params = []valueType{stringType, stringType}
			result = stringType
		case "file.base", "file.extension", "file.directory-of":
			params = []valueType{stringType}
			result = stringType
		case "file.delete", "file.delete-tree":
			params = []valueType{stringType}
			result = unitFileResultType
		case "file.make-folder":
			params = []valueType{stringType, boolType}
			result = unitFileResultType
		case "file.make-temp-folder":
			params = []valueType{stringType}
			result = stringFileResultType
		case "file.move":
			params = []valueType{stringType, stringType, boolType}
			result = unitFileResultType
		case "file.sync":
			params = []valueType{stringType}
			result = unitFileResultType
		case "file.set-mode":
			params = []valueType{stringType, intType}
			result = unitFileResultType
		case "file.write-private":
			params = []valueType{stringType, stringType}
			result = unitFileResultType
		case "file.make-folder-private":
			params = []valueType{stringType, boolType}
			result = unitFileResultType
		case "file.lock":
			params = []valueType{stringType, boolType, boolType}
			result = lockFileResultType
		case "file.unlock":
			params = []valueType{lockType}
			result = unitType
		case "console.exit":
			params = []valueType{intType}
			result = neverType
		case "console.fail":
			params = []valueType{stringType}
			result = neverType
		case "console.err":
			params = []valueType{stringType}
			result = unitType
		case "console.write", "console.err-write":
			params = []valueType{stringType}
			result = unitType
		case "terminal.stdin-is-tty", "terminal.stdout-is-tty", "terminal.stderr-is-tty":
			result = boolType
		case "terminal.enter-raw":
			result = valueTypeResultUnitError
		case "terminal.leave-raw":
			result = unitType
		case "terminal.read-key":
			params = []valueType{intType}
			result = terminalReadKeyResultType
		case "terminal.size":
			result = terminalSizeResultType
		case "net.fetch":
			params = []valueType{stringType, stringType, netHeadersType, bytesType, intType}
			result = netResponseResultType
		case "net.status":
			params = []valueType{netResponseType}
			result = intType
		case "net.status-text", "net.url":
			params = []valueType{netResponseType}
			result = stringType
		case "net.headers":
			params = []valueType{netResponseType}
			result = netHeadersType
		case "net.response-stream":
			params = []valueType{netResponseType}
			result = netStreamType
		case "net.close-response":
			params = []valueType{netResponseType}
			result = unitType
		case "net.read-line":
			params = []valueType{netStreamType, intType, intType}
			result = terminalReadKeyResultType
		case "net.read-chunk":
			params = []valueType{netStreamType, intType, intType}
			result = optionBytesFileResultType
		case "net.used":
			params = []valueType{netStreamType}
			result = boolType
		case "net.close":
			params = []valueType{netStreamType}
			result = unitType
		case "console.arg":
			params = []valueType{intType}
			result = stringResultType
		case "console.read-all":
			result = stringResultType
		case "console.args-count":
			result = intType
		case "console.args":
			result = listOfStrings
		case "console.options", "console.usage":
			found, err := c.checkOptions(x, args)
			if err != nil {
				return "", err
			}
			params, result = args, found
		case "env.get":
			params = []valueType{stringType}
			result = valueType("Option<String>")
		case "env.load":
			params = []valueType{stringType}
			result = valueTypeResultUnitError
		case "env.all":
			result = valueType("Map<String, String>")
		case "proc.open-url":
			params = []valueType{stringType}
			result = valueTypeResultUnitError
		case "proc.run":
			params = []valueType{valueType("List<String>"), stringType, intType, stringType, intType, boolType, boolType, valueType("Map<String, String>")}
			result = valueType("Result<Json, Error>")
		case "net.listen":
			params = []valueType{stringType, intType}
			result = netListenerResultType
		case "net.port":
			params = []valueType{netListenerType}
			result = intType
		case "net.accept":
			params = []valueType{netListenerType, intType}
			result = netRequestOptionResultType
		case "net.method":
			params = []valueType{netRequestType}
			result = stringType
		case "net.request-url":
			params = []valueType{netRequestType}
			result = stringType
		case "net.request-headers":
			params = []valueType{netRequestType}
			result = netHeadersType
		case "net.request-stream":
			params = []valueType{netRequestType}
			result = netStreamType
		case "net.respond":
			params = []valueType{netRequestType, intType, stringType, netHeadersType, bytesType}
			result = valueTypeResultUnitError
		case "net.respond-stream":
			params = []valueType{netRequestType, intType, stringType, netHeadersType}
			result = netWriterResultType
		case "net.write-chunk":
			params = []valueType{netResponseWriterType, bytesType}
			result = valueTypeResultUnitError
		case "net.finish-response":
			params = []valueType{netResponseWriterType}
			result = valueTypeResultUnitError
		case "net.close-request":
			params = []valueType{netRequestType}
			result = unitType
		case "net.close-listener":
			params = []valueType{netListenerType}
			result = unitType
		case "proc.spawn":
			params = []valueType{valueType("List<String>"), stringType, boolType, valueType("Map<String, String>"), stringType}
			result = procResultType
		case "proc.write-line":
			params = []valueType{procType, stringType}
			result = valueTypeResultUnitError
		case "proc.write-bytes":
			params = []valueType{procType, bytesType}
			result = valueTypeResultUnitError
		case "proc.close-stdin", "proc.kill":
			params = []valueType{procType}
			result = unitType
		case "proc.read-line":
			params = []valueType{procType, intType, intType}
			result = terminalReadKeyResultType
		case "proc.wait":
			params = []valueType{procType, intType}
			result = intResultType
		case "proc.ended":
			params = []valueType{procType}
			result = valueType("Option<Int>")
		case "check.equal", "check.not-equal":
			if len(args) < 2 || len(args) > 3 {
				return "", withSpan(errorAt(x.pos, CodeArgumentCount, "%s requires 2 to 3 arguments, found %d", x.text, len(args)), x)
			}
			if err := c.checkComparable(x.pos, x.args[0], x.text, args[0], map[valueType]bool{}); err != nil {
				return "", err
			}
			params = []valueType{args[0], args[0], stringType}
			result = unitType
		case "check.true", "check.false":
			params = []valueType{boolType, stringType}
			result = unitType
		case "check.fail":
			params = []valueType{stringType}
			result = unitType
		case "check.clock":
			// Only a test may set the time, so no program can hold a word that does.
			if len(args) == 1 && !strings.HasSuffix(x.pos.file, ".test.zhex") {
				return "", withHint(withSpan(errorAt(x.pos, CodeCheckClock, "check.clock stands only in a *.test.zhex file"), x),
					"set the clock in a word test-...() of a *.test.zhex file and run it with zhex test")
			}
			params = []valueType{instantType}
			result = unitType
		case "check.files":
			if len(args) == 0 && !strings.HasSuffix(x.pos.file, ".test.zhex") {
				return "", withHint(withSpan(errorAt(x.pos, CodeCheckFiles, "check.files stands only in a *.test.zhex file"), x),
					"enable in-memory files in a word test-...() of a *.test.zhex file and run it with zhex test")
			}
			params = []valueType{}
			result = unitType
		case "check.fail-next-write":
			if len(args) <= 1 && !strings.HasSuffix(x.pos.file, ".test.zhex") {
				return "", withHint(withSpan(errorAt(x.pos, CodeCheckFiles, "check.fail-next-write stands only in a *.test.zhex file"), x),
					"inject write failures in a word test-...() of a *.test.zhex file and run it with zhex test")
			}
			params = []valueType{stringType}
			result = unitType
		case "read-line":
			params = []valueType{stringType}
			result = stringResultType
		case "range":
			return "", withHint(errorAt(x.pos, CodeRangeContext, "%s is only available in a for loop", x.text),
				"use range in a for loop or a comprehension: for n in range(0, 3) or [n for n in range(0, 3)]")
		case "file.stream", "console.lines":
			return "", errorAt(x.pos, CodeRangeContext, "%s is only available in a for loop", x.text)
		default:
			return "", withSpan(withHint(errorAt(x.pos, CodeUnknownWord, "unknown word %q", x.text), c.unknownWordHint(x.text, env.has)), x)
		}
	}
	minimum := len(params)
	if d := builtinTrailingDefaults[x.text]; len(d.values) > 0 {
		minimum -= len(d.values)
	}
	if x.word != nil {
		for minimum > 0 && x.word.params[minimum-1].defaultExpr != nil {
			minimum--
		}
	}
	if x.record != nil && !x.record.choice && len(x.argNames) == 0 {
		for minimum > 0 && x.record.fields[minimum-1].defaultExpr != nil {
			minimum--
		}
	}
	if len(args) < minimum || len(args) > len(params) {
		return "", argumentCountError(x, minimum, len(params), len(args), false)
	}
	if isCheckedCollectionOperation(x.text) && !x.checkedCollection {
		result, _ = resultInner(result)
	}
	for i, typ := range args {
		if typ != params[i] {
			var span *expression
			var operands []*expression
			if i < len(x.args) {
				span = x.args[i]
				operands = x.args[i : i+1]
			}
			// ok around a call that itself returns a Result names the call
			// and the missing try, not a plain type mismatch (#490).
			if x.text == "ok" && i == 0 && callsFallible(span) && isResult(typ) && !isResult(params[i]) {
				return "", okOfFallibleCall(x, span)
			}
			msg := fmt.Sprintf("%s of %s requires type %s, found %s", argumentLabel(x, i), x.text, params[i], typ)
			return "", valueError(x.pos, span, CodeArgumentType, msg, argumentHint(x.text, params[i], typ), operands...)
		}
	}
	if x.word != nil {
		for i, arg := range x.args {
			if args[i] == errorType && arg.binding != nil && arg.binding.errorFamily != "" && arg.binding.errorFamily != "Error" {
				return "", errorAt(x.pos, CodeArgumentType, "convert %s explicitly with error.wrap before passing it to a user word", arg.binding.errorFamily)
			}
		}
	}
	x.typ = result
	if len(args) > 0 {
		x.inputType = args[0]
	}
	return result, nil
}

// argumentHint is the hint on an argument-type mismatch. file.write-bytes
// took its path first before #399, so a String and a Bytes in each other's
// place get the order; everything else gets the Result hint, if any.
func argumentHint(word string, expected, found valueType) string {
	if word == "file.write-bytes" &&
		(expected == bytesType && found == stringType || expected == stringType && found == bytesType) {
		return "file.write-bytes takes the data first: file.write-bytes(data, path)"
	}
	return tryHint(found)
}

// callSource returns a call expression's own source text when it sits on one
// line, and "" otherwise. Positions carry the source, so a diagnostic can
// quote the user's call.
func callSource(x *expression) string {
	if x == nil || x.pos.source == nil || x.pos.line != x.end.line || x.end.column <= x.pos.column {
		return ""
	}
	line := []rune(zhexrt.SourceLine(*x.pos.source, x.pos.line))
	if x.pos.column < 1 || x.pos.column > len(line) || x.end.column > len(line)+1 {
		return ""
	}
	return string(line[x.pos.column-1 : x.end.column-1])
}

// withOnNonRecord reports record.with on a value that has no fields to change.
func withOnNonRecord(pos position, found string) error {
	return withHint(errorAt(pos, CodeArgumentType, "with requires a record, found %s", found),
		`write with after a record, as in at.with(phase: "push")`)
}

// withFieldType reports a new field value of another type than its field.
func withFieldType(arg *expression, field string, want, found valueType) error {
	hint := tryHint(found)
	if hint == "" {
		hint = fmt.Sprintf("give %s a value of type %s", field, want)
	}
	msg := fmt.Sprintf("field %q requires type %s, found %s", field, want, found)
	return valueError(arg.pos, arg, CodeArgumentType, msg, hint, arg)
}

// callsFallible reports whether x is a call of something that can fail.
// ok(...) and err(...) build a Result themselves, so try is no fix for them.
func callsFallible(x *expression) bool {
	return x != nil && x.kind == "call" && x.text != "ok" && x.text != "err"
}

// okOfFallibleCall reports ok(call) around a call that itself returns a
// Result (#490): the Result would go inside a Result. The message names the
// call, and the hint spells the fix with the call's own source text. The
// inference pass raises the same diagnostic, so its own mismatch cannot get
// there first, as #286 ruled for try.
func okOfFallibleCall(okCall, arg *expression) error {
	text := callSource(arg)
	name := arg.text
	if text != "" {
		name = text
	}
	err := errorAt(okCall.pos, CodeArgumentType, "%s can fail, so ok would put a Result inside a Result", name)
	if text != "" {
		return withSpan(withHint(err, "write ok("+text+" try)"), arg)
	}
	return withSpan(withHint(err, "add postfix try to the call inside ok"), arg)
}

// valueError composes the standard value-type mismatch diagnostic: a narrated
// message, an optional hint, and an optional caret span. The message is
// runtime-built, so it is never passed to errorAt as a format string; the
// operands feed the provenance narration.
func valueError(pos position, span *expression, code Code, msg, hint string, operands ...*expression) error {
	err := withHint(errorAt(pos, code, "%s", narrated(msg, narrate(operands...))), hint)
	if span != nil {
		err = withSpan(err, span)
	}
	return err
}

// lookupField resolves one field of an inline named record or nominal record,
// returning its canonical/declaration index, field type, and the type's field
// names for did-you-mean hints.
func (c *checker) lookupField(typ valueType, name string) (int, valueType, []string, bool) {
	if fields, ok := inlineRecordFields(typ); ok {
		names := make([]string, len(fields))
		for i, field := range fields {
			names[i] = field.name
			if field.name == name {
				return i, field.typ, names, true
			}
		}
		return -1, "", names, false
	}
	record := c.types.all[string(typ)]
	if record != nil && !record.choice && !record.alias {
		names := make([]string, len(record.fields))
		for i, field := range record.fields {
			names[i] = field.name
			if field.name == name {
				return i, field.typ, names, true
			}
		}
		return -1, "", names, false
	}
	return -1, "", nil, false
}

func unknownFieldError(pos position, typ valueType, part string, names []string) error {
	return withHint(errorAt(pos, CodeUnknownName, "type %s has no field %q", typ, part), suggestHint(part, names))
}

// printable reports whether print accepts typ, recursively through inline
// named record fields; on failure it names the field path and field type.
func (c *checker) printable(typ valueType, path string) (string, valueType, bool) {
	if _, isSet := setTypes(typ); typ == intType || typ == stringType || typ == boolType || typ == bytesType || isSet {
		return "", "", true
	}
	if fields, ok := inlineRecordFields(typ); ok {
		for _, field := range fields {
			next := field.name
			if path != "" {
				next = path + "." + field.name
			}
			if badPath, badType, ok := c.printable(field.typ, next); !ok {
				if badPath != "" {
					return badPath, badType, false
				}
				return next, field.typ, false
			}
		}
		return "", "", true
	}
	return "", typ, false
}

// printAccepts is the one printability rule: the scalar types, any Set, and
// inline named records whose fields are all printable. The checking pass's
// print case owns it — the inference pass deliberately imposes nothing on
// print's argument so it cannot preempt the print-type diagnostic with
// argument-type.
func printAccepts(typ valueType) bool {
	_, _, ok := (&checker{}).printable(typ, "")
	return ok
}

// checkInlineRecordLiteral checks an inline named record literal against an
// expected inline record type (when present), evaluates fields in source
// order, and records the canonical field order and type on the expression.
func (c *checker) checkInlineRecordLiteral(x *expression, env *scope) (valueType, error) {
	seen := map[string]bool{}
	for _, name := range x.argNames {
		if seen[name] {
			return "", errorAt(x.pos, CodeDuplicateName, "field %q is supplied more than once", name)
		}
		seen[name] = true
	}
	expectedFields := map[string]valueType{}
	var expectedNames []string
	if fields, ok := inlineRecordFields(c.expected); ok {
		for _, field := range fields {
			expectedFields[field.name] = field.typ
			expectedNames = append(expectedNames, field.name)
		}
		for _, name := range x.argNames {
			if _, ok := expectedFields[name]; !ok {
				return "", withHint(errorAt(x.pos, CodeArgumentType, "inline record has no field %q", name), suggestHint(name, expectedNames))
			}
		}
		for _, field := range fields {
			if !seen[field.name] {
				return "", withHint(errorAt(x.pos, CodeArgumentType, "inline record is missing field %q", field.name), fmt.Sprintf("inline record requires field %q", field.name))
			}
		}
	}
	fieldTypes := make(map[string]valueType, len(x.args))
	for i, arg := range x.args {
		name := x.argNames[i]
		expected := expectedFields[name]
		typ, err := c.expressionExpected(arg, env, expected)
		if err != nil {
			return "", err
		}
		if isResult(typ) || containsResultType(typ) {
			return "", errorAt(arg.pos, CodeUnhandledResult, "a Result cannot be stored in an inline record")
		}
		if expected != "" && typ != expected {
			msg := fmt.Sprintf("field %q requires type %s, found %s", name, expected, typ)
			return "", valueError(arg.pos, arg, CodeArgumentType, msg, tryHint(typ), arg)
		}
		fieldTypes[name] = typ
	}
	fields := make([]parameter, 0, len(x.args))
	for _, name := range x.argNames {
		fields = append(fields, parameter{name: name, typ: fieldTypes[name]})
	}
	canonical := inlineRecordType(fields)
	x.argFields = make([]int, len(x.argNames))
	for i, name := range x.argNames {
		index, _ := inlineRecordFieldIndex(canonical, name)
		x.argFields[i] = index
	}
	x.typ = canonical
	return canonical, nil
}

// checkLetPattern validates a let destructuring pattern against its RHS type
// and defines the immutable bindings in env.
func (c *checker) checkLetPattern(s *statement, rhs valueType, env *scope) error {
	if isResult(rhs) {
		return withHint(errorAt(s.pos, CodeUnhandledResult, "cannot destructure a Result"), "handle the Result with try or catch first")
	}
	fields, ok := inlineRecordFields(rhs)
	if !ok {
		return errorAt(s.pos, CodeArgumentType, "cannot destructure %s as an inline named record", rhs)
	}
	names := make([]string, 0, len(fields))
	byName := make(map[string]valueType, len(fields))
	for _, field := range fields {
		names = append(names, field.name)
		byName[field.name] = field.typ
	}
	seenField := map[string]bool{}
	seenName := map[string]bool{}
	indexByName := make(map[string]int, len(fields))
	for i, field := range fields {
		indexByName[field.name] = i
	}
	for i := range s.pattern {
		entry := &s.pattern[i]
		if seenField[entry.field] {
			return errorAt(entry.fieldPos, CodeDuplicateName, "field %q is defined more than once", entry.field)
		}
		seenField[entry.field] = true
		if seenName[entry.name] {
			return errorAt(entry.bindingPos, CodeDuplicateName, "name %q is bound more than once", entry.name)
		}
		seenName[entry.name] = true
		if _, ok := byName[entry.field]; !ok {
			return withHint(errorAt(entry.fieldPos, CodeArgumentType, "inline record has no field %q", entry.field), suggestHint(entry.field, names))
		}
		entry.index = indexByName[entry.field]
	}
	for _, field := range fields {
		if !seenField[field.name] {
			return withHint(errorAt(s.pos, CodeArgumentType, "destructuring is missing field %q", field.name), fmt.Sprintf("inline record requires field %q", field.name))
		}
	}
	for i := range s.pattern {
		entry := &s.pattern[i]
		b, err := c.define(env, entry.bindingPos, entry.bindingPos, entry.name, byName[entry.field], false)
		if err != nil {
			return err
		}
		entry.binding = b
	}
	return nil
}
