package lang

import (
	"fmt"
	"go/format"
	"sort"
	"strconv"
	"strings"
)

// CompileNativeSource checks the program exactly like CompileWat and
// emits the Go source of a standalone native program — the Option 1
// report on #6: the typed tree maps almost line-for-line onto Go, words
// become functions with concrete signatures, fallible words return
// (value, *zhexrt.Error), and hard runtime failures panic into zhexrt.Run
// which renders them exactly as zhex run's diagnostics. Constructs
// outside the compiled subset fail with a positioned
// not-available-in-build diagnostic. The caller (internal/native) writes
// this main.go beside a go.mod and the zhexrt runtime sources and builds
// with the Go toolchain.
func CompileNativeSource(entryPath, entrySource string, resolve func(string) (ModuleSource, bool)) (mainGo string, err error) {
	p, cerr := CompileModules(entryPath, entrySource, resolve)
	if cerr != nil {
		return "", cerr
	}
	defer func() {
		if r := recover(); r != nil {
			if d, ok := r.(*diagnostic); ok {
				mainGo, err = "", annotateSource(d, p.sources)
				return
			}
			panic(r)
		}
	}()
	e := &nativeEmitter{p: p}
	e.emit()
	// gofmt the artifact: the emitter writes flat preambles and blocks
	// without managing columns, and readable output is the product.
	source, ferr := format.Source([]byte(e.b.String()))
	if ferr != nil {
		source = []byte(e.b.String()) // keep the raw text for debugging; tests compile it and fail loudly
	}
	return string(source), nil
}

// nativeFence rejects an out-of-subset construct with the same pinned
// diagnostic and milestone-neutral hint the wasm backend uses.
func nativeFence(pos position, what string) {
	panic(withHint(errorAt(pos, CodeNotAvailableInBuild, "%s is not available in this build", what),
		"this construct is not compiled by zhex compile yet; run it with zhex run instead"))
}

// nativeFunc is the per-word emission context: how errors return from the
// current function, the local-name scope, hoisted expression preambles,
// and the pending cleanups every early return must run (traversal guards
// and open streams).
type nativeFunc struct {
	word        *word
	fallible    bool // returns (T, *zhexrt.Error); the entry returns *zhexrt.Error
	hasDefer    bool // emits __zhexCleanups / __zhexDefers top-level drain
	locals      map[string]string
	localUsed   map[string]bool
	asked       map[string]int // how often a name was asked for (#550)
	pre         *strings.Builder
	refs        map[*binding]bool // bindings the body reads or assigns
	reads       map[*binding]bool // bindings the body reads
	knownFits64 map[*binding]bool // immutable Int bindings statically known to fit int64
	cleanups    []string          // statements run before early returns inside their scope
}

// nativeEmitter walks a checked Program and writes Go.
type nativeEmitter struct {
	isNames      map[*binding]string   // Go names of the names `is` gives (#547)
	isFound      []*binding            // those the walk of the present function met
	sharedConsts map[*constDecl]string // constants kept once, for the uses that only read (#545)
	sharedDecls  []string

	p     *Program
	b     strings.Builder
	depth int

	words      []*word
	seenWord   map[*word]bool
	records    []*recordType
	byID       map[string]*recordType
	allRecords map[string]*recordType

	goNames   map[string]string
	usedNames map[string]bool

	posVars map[string]string

	tempCount         int
	loopCount         int
	rangeFastDepth    int
	loopLabels        []nativeLoopLabel   // Go labels of the enclosing Zhex loops, innermost last
	deferCaptures     map[*binding]string // binding -> defer-time temp, active inside a defer's handler
	flowFirst         string
	defaultRoots      map[*expression]bool
	expandingDefaults map[*expression]bool
	fn                *nativeFunc

	// bindingRefs collects the bindings a function body reads or assigns, so lets
	// Zhex never uses can evaluate for effect without a Go declaration
	// (Go rejects unused declarations; Zhex allows them).
	bindingRefs  map[*binding]bool
	bindingReads map[*binding]bool

	recordFields map[string][]string // record id -> Go field names

	inlineTypes      map[string]valueType // canonical inline type string -> type
	inlineOrder      []valueType          // deterministic emission order
	inlineFieldNames map[string][]string  // canonical inline type -> Go field names

	// stdPartials holds the function types of the standard-module words the
	// program's own code partially applies: invoking a value of one of them
	// is a boundary an error can leave a standard module through (#401).
	stdPartials map[valueType]bool
	// boundaries are the standard-module words the program's own code calls,
	// each given a wrapper that names the caller of a failure.
	boundaries   []*word
	seenBoundary map[*word]bool

	// codecs are the record functions typed JSON needs (#287), and
	codecs    []jsonCodec
	seenCodec map[string]bool

	// shows are the record, choice, and inline record types that
	// value.show calls reach (#530), in queue order.
	shows    []valueType
	seenShow map[string]bool

	// partials holds the function types the program partially applies. A
	// failing partial reports where it was invoked, not where it was made
	// (#432), so invoking a value of one of these types records the
	// position; ordinary calls record nothing.
	partials map[valueType]bool
	// invokedKey is the position key of the partial whose closure body is
	// being emitted: posVar answers the invocation position for it.
	invokedKey  string
	invokedUsed bool

	// usesTZData is set when the program calls timezone.load or
	// timezone.system; only then does the generated main.go blank-import
	// time/tzdata, so non-zone programs do not pay for the bundled zone
	// database.
	usesTZData bool
}

