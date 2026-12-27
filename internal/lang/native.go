package lang

import (
	"fmt"
	"go/ast"
	"go/format"
	goparser "go/parser"
	"sort"
	"strconv"
	"strings"

	"zhex/internal/zhexrt"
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
	word      *word
	fallible  bool // returns (T, *zhexrt.Error); the entry returns *zhexrt.Error
	hasDefer  bool // emits __zhexCleanups / __zhexDefers top-level drain
	locals    map[string]string
	localUsed map[string]bool
	asked     map[string]int // how often a name was asked for (#550)
	pre       *strings.Builder
	refs      map[*binding]bool // bindings the body reads or assigns
	reads     map[*binding]bool // bindings the body reads
	cleanups  []string          // statements run before early returns inside their scope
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

// line writes one Go line at the current depth. text is written verbatim:
// it is never a format, so the "%" of a remainder needs no escaping.
func (e *nativeEmitter) line(text string) {
	e.b.WriteString(strings.Repeat("\t", e.depth))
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

// ---------------------------------------------------------------- types

// goType maps a Zhex type to its Go representation. The checker is
// monomorphic, so the mapping is total on the compiled subset: Int is
// the interpreter's two-limb struct, collections are zhexrt generics
// over pointers (sharing semantics, GC-covered cycles), records and
// choices are the generated structs, and Results collapse to one runtime
// repr. Anything unsupported fences.
func (e *nativeEmitter) goType(pos position, t valueType) string {
	switch t {
	case intType:
		return "zhexrt.Int"
	case boolType:
		return "bool"
	case stringType:
		return "string"
	case bytesType:
		return "zhexrt.Bytes"
	case unitType, neverType:
		return "zhexrt.Unit"
	case bufferType:
		return "*zhexrt.Buffer"
	case fileType:
		return "*zhexrt.File"
	case lockType:
		return "*zhexrt.Lock"
	case netResponseType:
		return "*zhexrt.NetResponse"
	case netListenerType:
		return "*zhexrt.NetListener"
	case netRequestType:
		return "*zhexrt.NetRequest"
	case netResponseWriterType:
		return "*zhexrt.NetResponseWriter"
	case netStreamType:
		return "*zhexrt.NetStream"
	case procType:
		return "*zhexrt.Proc"
	case jsonType:
		return "*zhexrt.Json"
	case errorType:
		return "*zhexrt.Error"
	case dateType:
		return "zhexrt.Date"
	case timeType:
		return "zhexrt.Time"
	case durationType:
		return "zhexrt.Duration"
	case instantType:
		return "zhexrt.Instant"
	case timezoneType:
		return "zhexrt.TimeZone"
	case zonedType:
		return "zhexrt.ZonedDateTime"
	}
	if inner, ok := resultInner(t); ok {
		return "zhexrt.Result[" + e.goType(pos, inner) + "]"
	}
	if kind, inner, ok := collectionInner(t); ok {
		if kind == "List" {
			return "*zhexrt.List[" + e.goType(pos, inner) + "]"
		}
		return "*zhexrt.Array[" + e.goType(pos, inner) + "]"
	}
	if base, args, ok := typeApplication(t); ok {
		switch base {
		case "Option":
			return "zhexrt.Option[" + e.goType(pos, args[0]) + "]"
		case "Map":
			return "*zhexrt.Map[" + e.goType(pos, args[0]) + ", " + e.goType(pos, args[1]) + "]"
		case "Set":
			return "*zhexrt.Set[" + e.goType(pos, args[0]) + "]"
		}
	}
	if params, result, ok := functionTypeParts(t); ok {
		if anyResult(params) {
			nativeFence(pos, "fallible function values")
		}
		var ins []string
		for _, param := range params {
			ins = append(ins, e.goType(pos, param))
		}
		// a function value returning a Result carries the Result as its
		// Go return; try and catch unwrap it at the call sites
		return "func(" + strings.Join(ins, ", ") + ") " + e.goType(pos, result)
	}
	if isInlineRecordType(t) {
		return "*" + e.inlineStructName(t)
	}
	if record := e.byID[string(t)]; record != nil && !record.builtin {
		return "*" + e.packageName("t:"+record.id(), record.id())
	}
	nativeFence(pos, fmt.Sprintf("%s values", t))
	return ""
}

// anyResult reports whether any parameter type is a Result.
func anyResult(params []valueType) bool {
	for _, param := range params {
		if isResult(param) {
			return true
		}
	}
	return false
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

// inlineStructName names one canonical inline named record type's Go struct.
func (e *nativeEmitter) inlineStructName(t valueType) string {
	return e.packageName("inline:"+string(t), "inline "+string(t))
}

// inlineRecordFieldNames returns the Go field names for an inline record's
// canonical fields, deduplicated within the struct.
func (e *nativeEmitter) inlineRecordFieldNames(t valueType) []string {
	if got, ok := e.inlineFieldNames[string(t)]; ok {
		return got
	}
	fields, _ := inlineRecordFields(t)
	used := map[string]bool{}
	names := make([]string, len(fields))
	for i, field := range fields {
		name := goMangle(field.name)
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s_%d", goMangle(field.name), n)
		}
		used[name] = true
		names[i] = name
	}
	if e.inlineFieldNames == nil {
		e.inlineFieldNames = map[string][]string{}
	}
	e.inlineFieldNames[string(t)] = names
	return names
}

// emitInlineRecords writes one Go struct per reachable canonical inline named
// record type, deduplicated across words and modules.
func (e *nativeEmitter) emitInlineRecords() {
	for _, t := range e.inlineOrder {
		fields, _ := inlineRecordFields(t)
		name := e.inlineStructName(t)
		e.linef("// inline %s", t)
		e.linef("type %s struct {", name)
		e.depth++
		names := e.inlineRecordFieldNames(t)
		for i, field := range fields {
			e.linef("%s %s", names[i], e.goType(field.pos, field.typ))
		}
		e.depth--
		e.line("}")
		e.line("")
	}
}

// recordFieldNames returns the Go field names for a record's fields, in
// declaration order, deduplicated within the record. Choices flatten
// every variant's payload onto one struct, prefixed by variant name so
// spellings never collide.
func (e *nativeEmitter) recordFieldNames(r *recordType) []string {
	if got, ok := e.recordFields[r.id()]; ok {
		return got
	}
	var fields []parameter
	if r.choice {
		for _, variant := range r.variants {
			for _, field := range variant.fields {
				fields = append(fields, parameter{name: variant.name + "-" + field.name, typ: field.typ})
			}
		}
	} else {
		fields = r.fields
	}
	used := map[string]bool{}
	var names []string
	for _, field := range fields {
		name := goMangle(field.name)
		for i := 2; used[name]; i++ {
			name = fmt.Sprintf("%s_%d", goMangle(field.name), i)
		}
		used[name] = true
		names = append(names, name)
	}
	e.recordFields[r.id()] = names
	return names
}

// emitRecords writes one Go struct per reachable record and choice:
// field-for-field for records, a tag plus prefixed payload fields for
// choices.
func (e *nativeEmitter) emitRecords() {
	for _, r := range e.records {
		name := e.packageName("t:"+r.id(), r.id())
		if r.choice {
			e.linef("// %s: tag values %s", r.id(), e.variantIndexComment(r))
			e.linef("type %s struct {", name)
			e.depth++
			e.line("tag int")
			for i, variant := range r.variants {
				for j, field := range variant.fields {
					e.linef("%s %s", e.recordFieldNames(r)[e.variantFieldBase(r, i)+j], e.goType(field.pos, field.typ))
				}
			}
			e.depth--
			e.line("}")
			e.line("")
			continue
		}
		e.linef("type %s struct {", name)
		e.depth++
		names := e.recordFieldNames(r)
		for i, field := range r.fields {
			e.linef("%s %s", names[i], e.goType(field.pos, field.typ))
		}
		e.depth--
		e.line("}")
		e.line("")
	}
}

func (e *nativeEmitter) variantIndexComment(r *recordType) string {
	var parts []string
	for i, variant := range r.variants {
		parts = append(parts, fmt.Sprintf("%d=%s", i, variant.name))
	}
	return strings.Join(parts, ", ")
}

// variantFieldBase is the first payload field index of a variant on the
// flattened choice struct.
func (e *nativeEmitter) variantFieldBase(r *recordType, variant int) int {
	base := 0
	for i := 0; i < variant; i++ {
		base += len(r.variants[i].fields)
	}
	return base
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
	e.linef("zhexrt.EnterWord(__site, %q)", wordProfileName(w))
	e.line("defer zhexrt.LeaveWord()")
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
	e.line("defer func() {")
	e.depth++
	e.line("var __zhexPanic any")
	e.line("__zhexPanicked := false")
	e.line("if __r := recover(); __r != nil {")
	e.depth++
	e.line("__zhexPanic = __r")
	e.line("__zhexPanicked = true")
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

// statements emits a Zhex block; target is the lvalue receiving the
// block's value ("" discards it).
func (e *nativeEmitter) statements(body []*statement, target string) {
	for i, s := range body {
		last := i == len(body)-1
		if last && target != "" && blockValueKind(s) {
			e.statement(s, target)
		} else {
			e.statement(s, "")
		}
	}
}

// blockValueKind reports whether a statement can carry its block's value.
func blockValueKind(s *statement) bool {
	switch s.kind {
	case "expression", "if", "flow", "return":
		return true
	}
	return false
}

// statement emits one statement; target receives its value when the
// statement is its block's tail ("" discards).
func (e *nativeEmitter) statement(s *statement, target string) {
	switch s.kind {
	case "expression":
		e.emitExprStatement(s.expr, target)
	case "break":
		e.emitLoopControl("break", s.pos)
	case "continue":
		e.emitLoopControl("continue", s.pos)
	case "defer":
		e.emitDefer(s)
	case "pass":
	case "return":
		e.emitReturn(s)
	case "let", "var", "assign":
		e.emitBinding(s)
	case "let-pattern":
		e.emitLetPattern(s)
	case "if":
		e.emitIf(s, target)
	case "match":
		e.emitMatch(s.expr, target)
	case "while":
		e.emitWhile(s)
	case "for":
		e.emitForRange(s)
	case "for-collection":
		e.emitForCollection(s)
	case "for-lines":
		e.emitForLines(s)
	case "for-console":
		e.emitForConsole(s)
	case "flow":
		e.emitFlow(s, target)
	default:
		nativeFence(s.pos, s.kind+" statements")
	}
}

// emitReturn writes an early exit: the value first, while traversal guards
// are still held as in eval, then the cleanups, then the Go return.
func (e *nativeEmitter) emitReturn(s *statement) {
	e.fn.pre = &strings.Builder{}
	v, typ := "zhexrt.Unit{}", unitType
	if s.expr != nil {
		v, typ = e.expr(s.expr), s.expr.typ
	}
	e.flushPre()
	if neverReturns(s.expr) {
		e.linef("%s", v)
		return
	}
	fallible := e.fn.word != nil && e.fn.fallible
	if s.expr != nil && (len(e.fn.cleanups) > 0 || fallible && isResult(typ)) {
		temp := e.temp()
		e.linef("%s := %s", temp, v)
		v = temp
	}
	e.emitCleanups()
	switch {
	case fallible && isResult(typ):
		// An inferred Result word's Go function returns (value, error):
		// `return ok(v)` hands over v, `return err(e)` hands over e (#277).
		e.linef("return %s.Value, %s.Err", v, v)
	case fallible:
		e.linef("return %s, nil", v)
	default:
		e.linef("return %s", v)
	}
}

// neverReturns reports whether the expression is a console.exit,
// console.fail, or fail call: it terminates the statement's path instead
// of producing the fallback value, so a block tail carrying it assigns
// nothing.
func neverReturns(x *expression) bool {
	return x != nil && x.kind == "call" && (x.text == "console.exit" || x.text == "console.fail" || x.text == "fail")
}

// emitExprStatement evaluates an expression for its value or effect.
func (e *nativeEmitter) emitExprStatement(x *expression, target string) {
	if x.kind == "statement-value" {
		e.statement(x.statement, target)
		return
	}
	if x.kind == "match" {
		e.emitMatch(x, target)
		return
	}
	e.fn.pre = &strings.Builder{}
	v := e.expr(x)
	hoisted := e.fn.pre.Len() != 0
	e.flushPre()
	// err(...) standing in an inferred Unit word's tail is that word's
	// result, not a dropped value.
	if w := e.fn.word; target == "" && w != nil && e.fn.fallible && wordReturnsUnit(w) && x.kind == "call" && x.text == "err" {
		temp := e.temp()
		e.linef("%s := %s", temp, v)
		e.emitCleanups()
		e.linef("return __result, %s.Err", temp)
		return
	}
	if target != "" && neverReturns(x) {
		e.linef("%s", v)
		return
	}
	if target != "" && x.typ != unitType {
		e.linef("%s = %s", target, v)
	} else if isCallShaped(x) && !hoisted && isGoCall(v) {
		e.linef("%s", v)
	} else {
		e.linef("_ = %s", v)
	}
}

// emitBinding writes let/var/assign, including block-valued right-hand
// sides; a binding Zhex never reads evaluates for effect only.
func (e *nativeEmitter) emitBinding(s *statement) {
	if s.kind != "assign" && !e.fn.refs[s.binding] {
		e.emitExprStatement(s.expr, "")
		return
	}
	name := e.localName(s.name)
	if s.kind == "assign" && s.binding != nil {
		name = e.bindingRef(s.binding)
	}
	// An assigned-only local still needs its storage for subsequent writes.
	// Go requires a read even when the Zhex program never reads the value.
	markUnread := func() {
		if s.kind == "var" && !e.fn.reads[s.binding] {
			e.linef("_ = %s", name)
		}
	}
	if s.expr != nil && s.expr.typ == neverType {
		if s.kind != "assign" {
			e.linef("var %s %s", name, e.goType(s.pos, s.binding.typ))
			e.linef("_ = %s", name)
		}
		e.emitExprStatement(s.expr, "")
		return
	}
	if s.expr != nil && s.expr.kind == "statement-value" {
		e.emitBlockValue(s, name, markUnread, func(target string) { e.statement(s.expr.statement, target) })
		return
	}
	// the parser hands a let-bound match straight to the expression
	// grammar, unwrapped (statementExpression)
	if s.expr != nil && s.expr.kind == "match" {
		e.emitBlockValue(s, name, markUnread, func(target string) { e.emitMatch(s.expr, target) })
		return
	}
	e.fn.pre = &strings.Builder{}
	v := e.expr(s.expr)
	e.flushPre()
	if s.kind == "assign" {
		e.linef("%s = %s", name, v)
	} else {
		e.linef("%s := %s", name, v)
		markUnread()
	}
}

// emitBlockValue writes a binding whose value a block makes. A name the
// block binds itself, as the pattern in `let n = match o` / `case
// Option.Some(n)`, hides the Go variable of the same name, so the value
// then goes through a temporary (#550).
func (e *nativeEmitter) emitBlockValue(s *statement, name string, markUnread func(), block func(target string)) {
	const hole = "\x00target\x00"
	asked := e.fn.asked[s.name]
	saved := e.b
	e.b = strings.Builder{}
	block(hole)
	body := e.b.String()
	e.b = saved
	typ := e.goType(s.pos, s.expr.typ)
	if e.fn.asked[s.name] > asked {
		temp := e.temp()
		e.linef("var %s %s", temp, typ)
		e.b.WriteString(strings.ReplaceAll(body, hole, temp))
		if s.kind == "assign" {
			e.linef("%s = %s", name, temp)
			return
		}
		e.linef("%s := %s", name, temp)
		markUnread()
		return
	}
	if s.kind != "assign" {
		e.linef("var %s %s", name, e.goType(s.pos, s.binding.typ))
		markUnread()
	}
	e.b.WriteString(strings.ReplaceAll(body, hole, name))
}

// emitLetPattern evaluates a destructuring RHS once, then extracts each
// referenced pattern binding from the inline record's canonical fields.
func (e *nativeEmitter) emitLetPattern(s *statement) {
	needed := false
	for i := range s.pattern {
		if s.pattern[i].binding != nil && e.fn.refs[s.pattern[i].binding] {
			needed = true
			break
		}
	}
	if !needed {
		e.emitExprStatement(s.expr, "")
		return
	}
	temp := e.temp()
	if s.expr != nil && s.expr.kind == "statement-value" {
		e.linef("var %s %s", temp, e.goType(s.pos, s.expr.typ))
		e.statement(s.expr.statement, temp)
	} else if s.expr != nil && s.expr.kind == "match" {
		e.linef("var %s %s", temp, e.goType(s.pos, s.expr.typ))
		e.emitMatch(s.expr, temp)
	} else {
		e.fn.pre = &strings.Builder{}
		v := e.expr(s.expr)
		e.flushPre()
		e.linef("%s := %s", temp, v)
	}
	names := e.inlineRecordFieldNames(s.expr.typ)
	for i := range s.pattern {
		entry := &s.pattern[i]
		if entry.binding == nil || !e.fn.refs[entry.binding] {
			continue
		}
		local := e.localName(entry.name)
		e.linef("%s := %s.%s", local, temp, names[entry.index])
	}
}

func (e *nativeEmitter) emitIf(s *statement, target string) {
	e.fn.pre = &strings.Builder{}
	cond := e.expr(s.expr)
	e.flushPre()
	e.linef("if %s {", cond)
	e.depth++
	e.statements(s.body, target)
	e.depth--
	if len(s.otherwise) != 0 {
		e.line("} else {")
		e.depth++
		e.statements(s.otherwise, target)
		e.depth--
	}
	e.line("}")
}

// emitMatch writes a match as a switch of pattern conditions: literals and
// variant tags per arm, payload patterns folded with && (#531).
func (e *nativeEmitter) emitMatch(x *expression, target string) {
	e.fn.pre = &strings.Builder{}
	subject := e.expr(x.left)
	e.flushPre()
	temp := e.temp()
	e.linef("%s := %s", temp, subject)
	e.line("_ = " + temp)
	e.line("switch {")
	for _, arm := range x.arms {
		conds := make([]string, 0, len(arm.patterns))
		for pi := range arm.patterns {
			if cond := e.patternCond(x.left.typ, &arm.patterns[pi], temp); cond != "" {
				conds = append(conds, cond)
			}
		}
		if len(conds) == 0 {
			e.depth--
			e.line("default:")
			e.depth++
		} else {
			e.depth--
			e.linef("case %s:", strings.Join(conds, " || "))
			e.depth++
		}
		e.depth++
		e.bindPattern(x.left.typ, &arm.patterns[0], temp)
		e.statements(arm.body, target)
		e.depth--
	}
	e.line("}")
}

// patternCond builds the Go boolean one pattern matches: "" for a wildcard or
// a binding, which matches everything.
func (e *nativeEmitter) patternCond(t valueType, p *matchPattern, read string) string {
	switch p.kind {
	case "wildcard", "bind":
		return ""
	case "text":
		return fmt.Sprintf("%s == %s", read, strconv.Quote(p.literal))
	case "number":
		if p.number.Fits64() {
			return fmt.Sprintf("%s == zhexrt.I64(%d)", read, p.number.AsInt64())
		}
		return fmt.Sprintf("%s == zhexrt.Int{Lo: %d, Hi: %d}", read, p.number.Lo, p.number.Hi)
	case "bool":
		return fmt.Sprintf("%s == %t", read, p.boolean)
	}
	if inner := e.optionInner(t); inner != "" {
		if p.variant == 0 {
			return fmt.Sprintf("!%s.Some", read)
		}
		cond := fmt.Sprintf("%s.Some", read)
		if sub := e.patternCond(inner, &p.fields[0], read+".Value"); sub != "" {
			cond += " && " + sub
		}
		return "(" + cond + ")"
	}
	if t == jsonType {
		cond := fmt.Sprintf("%s.Kind == %d", read, p.variant)
		for j := range p.fields {
			if sub := e.patternCond(p.types[j], &p.fields[j], read+"."+jsonPayloadField(p.variant)); sub != "" {
				cond += " && " + sub
			}
		}
		return "(" + cond + ")"
	}
	record := e.byID[string(t)]
	if record == nil {
		nativeFence(p.pos, "pattern of type "+string(t))
	}
	names := e.recordFieldNames(record)
	base := e.variantFieldBase(record, p.variant)
	cond := fmt.Sprintf("%s.tag == %d", read, p.variant)
	for j := range p.fields {
		if sub := e.patternCond(p.types[j], &p.fields[j], read+"."+names[base+j]); sub != "" {
			cond += " && " + sub
		}
	}
	return "(" + cond + ")"
}

// bindPattern assigns the names a matched pattern binds.
func (e *nativeEmitter) bindPattern(t valueType, p *matchPattern, read string) {
	e.patternNames(t, p, read, func(b *binding, read string) { e.linef("%s := %s", e.localName(b.name), read) })
}

// patternNames gives each name a pattern binds, and that is used, to bind.
func (e *nativeEmitter) patternNames(t valueType, p *matchPattern, read string, bind func(*binding, string)) {
	switch p.kind {
	case "bind":
		if p.binding == nil || !e.fn.refs[p.binding] {
			return
		}
		bind(p.binding, read)
	case "variant":
		if !patternBinds(p) {
			return
		}
		if inner := e.optionInner(t); inner != "" {
			if p.variant != 0 {
				e.patternNames(inner, &p.fields[0], read+".Value", bind)
			}
			return
		}
		if t == jsonType {
			for j := range p.fields {
				e.patternNames(p.types[j], &p.fields[j], read+"."+jsonPayloadField(p.variant), bind)
			}
			return
		}
		record := e.byID[string(t)]
		if record == nil {
			nativeFence(p.pos, "pattern of type "+string(t))
		}
		names := e.recordFieldNames(record)
		base := e.variantFieldBase(record, p.variant)
		for j := range p.fields {
			e.patternNames(p.types[j], &p.fields[j], read+"."+names[base+j], bind)
		}
	}
}

// jsonPayloadField is the zhexrt.Json field holding the payload of the
// builtin Json alternative at variant: Bool, Text (Text's value or Number's
// literal), List, or Object.
func jsonPayloadField(variant int) string {
	switch variant {
	case 1:
		return "Bool"
	case 2, 3:
		return "Text"
	case 4:
		return "List"
	case 5:
		return "Object"
	}
	return ""
}

// optionInner returns Option<T>'s inner type, or "".
func (e *nativeEmitter) optionInner(t valueType) valueType {
	if base, args, ok := typeApplication(t); ok && base == "Option" && len(args) == 1 {
		return args[0]
	}
	return ""
}

func (e *nativeEmitter) emitWhile(s *statement) {
	e.fn.pre = &strings.Builder{}
	cond := e.expr(s.expr)
	pre := e.fn.pre.String()
	e.fn.pre.Reset()
	label := e.newLoopLabel(loopNeedsControl(s.body))
	if pre == "" {
		e.emitLoopLabel(label)
		e.linef("for %s {", cond)
		e.depth++
		e.pushLoopLabel(label)
		e.statements(s.body, "")
		e.popLoopLabel()
		e.depth--
		e.line("}")
		return
	}
	// the condition's preamble must re-run each pass
	e.emitLoopLabel(label)
	e.line("for {")
	e.depth++
	e.linef("%s", pre)
	e.linef("if !%s {", cond)
	e.depth++
	e.line("break")
	e.depth--
	e.line("}")
	e.pushLoopLabel(label)
	e.statements(s.body, "")
	e.popLoopLabel()
	e.depth--
	e.line("}")
}

// rangeTemps evaluates a range's start, end, and step once, in source
// order, into temporaries and checks the step is not zero. An omitted step
// is the literal 1.
func (e *nativeEmitter) rangeTemps(startExpr, endExpr, stepExpr *expression) (string, string, string) {
	start := e.expr(startExpr)
	e.flushPre()
	startTemp := e.temp()
	e.linef("%s := %s", startTemp, start)
	end := e.expr(endExpr)
	e.flushPre()
	endTemp := e.temp()
	e.linef("%s := %s", endTemp, end)
	stepTemp := "zhexrt.I64(1)"
	stepPos := endExpr.pos
	if stepExpr != nil {
		step := e.expr(stepExpr)
		e.flushPre()
		stepTemp = e.temp()
		e.linef("%s := %s", stepTemp, step)
		stepPos = stepExpr.pos
	}
	e.linef("zhexrt.RangeStep(%s, %s)", e.posVar(stepPos), stepTemp)
	return startTemp, endTemp, stepTemp
}

func rangeCondition(name, end, step string) string {
	return fmt.Sprintf("((zhexrt.Cmp(%s, zhexrt.I64(0)) > 0 && zhexrt.Cmp(%s, %s) < 0) || (zhexrt.Cmp(%s, zhexrt.I64(0)) < 0 && zhexrt.Cmp(%s, %s) > 0))",
		step, name, end, step, name, end)
}

// emitForRange writes `for n in range(start, end[, step])` — exclusive end.
func (e *nativeEmitter) emitForRange(s *statement) {
	e.fn.pre = &strings.Builder{}
	start, end, step := e.rangeTemps(s.expr, s.end, s.step)
	name := e.localName(s.name)
	label := e.newLoopLabel(loopNeedsControl(s.body))
	e.emitLoopLabel(label)
	e.linef("for %s := %s; %s; %s = zhexrt.RangeNext(%s, %s, %s) {", name, start, rangeCondition(name, end, step), name, name, step, end)
	e.depth++
	e.pushLoopLabel(label)
	e.statements(s.body, "")
	e.popLoopLabel()
	e.depth--
	e.line("}")
}

// emitForCollection writes `for v in list|array|map` and the dual-binding
// forms, with the interpreter's traversal guards as cleanups.
func (e *nativeEmitter) emitForCollection(s *statement) {
	label := e.newLoopLabel(loopNeedsControl(s.body))
	e.emitCollectionLoop(s.expr, s.name, s.secondName, s.binding, s.secondBinding, label, false, func() {
		e.statements(s.body, "")
	})
}

// emitCollectionLoop emits one collection traversal. transparent is true for
// a collect entry's for loop: it is a Go loop but not a Zhex loop target, so
// break/continue inside it still reach the enclosing Zhex loop's label.
func (e *nativeEmitter) emitCollectionLoop(expr *expression, name, secondName string, binding, secondBinding *binding, label string, transparent bool, body func()) {
	enter := func() {
		if !transparent {
			e.pushLoopLabel(label)
		}
	}
	leave := func() {
		if !transparent {
			e.popLoopLabel()
		}
	}
	e.fn.pre = &strings.Builder{}
	receiver := e.expr(expr)
	e.flushPre()
	temp := e.temp()
	e.linef("%s := %s", temp, receiver)
	local := e.localName(name)
	second := ""
	if secondName != "" {
		second = e.localName(secondName)
	}
	if kind, _, ok := collectionInner(expr.typ); ok && kind == "List" {
		e.linef("%s.Active++", temp)
		e.pushCleanup(fmt.Sprintf("%s.Active--", temp))
		index, item := "_", "_"
		if second != "" {
			if e.fn.refs[binding] {
				index = "__i"
			}
			if e.fn.refs[secondBinding] {
				item = second
			}
		} else if e.fn.refs[binding] {
			item = local
		}
		e.emitLoopLabel(label)
		if index == "_" && item == "_" {
			e.linef("for range %s.Items {", temp)
		} else {
			e.linef("for %s, %s := range %s.Items {", index, item, temp)
		}
		e.depth++
		if index != "_" {
			e.linef("%s := zhexrt.I64(int64(%s))", local, index)
		}
		enter()
		body()
		leave()
		e.depth--
		e.line("}")
		e.popCleanup()
		return
	}
	if kind, _, ok := collectionInner(expr.typ); ok && kind == "Array" {
		e.linef("%s.Active++", temp)
		e.pushCleanup(fmt.Sprintf("%s.Active--", temp))
		index, item := "_", "_"
		if second != "" {
			if e.fn.refs[binding] {
				index = "__i"
			}
			if e.fn.refs[secondBinding] {
				item = second
			}
		} else if e.fn.refs[binding] {
			item = local
		}
		e.emitLoopLabel(label)
		if index == "_" && item == "_" {
			e.linef("for range %s.Items {", temp)
		} else {
			e.linef("for %s, %s := range %s.Items {", index, item, temp)
		}
		e.depth++
		if index != "_" {
			// Coordinates are a fresh list, matching the interpreter.
			e.linef("__coords := make([]zhexrt.Int, len(%s.Shape))", temp)
			e.linef("__n := int64(%s)", index)
			e.linef("for __axis := len(%s.Shape) - 1; __axis >= 0; __axis-- {", temp)
			e.depth++
			e.linef("__coords[__axis] = zhexrt.I64(__n %% %s.Shape[__axis])", temp)
			e.linef("__n /= %s.Shape[__axis]", temp)
			e.depth--
			e.line("}")
			e.linef("%s := &zhexrt.List[zhexrt.Int]{Items: __coords}", local)
		}
		enter()
		body()
		leave()
		e.depth--
		e.line("}")
		e.popCleanup()
		return
	}
	// map: single binding iterates values, dual binding key then value
	e.linef("%s.Active++", temp)
	e.linef("%s.Rows()", temp)
	e.pushCleanup(fmt.Sprintf("%s.Active--", temp))
	if !e.fn.refs[binding] && (second == "" || !e.fn.refs[secondBinding]) {
		e.emitLoopLabel(label)
		e.linef("for range %s.Rows() {", temp)
		e.depth++
	} else if second != "" {
		e.emitLoopLabel(label)
		e.linef("for _, __entry := range %s.Rows() {", temp)
		e.depth++
		if e.fn.refs[binding] {
			e.linef("%s := __entry.Key", local)
		}
		if e.fn.refs[secondBinding] {
			e.linef("%s := __entry.Value", second)
		}
	} else {
		e.emitLoopLabel(label)
		e.linef("for _, __entry := range %s.Rows() {", temp)
		e.depth++
		if e.fn.refs[binding] {
			e.linef("%s := __entry.Value", local)
		}
	}
	enter()
	body()
	leave()
	e.depth--
	e.line("}")
	e.popCleanup()
}

// emitForLines writes `for line in file.stream(path)` — the stream always
// closes, including on early returns inside the body.
func (e *nativeEmitter) emitForLines(s *statement) {
	e.fn.pre = &strings.Builder{}
	path := e.expr(s.expr)
	e.flushPre()
	file := e.temp()
	e.linef("%s := zhexrt.StreamOpen(%s, %s)", file, e.posVar(s.pos), path)
	e.pushCleanup(fmt.Sprintf("zhexrt.FileClose(%s)", file))
	name := e.localName(s.name)
	linePos := e.posVar(s.pos)
	label := e.newLoopLabel(loopNeedsControl(s.body))
	e.emitLoopLabel(label)
	e.line("for {")
	e.depth++
	next := "_"
	if e.fn.refs[s.binding] {
		next = e.temp()
	}
	e.linef("%s, __ok := zhexrt.StreamLine(%s, %s)", next, linePos, file)
	e.line("if !__ok {")
	e.depth++
	e.line("break")
	e.depth--
	e.line("}")
	if next != "_" {
		e.linef("%s := %s", name, next)
	}
	e.pushLoopLabel(label)
	e.statements(s.body, "")
	e.popLoopLabel()
	e.depth--
	e.line("}")
	e.popCleanup()
}

// emitForConsole writes `for line in console.lines()`, one line of standard
// input per pass.
func (e *nativeEmitter) emitForConsole(s *statement) {
	name := e.localName(s.name)
	linePos := e.posVar(s.pos)
	label := e.newLoopLabel(loopNeedsControl(s.body))
	e.emitLoopLabel(label)
	e.line("for {")
	e.depth++
	next := "_"
	if e.fn.refs[s.binding] {
		next = e.temp()
	}
	e.linef("%s, __ok := zhexrt.ConsoleLine(%s)", next, linePos)
	e.line("if !__ok {")
	e.depth++
	e.line("break")
	e.depth--
	e.line("}")
	if next != "_" {
		e.linef("%s := %s", name, next)
	}
	e.pushLoopLabel(label)
	e.statements(s.body, "")
	e.popLoopLabel()
	e.depth--
	e.line("}")
}

// newLoopLabel reserves a Go label for one Zhex loop when the loop body has
// a break or continue targeting it. Go rejects unused labels, so a loop with
// no loop-control statement stays unlabeled.
func (e *nativeEmitter) newLoopLabel(needed bool) string {
	if !needed {
		return ""
	}
	e.loopCount++
	return fmt.Sprintf("__zhexLoop%d", e.loopCount)
}

func (e *nativeEmitter) emitLoopLabel(label string) {
	if label != "" {
		e.linef("%s:", label)
	}
}

func (e *nativeEmitter) pushLoopLabel(label string) {
	e.loopLabels = append(e.loopLabels, nativeLoopLabel{label: label, cleanupMark: len(e.fn.cleanups)})
}

func (e *nativeEmitter) popLoopLabel() {
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

// loopNeedsControl reports whether a loop body contains a break or continue
// targeting that loop. It descends into branches, match arms, catch
// handlers, flow steps, statement-value expressions, and nested loops'
// header expressions, but not into nested loop bodies. A statement-bearing
// AST field added later must extend this scan, the continue-only twin in
// wat.go (loopBodyContinues), and the checker's loopDepth together: a miss
// here means an unlabeled loop, and emitLoopControl fences loudly.
func loopNeedsControl(body []*statement) bool {
	return statementsHaveLoopControl(body)
}

func statementsHaveLoopControl(stmts []*statement) bool {
	for _, s := range stmts {
		if statementHasLoopControl(s) {
			return true
		}
	}
	return false
}

func statementHasLoopControl(s *statement) bool {
	if s == nil {
		return false
	}
	switch s.kind {
	case "break", "continue":
		return true
	case "while", "for", "for-collection", "for-lines", "for-console":
		// A nested loop owns its body's break/continue; its header still
		// evaluates in this loop's body.
		return exprHasLoopControl(s.expr) || exprHasLoopControl(s.end) || exprHasLoopControl(s.step)
	case "defer":
		return false
	}
	if exprHasLoopControl(s.expr) || exprHasLoopControl(s.end) || exprHasLoopControl(s.step) {
		return true
	}
	if statementsHaveLoopControl(s.body) || statementsHaveLoopControl(s.otherwise) {
		return true
	}
	for _, step := range s.steps {
		if exprHasLoopControl(step) {
			return true
		}
	}
	return false
}

func exprHasLoopControl(x *expression) bool {
	if x == nil {
		return false
	}
	if x.kind == "statement-value" && statementHasLoopControl(x.statement) {
		return true
	}
	if exprHasLoopControl(x.left) || exprHasLoopControl(x.right) {
		return true
	}
	for _, arg := range x.args {
		if exprHasLoopControl(arg) {
			return true
		}
	}
	for _, arm := range x.arms {
		if statementsHaveLoopControl(arm.body) {
			return true
		}
	}
	if statementsHaveLoopControl(x.handler) {
		return true
	}
	for _, entry := range x.entries {
		if collectEntryHasLoopControl(entry) {
			return true
		}
	}
	return false
}

func collectEntryHasLoopControl(entry *collectEntry) bool {
	if entry == nil {
		return false
	}
	if exprHasLoopControl(entry.expr) || exprHasLoopControl(entry.rangeEnd) || exprHasLoopControl(entry.rangeStep) {
		return true
	}
	for _, inner := range entry.body {
		if collectEntryHasLoopControl(inner) {
			return true
		}
	}
	for _, inner := range entry.otherwise {
		if collectEntryHasLoopControl(inner) {
			return true
		}
	}
	return false
}

// emitLoopControl emits break and continue (#347) targeting the innermost
// Zhex loop by its Go label: a bare break inside a match arm would break the
// Go switch instead of the loop. Any intervening transparent loops (such as a
// collect entry's for loop) drain their cleanups before branching; the target
// loop's own cleanup runs after its closing brace.
func (e *nativeEmitter) emitLoopControl(kw string, pos position) {
	if len(e.loopLabels) == 0 {
		nativeFence(pos, kw+" statement")
	}
	target := e.loopLabels[len(e.loopLabels)-1]
	if target.label == "" {
		// Unreachable: the checker rejects loop control outside a loop and
		// loopNeedsControl labels every loop its scan finds control in, so
		// an empty label means the scan missed a carrier — fail loudly
		// instead of emitting a bare Go break that would bind to a switch.
		nativeFence(pos, kw+" statement")
	}
	if e.fn.hasDefer && len(e.fn.cleanups) > target.cleanupMark {
		e.linef("__zhexCleanups = __zhexCleanups[:len(__zhexCleanups)-%d]", len(e.fn.cleanups)-target.cleanupMark)
	}
	for i := len(e.fn.cleanups) - 1; i >= target.cleanupMark; i-- {
		e.linef("%s", e.fn.cleanups[i])
	}
	e.linef("%s %s", kw, target.label)
}

// emitDefer lowers one defer statement (#348) to a Go deferred closure:
// arguments, omitted word defaults, a function-value callee, and the catch
// handler's enclosing bindings evaluate eagerly into temps at defer time,
// then the closure invokes the target at function exit. Go's defer gives
// LIFO order, unwinds through console.exit/fail panics, and costs nothing
// when the defer never executes; explicit loop and stream cleanups stay as
// emitted and run before the deferred closures on normal and early returns.
func (e *nativeEmitter) emitDefer(s *statement) {
	call := s.expr
	var catch *expression
	if call != nil && call.kind == "catch" {
		catch = call
		call = call.left
	}
	e.fn.pre = &strings.Builder{}
	// Snapshot the catch handler's enclosing bindings at defer time: Go
	// closures capture variables by reference, so copy them into temps.
	savedCaptures := e.deferCaptures
	if catch != nil && len(s.deferCaptures) > 0 {
		captures := make(map[*binding]string, len(s.deferCaptures))
		for _, b := range s.deferCaptures {
			temp := e.temp()
			e.pre("%s := %s", temp, e.bindingName(b))
			e.pre("_ = %s", temp)
			captures[b] = temp
		}
		e.deferCaptures = captures
	} else {
		e.deferCaptures = nil
	}
	calleeTemp := ""
	if call.binding != nil && call.left != nil {
		calleeTemp = e.calleeRef(call)
	}
	// Eager arguments in source order, including omitted word defaults.
	arguments := append([]*expression(nil), call.args...)
	if call.word != nil {
		for i := len(arguments); i < len(call.word.params); i++ {
			if call.word.params[i].defaultExpr == nil {
				nativeFence(call.pos, "word parameter defaults")
			}
			arguments = append(arguments, call.word.params[i].defaultExpr)
		}
	}
	values := e.exprs(arguments)
	argTemps := make([]string, len(values))
	for i, v := range values {
		temp := e.temp()
		e.pre("%s := %s", temp, v)
		argTemps[i] = temp
	}
	if call.binding != nil && call.left == nil {
		calleeTemp = e.temp()
		e.pre("%s := %s", calleeTemp, e.bindingName(call.binding))
	}
	e.flushPre()
	body := e.deferClosureBody(call, catch, argTemps, calleeTemp)
	e.deferCaptures = savedCaptures
	e.line("__zhexDefers = append(__zhexDefers, func() {")
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		if line == "" {
			continue
		}
		e.line(line)
	}
	e.line("})")
}

// deferClosureBody emits the deferred call and its catch handler into a
// scratch buffer, returning the closure body's lines.
func (e *nativeEmitter) deferClosureBody(call *expression, catch *expression, argTemps []string, calleeTemp string) string {
	savedB, savedPre, savedDepth := e.b, e.fn.pre, e.depth
	savedHasDefer, savedCleanups, savedLabels := e.fn.hasDefer, e.fn.cleanups, e.loopLabels
	e.b, e.fn.pre, e.depth = strings.Builder{}, &strings.Builder{}, 1
	e.fn.hasDefer, e.fn.cleanups, e.loopLabels = false, nil, nil
	defer func() {
		e.b, e.fn.pre, e.depth = savedB, savedPre, savedDepth
		e.fn.hasDefer, e.fn.cleanups, e.loopLabels = savedHasDefer, savedCleanups, savedLabels
	}()

	// emitHandler wraps the catch handler's failure branch around one
	// Result error expression.
	emitHandler := func(errExpr string) {
		e.linef("if %s != nil {", errExpr)
		e.depth++
		if catch.binding != nil && e.fn.refs[catch.binding] {
			e.linef("%s := %s", e.localName(catch.binding.name), errExpr)
		}
		e.statements(catch.handler, "")
		e.depth--
		e.line("}")
	}
	switch {
	case call.binding != nil:
		_, fnResult, _ := functionTypeParts(call.binding.typ)
		callText := e.bindingCall(call, calleeTemp, argTemps)
		if isResult(fnResult) {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			if catch != nil {
				emitHandler(res + ".Err")
			} else {
				e.linef("_ = %s", res)
			}
		} else {
			e.linef("%s", callText)
		}
	case call.word != nil:
		w := call.word
		args := append(append([]string(nil), argTemps...), e.posVar(call.pos))
		callText := fmt.Sprintf("%s(%s)", e.wordAt(w, call.pos), strings.Join(args, ", "))
		if w.inferred {
			errv := e.temp()
			e.linef("_, %s := %s", errv, callText)
			if catch != nil {
				emitHandler(errv)
			} else {
				e.linef("_ = %s", errv)
			}
		} else if _, ok := resultInner(w.result); ok {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			if catch != nil {
				emitHandler(res + ".Err")
			} else {
				e.linef("_ = %s", res)
			}
		} else {
			e.linef("%s", callText)
		}
	default:
		callText := e.builtinCall(call, argTemps)
		if callText == "" {
			nativeFence(call.pos, call.text)
		}
		e.flushPre()
		if isCheckedCollectionOperation(call.text) && !call.checkedCollection {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			e.linef("if %s.Err != nil {", res)
			e.depth++
			e.linef("panic(%s.Err)", res)
			e.depth--
			e.line("}")
		} else if isResult(call.typ) {
			res := e.temp()
			e.linef("%s := %s", res, callText)
			if catch != nil {
				emitHandler(res + ".Err")
			} else {
				e.linef("_ = %s", res)
			}
		} else if call.typ == unitType {
			e.linef("%s", callText)
		} else {
			e.linef("_ = %s", callText)
		}
	}
	return e.b.String()
}

// emitFlow writes a threaded flow or a with block as straight-line calls.
// A with block fixes the seed: every step receives it as the first
// argument instead of the previous step's result.
func (e *nativeEmitter) emitFlow(s *statement, target string) {
	e.fn.pre = &strings.Builder{}
	seed := e.expr(s.expr)
	e.flushPre()
	// materialize the seed once: a with block hands the same value to
	// every step, and a threaded flow starts from it
	seedTemp := e.temp()
	e.linef("%s := %s", seedTemp, seed)
	cursor := seedTemp
	withBlock := s.with != ""
	for index, step := range s.steps {
		e.fn.pre = &strings.Builder{}
		last := index == len(s.steps)-1
		first := cursor
		if withBlock {
			first = seedTemp
		}
		value := e.stepValue(step, first)
		if step.propagate {
			// a step marked try unwraps its Result and propagates the
			// failure to the word boundary exactly as the interpreter does
			// at each step (eval)
			value = e.unwrapStep(value)
		}
		e.flushPre()
		if last && target != "" && step.typ != unitType {
			e.linef("%s = %s", target, value)
			continue
		}
		// with-block steps discard their values (the seed is fixed); a
		// Unit step or the discarded tail runs for its effect
		if last || step.typ == unitType || withBlock {
			e.linef("_ = %s", value)
			cursor = "zhexrt.Unit{}"
			continue
		}
		next := e.temp()
		e.linef("%s := %s", next, value)
		cursor = next
	}
}

// stepValue emits one flow step receiving first as its first argument.
func (e *nativeEmitter) stepValue(step *expression, first string) string {
	prev := e.flowFirst
	e.flowFirst = first
	defer func() { e.flowFirst = prev }()
	return e.expr(step)
}

// flowExpr emits a one-line flow standing in expression position into a
// scratch buffer and hoists its statements into the enclosing expression's
// preamble, returning the temporary holding its result.
func (e *nativeEmitter) flowExpr(x *expression) string {
	out := ""
	if x.typ != unitType {
		out = e.temp()
		e.pre("var %s %s", out, e.goType(x.pos, x.typ))
	}
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.emitFlow(x.statement, out)
	body := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(body)
	if out == "" {
		return "zhexrt.Unit{}"
	}
	return out
}

// ifExpr emits a one-line if into the enclosing preamble and returns the
// temporary holding the chosen value; the unchosen arm emits no code.
func (e *nativeEmitter) ifExpr(x *expression) string {
	out := ""
	if x.typ != unitType {
		out = e.temp()
		e.pre("var %s %s", out, e.goType(x.pos, x.typ))
	}
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.emitIf(x.statement, out)
	body := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(body)
	if out == "" {
		return "zhexrt.Unit{}"
	}
	return out
}

// collectExpr emits a collect block into the enclosing preamble and returns
// the temporary holding the fresh list.
func (e *nativeEmitter) collectExpr(x *expression) string {
	_, inner, _ := collectionInner(x.typ)
	elemType := e.goType(x.pos, inner)
	out := e.temp()
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.linef("%s := &zhexrt.List[%s]{}", out, elemType)
	e.collectEntries(x.entries, out, inner)
	body := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(body)
	return out
}

func (e *nativeEmitter) collectEntries(entries []*collectEntry, out string, inner valueType) {
	for _, entry := range entries {
		switch entry.kind {
		case "expression":
			v := e.expr(entry.expr)
			e.flushPre()
			e.linef("%s = zhexrt.CollectAppend(%s, %s, %s)", out, e.posVar(entry.expr.pos), out, v)
		case "splice":
			src := e.expr(entry.expr)
			e.flushPre()
			e.linef("%s = zhexrt.CollectAppendAll(%s, %s, %s)", out, e.posVar(entry.expr.pos), out, src)
		case "if":
			cond := e.expr(entry.expr)
			e.flushPre()
			e.linef("if %s {", cond)
			e.depth++
			e.collectEntries(entry.body, out, inner)
			e.depth--
			if len(entry.otherwise) > 0 {
				e.line("} else {")
				e.depth++
				e.collectEntries(entry.otherwise, out, inner)
				e.depth--
			}
			e.line("}")
		case "for":
			if entry.rangeEnd != nil {
				start, end, step := e.rangeTemps(entry.expr, entry.rangeEnd, entry.rangeStep)
				name := e.localName(entry.name)
				e.linef("for %s := %s; %s; %s = zhexrt.RangeNext(%s, %s, %s) {", name, start, rangeCondition(name, end, step), name, name, step, end)
				e.depth++
				e.collectEntries(entry.body, out, inner)
				e.depth--
				e.line("}")
				continue
			}
			e.emitCollectionLoop(entry.expr, entry.name, entry.secondName, entry.binding, entry.secondBinding, "", true, func() {
				e.collectEntries(entry.body, out, inner)
			})
		}
	}
}

// unwrapStep materializes a step's Result and unwraps it, propagating a
// failure to the current function's error return — the statement-level
// twin of tryExpr's Result branch.
func (e *nativeEmitter) unwrapStep(value string) string {
	temp := e.temp()
	e.pre("%s := %s", temp, value)
	e.pre("if %s.Err != nil {", temp)
	e.failReturn(temp + ".Err")
	e.pre("}")
	return temp + ".Value"
}

// flushPre writes the hoisted expression preamble ahead of the statement
// line being assembled.
func (e *nativeEmitter) flushPre() {
	text := e.fn.pre.String()
	e.fn.pre.Reset()
	if text != "" {
		e.b.WriteString(text)
	}
}

// isCallShaped reports whether the expression is a plain call that may
// stand alone as a Go statement when its value is discarded.
func isCallShaped(x *expression) bool {
	return x != nil && x.kind == "call"
}

// isGoCall reports whether the emitted Go text is a function call, the only
// expression Go accepts as a statement. A record or choice constructor is a
// Zhex call too, but it emits a composite literal (#430).
func isGoCall(text string) bool {
	x, err := goparser.ParseExpr(text)
	_, call := x.(*ast.CallExpr)
	return err == nil && call
}

// ---------------------------------------------------------------- expressions

// expr emits an expression, hoisting statements it needs into the
// current preamble, and returns its Go expression string.
func (e *nativeEmitter) expr(x *expression) string {
	if e.defaultRoots[x] {
		if e.expandingDefaults[x] {
			nativeFence(x.pos, "recursive word defaults")
		}
		e.expandingDefaults[x] = true
		defer delete(e.expandingDefaults, x)
	}
	switch x.kind {
	case "int":
		if x.number.Fits64() {
			return fmt.Sprintf("zhexrt.I64(%d)", x.number.AsInt64())
		}
		return fmt.Sprintf("zhexrt.Int{Lo: %d, Hi: %d}", x.number.Lo, x.number.Hi)
	case "bool":
		return x.text
	case "string":
		return strconv.Quote(x.text)
	case "name":
		return e.nameExpr(x)
	case "flow-value":
		return e.flowFirst
	case "field":
		return e.fieldExpr(x)
	case "list":
		return e.listLiteral(x)
	case "map":
		return e.mapLiteral(x)
	case "index":
		return e.indexRead(x)
	case "slice":
		return e.sliceExpr(x)
	case "index-write":
		return e.indexWrite(x)
	case "unary":
		v := e.expr(x.left)
		if x.text == "not" {
			return "!(" + v + ")"
		}
		return fmt.Sprintf("zhexrt.Neg(%s, %s)", e.posVar(x.pos), v)
	case "is":
		return e.isExpr(x)
	case "binary":
		return e.binary(x)
	case "call":
		return e.call(x)
	case "inline-record":
		return e.inlineRecordConstructor(x)
	case "record-with":
		return e.recordWith(x)
	case "try":
		return e.tryExpr(x)
	case "catch":
		return e.catchExpr(x)
	case "collect":
		return e.collectExpr(x)
	case "statement-value":
		if x.statement.kind == "flow" {
			return e.flowExpr(x)
		}
		if x.statement.kind == "if" {
			return e.ifExpr(x)
		}
		nativeFence(x.pos, "block values in expression position")
	}
	nativeFence(x.pos, x.kind+" expressions")
	return ""
}

// exprs preserves left-to-right evaluation when a later operand needs
// hoisted statements. Earlier inline operands run before that preamble;
// expressions without preambles keep their ordinary Go expression form.
func (e *nativeEmitter) exprs(expressions []*expression) []string {
	values := make([]string, 0, len(expressions))
	pending := 0
	for _, x := range expressions {
		saved := e.fn.pre
		e.fn.pre = &strings.Builder{}
		value := e.expr(x)
		pre := e.fn.pre.String()
		e.fn.pre = saved
		if pre != "" {
			for i := pending; i < len(values); i++ {
				temp := e.temp()
				e.pre("%s := %s", temp, values[i])
				values[i] = temp
			}
			pending = len(values)
			e.fn.pre.WriteString(pre)
		}
		values = append(values, value)
	}
	return values
}

// bindingRef names a binding's Go local, substituting the defer-time
// snapshot temp while inside a deferred closure's catch handler (#348).
func (e *nativeEmitter) bindingRef(b *binding) string {
	if override, captured := e.deferCaptures[b]; captured {
		// Inside a deferred closure's catch handler an enclosing binding
		// reads its defer-time snapshot temp, not the live variable (#348).
		return override
	}
	return e.bindingName(b)
}

// nameExpr reads a binding (with optional field path) or a bare choice
// constructor such as Option.None. The parser spells a field path as one
// dotted text, so the base local comes from the binding, not x.text.
func (e *nativeEmitter) nameExpr(x *expression) string {
	if x.record != nil && x.record.choice {
		return e.choiceConstructor(x.record, x.variant, nil, x)
	}
	if x.constDecl != nil {
		base := ""
		if x.shared {
			base = e.sharedConst(x)
		} else {
			base = e.emitConstValue(x.pos, x.constDecl.val, x.constDecl.typ)
		}
		if len(x.fields) == 0 {
			return base
		}
		if strings.HasPrefix(base, "&") {
			base = "(" + base + ")"
		}
		record := x.constDecl.typ
		for _, index := range x.fields {
			var fieldName string
			var next valueType
			if fields, ok := inlineRecordFields(record); ok {
				fieldName, next = e.inlineRecordFieldNames(record)[index], fields[index].typ
			} else {
				r := e.byID[string(record)]
				if r == nil || r.choice {
					nativeFence(x.pos, "fields on "+string(record))
				}
				fieldName = e.recordFieldNames(r)[index]
				if index < len(r.fields) {
					next = r.fields[index].typ
				}
			}
			base = base + "." + fieldName
			record = next
		}
		return base
	}
	if x.binding == nil {
		// A bare word name in expression position carries no binding to
		// emit. Only a checker-typed word argument reaches here (the
		// reporter of error.set-reporter), and that call fences first.
		nativeFence(x.pos, "the word "+x.text+" as a value")
	}
	base := e.bindingRef(x.binding)
	if len(x.fields) == 0 {
		return base
	}
	record := x.binding.typ
	for _, index := range x.fields {
		var fieldName string
		var next valueType
		if fields, ok := inlineRecordFields(record); ok {
			fieldName, next = e.inlineRecordFieldNames(record)[index], fields[index].typ
		} else {
			r := e.byID[string(record)]
			if r == nil || r.choice {
				nativeFence(x.pos, "fields on "+string(record))
			}
			fieldName = e.recordFieldNames(r)[index]
			if index < len(r.fields) {
				next = r.fields[index].typ
			}
		}
		base = base + "." + fieldName
		record = next
	}
	return base
}

// inlineRecordConstructor evaluates field expressions once in source order
// and writes the struct literal fields in that same order: Go evaluates
// composite literal elements left to right, while the canonical field order
// would reorder side effects.
func (e *nativeEmitter) inlineRecordConstructor(x *expression) string {
	fields, _ := inlineRecordFields(x.typ)
	names := e.inlineRecordFieldNames(x.typ)
	values := e.exprs(x.args)
	parts := make([]string, 0, len(fields))
	for i, value := range values {
		index := i
		if i < len(x.argFields) {
			index = x.argFields[i]
		}
		if index >= 0 && index < len(fields) {
			parts = append(parts, names[index]+": "+value)
		}
	}
	return "&" + e.inlineStructName(x.typ) + "{" + strings.Join(parts, ", ") + "}"
}

// recordWith copies the receiver with the named fields replaced: the
// receiver evaluates once into a temporary, then each new value in source
// order, and every field not named reads off the receiver unchanged.
func (e *nativeEmitter) recordWith(x *expression) string {
	recv := e.temp()
	e.pre("%s := %s", recv, e.expr(x.left))
	replaced := make(map[int]string, len(x.args))
	for i, arg := range x.args {
		value := e.temp()
		e.pre("%s := %s", value, e.expr(arg))
		replaced[x.argFields[i]] = value
	}
	unchanged := 0
	if fields, ok := inlineRecordFields(x.left.typ); ok {
		names := e.inlineRecordFieldNames(x.left.typ)
		parts := make([]string, 0, len(fields))
		for i := range fields {
			if value, ok := replaced[i]; ok {
				parts = append(parts, names[i]+": "+value)
				continue
			}
			unchanged++
			parts = append(parts, names[i]+": "+recv+"."+names[i])
		}
		if unchanged == 0 {
			e.pre("_ = %s", recv) // every field replaced: the receiver's effects still ran
		}
		return "&" + e.inlineStructName(x.left.typ) + "{" + strings.Join(parts, ", ") + "}"
	}
	r := e.byID[string(x.left.typ)]
	if r == nil || r.choice {
		nativeFence(x.pos, "record updates on "+string(x.left.typ))
	}
	names := e.recordFieldNames(r)
	parts := make([]string, 0, len(r.fields))
	for i := range r.fields {
		if value, ok := replaced[i]; ok {
			parts = append(parts, names[i]+": "+value)
			continue
		}
		unchanged++
		parts = append(parts, names[i]+": "+recv+"."+names[i])
	}
	if unchanged == 0 {
		e.pre("_ = %s", recv)
	}
	name := e.packageName("t:"+r.id(), r.id())
	return fmt.Sprintf("&%s{%s}", name, strings.Join(parts, ", "))
}

// emitConstValue emits a folded compile-time constant value as a Go expression.
func (e *nativeEmitter) emitConstValue(pos position, v value, typ valueType) string {
	if v.function != nil {
		return e.expr(v.function.source)
	}
	switch typ {
	case intType:
		if v.number.Fits64() {
			return fmt.Sprintf("zhexrt.I64(%d)", v.number.AsInt64())
		}
		return fmt.Sprintf("zhexrt.Int{Lo: %d, Hi: %d}", v.number.Lo, v.number.Hi)
	case boolType:
		if v.boolean {
			return "true"
		}
		return "false"
	case stringType:
		return strconv.Quote(v.text)
	case bytesType:
		parts := make([]string, len(v.data))
		for i, b := range v.data {
			parts[i] = strconv.Itoa(int(b))
		}
		return fmt.Sprintf("zhexrt.BytesFromBytes([]byte{%s})", strings.Join(parts, ", "))
	}
	if inner := e.optionInner(typ); inner != "" {
		if v.choice.variant == 0 {
			return fmt.Sprintf("zhexrt.None[%s]()", e.goType(pos, inner))
		}
		return fmt.Sprintf("zhexrt.Some(%s)", e.emitConstValue(pos, v.choice.fields[0], inner))
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if v.record == nil {
			nativeFence(pos, "constant of type "+string(typ))
		}
		names := e.inlineRecordFieldNames(typ)
		parts := make([]string, len(fields))
		for i, field := range fields {
			parts[i] = names[i] + ": " + e.emitConstValue(pos, v.record.fields[i], field.typ)
		}
		return "&" + e.inlineStructName(typ) + "{" + strings.Join(parts, ", ") + "}"
	}
	if v.list != nil {
		_, inner, _ := collectionInner(typ)
		items := make([]string, len(v.list.items))
		for i, item := range v.list.items {
			items[i] = e.emitConstValue(pos, item, inner)
		}
		element := e.goType(pos, inner)
		return fmt.Sprintf("&zhexrt.List[%s]{Items: []%s{%s}}", element, element, strings.Join(items, ", "))
	}
	if v.mapping != nil {
		keyType, inner, _ := mapTypes(typ)
		var keys, items []string
		for _, row := range v.mapping.rows() {
			keys = append(keys, e.emitConstValue(pos, v.mapping.keyValue(row.key), keyType))
			items = append(items, e.emitConstValue(pos, row.value, inner))
		}
		key, element := e.goType(pos, keyType), e.goType(pos, inner)
		return fmt.Sprintf("zhexrt.MapOf([]%s{%s}, []%s{%s})", key, strings.Join(keys, ", "), element, strings.Join(items, ", "))
	}
	r := e.byID[string(typ)]
	if r == nil {
		nativeFence(pos, "constant of type "+string(typ))
	}
	name := e.packageName("t:"+r.id(), r.id())
	if r.choice {
		variant := v.choice.variant
		vFields := r.variants[variant].fields
		if len(vFields) == 0 {
			return fmt.Sprintf("&%s{tag: %d}", name, variant)
		}
		names := e.recordFieldNames(r)
		base := e.variantFieldBase(r, variant)
		fields := make([]string, 0, len(vFields))
		for i, f := range vFields {
			fields = append(fields, fmt.Sprintf("%s: %s", names[base+i], e.emitConstValue(pos, v.choice.fields[i], f.typ)))
		}
		return fmt.Sprintf("&%s{tag: %d, %s}", name, variant, strings.Join(fields, ", "))
	}
	names := e.recordFieldNames(r)
	fields := make([]string, 0, len(r.fields))
	for i, f := range r.fields {
		fields = append(fields, fmt.Sprintf("%s: %s", names[i], e.emitConstValue(pos, v.record.fields[i], f.typ)))
	}
	return fmt.Sprintf("&%s{%s}", name, strings.Join(fields, ", "))
}

// sharedConst names the package variable that keeps a constant whose list or
// map this use only reads (#545).
func (e *nativeEmitter) sharedConst(x *expression) string {
	if name := e.sharedConsts[x.constDecl]; name != "" {
		return name
	}
	name := fmt.Sprintf("__zhexConst%d", len(e.sharedConsts)+1)
	e.sharedConsts[x.constDecl] = name
	e.sharedDecls = append(e.sharedDecls, "var "+name+" = "+e.emitConstValue(x.pos, x.constDecl.val, x.constDecl.typ))
	return name
}

// fieldExpr reads record fields off any receiver expression.
func (e *nativeEmitter) fieldExpr(x *expression) string {
	receiver := e.expr(x.left)
	if len(x.fields) > 0 && strings.HasPrefix(receiver, "&") {
		receiver = "(" + receiver + ")"
	}
	record := x.left.typ
	for _, index := range x.fields {
		var fieldName string
		var next valueType
		if fields, ok := inlineRecordFields(record); ok {
			fieldName, next = e.inlineRecordFieldNames(record)[index], fields[index].typ
		} else {
			r := e.byID[string(record)]
			if r == nil || r.choice {
				nativeFence(x.pos, "fields on "+string(record))
			}
			fieldName = e.recordFieldNames(r)[index]
			if index < len(r.fields) {
				next = r.fields[index].typ
			}
		}
		receiver = receiver + "." + fieldName
		record = next
	}
	return receiver
}

func (e *nativeEmitter) listLiteral(x *expression) string {
	_, inner, _ := collectionInner(x.typ)
	elementType := e.goType(x.pos, inner)
	items := e.exprs(x.args)
	return fmt.Sprintf("&zhexrt.List[%s]{Items: []%s{%s}}", elementType, elementType, strings.Join(items, ", "))
}

func (e *nativeEmitter) mapLiteral(x *expression) string {
	base, args, ok := typeApplication(x.typ)
	if !ok || base != "Map" {
		nativeFence(x.pos, "map literals")
	}
	temp := e.temp()
	e.pre("%s := zhexrt.NewMap[%s, %s]()", temp, e.goType(x.pos, args[0]), e.goType(x.pos, args[1]))
	values := e.exprs(x.args)
	for i := 0; i < len(values); i += 2 {
		e.pre("zhexrt.MapPut(%s, %s, %s)", temp, values[i], values[i+1])
	}
	return temp
}

// mapKeyType returns the Map's key type string, or "" when not a map.
func (e *nativeEmitter) mapKeyType(t valueType) string {
	if base, args, ok := typeApplication(t); ok && base == "Map" && len(args) == 2 {
		return string(args[0])
	}
	return ""
}

// indexRead emits m[k] (an Option), and the plain or checked list/array
// indexed read.
func (e *nativeEmitter) indexRead(x *expression) string {
	values := e.exprs(append([]*expression{x.left}, x.args...))
	receiver, indices := values[0], values[1:]
	if e.mapKeyType(x.left.typ) != "" {
		return fmt.Sprintf("zhexrt.MapLookup(%s, %s)", receiver, indices[0])
	}
	pos := e.posVar(x.pos)
	if x.left.typ == bytesType {
		call := fmt.Sprintf("zhexrt.BytesAt(%s, %s, %s)", pos, receiver, indices[0])
		if x.checkedIndex {
			return call
		}
		return e.hardUnwrap(call)
	}
	if kind, _, ok := collectionInner(x.left.typ); ok && kind == "List" {
		call := fmt.Sprintf("zhexrt.ListGet(%s, %s, %s)", pos, receiver, indices[0])
		if x.checkedIndex {
			return call
		}
		return e.hardUnwrap(call)
	}
	call := fmt.Sprintf("zhexrt.ArrayGet(%s, %s, []zhexrt.Int{%s})", pos, receiver, strings.Join(indices, ", "))
	if x.checkedIndex {
		return call
	}
	return e.hardUnwrap(call)
}

func (e *nativeEmitter) sliceExpr(x *expression) string {
	start, end := x.args[0], x.args[1]
	if x.left.typ == bytesType {
		switch {
		case start != nil && end != nil:
			vals := e.exprs([]*expression{x.left, start, end})
			return fmt.Sprintf("zhexrt.BytesSlice(%s, %s, %s)", vals[0], vals[1], vals[2])
		case start == nil && end != nil:
			vals := e.exprs([]*expression{x.left, end})
			return fmt.Sprintf("zhexrt.BytesSlice(%s, zhexrt.I64(0), %s)", vals[0], vals[1])
		case start != nil && end == nil:
			vals := e.exprs([]*expression{x.left, start})
			return fmt.Sprintf("zhexrt.BytesSliceFrom(%s, %s)", vals[0], vals[1])
		default:
			return fmt.Sprintf("zhexrt.BytesSliceFrom(%s, zhexrt.I64(0))", e.expr(x.left))
		}
	}
	switch {
	case start != nil && end != nil:
		vals := e.exprs([]*expression{x.left, start, end})
		return fmt.Sprintf("zhexrt.ListSlice(%s, %s, %s)", vals[0], vals[1], vals[2])
	case start == nil && end != nil:
		vals := e.exprs([]*expression{x.left, end})
		return fmt.Sprintf("zhexrt.ListSlice(%s, zhexrt.I64(0), %s)", vals[0], vals[1])
	case start != nil && end == nil:
		vals := e.exprs([]*expression{x.left, start})
		return fmt.Sprintf("zhexrt.ListSliceFrom(%s, %s)", vals[0], vals[1])
	default:
		return fmt.Sprintf("zhexrt.ListSliceFrom(%s, zhexrt.I64(0))", e.expr(x.left))
	}
}

// indexWrite emits the plain indexed write.
func (e *nativeEmitter) indexWrite(x *expression) string {
	idx := x.left
	operands := append([]*expression{idx.left}, idx.args...)
	var values []string
	if x.right.kind == "statement-value" || x.right.kind == "match" {
		// A block right side (#523) emits statements, not a plain expression:
		// the receiver and indices are worked out first, their values held in
		// temps, then the block's value lands in one the write reads.
		values = e.exprs(operands)
		for i := range values {
			tmp := e.temp()
			e.pre("%s := %s", tmp, values[i])
			values[i] = tmp
		}
		e.flushPre()
		tmp := e.temp()
		e.linef("var %s %s", tmp, e.goType(x.right.pos, x.right.typ))
		if x.right.kind == "match" {
			e.emitMatch(x.right, tmp)
		} else {
			e.statement(x.right.statement, tmp)
		}
		values = append(values, tmp)
	} else {
		values = e.exprs(append(operands, x.right))
	}
	receiver, indices := values[0], values[1:len(values)-1]
	value := values[len(values)-1]
	pos := e.posVar(x.pos)
	if idx.left.typ == bytesType {
		nativeFence(x.pos, "indexed write on Bytes")
	}
	if e.mapKeyType(idx.left.typ) != "" {
		e.pre("zhexrt.MapSetHard(%s, %s, %s, %s)", pos, receiver, indices[0], value)
		return "zhexrt.Unit{}"
	}
	if kind, _, ok := collectionInner(idx.left.typ); ok && kind == "List" {
		return e.hardUnwrap(fmt.Sprintf("zhexrt.ListSet(%s, %s, %s, %s)", pos, receiver, indices[0], value))
	}
	return e.hardUnwrap(fmt.Sprintf("zhexrt.ArraySet(%s, %s, []zhexrt.Int{%s}, %s)", pos, receiver, strings.Join(indices, ", "), value))
}

// hardUnwrap converts a checked Result into its plain form: the value
// when it succeeded, a hard panic when it failed (plainReadResult).
func (e *nativeEmitter) hardUnwrap(resultExpr string) string {
	temp := e.temp()
	e.pre("%s := %s", temp, resultExpr)
	e.pre("if %s.Err != nil {", temp)
	e.pre("	panic(%s.Err)", temp)
	e.pre("}")
	return temp + ".Value"
}

// equalityExpr compares two Go values of an equality-capable type. left and
// right are read more than once for a record, so they must be plain names or
// field paths there.
func (e *nativeEmitter) equalityExpr(pos position, left, right string, typ valueType) string {
	if inner, ok := optionInner(typ); ok {
		goInner := e.goType(pos, inner)
		return "zhexrt.OptionEqual(" + left + ", " + right + ", func(a, b " + goInner + ") bool { return " + e.equalityExpr(pos, "a", "b", inner) + " })"
	}
	if fields, ok := inlineRecordFields(typ); ok {
		names := e.inlineRecordFieldNames(typ)
		parts := make([]string, len(fields))
		for i, field := range fields {
			parts[i] = e.equalityExpr(pos, left+"."+names[i], right+"."+names[i], field.typ)
			if isInlineRecordType(field.typ) {
				parts[i] = "(" + parts[i] + ")"
			}
		}
		return strings.Join(parts, " && ")
	}
	if typ == jsonType {
		return "zhexrt.JsonEqual(" + left + ", " + right + ")"
	}
	if kind, inner, ok := collectionInner(typ); ok && (kind == "List" || kind == "Array") {
		word := "zhexrt.ListEqual"
		if kind == "Array" {
			word = "zhexrt.ArrayEqual"
		}
		return word + "(" + left + ", " + right + ", " + e.equalityCallback(pos, inner) + ")"
	}
	if _, ok := setTypes(typ); ok {
		// Set elements are Int, String, or Bool: == compares them directly.
		return "zhexrt.SetEqual(" + left + ", " + right + ")"
	}
	if _, val, ok := mapTypes(typ); ok {
		return "zhexrt.MapEqual(" + left + ", " + right + ", " + e.equalityCallback(pos, val) + ")"
	}
	if rec := e.byID[string(typ)]; rec != nil && !rec.builtin {
		names := e.recordFieldNames(rec)
		if rec.choice {
			var cases []string
			for i := range rec.variants {
				base := e.variantFieldBase(rec, i)
				var parts []string
				for j, field := range rec.variants[i].fields {
					parts = append(parts, e.equalityExpr(pos, "a."+names[base+j], "b."+names[base+j], field.typ))
				}
				body := "return true"
				if len(parts) > 0 {
					body = "return " + strings.Join(parts, " && ")
				}
				cases = append(cases, fmt.Sprintf("case %d: %s", i, body))
			}
			goType := e.goType(pos, typ)
			return "func(a, b " + goType + ") bool { if a.tag != b.tag { return false }; switch a.tag { " +
				strings.Join(cases, "; ") + " }; return true }(" + left + ", " + right + ")"
		}
		var parts []string
		for i, field := range rec.fields {
			parts = append(parts, e.equalityExpr(pos, left+"."+names[i], right+"."+names[i], field.typ))
		}
		if len(parts) == 0 {
			return "true"
		}
		return strings.Join(parts, " && ")
	}
	if typ == bytesType {
		return "zhexrt.BytesEqual(" + left + ", " + right + ")"
	}
	return left + " == " + right
}

// equalityCallback is the equal function one structural comparison hands to
// a zhexrt collection helper.
func (e *nativeEmitter) equalityCallback(pos position, typ valueType) string {
	return "func(a, b " + e.goType(pos, typ) + ") bool { return " + e.equalityExpr(pos, "a", "b", typ) + " }"
}

// structuralEquality reports whether == on typ compiles through the
// generated comparison: Json, collections, maps, sets, named records and
// choices, inline records, and Options.
func (e *nativeEmitter) structuralEquality(typ valueType) bool {
	switch typ {
	case intType, boolType, stringType, bytesType:
		return false
	case jsonType:
		return true
	}
	if isInlineRecordType(typ) {
		return true
	}
	if _, ok := optionInner(typ); ok {
		return true
	}
	if kind, _, ok := collectionInner(typ); ok && (kind == "List" || kind == "Array") {
		return true
	}
	if _, ok := setTypes(typ); ok {
		return true
	}
	if _, _, ok := mapTypes(typ); ok {
		return true
	}
	if rec := e.byID[string(typ)]; rec != nil && !rec.builtin {
		return true
	}
	return false
}

// inlinePrintExpr builds the Go string expression for printing an inline named
// record in canonical order.
func (e *nativeEmitter) inlinePrintExpr(base string, typ valueType) string {
	fields, _ := inlineRecordFields(typ)
	names := e.inlineRecordFieldNames(typ)
	parts := make([]string, len(fields))
	for i, field := range fields {
		access := base + "." + names[i]
		parts[i] = strconv.Quote(field.name+": ") + " + " + e.inlineFieldPrintExpr(access, field.typ)
	}
	return `"(" + ` + strings.Join(parts, ` + ", " + `) + ` + ")"`
}

func (e *nativeEmitter) inlineFieldPrintExpr(access string, typ valueType) string {
	if isInlineRecordType(typ) {
		return e.inlinePrintExpr(access, typ)
	}
	switch typ {
	case intType:
		return "zhexrt.Str(" + access + ")"
	case boolType:
		return "zhexrt.BoolString(" + access + ")"
	case stringType:
		return "zhexrt.Quote(" + access + ")"
	case bytesType:
		return "zhexrt.BytesSummary(" + access + ")"
	}
	if elem, ok := setTypes(typ); ok {
		show := map[valueType]string{intType: "zhexrt.SetStringInt", stringType: "zhexrt.SetStringString", boolType: "zhexrt.SetStringBool"}[elem]
		if show != "" {
			return show + "(" + access + ")"
		}
	}
	return access
}

func binaryPrec(op string) int {
	switch op {
	case "or":
		return 1
	case "and":
		return 2
	case "==", "!=", "<", "<=", ">", ">=":
		return 3
	case "+", "-":
		return 4
	default:
		return 5
	}
}

// rightNeedsParen reports whether a binary right operand needs keeping in
// parentheses: lower precedence than its parent, or equal precedence
// under a non-commutative operator (the parser only nests those through
// explicit grouping).
func rightNeedsParen(op string, right *expression) bool {
	if right.kind != "binary" {
		return false
	}
	rp, pp := binaryPrec(right.text), binaryPrec(op)
	return rp < pp || rp == pp && (op == "-" || op == "/" || op == "%")
}

func (e *nativeEmitter) binary(x *expression) string {
	switch x.text {
	case "and", "or":
		left := e.expr(x.left)
		save := e.fn.pre
		e.fn.pre = &strings.Builder{}
		right := e.expr(x.right)
		rightPre := e.fn.pre.String()
		e.fn.pre = save
		op := "&&"
		if x.text == "or" {
			op = "||"
		}
		if rightPre == "" {
			if rightNeedsParen(x.text, x.right) {
				right = "(" + right + ")"
			}
			return fmt.Sprintf("(%s %s %s)", left, op, right)
		}
		// Short-circuit: the right side's preamble must not run when the
		// left side already decides.
		temp := e.temp()
		e.pre("%s := %s", temp, left)
		if op == "&&" {
			e.pre("if %s {", temp)
		} else {
			e.pre("if !%s {", temp)
		}
		e.pre("%s", rightPre)
		e.pre("%s = %s", temp, right)
		e.pre("}")
		return temp
	}
	values := e.exprs([]*expression{x.left, x.right})
	left, right := values[0], values[1]
	if rightNeedsParen(x.text, x.right) {
		right = "(" + right + ")"
	}
	switch x.text {
	case "==", "!=":
		if e.structuralEquality(x.left.typ) {
			leftTemp, rightTemp := e.temp(), e.temp()
			e.pre("%s := %s", leftTemp, left)
			e.pre("%s := %s", rightTemp, right)
			cmp := e.equalityExpr(x.pos, leftTemp, rightTemp, x.left.typ)
			if x.text == "!=" {
				return "(!(" + cmp + "))"
			}
			return "(" + cmp + ")"
		}
		if x.left.typ == bytesType {
			if x.text == "!=" {
				return fmt.Sprintf("!zhexrt.BytesEqual(%s, %s)", left, right)
			}
			return fmt.Sprintf("zhexrt.BytesEqual(%s, %s)", left, right)
		}
		op := x.text
		return fmt.Sprintf("(%s %s %s)", left, op, right)
	case "<", "<=", ">", ">=":
		order := map[string]string{"<": "< 0", "<=": "<= 0", ">": "> 0", ">=": ">= 0"}[x.text]
		return fmt.Sprintf("(zhexrt.Cmp(%s, %s) %s)", left, right, order)
	case "+":
		if x.typ == stringType {
			if x.left.typ == intType {
				left = "zhexrt.Str(" + left + ")"
			}
			if x.right.typ == intType {
				right = "zhexrt.Str(" + right + ")"
			}
			return left + " + " + right
		}
		return fmt.Sprintf("zhexrt.Add(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "-":
		return fmt.Sprintf("zhexrt.Sub(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "*":
		return fmt.Sprintf("zhexrt.Mul(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "/":
		return fmt.Sprintf("zhexrt.Div(%s, %s, %s)", e.posVar(x.pos), left, right)
	case "%":
		return fmt.Sprintf("zhexrt.Rem(%s, %s, %s)", e.posVar(x.pos), left, right)
	}
	nativeFence(x.pos, x.text+" expressions")
	return ""
}

// isFallibleCall reports whether x is a call to a word with an inferred
// effective Result signature (the (value, error) Go shape).
func isFallibleCall(x *expression) bool {
	return x.kind == "call" && x.word != nil && x.word.inferred && x.binding == nil && !x.partial
}

func (e *nativeEmitter) defaultValueExpr(arg *expression) string {
	if arg.left != nil {
		return e.expr(arg.left)
	}
	d, ok := builtinTrailingDefaults[arg.text]
	if !ok || len(d.values) == 0 {
		nativeFence(arg.pos, "built-in parameter defaults")
	}
	first := d.arity - len(d.values)
	index := arg.defaultIndex - first
	if index < 0 || index >= len(d.values) {
		nativeFence(arg.pos, "built-in parameter defaults")
	}
	v := d.values[index]
	switch d.kind {
	case intType:
		if v.number.Fits64() {
			return fmt.Sprintf("zhexrt.I64(%d)", v.number.AsInt64())
		}
		return fmt.Sprintf("zhexrt.Int{Lo: %d, Hi: %d}", v.number.Lo, v.number.Hi)
	case stringType:
		return strconv.Quote(v.text)
	case boolType:
		if v.boolean {
			return "true"
		}
		return "false"
	case errorDetailsType:
		return "zhexrt.NewMap[string, string]()"
	}
	nativeFence(arg.pos, "built-in parameter defaults")
	return ""
}

// nativeCallArgs evaluates a normalized call's supplied arguments in source
// order, then omitted defaults in parameter order, returning one value per
// parameter. Each value is materialized in a temp so parameter order never
// changes the order of side effects.
func (e *nativeEmitter) nativeCallArgs(x *expression) []string {
	values := make([]string, len(x.args))
	for k, src := range x.sourceArgs {
		idx := x.sourceParams[k]
		if src.kind == "hole" {
			continue
		}
		if src.kind == "flow-value" {
			values[idx] = e.flowFirst
			continue
		}
		temp := e.temp()
		e.pre("%s := %s", temp, e.expr(src))
		values[idx] = temp
	}
	for i, arg := range x.args {
		if arg.kind != "default" {
			continue
		}
		temp := e.temp()
		e.pre("%s := %s", temp, e.defaultValueExpr(arg))
		values[i] = temp
	}
	return values
}

// callValue emits a user-word call: pure words are plain expressions;
// fallible words materialize a (value, error) pair. Word parameter
// defaults evaluate inline at the call site (they are closed
// expressions).
func (e *nativeEmitter) callValue(x *expression) (v, errv string) {
	var args []string
	if len(x.sourceArgs) > 0 {
		args = e.nativeCallArgs(x)
	} else {
		arguments := append([]*expression(nil), x.args...)
		for i := len(arguments); i < len(x.word.params); i++ {
			defaultExpr := x.word.params[i].defaultExpr
			if defaultExpr == nil {
				nativeFence(x.pos, "word parameter defaults")
			}
			arguments = append(arguments, defaultExpr)
		}
		args = e.exprs(arguments)
	}
	args = append(args, e.posVar(x.pos))
	call := fmt.Sprintf("%s(%s)", e.wordAt(x.word, x.pos), strings.Join(args, ", "))
	if !x.word.inferred {
		return call, ""
	}
	v, errv = e.temp(), e.temp()
	e.pre("%s, %s := %s", v, errv, call)
	return v, errv
}

// callArgs emits the argument expressions in order, substituting the flow
// cursor for the synthetic flow-value placeholder.
func (e *nativeEmitter) callArgs(x *expression) []string {
	var arguments []*expression
	for _, arg := range x.args {
		if arg.kind != "hole" {
			arguments = append(arguments, arg)
		}
	}
	return e.exprs(arguments)
}

func (e *nativeEmitter) call(x *expression) string {
	if x.partial {
		return e.partialExpr(x)
	}
	if x.binding != nil {
		// a captured function value invoked with the call's arguments
		callee := e.calleeRef(x)
		args := e.callArgs(x)
		return e.bindingCall(x, callee, args)
	}
	if x.record != nil {
		if x.record.choice {
			return e.choiceConstructor(x.record, x.variant, e.callArgs(x), x)
		}
		return e.recordConstructor(x)
	}
	if x.text == "error.set-reporter" {
		// The checker types the reporter argument by hand, so it is a bare
		// word name with nothing to emit. Fence on the call before the
		// arguments, the way every other unsupported builtin does.
		nativeFence(x.pos, x.text)
	}
	if x.text == "fail" {
		// fail(code, message) leaves the word with err(error.new(...)):
		// stage the error, then take the same early-error return a
		// propagating try takes. The call text returned here is the
		// unreachable placeholder statement value positions emit.
		var args []string
		if len(x.sourceArgs) > 0 {
			args = e.nativeCallArgs(x)
		} else {
			args = e.callArgs(x)
		}
		call := fmt.Sprintf("zhexrt.ErrorNew(%s, %s, %s, nil)", e.posVar(x.pos), args[0], args[1])
		temp := e.temp()
		e.pre("%s := %s", temp, call)
		e.failReturn(temp)
		return call
	}
	if x.word != nil {
		v, errv := e.callValue(x)
		if errv == "" {
			return v
		}
		// plain context: the call's value is its Result
		return fmt.Sprintf("zhexrt.Result[%s]{Value: %s, Err: %s}", e.goType(x.pos, x.word.success), v, errv)
	}
	return e.builtin(x)
}

// choiceConstructor builds one variant: Option and Json map to zhexrt
// literals, user choices to the generated struct.
func (e *nativeEmitter) choiceConstructor(r *recordType, variant int, args []string, x *expression) string {
	if r == builtinOption {
		if variant == 0 {
			return fmt.Sprintf("zhexrt.None[%s]()", e.goType(x.pos, e.optionInner(x.typ)))
		}
		return fmt.Sprintf("zhexrt.Some(%s)", args[0])
	}
	if r == builtinJSON {
		switch variant {
		case 0:
			return "&zhexrt.Json{Kind: 0}"
		case 1:
			return fmt.Sprintf("&zhexrt.Json{Kind: 1, Bool: %s}", args[0])
		case 2, 3:
			return fmt.Sprintf("&zhexrt.Json{Kind: %d, Text: %s}", variant, args[0])
		case 4:
			return fmt.Sprintf("&zhexrt.Json{Kind: 4, List: %s}", args[0])
		default:
			return fmt.Sprintf("&zhexrt.Json{Kind: 5, Object: %s}", args[0])
		}
	}
	name := e.packageName("t:"+r.id(), r.id())
	if len(r.variants[variant].fields) == 0 {
		return fmt.Sprintf("&%s{tag: %d}", name, variant)
	}
	names := e.recordFieldNames(r)
	base := e.variantFieldBase(r, variant)
	var fields []string
	for i, arg := range args {
		fields = append(fields, fmt.Sprintf("%s: %s", names[base+i], arg))
	}
	return fmt.Sprintf("&%s{tag: %d, %s}", name, variant, strings.Join(fields, ", "))
}

// recordConstructor builds a record literal, positional or all-named,
// filling omitted trailing defaults inline (closed expressions).
func (e *nativeEmitter) recordConstructor(x *expression) string {
	r := x.record
	name := e.packageName("t:"+r.id(), r.id())
	if len(x.sourceArgs) > 0 {
		values := e.nativeCallArgs(x)
		fields := make([]string, 0, len(r.fields))
		for i := range r.fields {
			value := "nil"
			if i < len(values) {
				value = values[i]
			}
			fields = append(fields, e.recordFieldNames(r)[i]+": "+value)
		}
		return fmt.Sprintf("&%s{%s}", name, strings.Join(fields, ", "))
	}
	arguments := append([]*expression(nil), x.args...)
	indices := make([]int, 0, len(r.fields))
	present := make([]bool, len(r.fields))
	for i := range x.args {
		index := i
		if len(x.argNames) != 0 {
			index = x.argFields[i]
		}
		indices = append(indices, index)
		present[index] = true
	}
	for i, field := range r.fields {
		if present[i] {
			continue
		}
		if field.defaultExpr == nil {
			nativeFence(x.pos, "record field defaults")
		}
		arguments = append(arguments, field.defaultExpr)
		indices = append(indices, i)
	}
	values := e.exprs(arguments)
	fields := make([]string, 0, len(r.fields))
	for i, value := range values {
		index := indices[i]
		fields = append(fields, e.recordFieldNames(r)[index]+": "+value)
	}
	return fmt.Sprintf("&%s{%s}", name, strings.Join(fields, ", "))
}

// partialExpr turns a partial application into a Go closure: captured
// arguments evaluate once, in source order, at creation; holes become
// the closure's parameters in order.
func (e *nativeEmitter) partialExpr(x *expression) string {
	params, result, ok := functionTypeParts(x.typ)
	if !ok {
		nativeFence(x.pos, "partials without a function type")
	}
	if anyResult(params) {
		nativeFence(x.pos, "fallible partials")
	}
	if x.record != nil {
		nativeFence(x.pos, "constructor partials")
	}
	target := ""
	if x.binding != nil {
		target = e.temp()
		e.pre("%s := %s", target, e.calleeRef(x))
	}
	// evaluate the captured arguments once, in source order, at
	// creation: each lands in a temp the closure reads, so later
	// reassignment of a captured name never leaks in
	captured := make([]string, len(x.args))
	if len(x.sourceArgs) > 0 {
		for k, src := range x.sourceArgs {
			idx := x.sourceParams[k]
			if src.kind == "hole" || src.kind == "flow-value" {
				continue
			}
			temp := e.temp()
			e.pre("%s := %s", temp, e.expr(src))
			captured[idx] = temp
		}
	} else {
		for i, arg := range x.args {
			if arg.kind == "hole" || arg.kind == "default" {
				continue
			}
			temp := e.temp()
			e.pre("%s := %s", temp, e.expr(arg))
			captured[i] = temp
		}
	}
	// the closure's parameters are the holes in order; params lists the
	// RESULTING function's parameter types, so hole i maps to params[i]
	var paramNames []string
	var paramTypes []string
	for i := range x.holes {
		name := fmt.Sprintf("__a%d", i)
		paramNames = append(paramNames, name)
		paramTypes = append(paramTypes, name+" "+e.goType(x.pos, params[i]))
	}
	// Inside the closure the partial's own position is the invocation's.
	savedKey, savedUsed := e.invokedKey, e.invokedUsed
	e.invokedKey, e.invokedUsed = fmt.Sprintf("%s:%d:%d", x.pos.file, x.pos.line, x.pos.column), false
	defer func() { e.invokedKey, e.invokedUsed = savedKey, savedUsed }()
	savedPre := e.fn.pre
	e.fn.pre = &strings.Builder{}
	// splice holes, captured slots, and deferred defaults back into the call shape
	var callArgs []string
	holeAt := 0
	for i := range x.args {
		arg := x.args[i]
		if arg.kind == "hole" {
			callArgs = append(callArgs, paramNames[holeAt])
			holeAt++
			continue
		}
		if arg.kind == "default" {
			temp := e.temp()
			e.pre("%s := %s", temp, e.defaultValueExpr(arg))
			callArgs = append(callArgs, temp)
			continue
		}
		callArgs = append(callArgs, captured[i])
	}
	var body string
	if x.binding != nil {
		// a partial of a word that is held in a name: what the name holds now
		// is called later, whatever it holds then (#537)
		callPre := e.fn.pre.String()
		e.fn.pre = savedPre
		body = callPre + fmt.Sprintf("return %s(%s)", target, strings.Join(callArgs, ", "))
	} else if x.word != nil {
		name := e.packageName(wordKey(x.word), wordGoName(x.word))
		for i := len(callArgs); i < len(x.word.params); i++ {
			if x.word.params[i].defaultExpr == nil {
				nativeFence(x.pos, "word parameter defaults")
			}
			temp := e.temp()
			e.pre("%s := %s", temp, e.expr(x.word.params[i].defaultExpr))
			callArgs = append(callArgs, temp)
		}
		callArgs = append(callArgs, e.posVar(x.pos))
		defaultPre := e.fn.pre.String()
		e.fn.pre = savedPre
		if x.word.inferred {
			body = defaultPre + fmt.Sprintf("__v, __e := %s(%s)\nreturn zhexrt.Result[%s]{Value: __v, Err: __e}", name, strings.Join(callArgs, ", "), e.goType(x.pos, x.word.success))
		} else {
			body = defaultPre + fmt.Sprintf("return %s(%s)", name, strings.Join(callArgs, ", "))
		}
	} else {
		// Builtin preambles (print over an inline record allocates a temp)
		// reference the closure's hole parameters, so they belong inside
		// the closure body, not in the enclosing function.
		call := e.builtinCall(x, callArgs)
		builtinPre := e.fn.pre.String()
		e.fn.pre = savedPre
		if call == "" {
			nativeFence(x.pos, x.text+" partials")
		}
		if isCheckedCollectionOperation(x.text) && !x.checkedCollection {
			// the plain form of a checked operation: the closure hardens
			// the failure
			body = builtinPre + fmt.Sprintf("__r := %s\nif __r.Err != nil {\n	panic(__r.Err)\n}\nreturn __r.Value", call)
		} else {
			body = builtinPre + "return " + call
		}
	}
	if e.invokedUsed {
		body = "__at := zhexrt.InvokedAt()\n_ = __at\n" + body
	}
	return fmt.Sprintf("func(%s) %s {\n%s\n}", strings.Join(paramTypes, ", "), e.goType(x.pos, result), body)
}

// tryExpr unwraps a Result and propagates its failure to the word
// boundary (or reports it at the top level).
func (e *nativeEmitter) tryExpr(x *expression) string {
	if isFallibleCall(x.left) {
		v, errv := e.callValue(x.left)
		e.pre("if %s != nil {", errv)
		e.failReturn(errv)
		e.pre("}")
		return v
	}
	r := e.expr(x.left)
	temp := e.temp()
	e.pre("%s := %s", temp, r)
	e.pre("if %s.Err != nil {", temp)
	e.failReturn(temp + ".Err")
	e.pre("}")
	return temp + ".Value"
}

// catchExpr handles a failed Result, or an Option without a value (#520),
// with a fallback value or block; the optional binding receives the error.
func (e *nativeEmitter) catchExpr(x *expression) string {
	inner, isResult := resultInner(x.left.typ)
	failed := "%s.Err != nil"
	temp := e.temp()
	if !isResult {
		failed = "!%s.Some"
		e.pre("%s := %s", temp, e.expr(x.left))
	} else if isFallibleCall(x.left) {
		v, errv := e.callValue(x.left)
		e.pre("%s := zhexrt.Result[%s]{Value: %s, Err: %s}", temp, e.goType(x.pos, inner), v, errv)
	} else {
		e.pre("%s := %s", temp, e.expr(x.left))
	}
	out := e.temp()
	e.pre("var %s %s", out, e.goType(x.pos, x.typ))
	e.pre("if "+failed+" {", temp)
	if x.binding != nil && e.fn.refs[x.binding] {
		e.pre("%s := %s.Err", e.localName(x.binding.name), temp)
	}
	// The handler is a block: emit it into a scratch buffer so its
	// statements (and their own preambles) land inside the if.
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.statements(x.handler, out)
	handler := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(handler)
	e.pre("} else {")
	e.pre("%s = %s.Value", out, temp)
	e.pre("}")
	return out
}

// ---------------------------------------------------------------- builtins

// builtin emits the compiled builtins; anything else fences with its
// name, so the diagnostic names exactly what the program used. Checked
// collection operations in their plain form harden the failure.
func (e *nativeEmitter) builtin(x *expression) string {
	var args []string
	if len(x.sourceArgs) > 0 {
		args = e.nativeCallArgs(x)
	} else {
		args = e.callArgs(x)
	}
	call := e.builtinCall(x, args)
	if call == "" {
		nativeFence(x.pos, x.text)
	}
	// A built-in handed a standard-module word runs it at this position.
	for _, arg := range x.args {
		if e.stdPartials[arg.typ] && !inStdModule(x.pos) && !isCheckedCollectionOperation(x.text) {
			call = e.invocation(x.pos, x.typ, call)
			break
		}
	}
	if isCheckedCollectionOperation(x.text) && !x.checkedCollection {
		return e.hardUnwrap(call)
	}
	return call
}

// builtinCall preserves the interpreter's operation provenance on failed
// builtin Results, including calls deferred by a partial application.
func (e *nativeEmitter) builtinCall(x *expression, args []string) string {
	call := e.rawBuiltinCall(x, args)
	result := x.typ
	if _, output, ok := functionTypeParts(result); ok && x.partial {
		result = output
	}
	// A built-in that runs a function value invokes it at its own position.
	// The checked collection operations only store one.
	if call != "" && !isCheckedCollectionOperation(x.text) {
		for _, arg := range x.args {
			if e.partials[arg.typ] {
				call = e.invokedFrom(x.pos, result, call)
				break
			}
		}
	}
	if call != "" && (isResult(result) || isCheckedCollectionOperation(x.text)) {
		return fmt.Sprintf("zhexrt.WithOperation(%s, %q)", call, x.text)
	}
	return call
}

// rawBuiltinCall resolves one builtin to its zhexrt call, or "" when the
// name is outside the compiled vocabulary.
func (e *nativeEmitter) rawBuiltinCall(x *expression, args []string) string {
	pos := e.posVar(x.pos)
	need := func(n int) {
		if len(args) < n {
			nativeFence(x.pos, x.text)
		}
	}
	switch x.text {
	// console and input
	case "print":
		need(1)
		if isInlineRecordType(x.args[0].typ) {
			temp := e.temp()
			e.pre("%s := %s", temp, args[0])
			return fmt.Sprintf("zhexrt.Print(%s, %s)", pos, e.inlinePrintExpr(temp, x.args[0].typ))
		}
		if x.args[0].typ == intType {
			return fmt.Sprintf("zhexrt.PrintInt(%s, %s)", pos, args[0])
		}
		if x.args[0].typ == boolType {
			return fmt.Sprintf("zhexrt.PrintBool(%s, %s)", pos, args[0])
		}
		if x.inputType == bytesType || x.args[0].typ == bytesType {
			return fmt.Sprintf("zhexrt.Print(%s, zhexrt.BytesSummary(%s))", pos, args[0])
		}
		if elem, ok := setTypes(x.inputType); ok {
			// the interpreter's set braces; String members stay quoted
			show := map[valueType]string{intType: "zhexrt.SetStringInt", stringType: "zhexrt.SetStringString", boolType: "zhexrt.SetStringBool"}[elem]
			return fmt.Sprintf("zhexrt.Print(%s, %s(%s))", pos, show, args[0])
		}
		return fmt.Sprintf("zhexrt.Print(%s, %s)", pos, args[0])
	case "value.show":
		need(1)
		temp := e.temp()
		e.pre("%s := %s", temp, args[0])
		shown := e.showExpr(x.pos, temp, x.args[0].typ, "0")
		if !strings.Contains(shown, temp) {
			// The opaque kinds name themselves without reading the
			// value; the argument still evaluates for its effects.
			e.pre("_ = %s", temp)
		}
		return shown
	case "read-line":
		need(1)
		return fmt.Sprintf("zhexrt.ReadLine(%s, %s)", pos, args[0])
	case "text.to-int":
		need(1)
		return fmt.Sprintf("zhexrt.ToInt(%s, %s)", pos, args[0])
	case "int.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.Str(%s)", args[0])
	case "int.mod-floor":
		need(2)
		// The shared floored modulo body: division-zero on a zero modulus.
		return fmt.Sprintf("zhexrt.ModFloor(%s, %s, %s)", pos, args[0], args[1])
	case "int.and", "int.or", "int.xor":
		need(2)
		// Pure limbwise bit operations (#231): two's complement over the
		// full 128-bit width, no failure modes to carry a position for.
		return fmt.Sprintf("zhexrt.%s(%s, %s)", map[string]string{
			"int.and": "And",
			"int.or":  "Or",
			"int.xor": "Xor",
		}[x.text], args[0], args[1])
	case "int.popcount":
		need(1)
		return fmt.Sprintf("zhexrt.Popcount(%s)", args[0])
	case "int.count-trailing-zeros":
		need(1)
		return fmt.Sprintf("zhexrt.CountTrailingZeros(%s)", args[0])
	case "int.shift-left", "int.shift-right":
		need(2)
		// The shared checked bodies (#231): int-shift-count on a negative
		// count, integer-overflow when shift-left's result leaves the range.
		return fmt.Sprintf("zhexrt.%s(%s, %s, %s)", map[string]string{
			"int.shift-left":  "ShiftLeft",
			"int.shift-right": "ShiftRight",
		}[x.text], pos, args[0], args[1])
	case "console.read-all":
		return fmt.Sprintf("zhexrt.ConsoleReadAll(%s)", pos)
	case "console.arg":
		need(1)
		return fmt.Sprintf("zhexrt.ArgsAt(%s, %s)", pos, args[0])
	case "console.args":
		return "zhexrt.ProgramArgs()"
	case "console.options", "console.usage":
		need(2)
		return e.optionsCall(x, pos, args)
	case "console.args-count":
		return "zhexrt.ArgsCount()"
	case "console.exit":
		need(1)
		return fmt.Sprintf("zhexrt.ExitWith(%s, %s)", pos, args[0])
	case "console.fail":
		need(1)
		return fmt.Sprintf("zhexrt.FailWith(%s)", args[0])
	case "console.err":
		need(1)
		return fmt.Sprintf("zhexrt.ConsoleErr(%s)", args[0])
	case "console.write":
		need(1)
		return fmt.Sprintf("zhexrt.ConsoleWrite(%s, %s)", pos, args[0])
	case "console.err-write":
		need(1)
		return fmt.Sprintf("zhexrt.ConsoleErrWrite(%s)", args[0])
	case "terminal.stdin-is-tty":
		return "zhexrt.StdinIsTTY()"
	case "terminal.stdout-is-tty":
		return "zhexrt.StdoutIsTTY()"
	case "terminal.stderr-is-tty":
		return "zhexrt.StderrIsTTY()"
	case "terminal.enter-raw":
		return fmt.Sprintf("zhexrt.TerminalEnterRaw(%s)", pos)
	case "terminal.leave-raw":
		return fmt.Sprintf("zhexrt.TerminalLeaveRaw(%s)", pos)
	case "terminal.read-key":
		timeout := "zhexrt.I64(0)" // the omitted timeout default: poll
		if len(args) > 0 {
			timeout = args[0]
		}
		return fmt.Sprintf("zhexrt.TerminalReadKeyActive(%s, %s)", pos, timeout)
	case "terminal.size":
		inner, ok := resultInner(x.typ)
		if !ok {
			nativeFence(x.pos, x.text)
		}
		structName := e.inlineStructName(inner)
		names := e.inlineRecordFieldNames(inner)
		return fmt.Sprintf("zhexrt.MapResult(zhexrt.TerminalSize(%s), func(v zhexrt.TerminalSizeValue) *%s { return &%s{%s: v.Cols, %s: v.Rows} })", pos, structName, structName, names[0], names[1])
	case "net.fetch":
		need(4)
		timeout := "zhexrt.I64(300000)" // the omitted timeout-ms default: five minutes
		if len(args) > 4 {
			timeout = args[4]
		}
		return fmt.Sprintf("zhexrt.NetFetchActive(%s, %s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3], timeout)
	case "net.status":
		need(1)
		return fmt.Sprintf("zhexrt.NetStatus(%s)", args[0])
	case "net.status-text":
		need(1)
		return fmt.Sprintf("zhexrt.NetStatusText(%s)", args[0])
	case "net.url":
		need(1)
		return fmt.Sprintf("zhexrt.NetURL(%s)", args[0])
	case "net.headers":
		need(1)
		return fmt.Sprintf("zhexrt.NetHeaders(%s)", args[0])
	case "net.response-stream":
		need(1)
		return fmt.Sprintf("zhexrt.NetResponseStream(%s)", args[0])
	case "net.close-response":
		need(1)
		return fmt.Sprintf("zhexrt.NetCloseResponse(%s)", args[0])
	case "net.read-line":
		// The omitted defaults: the 300_000 ms stall watchdog and the
		// 1_048_576-byte line cap, in the word's parameter order.
		need(1)
		timeout := "zhexrt.I64(300000)"
		if len(args) > 1 {
			timeout = args[1]
		}
		maxBytes := "zhexrt.I64(1048576)"
		if len(args) > 2 {
			maxBytes = args[2]
		}
		return fmt.Sprintf("zhexrt.NetReadLineActive(%s, %s, %s, %s)", pos, args[0], timeout, maxBytes)
	case "net.read-chunk":
		// The omitted defaults: the 300_000 ms stall watchdog and the
		// 65_536-byte chunk, in the word's parameter order.
		need(1)
		timeout := "zhexrt.I64(300000)"
		if len(args) > 1 {
			timeout = args[1]
		}
		maxBytes := "zhexrt.I64(65536)"
		if len(args) > 2 {
			maxBytes = args[2]
		}
		return fmt.Sprintf("zhexrt.NetReadChunkActive(%s, %s, %s, %s)", pos, args[0], timeout, maxBytes)
	case "net.used":
		need(1)
		return fmt.Sprintf("zhexrt.NetUsed(%s)", args[0])
	case "net.close":
		need(1)
		return fmt.Sprintf("zhexrt.NetClose(%s)", args[0])
	case "env.get":
		need(1)
		return fmt.Sprintf("zhexrt.EnvGet(%s)", args[0])
	case "env.load":
		need(1)
		return fmt.Sprintf("zhexrt.EnvLoad(%s, %s)", pos, args[0])
	case "env.all":
		return "zhexrt.EnvAll()"
	case "proc.open-url":
		need(1)
		return fmt.Sprintf("zhexrt.ProcOpenURL(%s, %s)", pos, args[0])
	case "proc.spawn":
		need(5)
		return fmt.Sprintf("zhexrt.ProcSpawnActive(%s, %s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3], args[4])
	case "proc.write-line":
		need(2)
		return fmt.Sprintf("zhexrt.ProcWriteLineActive(%s, %s, %s)", pos, args[0], args[1])
	case "proc.write-bytes":
		need(2)
		return fmt.Sprintf("zhexrt.ProcWriteBytesActive(%s, %s, %s)", pos, args[0], args[1])
	case "proc.close-stdin":
		need(1)
		return fmt.Sprintf("zhexrt.ProcCloseStdin(%s)", args[0])
	case "proc.read-line":
		// timeout-ms defaults to five idle minutes, max-bytes to one mebibyte.
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.ProcReadLineActive(%s, %s, zhexrt.I64(300000), zhexrt.I64(1048576))", pos, args[0])
		}
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.ProcReadLineActive(%s, %s, %s, zhexrt.I64(1048576))", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.ProcReadLineActive(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "proc.wait":
		// timeout-ms defaults to zero: wait forever.
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.ProcWaitActive(%s, %s, zhexrt.I64(0))", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.ProcWaitActive(%s, %s, %s)", pos, args[0], args[1])
	case "proc.ended":
		need(1)
		return fmt.Sprintf("zhexrt.ProcEnded(%s)", args[0])
	case "proc.kill":
		need(1)
		return fmt.Sprintf("zhexrt.ProcKill(%s)", args[0])
	case "proc.run":
		need(8)
		return fmt.Sprintf("zhexrt.ProcRunActive(%s, %s, %s, %s, %s, %s, %s, %s, %s)",
			pos, args[0], args[1], args[2], args[3], args[4], args[5], args[6], args[7])

	// error words
	case "fail":
		need(2)
		return fmt.Sprintf("zhexrt.ErrorNew(%s, %s, %s, nil)", pos, args[0], args[1])
	case "error.new":
		need(2)
		details := "nil"
		if len(args) > 2 {
			details = args[2]
		}
		return fmt.Sprintf("zhexrt.ErrorNew(%s, %s, %s, %s)", pos, args[0], args[1], details)
	case "error.wrap":
		need(3)
		details := "nil"
		if len(args) > 3 {
			details = args[3]
		}
		return fmt.Sprintf("zhexrt.ErrorWrap(%s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], details)
	case "error.cause":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorCause(%s)", args[0])
	case "error.code":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorCode(%s)", args[0])
	case "error.message":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorMessage(%s)", args[0])
	case "error.operation":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorOperation(%s)", args[0])
	case "error.file":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorFile(%s)", args[0])
	case "error.line":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorLine(%s)", args[0])
	case "error.column":
		need(1)
		return fmt.Sprintf("zhexrt.ErrorColumn(%s)", args[0])
	case "error.detail":
		need(2)
		return fmt.Sprintf("zhexrt.ErrorDetail(%s, %s)", args[0], args[1])

	// ok / err
	case "ok":
		if len(args) == 0 {
			return "zhexrt.Ok(zhexrt.Unit{})"
		}
		need(1)
		return fmt.Sprintf("zhexrt.Ok(%s)", args[0])
	case "err":
		need(1)
		inner, _ := resultInner(x.typ)
		return fmt.Sprintf("zhexrt.Result[%s]{Err: %s}", e.goType(x.pos, inner), args[0])

	// temporal words
	case "date.new":
		need(3)
		return fmt.Sprintf("zhexrt.DateNew(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "date.parse":
		need(1)
		return fmt.Sprintf("zhexrt.DateParse(%s, %s)", pos, args[0])
	case "date.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.DateToString(%s)", args[0])
	case "date.add-days":
		need(2)
		return fmt.Sprintf("zhexrt.DateAddDays(%s, %s, %s)", pos, args[0], args[1])
	case "date.today":
		need(1)
		return fmt.Sprintf("zhexrt.DateToday(%s)", args[0])
	case "time.new":
		need(3)
		return fmt.Sprintf("zhexrt.TimeNew(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "time.parse":
		need(1)
		return fmt.Sprintf("zhexrt.TimeParse(%s, %s)", pos, args[0])
	case "time.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.TimeToString(%s)", args[0])
	case "duration.new":
		need(1)
		return fmt.Sprintf("zhexrt.DurationNew(%s, %s)", pos, args[0])
	case "duration.parse":
		need(1)
		return fmt.Sprintf("zhexrt.DurationParse(%s, %s)", pos, args[0])
	case "duration.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.DurationToString(%s)", args[0])
	case "duration.between":
		need(2)
		return fmt.Sprintf("zhexrt.DurationBetween(%s, %s, %s)", pos, args[0], args[1])
	case "duration.to-milliseconds":
		need(1)
		return fmt.Sprintf("zhexrt.DurationToMilliseconds(%s)", args[0])
	case "duration.from-milliseconds":
		need(1)
		return fmt.Sprintf("zhexrt.DurationFromMilliseconds(%s, %s)", pos, args[0])
	case "duration.sleep":
		// The active-cancellation seam (#334): zhexrt.Run installs the
		// signal-driven cancel before entry, and builtinCall wraps the
		// Result with WithOperation so a failure names duration.sleep.
		need(1)
		return fmt.Sprintf("zhexrt.DurationSleepActive(%s, %s)", pos, args[0])
	case "instant.now":
		return "zhexrt.InstantNow()"
	case "instant.parse":
		need(1)
		return fmt.Sprintf("zhexrt.InstantParse(%s, %s)", pos, args[0])
	case "instant.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.InstantToString(%s)", args[0])
	case "instant.add-duration":
		need(2)
		return fmt.Sprintf("zhexrt.InstantAddDuration(%s, %s, %s)", pos, args[0], args[1])
	case "timezone.load":
		need(1)
		e.usesTZData = true
		return fmt.Sprintf("zhexrt.TimeZoneLoad(%s, %s)", pos, args[0])
	case "timezone.system":
		e.usesTZData = true
		return fmt.Sprintf("zhexrt.TimeZoneSystem(%s)", pos)
	case "timezone.name":
		need(1)
		return fmt.Sprintf("zhexrt.TimeZoneName(%s)", args[0])
	case "zoned.new":
		need(3)
		return fmt.Sprintf("zhexrt.ZonedNew(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "zoned.to-string":
		need(1)
		return fmt.Sprintf("zhexrt.ZonedToString(%s)", args[0])
	case "zoned.instant":
		need(1)
		return fmt.Sprintf("zhexrt.ZonedInstant(%s)", args[0])
	case "zoned.in-zone":
		need(2)
		return fmt.Sprintf("zhexrt.ZonedInZone(%s, %s, %s)", pos, args[0], args[1])
	case "zoned.add-days":
		need(2)
		return fmt.Sprintf("zhexrt.ZonedAddDays(%s, %s, %s)", pos, args[0], args[1])
	case "zoned.add-duration":
		need(2)
		return fmt.Sprintf("zhexrt.ZonedAddDuration(%s, %s, %s)", pos, args[0], args[1])

	// text words
	case "text.reverse":
		need(1)
		return fmt.Sprintf("zhexrt.TextReverse(%s)", args[0])
	case "text.length":
		need(1)
		return fmt.Sprintf("zhexrt.TextLength(%s)", args[0])
	case "text.line-count":
		need(1)
		return fmt.Sprintf("zhexrt.TextLineCount(%s)", args[0])
	case "text.word-count":
		need(1)
		return fmt.Sprintf("zhexrt.TextWordCount(%s)", args[0])
	case "text.upper":
		need(1)
		return fmt.Sprintf("zhexrt.TextUpper(%s)", args[0])
	case "text.lower":
		need(1)
		return fmt.Sprintf("zhexrt.TextLower(%s)", args[0])
	case "text.trim":
		need(1)
		return fmt.Sprintf("zhexrt.TextTrim(%s)", args[0])
	case "text.contains":
		need(2)
		return fmt.Sprintf("zhexrt.TextContains(%s, %s)", args[0], args[1])
	case "text.index-of":
		need(2)
		return fmt.Sprintf("zhexrt.TextIndexOf(%s, %s)", args[0], args[1])
	case "text.code-at":
		need(2)
		return fmt.Sprintf("zhexrt.TextCodeAt(%s, %s)", args[0], args[1])
	case "text.slice":
		if len(args) == 3 {
			return fmt.Sprintf("zhexrt.TextSlice(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
		}
		need(2)
		return fmt.Sprintf("zhexrt.TextSliceFrom(%s, %s, %s)", pos, args[0], args[1])
	case "text.replace":
		need(3)
		return fmt.Sprintf("zhexrt.TextReplace(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.between":
		need(3)
		return fmt.Sprintf("zhexrt.TextBetween(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.replace-once":
		need(3)
		return fmt.Sprintf("zhexrt.TextReplaceOnce(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.split":
		need(2)
		return fmt.Sprintf("zhexrt.TextSplit(%s, %s, %s)", pos, args[0], args[1])
	case "text.lines":
		need(1)
		return fmt.Sprintf("zhexrt.TextLines(%s, %s)", pos, args[0])
	case "text.join":
		need(2)
		return fmt.Sprintf("zhexrt.TextJoin(%s, %s)", args[0], args[1])
	case "text.to-code-points":
		need(1)
		return fmt.Sprintf("zhexrt.TextToCodePoints(%s, %s)", pos, args[0])
	case "text.from-code-points":
		need(1)
		return fmt.Sprintf("zhexrt.TextFromCodePoints(%s, %s)", pos, args[0])
	case "text.starts-with":
		need(2)
		return fmt.Sprintf("zhexrt.TextStartsWith(%s, %s)", args[0], args[1])
	case "text.ends-with":
		need(2)
		return fmt.Sprintf("zhexrt.TextEndsWith(%s, %s)", args[0], args[1])
	case "text.repeat":
		need(2)
		return fmt.Sprintf("zhexrt.TextRepeat(%s, %s, %s)", pos, args[0], args[1])
	case "text.pad-left":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.TextPadLeft(%s, %s, %s, \" \")", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.TextPadLeft(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.pad-right":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.TextPadRight(%s, %s, %s, \" \")", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.TextPadRight(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.wrap":
		need(2)
		return fmt.Sprintf("zhexrt.TextWrap(%s, %s, %s)", pos, args[0], args[1])
	case "text.insert":
		need(3)
		return fmt.Sprintf("zhexrt.TextInsert(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "text.remove":
		need(3)
		return fmt.Sprintf("zhexrt.TextRemove(%s, %s, %s)", args[0], args[1], args[2])
	// set words
	case "set.new":
		elem, _ := setTypes(x.typ)
		return fmt.Sprintf("zhexrt.NewSet[%s]()", e.goType(x.pos, elem))
	case "set.add":
		need(2)
		return fmt.Sprintf("zhexrt.SetAdd(%s, %q, %s, %s)", pos, x.text, args[0], args[1])
	case "set.remove":
		need(2)
		return fmt.Sprintf("zhexrt.SetRemove(%s, %q, %s, %s)", pos, x.text, args[0], args[1])
	case "set.contains":
		need(2)
		return fmt.Sprintf("zhexrt.SetContains(%s, %s)", args[0], args[1])
	case "set.length":
		need(1)
		return fmt.Sprintf("zhexrt.SetLength(%s)", args[0])
	case "set.values":
		need(1)
		return fmt.Sprintf("zhexrt.SetValues(%s, %q, %s)", pos, x.text, args[0])
	case "text.sentences":
		need(1)
		return fmt.Sprintf("zhexrt.TextSentences(%s, %s)", pos, args[0])

	// list words
	case "list.new":
		_, inner, _ := collectionInner(x.typ)
		return fmt.Sprintf("&zhexrt.List[%s]{}", e.goType(x.pos, inner))
	case "list.append":
		need(2)
		return fmt.Sprintf("zhexrt.ListAppend(%s, %s, %s)", pos, args[0], args[1])
	case "list.insert":
		need(3)
		return fmt.Sprintf("zhexrt.ListInsert(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "list.first":
		need(1)
		return fmt.Sprintf("zhexrt.ListFirst(%s, %s)", pos, args[0])
	case "list.last":
		need(1)
		return fmt.Sprintf("zhexrt.ListLast(%s, %s)", pos, args[0])
	case "list.slice":
		if len(args) == 3 {
			return fmt.Sprintf("zhexrt.ListSlice(%s, %s, %s)", args[0], args[1], args[2])
		}
		need(2)
		return fmt.Sprintf("zhexrt.ListSliceFrom(%s, %s)", args[0], args[1])
	case "list.length":
		need(1)
		return fmt.Sprintf("zhexrt.ListLength(%s)", args[0])
	case "list.is-empty":
		need(1)
		return fmt.Sprintf("(zhexrt.ListLength(%s) == zhexrt.I64(0))", args[0])
	case "list.map":
		need(2)
		return fmt.Sprintf("zhexrt.ListMap(%s, %s)", args[0], args[1])
	case "list.filter":
		need(2)
		return fmt.Sprintf("zhexrt.ListFilter(%s, %s)", args[0], args[1])
	case "list.fold":
		need(3)
		return fmt.Sprintf("zhexrt.ListFold(%s, %s, %s)", args[0], args[1], args[2])
	case "list.find":
		need(2)
		return fmt.Sprintf("zhexrt.ListFind(%s, %s)", args[0], args[1])
	case "list.any":
		need(2)
		return fmt.Sprintf("zhexrt.ListAny(%s, %s)", args[0], args[1])
	case "list.all":
		need(2)
		return fmt.Sprintf("zhexrt.ListAll(%s, %s)", args[0], args[1])
	case "list.contains":
		need(2)
		return fmt.Sprintf("zhexrt.ListContains(%s, %s)", args[0], args[1])
	case "list.sort":
		need(1)
		if x.inputType == "List<String>" {
			return fmt.Sprintf("zhexrt.ListSortStrings(%s)", args[0])
		}
		return fmt.Sprintf("zhexrt.ListSortInts(%s)", args[0])
	case "list.sort-by":
		need(2)
		if e.sortKeyIsText(x) {
			return fmt.Sprintf("zhexrt.ListSortByString(%s, %s)", args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.ListSortByInt(%s, %s)", args[0], args[1])
	case "list.concat":
		need(1)
		return fmt.Sprintf("zhexrt.ListConcat(%s, %s)", pos, args[0])
	case "list.append-all":
		need(2)
		return fmt.Sprintf("zhexrt.ListAppendAll(%s, %s, %s)", pos, args[0], args[1])
	case "list.reverse":
		need(1)
		return fmt.Sprintf("zhexrt.ListReverse(%s)", args[0])
	case "list.remove-at":
		need(2)
		return fmt.Sprintf("zhexrt.ListRemoveAt(%s, %s, %s)", pos, args[0], args[1])
	case "list.unique":
		need(1)
		if x.inputType == "List<String>" {
			return fmt.Sprintf("zhexrt.ListUniqueStrings(%s)", args[0])
		}
		return fmt.Sprintf("zhexrt.ListUniqueInts(%s)", args[0])
	case "list.map-indexed":
		need(2)
		return fmt.Sprintf("zhexrt.ListMapIndexed(%s, %s)", args[0], args[1])
	case "list.zip-with":
		need(3)
		return fmt.Sprintf("zhexrt.ListZipWith(%s, %s, %s)", args[0], args[1], args[2])
	case "list.sort-with":
		need(2)
		return fmt.Sprintf("zhexrt.ListSortWith(%s, %s)", args[0], args[1])
	case "list.try-map":
		need(2)
		return fmt.Sprintf("zhexrt.ListTryMap(%s, %s)", args[0], args[1])

	// map words
	case "map.length":
		need(1)
		return fmt.Sprintf("zhexrt.MapLength(%s)", args[0])
	case "map.contains":
		need(2)
		return fmt.Sprintf("zhexrt.MapContains(%s, %s)", args[0], args[1])
	case "map.get":
		need(3)
		if _, _, ok := functionTypeParts(x.typ); ok && !x.partial {
			// Go cannot tell a function literal's type from the map's named one.
			return fmt.Sprintf("zhexrt.MapGet(%s, %s, %s(%s))", args[0], args[1], e.goType(x.pos, x.typ), args[2])
		}
		return fmt.Sprintf("zhexrt.MapGet(%s, %s, %s)", args[0], args[1], args[2])
	case "map.put":
		need(3)
		return fmt.Sprintf("zhexrt.MapPutChecked(%s, %q, %s, %s, %s)", pos, x.text, args[0], args[1], args[2])
	case "map.remove":
		need(2)
		return fmt.Sprintf("zhexrt.MapRemove(%s, %q, %s, %s)", pos, x.text, args[0], args[1])
	case "map.merge":
		need(2)
		return fmt.Sprintf("zhexrt.MapMerge(%s, %s, %s)", pos, args[0], args[1])
	case "map.keys":
		need(1)
		return fmt.Sprintf("zhexrt.MapKeys(%s, %q, %s)", pos, x.text, args[0])
	case "map.values":
		need(1)
		return fmt.Sprintf("zhexrt.MapValues(%s, %q, %s)", pos, x.text, args[0])

	// array words
	case "array.new":
		need(2)
		return fmt.Sprintf("zhexrt.ArrayNew(%s, %s, %s)", pos, args[0], args[1])
	case "array.resize":
		need(3)
		return fmt.Sprintf("zhexrt.ArrayResize(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "array.shape":
		need(1)
		return fmt.Sprintf("zhexrt.ArrayShape(%s)", args[0])
	case "array.rank":
		need(1)
		return fmt.Sprintf("zhexrt.ArrayRank(%s)", args[0])
	case "array.select":
		need(2)
		return fmt.Sprintf("zhexrt.ArraySelect(%s, %s, %s)", pos, args[0], args[1])
	case "array.length":
		need(1)
		return fmt.Sprintf("zhexrt.ArrayLength(%s)", args[0])

	// bytes words
	case "bytes.empty":
		return "zhexrt.BytesEmpty()"
	case "bytes.from-list":
		need(1)
		return fmt.Sprintf("zhexrt.BytesFromList(%s, %s)", pos, args[0])
	case "bytes.to-list":
		need(1)
		return fmt.Sprintf("zhexrt.BytesToList(%s, %s)", pos, args[0])
	case "bytes.length":
		need(1)
		return fmt.Sprintf("zhexrt.BytesLength(%s)", args[0])
	case "bytes.at":
		need(2)
		return fmt.Sprintf("zhexrt.BytesAt(%s, %s, %s)", pos, args[0], args[1])
	case "bytes.slice":
		need(3)
		return fmt.Sprintf("zhexrt.BytesSlice(%s, %s, %s)", args[0], args[1], args[2])
	case "bytes.concat":
		need(1)
		return fmt.Sprintf("zhexrt.BytesConcat(%s, %s)", pos, args[0])
	case "bytes.from-utf8":
		need(1)
		return fmt.Sprintf("zhexrt.BytesFromUTF8(%s, %s)", pos, args[0])
	case "bytes.to-utf8":
		need(1)
		return fmt.Sprintf("zhexrt.BytesToUTF8(%s, %s)", pos, args[0])
	case "bytes.to-utf8-lossy":
		need(1)
		return fmt.Sprintf("zhexrt.BytesToUTF8Lossy(%s)", args[0])

	// encoding, hash, and random words (#336)
	case "encoding.base64-encode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64Encode(%s)", args[0])
	case "encoding.base64-decode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64Decode(%s, %s)", pos, args[0])
	case "encoding.base64url-encode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64URLEncode(%s)", args[0])
	case "encoding.base64url-decode":
		need(1)
		return fmt.Sprintf("zhexrt.Base64URLDecode(%s, %s)", pos, args[0])
	case "encoding.hex-encode":
		need(1)
		return fmt.Sprintf("zhexrt.HexEncode(%s)", args[0])
	case "encoding.hex-decode":
		need(1)
		return fmt.Sprintf("zhexrt.HexDecode(%s, %s)", pos, args[0])
	case "encoding.url-encode":
		need(1)
		return fmt.Sprintf("zhexrt.URLEncode(%s)", args[0])
	case "encoding.url-decode":
		need(1)
		return fmt.Sprintf("zhexrt.URLDecode(%s, %s)", pos, args[0])
	case "encoding.form-encode":
		need(1)
		return fmt.Sprintf("zhexrt.FormEncode(%s)", args[0])
	case "encoding.form-decode":
		need(1)
		return fmt.Sprintf("zhexrt.FormDecode(%s, %s)", pos, args[0])
	case "hash.sha256":
		need(1)
		return fmt.Sprintf("zhexrt.SHA256(%s)", args[0])
	case "hash.hmac-sha256":
		need(2)
		return fmt.Sprintf("zhexrt.HMACSHA256(%s, %s)", args[0], args[1])
	case "random.secure-bytes":
		need(1)
		return fmt.Sprintf("zhexrt.SecureBytes(%s, %s)", pos, args[0])
	case "random.secure-int":
		need(2)
		return fmt.Sprintf("zhexrt.SecureInt(%s, %s, %s)", pos, args[0], args[1])
	case "random.uuid":
		return fmt.Sprintf("zhexrt.UUID(%s)", pos)

	// buffer words (#342): the shared byte-backed zhexrt.Buffer; every
	// mutation returns its receiver, and the words that can fail carry pos
	// (the cap on the growing ones, UTF-8 on the line views and to-text).
	case "buffer.new":
		return "zhexrt.BufferNew()"
	case "buffer.add-line":
		need(2)
		return fmt.Sprintf("zhexrt.BufferAddLine(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.append":
		need(2)
		return fmt.Sprintf("zhexrt.BufferAppend(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.append-bytes":
		need(2)
		return fmt.Sprintf("zhexrt.BufferAppendBytes(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.clear":
		need(1)
		return fmt.Sprintf("zhexrt.BufferClear(%s)", args[0])
	case "buffer.line-count":
		need(1)
		return fmt.Sprintf("zhexrt.BufferLineCount(%s, %s)", pos, args[0])
	case "buffer.line":
		need(2)
		return fmt.Sprintf("zhexrt.BufferLine(%s, %s, %s)", pos, args[0], args[1])
	case "buffer.set-line":
		need(3)
		return fmt.Sprintf("zhexrt.BufferSetLine(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "buffer.byte-length":
		need(1)
		return fmt.Sprintf("zhexrt.BufferByteLength(%s)", args[0])
	case "buffer.to-bytes":
		need(1)
		return fmt.Sprintf("zhexrt.BufferToBytes(%s)", args[0])
	case "buffer.to-text":
		need(1)
		return fmt.Sprintf("zhexrt.BufferToText(%s, %s)", pos, args[0])
	case "buffer.to-text-lossy":
		need(1)
		return fmt.Sprintf("zhexrt.BufferToTextLossy(%s)", args[0])

	// file words
	case "file.read":
		need(1)
		return fmt.Sprintf("zhexrt.FileRead(%s, %s)", pos, args[0])
	case "file.read-bytes":
		// max-bytes defaults to the Bytes cap when omitted (direct calls,
		// flow steps, and partial closures all hand in the supplied
		// arguments only — the same rule as file.write's append).
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileReadBytes(%s, %s, zhexrt.I64(%d))", pos, args[0], zhexrt.MaxBytes)
		}
		return fmt.Sprintf("zhexrt.FileReadBytes(%s, %s, %s)", pos, args[0], args[1])
	case "file.read-lossy":
		need(1)
		return fmt.Sprintf("zhexrt.FileReadLossy(%s, %s)", pos, args[0])
	case "file.open":
		need(1)
		return fmt.Sprintf("zhexrt.FileOpen(%s, %s)", pos, args[0])
	case "file.open-bytes":
		need(1)
		return fmt.Sprintf("zhexrt.FileOpenBytes(%s, %s)", pos, args[0])
	case "file.read-chunk":
		// max-bytes defaults to one 64 KiB chunk when omitted.
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileReadChunk(%s, %s, zhexrt.I64(%d))", pos, args[0], zhexrt.DefaultReadChunkBytes)
		}
		return fmt.Sprintf("zhexrt.FileReadChunk(%s, %s, %s)", pos, args[0], args[1])
	case "file.read-line":
		need(1)
		return fmt.Sprintf("zhexrt.FileReadLineOf(%s, %s)", pos, args[0])
	case "file.close":
		need(1)
		return fmt.Sprintf("zhexrt.FileClose(%s)", args[0])
	case "file.set-mode":
		need(2)
		return fmt.Sprintf("zhexrt.FileSetMode(%s, %s, %s)", pos, args[0], args[1])
	case "file.write-private":
		need(2)
		return fmt.Sprintf("zhexrt.FileWritePrivate(%s, %s, %s)", pos, args[0], args[1])
	case "file.make-folder-private":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileMakeFolderPrivate(%s, %s, false)", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.FileMakeFolderPrivate(%s, %s, %s)", pos, args[0], args[1])
	case "file.lock":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileLock(%s, %s, false, false)", pos, args[0])
		}
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileLock(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileLock(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.unlock":
		need(1)
		return fmt.Sprintf("zhexrt.LockUnlock(%s)", args[0])
	case "net.listen":
		need(2)
		return fmt.Sprintf("zhexrt.NetListen(%s, %s, %s)", pos, args[0], args[1])
	case "net.port":
		need(1)
		return fmt.Sprintf("zhexrt.NetPort(%s)", args[0])
	case "net.accept":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.NetAcceptActiveOption(%s, %s, zhexrt.I64(0))", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.NetAcceptActiveOption(%s, %s, %s)", pos, args[0], args[1])
	case "net.method":
		need(1)
		return fmt.Sprintf("zhexrt.NetMethod(%s)", args[0])
	case "net.request-url":
		need(1)
		return fmt.Sprintf("zhexrt.NetRequestURL(%s)", args[0])
	case "net.request-headers":
		need(1)
		return fmt.Sprintf("zhexrt.NetRequestHeaders(%s)", args[0])
	case "net.request-stream":
		need(1)
		return fmt.Sprintf("zhexrt.NetRequestStream(%s)", args[0])
	case "net.respond":
		need(5)
		return fmt.Sprintf("zhexrt.NetRespondActive(%s, %s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3], args[4])
	case "net.respond-stream":
		need(4)
		return fmt.Sprintf("zhexrt.NetRespondStreamActive(%s, %s, %s, %s, %s)", pos, args[0], args[1], args[2], args[3])
	case "net.write-chunk":
		need(2)
		return fmt.Sprintf("zhexrt.NetWriteChunkActive(%s, %s, %s)", pos, args[0], args[1])
	case "net.finish-response":
		need(1)
		return fmt.Sprintf("zhexrt.NetFinishResponse(%s, %s)", pos, args[0])
	case "net.close-request":
		need(1)
		return fmt.Sprintf("zhexrt.NetCloseRequest(%s)", args[0])
	case "net.close-listener":
		need(1)
		return fmt.Sprintf("zhexrt.NetCloseListener(%s)", args[0])
	case "file.write":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileWrite(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileWrite(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.write-bytes":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileWriteBytes(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileWriteBytes(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.list":
		need(1)
		return fmt.Sprintf("zhexrt.FileList(%s, %s)", pos, args[0])
	case "file.exists":
		need(1)
		return fmt.Sprintf("zhexrt.FileExists(%s, %s)", pos, args[0])
	case "file.size":
		need(1)
		return fmt.Sprintf("zhexrt.FileSize(%s, %s)", pos, args[0])
	case "file.modified":
		need(1)
		return fmt.Sprintf("zhexrt.FileModified(%s, %s)", pos, args[0])
	case "file.join":
		need(2)
		return fmt.Sprintf("zhexrt.FileJoin(%s, %s)", args[0], args[1])
	case "file.base":
		need(1)
		return fmt.Sprintf("zhexrt.FileBase(%s)", args[0])
	case "file.extension":
		need(1)
		return fmt.Sprintf("zhexrt.FileExtension(%s)", args[0])
	case "file.directory-of":
		need(1)
		return fmt.Sprintf("zhexrt.FileDirectoryOf(%s)", args[0])
	case "file.make-folder":
		need(1)
		if len(args) == 1 {
			return fmt.Sprintf("zhexrt.FileMakeFolder(%s, %s, false)", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.FileMakeFolder(%s, %s, %s)", pos, args[0], args[1])
	case "file.make-temp-folder":
		if len(args) == 0 {
			return fmt.Sprintf("zhexrt.FileMakeTempFolder(%s, \"zhex-\")", pos)
		}
		return fmt.Sprintf("zhexrt.FileMakeTempFolder(%s, %s)", pos, args[0])
	case "file.delete":
		need(1)
		return fmt.Sprintf("zhexrt.FileDelete(%s, %s)", pos, args[0])
	case "file.delete-tree":
		need(1)
		return fmt.Sprintf("zhexrt.FileDeleteTree(%s, %s)", pos, args[0])
	case "file.move":
		need(2)
		if len(args) == 2 {
			return fmt.Sprintf("zhexrt.FileMove(%s, %s, %s, false)", pos, args[0], args[1])
		}
		return fmt.Sprintf("zhexrt.FileMove(%s, %s, %s, %s)", pos, args[0], args[1], args[2])
	case "file.sync":
		need(1)
		return fmt.Sprintf("zhexrt.FileSync(%s, %s)", pos, args[0])

	// json tree words
	case "json.field":
		need(2)
		return fmt.Sprintf("zhexrt.JsonFieldOption(%s, %s)", args[0], args[1])
	case "json.at":
		need(2)
		return fmt.Sprintf("zhexrt.JsonAt(%s, %s)", args[0], args[1])
	case "json.text", "json.int", "json.bool", "json.list", "json.object":
		need(2)
		name := map[string]string{"json.text": "JsonText", "json.int": "JsonInt", "json.bool": "JsonBool", "json.list": "JsonList", "json.object": "JsonObject"}[x.text]
		return fmt.Sprintf("zhexrt.%s(%s, %s, %s)", name, pos, args[0], args[1])
	case "json.parse":
		need(1)
		return fmt.Sprintf("zhexrt.JsonParse(%s, %s)", pos, args[0])
	case "json.encode":
		need(1)
		if x.jsonSchema == nil {
			return fmt.Sprintf("zhexrt.JsonEncode(%s, %s)", pos, args[0])
		}
		return fmt.Sprintf("zhexrt.JsonEncodeValue(%s, %s, %s)", pos, args[0], e.jsonCodecExpr(x.jsonSchema, false))
	case "json.decode":
		need(2)
		return fmt.Sprintf("zhexrt.JsonDecodeValue(%s, %s, %s, %s)", pos, args[0], args[1], e.jsonCodecExpr(x.jsonSchema, true))
	}
	return ""
}

// sortKeyIsText reports whether sort-by's key function returns String.
func (e *nativeEmitter) sortKeyIsText(x *expression) bool {
	if len(x.args) >= 2 {
		if _, result, ok := functionTypeParts(x.args[1].typ); ok {
			return result == stringType
		}
	}
	return false
}