type nativeLoopLabel struct {
	label       string
	cleanupMark int
}

const nativeIndentTabs = "\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t\t"

// line writes one Go line at the current depth. text is written verbatim:
// it is never a format, so the "%" of a remainder needs no escaping.
func (e *nativeEmitter) line(text string) {
	if e.depth > 0 {
		if e.depth <= len(nativeIndentTabs) {
			e.b.WriteString(nativeIndentTabs[:e.depth])
		} else {
			e.b.WriteString(strings.Repeat("\t", e.depth))
		}
	}
	e.b.WriteString(text)
	e.b.WriteByte('\n')
}

// linef is line with a fmt format.
func (e *nativeEmitter) linef(format string, args ...any) {
	e.line(fmt.Sprintf(format, args...))
}

// pre appends a hoisted statement for the expression being emitted; the
// final gofmt pass indents, so the preamble can be flat.
func (e *nativeEmitter) pre(format string, args ...any) {
	fmt.Fprintf(e.fn.pre, format, args...)
	e.fn.pre.WriteByte('\n')
}

// ---------------------------------------------------------------- names

// goReserved blocks Go keywords, predeclared identifiers, and the
// emitter's own scaffolding from mangling collisions.
var goReserved = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
	"append": true, "cap": true, "clear": true, "close": true, "complex": true,
	"copy": true, "delete": true, "imag": true, "len": true, "make": true,
	"max": true, "min": true, "new": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true, "any": true, "bool": true,
	"byte": true, "comparable": true, "error": true, "float32": true,
	"float64": true, "int": true, "int16": true, "int32": true, "int64": true,
	"int8": true, "rune": true, "string": true, "uint": true, "uint16": true,
	"uint32": true, "uint64": true, "uint8": true, "uintptr": true, "true": true,
	"false": true, "iota": true, "nil": true, "init": true, "main": true,
	"zhexMain": true, "zhexrt": true, "zero": true, "stringer": true,
}

// goMangle spells one Zhex name as a Go identifier: hyphens and dots
// become underscores, other runes escape, keywords and predeclared names
// take a trailing underscore.
func goMangle(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_':
			b.WriteRune(r)
		case r == '-' || r == '.':
			b.WriteByte('_')
		default:
			fmt.Fprintf(&b, "_u%04X", r)
		}
	}
	out := b.String()
	if out == "_" {
		return "_zhex"
	}
	if strings.HasPrefix(out, "__") {
		out = "_" + out // keep the __ prefix for emitter temps
	}
	if goReserved[out] {
		out += "_"
	}
	return out
}

// packageName returns the Go identifier for a package-level Zhex name,
// deduplicated across words, records, and scaffolding.
func (e *nativeEmitter) packageName(key, name string) string {
	if got, ok := e.goNames[key]; ok {
		return got
	}
	candidate := goMangle(name)
	for i := 2; e.usedNames[candidate]; i++ {
		candidate = fmt.Sprintf("%s_%d", goMangle(name), i)
	}
	e.goNames[key] = candidate
	e.usedNames[candidate] = true
	return candidate
}

// localName returns the Go identifier for a binding inside the current
// function, deduplicated against other locals, the package-level names,
// and the emitter's reserved words.
func (e *nativeEmitter) localName(name string) string {
	if e.fn.asked == nil {
		e.fn.asked = map[string]int{}
	}
	e.fn.asked[name]++
	if got, ok := e.fn.locals[name]; ok {
		return got
	}
	candidate := goMangle(name)
	for i := 2; e.fn.localUsed[candidate] || e.usedNames[candidate]; i++ {
		candidate = fmt.Sprintf("%s_%d", goMangle(name), i)
	}
	e.fn.locals[name] = candidate
	e.fn.localUsed[candidate] = true
	return candidate
}

func (e *nativeEmitter) temp() string {
	e.tempCount++
	return fmt.Sprintf("__t%d", e.tempCount)
}

// posVar returns the package-level position variable for a source
// position, declaring it on first use.
func (e *nativeEmitter) posVar(pos position) string {
	key := fmt.Sprintf("%s:%d:%d", pos.file, pos.line, pos.column)
	if key == e.invokedKey {
		e.invokedUsed = true
		return "__at"
	}
	if got, ok := e.posVars[key]; ok {
		return got
	}
	name := fmt.Sprintf("_p%d_%d", pos.line, pos.column)
	for i := 2; e.usedNames[name] || e.fn != nil && e.fn.localUsed[name]; i++ {
		name = fmt.Sprintf("_p%d_%d_%d", pos.line, pos.column, i)
	}
	e.posVars[key] = name
	e.usedNames[name] = true
	return name
}

// writePosVars writes the position variable declarations after the walk,
// when every use is known, and the constants that are kept once.
func (e *nativeEmitter) writePosVars() {
	for _, decl := range e.sharedDecls {
		e.line(decl)
	}
	if len(e.posVars) == 0 {
		return
	}
	e.line("// Runtime positions: every operation that can fail reports its source.")
	keys := make([]string, 0, len(e.posVars))
	for key := range e.posVars {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return e.posVars[keys[i]] < e.posVars[keys[j]] })
	for _, key := range keys {
		columnSep := strings.LastIndexByte(key, ':')
		lineSep := strings.LastIndexByte(key[:columnSep], ':')
		line, _ := strconv.Atoi(key[lineSep+1 : columnSep])
		column, _ := strconv.Atoi(key[columnSep+1:])
		e.linef("var %s = zhexrt.At(%q, %d, %d)", e.posVars[key], key[:lineSep], line, column)
	}
}

// ---------------------------------------------------------------- walk

// collect gathers every reachable word and record exactly like the WAT
// emitter's collect: entry words in declaration order, then module words
// in first-reference order, walking the entry body first.
func (e *nativeEmitter) collect() {
	e.seenWord = map[*word]bool{}
	e.byID = map[string]*recordType{}
	e.allRecords = collectRecords(e.p.modules)
	for _, r := range e.p.records {
		e.allRecords[r.id()] = r
	}
	e.goNames = map[string]string{}
	e.usedNames = map[string]bool{}
	e.posVars = map[string]string{}
	e.sharedConsts = map[*constDecl]string{}
	e.defaultRoots = map[*expression]bool{}
	e.expandingDefaults = map[*expression]bool{}
	e.recordFields = map[string][]string{}
	e.inlineTypes = map[string]valueType{}
	e.inlineOrder = nil
	e.inlineFieldNames = map[string][]string{}
	e.byID[builtinJSON.id()] = builtinJSON
	e.byID[builtinOption.id()] = builtinOption
	for _, r := range e.p.records {
		e.addRecord(r)
	}
	for _, w := range e.p.words {
		e.addWord(w)
	}
	e.walkStatements(e.p.body)
	for wordIndex, recordIndex := 0, 0; wordIndex < len(e.words) || recordIndex < len(e.records); {
		if wordIndex < len(e.words) {
			w := e.words[wordIndex]
			wordIndex++
			e.addType(w.result)
			e.walkStatements(w.body)
			for _, param := range w.params {
				e.addType(param.typ)
				if param.defaultExpr != nil {
					e.defaultRoots[param.defaultExpr] = true
				}
				e.walkExpression(param.defaultExpr)
			}
		}
		if recordIndex < len(e.records) {
			r := e.records[recordIndex]
			recordIndex++
			for _, field := range r.fields {
				e.addType(field.typ)
				if field.defaultExpr != nil {
					e.defaultRoots[field.defaultExpr] = true
				}
				e.walkExpression(field.defaultExpr)
			}
			for _, variant := range r.variants {
				for _, field := range variant.fields {
					e.addType(field.typ)
				}
			}
		}
	}
	// Reserve every function name before assigning locals, including words
	// emitted later that share a spelling with a parameter or binding.
	for _, w := range e.words {
		e.packageName(wordKey(w), wordGoName(w))
	}
	for _, codec := range e.codecs {
		e.codecName(codec.schema.typ, codec.decode)
		if codec.decode {
			// reserve each field default's thunk name before any local
			for _, field := range codec.schema.fields {
				if field.defExpr != nil {
					e.jsonDefaultName(codec.schema, field.name)
				}
			}
		}
	}
}

func (e *nativeEmitter) addWord(w *word) {
	if w == nil || e.seenWord[w] {
		return
	}
	e.seenWord[w] = true
	e.words = append(e.words, w)
}

func (e *nativeEmitter) addRecord(r *recordType) {
	if r == nil || e.byID[r.id()] != nil {
		return
	}
	if r.builtin {
		return
	}
	if r.typeParam != "" {
		kind := "record"
		if r.choice {
			kind = "choice"
		}
		nativeFence(r.pos, "generic "+kind+" "+r.name)
	}
	e.records = append(e.records, r)
	e.byID[r.id()] = r
}

// addType follows nominal types reachable through signatures and fields,
// including module records that never appear in a constructor call.
func (e *nativeEmitter) addType(t valueType) {
	if fields, ok := inlineRecordFields(t); ok {
		key := string(t)
		if _, seen := e.inlineTypes[key]; !seen {
			e.inlineTypes[key] = t
			e.inlineOrder = append(e.inlineOrder, t)
			for _, field := range fields {
				e.addType(field.typ)
			}
		}
		return
	}
	if record := e.allRecords[string(t)]; record != nil {
		e.addRecord(record)
		return
	}
	if params, result, ok := functionTypeParts(t); ok {
		for _, param := range params {
			e.addType(param)
		}
		e.addType(result)
		return
	}
	if base, args, ok := typeApplication(t); ok {
		if record := e.allRecords[base]; record != nil {
			e.addRecord(record)
		}
		for _, arg := range args {
			e.addType(arg)
		}
	}
}

// walkStatements enqueues words and records referenced by expressions.
func (e *nativeEmitter) walkStatements(body []*statement) {
	for _, s := range body {
		e.walkStatement(s)
	}
}

func (e *nativeEmitter) walkStatement(s *statement) {
	if e.bindingRefs != nil && s.binding != nil && s.kind == "assign" {
		e.bindingRefs[s.binding] = true
	}
	if e.bindingRefs != nil {
		for _, b := range s.deferCaptures {
			e.bindingRefs[b] = true
			e.bindingReads[b] = true
		}
	}
	e.walkExpression(s.expr)
	if s.kind == "let-pattern" {
		for i := range s.pattern {
			if s.pattern[i].binding != nil {
				e.addType(s.pattern[i].binding.typ)
			}
		}
	}
	e.walkExpression(s.end)
	e.walkExpression(s.step)
	e.walkStatements(s.body)
	e.walkStatements(s.otherwise)
	for _, step := range s.steps {
		e.walkExpression(step)
	}
	if s.expr != nil {
		switch s.expr.kind {
		case "match":
			for _, arm := range s.expr.arms {
				e.walkStatements(arm.body)
			}
		case "catch":
			e.walkStatements(s.expr.handler)
		}
	}
}

func (e *nativeEmitter) walkExpression(x *expression) {
	if x == nil {
		return
	}
	if x.partial && x.word != nil && x.word.std && !inStdModule(x.pos) {
		if e.stdPartials == nil {
			e.stdPartials = map[valueType]bool{}
		}
		e.stdPartials[x.typ] = true
	}
	if x.partial {
		if e.partials == nil {
			e.partials = map[valueType]bool{}
		}
		e.partials[x.typ] = true
	}
	e.addType(x.typ)
	e.useJSON(x)
	e.useShow(x)
	if e.bindingRefs != nil && x.binding != nil && (x.kind == "name" || x.kind == "call") {
		e.bindingRefs[x.binding] = true
		e.bindingReads[x.binding] = true
	}
	if x.word != nil {
		e.addWord(x.word)
	}
	if x.record != nil {
		e.addRecord(x.record)
	}
	if x.constDecl != nil {
		e.addType(x.constDecl.typ)
		constValueWords(x.constDecl.val, e.walkExpression)
	}
	e.walkExpression(x.left)
	e.walkExpression(x.right)
	for _, arg := range x.args {
		e.walkExpression(arg)
	}
	e.walkStatements(x.handler)
	if x.statement != nil {
		e.walkStatement(x.statement)
	}
	for _, arm := range x.arms {
		if x.kind == "is" {
			e.isFound = append(e.isFound, arm.bindings...)
		}
		e.walkStatements(arm.body)
	}
	e.walkCollectEntries(x.entries)
}

func (e *nativeEmitter) walkCollectEntries(entries []*collectEntry) {
	for _, entry := range entries {
		e.walkExpression(entry.expr)
		e.walkExpression(entry.rangeEnd)
		e.walkExpression(entry.rangeStep)
		if entry.binding != nil {
			e.addType(entry.binding.typ)
		}
		if entry.secondBinding != nil {
			e.addType(entry.secondBinding.typ)
		}
		e.walkCollectEntries(entry.body)
		e.walkCollectEntries(entry.otherwise)
	}
}

// collectRefs prewalks a body to collect all references and the subset that
// read values. The emitter uses these to avoid unused Go declarations.
func (e *nativeEmitter) collectRefs(body []*statement) (map[*binding]bool, map[*binding]bool) {
	e.bindingRefs = map[*binding]bool{}
	e.bindingReads = map[*binding]bool{}
	e.isFound = nil
	e.walkStatements(body)
	refs, reads := e.bindingRefs, e.bindingReads
	e.bindingRefs = nil
	e.bindingReads = nil
	return refs, reads
}

// ---------------------------------------------------------------- emit

func (e *nativeEmitter) emit() {
	e.collect()
	e.emitRecords()
	e.emitInlineRecords()
	e.emitBody()
	body := e.b.String()
	e.b = strings.Builder{}
	e.emitHeader()
	e.writePosVars()
	e.line("")
	e.b.WriteString(body)
}

// emitHeader writes the package clause, the zhexrt import, and the
// embedded sources the caret rendering reads.
func (e *nativeEmitter) emitHeader() {
	e.line("// Code generated by zhex compile --target=native. Edit the Zhex source, not this file.")
	e.line("package main")
	e.line("")
	if e.usesTZData {
		e.line("import (")
		e.line("\t\"zhexprog/zhexrt\"")
		e.line("\t_ \"time/tzdata\"")
		e.line(")")
	} else {
		e.line("import \"zhexprog/zhexrt\"")
	}
	e.line("")
	e.line("func init() {")
	e.depth++
	// Sorted by path: one program must always generate the same Go source,
	// whatever order the source map iterates in.
	paths := make([]string, 0, len(e.p.sources))
	for path := range e.p.sources {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		e.linef("zhexrt.Sources[%q] = %s", path, strconv.Quote(e.p.sources[path]))
		if source, ok := StdSourceByPath(path); ok && source == e.p.sources[path] {
			e.linef("zhexrt.StdFiles[%q] = true", path)
		}
	}
	e.depth--
	e.line("}")
	e.line("")
}

// emitBody writes the words and the entry; the header and position table
// are assembled around it afterwards.
func (e *nativeEmitter) emitBody() {
	for _, w := range e.words {
		e.emitWord(w)
		e.line("")
	}
	e.emitEntry()
	for _, w := range e.boundaries {
		e.line("")
		e.emitBoundary(w)
	}
	e.emitJSONCodecs()
	e.emitShowFuncs()
}

// wordKey identifies a word for package-level naming.
func wordKey(w *word) string {
	if w.module == "" {
		return "w:" + w.name
	}
	return "w:" + w.origin() + "." + w.name
}

// wordGoName is the word's qualified Zhex name, for diagnostics.
func wordGoName(w *word) string {
	if w.module == "" {
		return w.name
	}
	return w.module + "." + w.name
}

// emitWord writes one Zhex word as a Go function. A pure word returns its
// value; a word with an inferred effective Result signature returns
// (value, *zhexrt.Error) where a non-nil error is the Result's failure; a
// word with an explicit Result signature returns the Result directly and
// escaping failures become its Err.
func (e *nativeEmitter) emitWord(w *word) {
	refs, reads := e.collectRefs(w.body)
	e.fn = &nativeFunc{word: w, fallible: w.inferred, hasDefer: w.hasDefer, locals: map[string]string{}, localUsed: map[string]bool{}, refs: refs, reads: reads}
	e.fn.pre = &strings.Builder{}
	name := e.packageName(wordKey(w), wordGoName(w))
	resultType := e.wordHeader(w, name)
	e.depth++
	if wordIsLeaf(w) {
		e.linef("zhexrt.CheckWordDepth(__site, %q)", wordProfileName(w))
	} else {
		e.linef("zhexrt.EnterWord(__site, %q)", wordProfileName(w))
		if w.hasDefer {
			e.line("defer zhexrt.LeaveWord()")
		} else {
			e.fn.cleanups = append(e.fn.cleanups, "zhexrt.LeaveWord()")
		}
	}
	e.emitDeferFrame()
	e.linef("var __result %s", resultType)
	e.declareIsNames(e.isFound)
	if wordReturnsUnit(w) {
		// A Unit word reads nothing: every line of its body is an
		// ordinary line (#226), so the tail assigns nothing. An inferred
		// Unit word keeps its success type in success, not result (#276).
		e.statements(w.body, "")
	} else {
		e.statements(w.body, "__result")
	}
	e.emitCleanups()
	if w.inferred {
		e.line("return __result, nil")
	} else {
		e.line("return __result")
	}
	e.depth--
	e.line("}")
}

// wordHeader opens the Go function of one word under name and returns the Go
// type of its value.
func (e *nativeEmitter) wordHeader(w *word, name string) string {
	resultType := e.goType(w.pos, w.result)
	if w.inferred {
		resultType = e.goType(w.pos, w.success)
	}
	var params []string
	for _, param := range w.params {
		params = append(params, e.localName(param.name)+" "+e.goType(param.pos, param.typ))
	}
	// __site carries the call's position so the depth-limit diagnostic
	// reports the 257th call site, like the interpreter (eval reports the
	// call expression, never the declaration)
	params = append(params, "__site zhexrt.Pos")
	if w.inferred {
		e.linef("func %s(%s) (%s, *zhexrt.Error) {", name, strings.Join(params, ", "), resultType)
	} else {
		e.linef("func %s(%s) %s {", name, strings.Join(params, ", "), resultType)
	}
	return resultType
}

// wordIsLeaf reports whether w's body is proven never to invoke any user
// word (directly, indirectly through a function value, via a callback
// built-in, through a record field default, or through json.decode default
// thunks). Such words cannot deepen the call stack, so they emit
// zhexrt.CheckWordDepth instead of zhexrt.EnterWord/defer zhexrt.LeaveWord(),
// avoiding defer overhead while preserving exact 256-frame depth-limit semantics.
func wordIsLeaf(w *word) bool {
	return statementsAreLeaf(w.body, nil)
}

func statementsAreLeaf(stmts []*statement, seen map[*recordType]bool) bool {
	for _, s := range stmts {
		if !statementIsLeaf(s, seen) {
			return false
		}
	}
	return true
}

func statementIsLeaf(s *statement, seen map[*recordType]bool) bool {
	if s == nil {
		return true
	}
	if !exprIsLeaf(s.expr, seen) || !exprIsLeaf(s.end, seen) || !exprIsLeaf(s.step, seen) {
		return false
	}
	if !statementsAreLeaf(s.body, seen) || !statementsAreLeaf(s.otherwise, seen) {
		return false
	}
	for _, step := range s.steps {
		if !exprIsLeaf(step, seen) {
			return false
		}
	}
	return true
}

func exprIsLeaf(x *expression, seen map[*recordType]bool) bool {
	if x == nil {
		return true
	}
	if x.kind == "call" && !x.partial {
		if x.word != nil || x.binding != nil || x.left != nil {
			return false
		}
		if x.record != nil {
			if !x.record.choice {
				if seen == nil {
					seen = map[*recordType]bool{}
				}
				if !seen[x.record] {
					seen[x.record] = true
					for _, f := range x.record.fields {
						if f.defaultExpr != nil && !exprIsLeaf(f.defaultExpr, seen) {
							return false
						}
					}
				}
			}
		} else {
			if x.text == "json.decode" {
				return false
			}
			for _, arg := range x.args {
				if _, _, isFn := functionTypeParts(arg.typ); isFn {
					return false
				}
			}
		}
	}
	if !exprIsLeaf(x.left, seen) || !exprIsLeaf(x.right, seen) {
		return false
	}
	for _, arg := range x.args {
		if !exprIsLeaf(arg, seen) {
			return false
		}
	}
	for _, arg := range x.sourceArgs {
		if !exprIsLeaf(arg, seen) {
			return false
		}
	}
	if !statementsAreLeaf(x.handler, seen) {
		return false
	}
	if x.statement != nil && !statementIsLeaf(x.statement, seen) {
		return false
	}
	for i := range x.arms {
		if !statementsAreLeaf(x.arms[i].body, seen) {
			return false
		}
	}
	for _, entry := range x.entries {
		if !collectEntryIsLeaf(entry, seen) {
			return false
		}
	}
	return true
}

func collectEntryIsLeaf(entry *collectEntry, seen map[*recordType]bool) bool {
	if entry == nil {
		return true
	}
	if !exprIsLeaf(entry.expr, seen) || !exprIsLeaf(entry.rangeEnd, seen) || !exprIsLeaf(entry.rangeStep, seen) {
		return false
	}
	for _, inner := range entry.body {
		if !collectEntryIsLeaf(inner, seen) {
			return false
		}
	}
	for _, inner := range entry.otherwise {
		if !collectEntryIsLeaf(inner, seen) {
			return false
		}
	}
	return true
}

// wordAt names the Go function a call at pos uses: the word's own, or, for a
// standard-module word called from outside the standard modules, the wrapper
// that names that caller on failure (#401).
func (e *nativeEmitter) wordAt(w *word, pos position) string {
	if !w.std || inStdModule(pos) {
		return e.packageName(wordKey(w), wordGoName(w))
	}
	if !e.seenBoundary[w] {
		if e.seenBoundary == nil {
			e.seenBoundary = map[*word]bool{}
		}
		e.seenBoundary[w] = true
		e.boundaries = append(e.boundaries, w)
	}
	return e.boundaryName(w)
}

func (e *nativeEmitter) boundaryName(w *word) string {
	return e.packageName("called:"+wordKey(w), wordGoName(w)+"__called")
}

// emitBoundary writes the wrapper of one standard-module word: __site is
// already the caller's position, so it only has to name it on the way out.
func (e *nativeEmitter) emitBoundary(w *word) {
	e.fn = &nativeFunc{word: w, locals: map[string]string{}, localUsed: map[string]bool{}}
	e.wordHeader(w, e.boundaryName(w))
	e.depth++
	e.line("__outer := zhexrt.EnterStd(__site)")
	var args []string
	for _, param := range w.params {
		args = append(args, e.localName(param.name))
	}
	call := fmt.Sprintf("%s(%s)", e.packageName(wordKey(w), wordGoName(w)), strings.Join(append(args, "__site"), ", "))
	if w.inferred {
		e.linef("__value, __err := %s", call)
		e.line("zhexrt.LeaveStd(__outer)")
		e.line("return __value, zhexrt.Called(__site, __err)")
	} else {
		e.linef("__value := %s", call)
		e.line("zhexrt.LeaveStd(__outer)")
		if isResult(w.result) {
			e.line("return zhexrt.CalledResult(__site, __value)")
		} else {
			e.line("return __value")
		}
	}
	e.depth--
	e.line("}")
}

// invocation is a call at pos that runs a function value of the program's: a
// boundary like wordAt's, since the value may be a standard-module word.
func (e *nativeEmitter) invocation(pos position, result valueType, call string) string {
	at := e.posVar(pos)
	named := "__value"
	if isResult(result) {
		named = fmt.Sprintf("zhexrt.CalledResult(%s, __value)", at)
	}
	return fmt.Sprintf("func() %s {\n__outer := zhexrt.EnterStd(%s)\n__value := %s\nzhexrt.LeaveStd(__outer)\nreturn %s\n}()", e.goType(pos, result), at, call, named)
}

// bindingCall invokes the function value x names with args.
func (e *nativeEmitter) bindingCall(x *expression, callee string, args []string) string {
	call := fmt.Sprintf("%s(%s)", callee, strings.Join(args, ", "))
	_, result, ok := functionTypeParts(x.binding.typ)
	if !ok {
		return call
	}
	if e.partials[x.binding.typ] {
		call = e.invokedFrom(x.pos, result, call)
	}
	if !e.stdPartials[x.binding.typ] || inStdModule(x.pos) {
		return call
	}
	return e.invocation(x.pos, result, call)
}

// invokedFrom runs call, which invokes a function value, as invoked at pos:
// a partial reports its failures there (#432).
func (e *nativeEmitter) invokedFrom(pos position, result valueType, call string) string {
	return fmt.Sprintf("func() %s {\n__from := zhexrt.InvokeFrom(%s)\n__value := %s\nzhexrt.InvokeFrom(__from)\nreturn __value\n}()", e.goType(pos, result), e.posVar(pos), call)
}

// emitDeferFrame installs one top-level defer for functions that contain a
// defer statement (#348): on any exit (including console.exit/fail and
// runtime diagnostic panics), active loop guards and open streams drain
// first, then registered defers run LIFO even if an earlier defer panics
// (last panic wins, matching eval.drainDefers).
func (e *nativeEmitter) emitDeferFrame() {
	if !e.fn.hasDefer {
		return
	}
	e.line("var __zhexCleanups []func()")
	e.line("var __zhexDefers []func()")
	e.line("__zhexDepth := zhexrt.Depth()")
	e.line("defer func() {")
	e.depth++
	e.line("var __zhexPanic any")
	e.line("__zhexPanicked := false")
	e.line("if __r := recover(); __r != nil {")
	e.depth++
	e.line("__zhexPanic = __r")
	e.line("__zhexPanicked = true")
	e.line("zhexrt.SetDepth(__zhexDepth)")
	e.depth--
	e.line("}")
	e.line("for __i := len(__zhexCleanups) - 1; __i >= 0; __i-- {")
	e.depth++
	e.line("__zhexCleanups[__i]()")
	e.depth--
	e.line("}")
	e.line("for __i := len(__zhexDefers) - 1; __i >= 0; __i-- {")
	e.depth++
	e.line("func() {")
	e.depth++
	e.line("defer func() {")
	e.depth++
	e.line("if __r := recover(); __r != nil {")
	e.depth++
	e.line("__zhexPanic = __r")
	e.line("__zhexPanicked = true")
	e.depth--
	e.line("}")
	e.depth--
	e.line("}()")
	e.line("__zhexDefers[__i]()")
	e.depth--
	e.line("}()")
	e.depth--
	e.line("}")
	e.line("if __zhexPanicked {")
	e.depth++
	e.line("panic(__zhexPanic)")
	e.depth--
	e.line("}")
	e.depth--
	e.line("}()")
}

// pushCleanup registers a statement every early return inside the
// current scope must run first (traversal guards, open streams).
func (e *nativeEmitter) pushCleanup(statement string) {
	e.fn.cleanups = append(e.fn.cleanups, statement)
	if e.fn.hasDefer {
		e.linef("__zhexCleanups = append(__zhexCleanups, func() { %s })", statement)
	}
}

// popCleanup deregisters the innermost cleanup, emitting it for the
// normal path.
func (e *nativeEmitter) popCleanup() {
	last := len(e.fn.cleanups) - 1
	if e.fn.hasDefer {
		e.line("__zhexCleanups = __zhexCleanups[:len(__zhexCleanups)-1]")
	}
	e.linef("%s", e.fn.cleanups[last])
	e.fn.cleanups = e.fn.cleanups[:last]
}

// emitCleanups writes every pending cleanup, for an early return.
func (e *nativeEmitter) emitCleanups() {
	if e.fn.hasDefer && len(e.fn.cleanups) > 0 {
		e.line("__zhexCleanups = __zhexCleanups[:0]")
	}
	for i := len(e.fn.cleanups) - 1; i >= 0; i-- {
		e.linef("%s", e.fn.cleanups[i])
	}
}

// failReturn emits the early-error return for the current function shape:
// the entry returns the diagnostic, a fallible word pairs it with the
// zero of its success type, and an explicit-Result word makes it the
// returned Result's Err.
func (e *nativeEmitter) failReturn(errExpr string) {
	if e.fn.hasDefer && len(e.fn.cleanups) > 0 {
		e.pre("__zhexCleanups = __zhexCleanups[:0]")
	}
	for i := len(e.fn.cleanups) - 1; i >= 0; i-- {
		e.pre("%s", e.fn.cleanups[i])
	}
	if e.fn.word == nil {
		e.pre("return %s", errExpr)
		return
	}
	if e.fn.fallible {
		e.pre("return zhexrt.Zero[%s](), %s", e.goType(e.fn.word.pos, e.fn.word.success), errExpr)
		return
	}
	inner, _ := resultInner(e.fn.word.result)
	e.pre("return zhexrt.Result[%s]{Err: %s}", e.goType(e.fn.word.pos, inner), errExpr)
}

// emitEntry writes zhexMain (the top-level statements, or the entry's
// zero-argument main word) and the Go main that runs it.
func (e *nativeEmitter) emitEntry() {
	refs, reads := e.collectRefs(e.p.body)
	e.fn = &nativeFunc{hasDefer: statementsHaveDefer(e.p.body), locals: map[string]string{}, localUsed: map[string]bool{}, refs: refs, reads: reads}
	e.fn.pre = &strings.Builder{}
	e.line("func zhexMain() *zhexrt.Error {")
	e.depth++
	e.emitDeferFrame()
	e.declareIsNames(e.isFound)
	if len(e.p.body) == 0 {
		if main := entryMainWord(e.p); main != nil {
			name := e.packageName(wordKey(main), wordGoName(main))
			if main.inferred {
				// an if-guard, so the success path falls through to the
				// plain return below instead of past an unreachable one
				e.linef("_, err := %s(%s)", name, e.posVar(main.pos))
				e.line("if err != nil {")
				e.depth++
				e.line("return err")
				e.depth--
				e.line("}")
			} else if _, ok := resultInner(main.result); ok {
				e.linef("return %s(%s).Err", name, e.posVar(main.pos))
			} else {
				e.linef("%s(%s)", name, e.posVar(main.pos))
			}
		}
	} else {
		e.statements(e.p.body, "")
	}
	e.line("return nil")
	e.depth--
	e.line("}")
	e.line("")
	e.line("func main() {")
	e.depth++
	e.line("zhexrt.Run(zhexMain)")
	e.depth--
	e.line("}")
}
