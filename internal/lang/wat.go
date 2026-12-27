package lang

import (
	encodingbinary "encoding/binary"
	"fmt"
	"slices"
	"strings"
)

// CompileWat checks the program exactly like CompileModules (checker errors
// return unchanged) and emits the full WebAssembly text: the skin's host
// imports, the runtime preludes, the skin's host layer, program-specific
// types, one wasm function per word, zhex_main for the top-level statements,
// and the exports (internal/wasm/DESIGN.md §1, §7; DESIGN-M3 §1). Constructs
// outside the compiled subset fail with a positioned not-available-in-build
// diagnostic. The skin selects the host layer (browser by default, D4).
func CompileWat(entryPath, entrySource string, resolve func(string) (ModuleSource, bool), skin WatSkin) (wat string, err error) {
	p, cerr := CompileModules(entryPath, entrySource, resolve)
	if cerr != nil {
		return "", cerr
	}
	defer func() {
		if r := recover(); r != nil {
			if d, ok := r.(*diagnostic); ok {
				wat, err = "", annotateSource(d, p.sources)
				return
			}
			panic(r)
		}
	}()
	e := &watEmitter{p: p, skin: skin}
	return e.emit(), nil
}

// watFence rejects an out-of-subset construct with the pinned diagnostic.
// The hint is milestone-neutral so it does not churn per milestone
// (DESIGN-M2 §6).
func watFence(pos position, what string) {
	panic(withHint(errorAt(pos, CodeNotAvailableInBuild, "%s is not available in this build", what),
		"this construct is not compiled by zhex compile yet; run it with zhex run instead"))
}

// watCleanup resets one traversal's $active counter on an early word return,
// mirroring eval's deferred active-- on the returnValue path.
type watCleanup struct{ local, structType string }

// watLoopLabel names one enclosing loop's Wasm targets: break branches to
// exit, continue to cont — a block around the body, so a continue lands on
// the pass tail (the counter increment or condition re-eval) instead of
// skipping it. cont is empty when the loop body contains no continue
// targeting this loop, so no block is emitted. cleanupMark and streamMark
// record the cleanup depths at loop entry so break/continue out of a
// transparent collect-for drains intervening guards before branching.
type watLoopLabel struct {
	exit, cont  string
	cleanupMark int
	streamMark  int
}

// watMaxNewFixed is V8's element cap on array.new_fixed. A literal past it is
// built another way (#412).
const watMaxNewFixed = 10_000

// watBytesSeg is one deduplicated passive data segment holding a const Bytes
// payload or a long string's code points, materialized via array.new_data so
// large constants never exceed V8's array.new_fixed element cap.
type watBytesSeg struct {
	name string
	data []byte
}

// watEmitter walks a checked Program and writes WAT. Statements are
// stack-neutral; a block pushes its tail statement's value (nothing for
// Unit), mirroring eval.block. Locals are discovered during emission and
// declared in the function header afterwards.
type watEmitter struct {
	sharedConsts map[*constDecl]string // constants kept once, for the uses that only read (#545)
	sharedDecls  []string

	p       *Program
	b       strings.Builder
	depth   int
	pos     position
	idCount int
	skin    WatSkin

	words      []*word
	seenWord   map[*word]bool
	records    []*recordType
	byID       map[string]*recordType
	allRecords map[string]*recordType

	// #378: whether the program can read an error's operation or position
	// (only then are call sites stamped), and whether it makes a partial
	// whose failure reports where it is invoked
	readsPlace     bool
	placedPartials bool
	partialThunk   bool // emitting a partial's thunk body

	// #534: the param and field default expressions (recursion roots) and
	// those currently expanding — a default that reaches itself fences like
	// the native target's "recursive word defaults".
	defaultRoots      map[*expression]bool
	expandingDefaults map[*expression]bool

	// per-function state
	locals         []string
	localCount     int
	bindings       map[*binding]string
	temps          map[string]string
	resultLocal    string
	wordInferred   bool
	cleanups       []watCleanup
	loopLabels     []watLoopLabel // enclosing loop targets for break and continue
	streams        []string       // open file.stream handles, closed on early word return
	unitTail       bool           // emitting an inferred Unit word's body, whose tail may be err(...)
	deferFrame     string         // this invocation's defer frame local; "" when no defer (#348)
	flowCursor     string         // flow step's incoming value local; "" for Unit
	flowCursorType valueType      // the cursor value's Zhex type

	thunks       []string      // site-local closure thunk texts, appended after $zhex_main
	thunkNames   []string      // the thunks' function names, for the elem declare
	cloTypes     []string      // signatures of function values the preludes do not hold
	bytesData    []watBytesSeg // deduplicated passive data segments for const Bytes
	bytesDataIdx map[string]string

	inlineTypes    map[string]valueType // canonical inline type -> type
	inlineOrder    []valueType          // deterministic type emission order
	inlineEqTypes  map[string]valueType // inline records and Options needing an equality helper
	inlineEqOrder  []valueType
	inlinePrint    map[string]valueType // inline types needing a print helper
	inlinePrintOrd []valueType
	inlinePrintPos map[string]position

	showTypes map[string]valueType // types needing a value.show helper (#530)
	showOrder []valueType
	showPos   map[string]position
}

// line writes one WAT line at the current depth. text is written verbatim:
// it is never a format, so a "%" in emitted code needs no escaping.
func (e *watEmitter) line(text string) {
	e.b.WriteString(strings.Repeat("  ", e.depth))
	e.b.WriteString(text)
	e.b.WriteByte('\n')
}

// linef is line with a fmt format.
func (e *watEmitter) linef(format string, args ...any) {
	e.line(fmt.Sprintf(format, args...))
}

// ---------------------------------------------------------------- collection

// collect gathers every reachable word and record: entry words in
// declaration order, then module words in first-reference order, walking
// the entry body first so its callees (and their constructors) are enqueued
// before any loop over the growing word list runs (module files have no
// top-level statements, so unreferenced module words are dead and never
// emitted). Entry records are always emitted.
func (e *watEmitter) collect() {
	e.seenWord = map[*word]bool{}
	e.defaultRoots = map[*expression]bool{}
	e.expandingDefaults = map[*expression]bool{}
	e.inlineTypes = map[string]valueType{}
	e.inlineOrder = nil
	e.inlineEqTypes = map[string]valueType{}
	e.inlineEqOrder = nil
	e.inlinePrint = map[string]valueType{}
	e.inlinePrintOrd = nil
	e.inlinePrintPos = map[string]position{}
	e.showTypes = map[string]valueType{}
	e.showOrder = nil
	e.showPos = map[string]position{}
	e.byID = map[string]*recordType{}
	e.allRecords = collectRecords(e.p.modules)
	for _, r := range e.p.records {
		e.allRecords[r.id()] = r
	}
	// The host-predeclared Json tree resolves like a user choice for match
	// and constructor emission; its variant structs are prelude-owned, so it
	// is never added to e.records (DESIGN-M3 §6).
	e.byID[builtinJSON.id()] = builtinJSON
	for _, r := range e.p.records {
		e.addRecord(r)
	}
	for _, w := range e.p.words {
		e.addWord(w)
	}
	e.walkStatements(e.p.body)
	for wi, ri := 0, 0; wi < len(e.words) || ri < len(e.records); {
		if wi < len(e.words) {
			w := e.words[wi]
			wi++
			if typeContainsInlineRecord(w.result) {
				e.addType(w.result)
			}
			for _, param := range w.params {
				if typeContainsInlineRecord(param.typ) {
					e.addType(param.typ)
				}
				if param.defaultExpr != nil {
					e.defaultRoots[param.defaultExpr] = true
					e.walkExpr(param.defaultExpr)
				}
			}
			e.walkStatements(w.body)
		}
		if ri < len(e.records) {
			r := e.records[ri]
			ri++
			for _, f := range r.fields {
				e.addType(f.typ)
				if f.defaultExpr != nil {
					e.defaultRoots[f.defaultExpr] = true
					e.walkExpr(f.defaultExpr)
				}
			}
			for _, v := range r.variants {
				for _, f := range v.fields {
					e.addType(f.typ)
				}
			}
		}
	}
}

func (e *watEmitter) addType(t valueType) {
	if fields, ok := inlineRecordFields(t); ok {
		if e.inlineTypes == nil {
			e.inlineTypes = map[string]valueType{}
		}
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
	if r := e.allRecords[string(t)]; r != nil {
		e.addRecord(r)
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
		if r := e.allRecords[base]; r != nil {
			e.addRecord(r)
		}
		for _, arg := range args {
			e.addType(arg)
		}
	}
}

func (e *watEmitter) addWord(w *word) {
	if w == nil || e.seenWord[w] {
		return
	}
	e.seenWord[w] = true
	e.words = append(e.words, w)
}

func (e *watEmitter) addRecord(r *recordType) {
	if r == nil || r.builtin || r == builtinOption || e.byID[r.id()] != nil {
		return
	}
	if r.typeParam != "" {
		watFence(r.pos, "generic choice "+r.id())
	}
	e.byID[r.id()] = r
	e.records = append(e.records, r)
}

func (e *watEmitter) walkStatements(list []*statement) {
	for _, s := range list {
		if s.kind == "let-pattern" {
			for i := range s.pattern {
				if s.pattern[i].binding != nil && typeContainsInlineRecord(s.pattern[i].binding.typ) {
					e.addType(s.pattern[i].binding.typ)
				}
			}
		}
		e.walkExpr(s.expr)
		e.walkExpr(s.end)
		e.walkExpr(s.step)
		e.walkStatements(s.body)
		e.walkStatements(s.otherwise)
		for _, step := range s.steps {
			e.walkExpr(step)
		}
	}
}

func (e *watEmitter) walkExpr(x *expression) {
	if x == nil {
		return
	}
	e.noteErrorUse(x)
	e.addWord(x.word)
	e.addRecord(x.record)
	if typeContainsInlineRecord(x.typ) {
		e.addType(x.typ)
	}
	if x.constDecl != nil {
		e.addType(x.constDecl.typ)
		constValueWords(x.constDecl.val, e.walkExpr)
	}
	if x.kind == "binary" && (x.text == "==" || x.text == "!=") && hasEqualityHelper(x.left.typ) {
		e.addType(x.left.typ)
		e.markEqType(x.left.typ)
	}
	if x.kind == "call" && x.text == "value.show" && len(x.args) > 0 {
		e.markShowType(x.args[0].typ, x.pos)
	}
	if x.kind == "call" && x.text == "print" {
		typ := x.inputType
		if len(x.args) > 0 && isInlineRecordType(x.args[0].typ) {
			typ = x.args[0].typ
		}
		if isInlineRecordType(typ) {
			e.markInlinePrintType(typ, x.pos)
		}
	}
	e.walkExpr(x.left)
	e.walkExpr(x.right)
	for _, a := range x.args {
		e.walkExpr(a)
	}
	for i := range x.arms {
		e.walkStatements(x.arms[i].body)
	}
	e.walkStatements(x.handler)
	if x.statement != nil {
		e.walkStatements([]*statement{x.statement})
	}
	e.walkCollectEntries(x.entries)
}

func (e *watEmitter) walkCollectEntries(entries []*collectEntry) {
	for _, entry := range entries {
		e.walkExpr(entry.expr)
		e.walkExpr(entry.rangeEnd)
		e.walkExpr(entry.rangeStep)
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

// ------------------------------------------------------------------- module

func (e *watEmitter) emit() string {
	e.collect()
	var out strings.Builder
	// Imports precede every definition (wasm-tools rule); the prelude trio is
	// byte-identical for both skins with the browser-seam defs stripped, and
	// only the host layer differs (DESIGN-M3 §1, watnames_m3's emit recipe).
	out.WriteString(watHostImports(e.skin))
	out.WriteString(watStripSeamDefs(watPrelude + watPreludeM2 + watPreludeM3 + watPreludeM4 + watPreludeDefer + watPreludeM7 + watPreludeM8 + watPreludeShow))
	out.WriteString(watHostFuncs(e.skin))
	out.WriteString("\n;; program types\n")
	e.emitProgramTypesTopo(&out)
	if len(e.showOrder) > 0 {
		out.WriteString("\n;; value.show helpers\n")
		e.emitShowHelpers(&out)
	}
	if len(e.inlineEqOrder) > 0 || len(e.inlinePrintOrd) > 0 {
		out.WriteString("\n;; equality and inline record print helpers\n")
		for _, t := range e.inlineEqOrder {
			e.emitEqHelper(&out, t)
		}
		for _, t := range e.inlinePrintOrd {
			e.emitInlinePrintHelper(&out, t)
		}
	}
	out.WriteString("\n;; words\n")
	for _, w := range e.words {
		out.WriteString(e.wordFunction(w))
	}
	out.WriteString(e.mainFunction())
	if len(e.thunks) > 0 {
		out.WriteString("\n;; closure thunks\n")
		for _, t := range e.thunks {
			out.WriteString(t)
		}
		fmt.Fprintf(&out, "(elem declare func %s)\n", strings.Join(e.thunkNames, " "))
	}
	e.emitCloTypes(&out)
	if len(e.sharedDecls) > 0 {
		out.WriteString("\n;; constants that are only read\n" + strings.Join(e.sharedDecls, "\n") + "\n")
	}
	if len(e.bytesData) > 0 {
		out.WriteString("\n;; const bytes data\n")
		for _, seg := range e.bytesData {
			fmt.Fprintf(&out, "(data %s %s)\n", seg.name, watQuoteBytes(seg.data))
		}
	}
	out.WriteString(`
	(export "memory" (memory $zhex_mem))
(export "zhex_main" (func $zhex_main))
(export "zhex_last_error" (func $zhex_last_error))
`)
	return out.String()
}

// emitProgramTypesTopo emits nominal records and inline named record types in
// dependency order (field types before the structs that store them), which
// WasmGC type declarations require.
func (e *watEmitter) emitProgramTypesTopo(out *strings.Builder) {
	type node struct {
		kind   string // "record" or "inline"
		record *recordType
		inline valueType
	}
	nodes := map[string]node{}
	var roots []string
	for _, r := range e.records {
		key := "r:" + r.id()
		nodes[key] = node{kind: "record", record: r}
		roots = append(roots, key)
	}
	for _, t := range e.inlineOrder {
		key := "i:" + string(t)
		nodes[key] = node{kind: "inline", inline: t}
		roots = append(roots, key)
	}
	direct := func(t valueType) (string, bool) {
		if isInlineRecordType(t) {
			return "i:" + string(t), true
		}
		if r := e.byID[string(t)]; r != nil && !r.choice && !r.builtin {
			return "r:" + r.id(), true
		}
		return "", false
	}
	deps := func(key string) []string {
		n := nodes[key]
		var fields []parameter
		if n.kind == "record" {
			fields = append(fields, n.record.fields...)
			for _, v := range n.record.variants {
				fields = append(fields, v.fields...)
			}
		} else {
			fields, _ = inlineRecordFields(n.inline)
		}
		var out []string
		for _, field := range fields {
			if dep, ok := direct(field.typ); ok {
				if _, exists := nodes[dep]; exists {
					out = append(out, dep)
				}
			}
		}
		return out
	}
	state := map[string]int{} // 1 visiting, 2 done
	var visit func(key string)
	visit = func(key string) {
		if state[key] != 0 {
			return
		}
		state[key] = 1
		for _, dep := range deps(key) {
			visit(dep)
		}
		state[key] = 2
		n := nodes[key]
		if n.kind == "record" {
			e.emitRecordType(out, n.record)
		} else {
			e.emitInlineType(out, n.inline)
		}
	}
	for _, root := range roots {
		visit(root)
	}
}

func (e *watEmitter) emitRecordType(out *strings.Builder, r *recordType) {
	e.pos = r.pos
	if r.choice {
		for i := range r.variants {
			v := &r.variants[i]
			fmt.Fprintf(out, "(type %s (struct", watVariantName(r, i))
			// WasmGC declared types are structural: same-shape siblings
			// canonicalize together and ref.test cannot tell them apart, so
			// variant i is padded with i leading i64 fields plus an i32
			// discriminant — a later variant differs at position i by
			// construction.
			for d := 0; d < i; d++ {
				fmt.Fprintf(out, " (field $d%d i64)", d)
			}
			fmt.Fprintf(out, " (field $v i32)")
			for j, f := range v.fields {
				fmt.Fprintf(out, " (field $f%d %s)", j, e.watLocalType(f.typ))
			}
			out.WriteString("))\n")
		}
		return
	}
	fmt.Fprintf(out, "(type %s (struct", watRecordName(r))
	for i, f := range r.fields {
		fmt.Fprintf(out, " (field $f%d %s)", i, e.watLocalType(f.typ))
	}
	out.WriteString("))\n")
}

// ------------------------------------------------------- inline records

func watInlineName(t valueType) string {
	return "$zt_inline_" + watTypeKey(string(t))
}

// hasEqualityHelper reports the types == compares through a generated
// function: inline named records, Options, Json, lists, arrays, sets, maps,
// and named records and choices.
func hasEqualityHelper(t valueType) bool {
	switch t {
	case intType, boolType, stringType, bytesType, unitType, neverType, errorType,
		dateType, timeType, durationType, instantType, timezoneType, zonedType,
		bufferType, fileType, lockType, procType,
		netListenerType, netRequestType, netResponseType, netResponseWriterType, netStreamType:
		return false
	case jsonType:
		return true
	}
	if isInlineRecordType(t) {
		return true
	}
	if _, ok := optionInner(t); ok {
		return true
	}
	if kind, _, ok := collectionInner(t); ok && (kind == "List" || kind == "Array") {
		return true
	}
	if _, ok := setTypes(t); ok {
		return true
	}
	if _, _, ok := mapTypes(t); ok {
		return true
	}
	if _, _, ok := functionTypeParts(t); ok {
		return false
	}
	if isResult(t) {
		return false
	}
	// A named record or choice: the checker refuses == on everything else
	// that reaches here.
	return true
}

func watEqName(t valueType) string {
	if isInlineRecordType(t) {
		return "$zf_inline_eq_" + watTypeKey(string(t))
	}
	if _, ok := optionInner(t); ok {
		return "$zf_option_eq_" + watTypeKey(string(t))
	}
	return "$zf_eq_" + watTypeKey(string(t))
}

func watInlinePrintName(t valueType) string {
	return "$zf_inline_print_" + watTypeKey(string(t))
}

func (e *watEmitter) markEqType(t valueType) {
	if !hasEqualityHelper(t) {
		return
	}
	if _, seen := e.inlineEqTypes[string(t)]; seen {
		return
	}
	e.inlineEqTypes[string(t)] = t
	e.inlineEqOrder = append(e.inlineEqOrder, t)
	if inner, ok := optionInner(t); ok {
		e.markEqType(inner)
		return
	}
	if kind, inner, ok := collectionInner(t); ok && (kind == "List" || kind == "Array") {
		e.markEqType(inner)
		return
	}
	if _, ok := setTypes(t); ok {
		return
	}
	if _, val, ok := mapTypes(t); ok {
		e.markEqType(val)
		return
	}
	if isInlineRecordType(t) {
		fields, _ := inlineRecordFields(t)
		for _, field := range fields {
			e.markEqType(field.typ)
		}
		return
	}
	if t == jsonType {
		for _, variant := range builtinJSON.variants {
			for _, field := range variant.fields {
				e.markEqType(field.typ)
			}
		}
		return
	}
	if r := e.byID[string(t)]; r != nil {
		for _, field := range r.fields {
			e.markEqType(field.typ)
		}
		for _, variant := range r.variants {
			for _, field := range variant.fields {
				e.markEqType(field.typ)
			}
		}
	}
}

func (e *watEmitter) markInlinePrintType(t valueType, pos position) {
	if !isInlineRecordType(t) {
		return
	}
	e.addType(t)
	if _, seen := e.inlinePrint[string(t)]; seen {
		return
	}
	e.inlinePrint[string(t)] = t
	e.inlinePrintOrd = append(e.inlinePrintOrd, t)
	e.inlinePrintPos[string(t)] = pos
	fields, _ := inlineRecordFields(t)
	for _, field := range fields {
		if isInlineRecordType(field.typ) {
			e.markInlinePrintType(field.typ, pos)
		}
	}
}

func (e *watEmitter) emitInlineType(out *strings.Builder, t valueType) {
	fields, _ := inlineRecordFields(t)
	fmt.Fprintf(out, "(type %s (struct", watInlineName(t))
	for i, field := range fields {
		fieldType := "(ref null eq)"
		if field.typ != unitType {
			fieldType = e.watLocalType(field.typ)
		}
		fmt.Fprintf(out, " (field $f%d %s)", i, fieldType)
	}
	out.WriteString("))\n")
}

// watEqExpr compares two values of an equality-capable type, each in its
// storage form (a local or a field read).
func (e *watEmitter) watEqExpr(t valueType, a, b string) string {
	switch t {
	case intType:
		return "(i64.eq " + a + " " + b + ")"
	case boolType:
		return "(i32.eq " + a + " " + b + ")"
	case stringType:
		return "(call " + watStrEq + " (ref.as_non_null " + a + ") (ref.as_non_null " + b + "))"
	case bytesType:
		return "(call " + watBytesEq + " (ref.as_non_null " + a + ") (ref.as_non_null " + b + "))"
	}
	if isInlineRecordType(t) {
		return "(call " + watEqName(t) + " (ref.as_non_null " + a + ") (ref.as_non_null " + b + "))"
	}
	if hasEqualityHelper(t) {
		return "(call " + watEqName(t) + " " + a + " " + b + ")"
	}
	watFence(e.pos, "equality on "+string(t))
	return ""
}

// watCastEqRef narrows an eq reference read from a collection or payload to
// the value's concrete storage type when it has one (choices and Options stay
// eq references).
func (e *watEmitter) watCastEqRef(t valueType, expr string) string {
	if target := e.refTarget(t); target != "" {
		return "(ref.cast " + target + " " + expr + ")"
	}
	return expr
}

// watElemEqExpr compares two collection elements of type t in their storage
// form: unboxed i64 or i32, or eq references narrowed to t.
func (e *watEmitter) watElemEqExpr(t valueType, a, b string) string {
	switch watSpecOf(t) {
	case watSpecI64:
		return "(i64.eq " + a + " " + b + ")"
	case watSpecI32:
		return "(i32.eq " + a + " " + b + ")"
	}
	return e.watEqExpr(t, e.watCastEqRef(t, a), e.watCastEqRef(t, b))
}

func foldAnd(parts []string) string {
	if len(parts) == 0 {
		return "(i32.const 1)"
	}
	expr := parts[0]
	for _, part := range parts[1:] {
		expr = "(i32.and " + expr + " " + part + ")"
	}
	return expr
}

func (e *watEmitter) watRecordEqExpr(t valueType) string {
	fields, _ := inlineRecordFields(t)
	name := watInlineName(t)
	var parts []string
	for i, field := range fields {
		get := func(side string) string {
			return fmt.Sprintf("(struct.get %s $f%d (local.get %s))", name, i, side)
		}
		parts = append(parts, e.watEqExpr(field.typ, get("$a"), get("$b")))
	}
	return foldAnd(parts)
}

// emitEqHelper writes the == function of one equality-capable type: inline
// records and Options through their own layouts, and Json, collections,
// maps, sets, named records, and choices through the structural helpers.
func (e *watEmitter) emitEqHelper(out *strings.Builder, t valueType) {
	if inner, option := optionInner(t); option {
		some := watSomeType(watSpecOf(inner))
		get := func(side string) string {
			value := "(struct.get " + some + " $value (ref.cast (ref " + some + ") (local.get " + side + ")))"
			if target := e.refTarget(inner); watSpecOf(inner) == watSpecRef && target != "" {
				value = "(ref.cast " + target + " " + value + ")"
			}
			return value
		}
		fmt.Fprintf(out, `(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)
  (if (result i32) (ref.test (ref %s) (local.get $a))
    (then (ref.test (ref %s) (local.get $b)))
    (else
      (if (result i32) (ref.test (ref %s) (local.get $b))
        (then (i32.const 0))
        (else %s)))))
`, watEqName(t), watTypeNone, watTypeNone, watTypeNone, e.watEqExpr(inner, get("$a"), get("$b")))
		return
	}
	if isInlineRecordType(t) {
		name := watInlineName(t)
		fmt.Fprintf(out, "(func %s (param $a (ref %s)) (param $b (ref %s)) (result i32)\n  %s)\n",
			watEqName(t), name, name, e.watRecordEqExpr(t))
		return
	}
	if kind, inner, ok := collectionInner(t); ok && (kind == "List" || kind == "Array") {
		e.emitSequenceEqHelper(out, t, kind, inner)
		return
	}
	if elem, ok := setTypes(t); ok {
		e.emitMapEqHelper(out, t, elem, "", true)
		return
	}
	if key, val, ok := mapTypes(t); ok {
		e.emitMapEqHelper(out, t, key, val, false)
		return
	}
	if r := e.byID[string(t)]; r != nil {
		if r.choice {
			e.emitChoiceEqHelper(out, t, r)
		} else {
			e.emitNamedRecordEqHelper(out, t, r)
		}
		return
	}
	watFence(e.pos, "equality helper for "+string(t))
}

func (e *watEmitter) emitNamedRecordEqHelper(out *strings.Builder, t valueType, r *recordType) {
	name := watRecordName(r)
	var parts []string
	for i, field := range r.fields {
		get := func(side string) string {
			return fmt.Sprintf("(struct.get %s $f%d (local.get %s))", name, i, side)
		}
		parts = append(parts, e.watEqExpr(field.typ, get("$ra"), get("$rb")))
	}
	fmt.Fprintf(out, `(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)
  (local $ra (ref %s)) (local $rb (ref %s))
  (local.set $ra (ref.cast (ref %s) (local.get $a)))
  (local.set $rb (ref.cast (ref %s) (local.get $b)))
  %s)
`, watEqName(t), name, name, name, name, foldAnd(parts))
}

func (e *watEmitter) emitChoiceEqHelper(out *strings.Builder, t valueType, r *recordType) {
	var chain string
	for i := len(r.variants) - 1; i >= 0; i-- {
		variant := &r.variants[i]
		vname := watVariantName(r, i)
		var parts []string
		for j, field := range variant.fields {
			get := func(side string) string {
				return fmt.Sprintf("(struct.get %s $f%d (ref.cast (ref %s) (local.get %s)))", vname, j, vname, side)
			}
			parts = append(parts, e.watEqExpr(field.typ, get("$a"), get("$b")))
		}
		fieldsExpr := foldAnd(parts)
		thenB := fmt.Sprintf("(if (result i32) (ref.test (ref %s) (local.get $b))\n        (then %s)\n        (else (i32.const 0)))", vname, fieldsExpr)
		if chain == "" {
			chain = fmt.Sprintf("(if (result i32) (ref.test (ref %s) (local.get $a))\n      (then %s)\n      (else (i32.const 0)))", vname, thenB)
		} else {
			chain = fmt.Sprintf("(if (result i32) (ref.test (ref %s) (local.get $a))\n      (then %s)\n      (else %s))", vname, thenB, chain)
		}
	}
	fmt.Fprintf(out, "(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)\n  %s)\n", watEqName(t), chain)
}

func (e *watEmitter) emitSequenceEqHelper(out *strings.Builder, t valueType, kind string, inner valueType) {
	spec := watSpecOf(inner)
	seqType := watListType(spec)
	if kind == "Array" {
		seqType = watArrayType(spec)
	}
	arrType := "$zhex_arr_" + string(spec)
	elem := func(side string) string {
		return "(array.get " + arrType + " (ref.as_non_null (local.get " + side + ")) (local.get $i))"
	}
	elemCmp := e.watElemEqExpr(inner, elem("$ia"), elem("$ib"))
	var b strings.Builder
	fmt.Fprintf(&b, "(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)\n", watEqName(t))
	fmt.Fprintf(&b, "  (local $qa (ref %s)) (local $qb (ref %s))\n", seqType, seqType)
	fmt.Fprintf(&b, "  (local $ia (ref null %s)) (local $ib (ref null %s))\n", arrType, arrType)
	if kind == "Array" {
		b.WriteString("  (local $sa (ref $zhex_arr_i64)) (local $sb (ref $zhex_arr_i64))\n")
	}
	b.WriteString("  (local $n i32) (local $i i32)\n")
	fmt.Fprintf(&b, "  (local.set $qa (ref.cast (ref %s) (local.get $a)))\n", seqType)
	fmt.Fprintf(&b, "  (local.set $qb (ref.cast (ref %s) (local.get $b)))\n", seqType)
	if kind == "Array" {
		// The shape array must match dimension by dimension before values.
		fmt.Fprintf(&b, "  (local.set $sa (struct.get %s $shape (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $sb (struct.get %s $shape (local.get $qb)))\n", seqType)
		b.WriteString("  (if (i32.ne (array.len (local.get $sa)) (array.len (local.get $sb)))\n    (then (return (i32.const 0))))\n")
		b.WriteString("  (local.set $n (array.len (local.get $sa)))\n")
		b.WriteString("  (block $shape-done\n    (loop $shape\n      (br_if $shape-done (i32.ge_u (local.get $i) (local.get $n)))\n")
		b.WriteString("      (if (i64.ne (array.get $zhex_arr_i64 (local.get $sa) (local.get $i)) (array.get $zhex_arr_i64 (local.get $sb) (local.get $i)))\n        (then (return (i32.const 0))))\n")
		b.WriteString("      (local.set $i (i32.add (local.get $i) (i32.const 1)))\n      (br $shape)))\n")
		b.WriteString("  (local.set $i (i32.const 0))\n")
		fmt.Fprintf(&b, "  (local.set $ia (struct.get %s $items (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $ib (struct.get %s $items (local.get $qb)))\n", seqType)
		b.WriteString("  (if (i32.ne (array.len (ref.as_non_null (local.get $ia))) (array.len (ref.as_non_null (local.get $ib))))\n    (then (return (i32.const 0))))\n")
		b.WriteString("  (local.set $n (array.len (ref.as_non_null (local.get $ia))))\n")
	} else {
		fmt.Fprintf(&b, "  (local.set $n (struct.get %s $len (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (if (i32.ne (local.get $n) (struct.get %s $len (local.get $qb)))\n    (then (return (i32.const 0))))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $ia (struct.get %s $items (local.get $qa)))\n", seqType)
		fmt.Fprintf(&b, "  (local.set $ib (struct.get %s $items (local.get $qb)))\n", seqType)
	}
	b.WriteString("  (local.set $i (i32.const 0))\n")
	fmt.Fprintf(&b, "  (block $done\n    (loop $each\n      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))\n      (if (i32.eqz %s)\n        (then (return (i32.const 0))))\n", elemCmp)
	b.WriteString("      (local.set $i (i32.add (local.get $i) (i32.const 1)))\n      (br $each)))\n  (i32.const 1))\n")
	out.WriteString(b.String())
}

func (e *watEmitter) emitMapEqHelper(out *strings.Builder, t valueType, key, val valueType, isSet bool) {
	keySpec := mapKeySpec(key)
	valSpec := watSpecRef
	if !isSet {
		valSpec = watSpecOf(val)
	}
	mapType := watMapType(keySpec, valSpec)
	keyArr := "$zhex_arr_" + string(keySpec)
	valArr := "$zhex_arr_" + string(valSpec)
	contains := "$zhex_map_contains_" + string(keySpec) + "_" + string(valSpec)
	lookup := "$zhex_map_lookup_" + string(keySpec) + "_" + string(valSpec)
	keyRead := "(array.get " + keyArr + " (ref.as_non_null (local.get $keys)) (local.get $i))"
	var b strings.Builder
	fmt.Fprintf(&b, "(func %s (param $a (ref null eq)) (param $b (ref null eq)) (result i32)\n", watEqName(t))
	fmt.Fprintf(&b, "  (local $ma (ref %s)) (local $mb (ref %s))\n", mapType, mapType)
	fmt.Fprintf(&b, "  (local $keys (ref null %s)) (local $vals (ref null %s))\n", keyArr, valArr)
	b.WriteString("  (local $n i32) (local $i i32)\n")
	fmt.Fprintf(&b, "  (local.set $ma (ref.cast (ref %s) (local.get $a)))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $mb (ref.cast (ref %s) (local.get $b)))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $n (struct.get %s $len (local.get $ma)))\n", mapType)
	fmt.Fprintf(&b, "  (if (i32.ne (local.get $n) (struct.get %s $len (local.get $mb)))\n    (then (return (i32.const 0))))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $keys (struct.get %s $keys (local.get $ma)))\n", mapType)
	fmt.Fprintf(&b, "  (local.set $vals (struct.get %s $vals (local.get $ma)))\n", mapType)
	b.WriteString("  (local.set $i (i32.const 0))\n")
	b.WriteString("  (block $done\n    (loop $each\n      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))\n")
	fmt.Fprintf(&b, "      (if (i32.eqz (call %s (local.get $mb) %s))\n        (then (return (i32.const 0))))\n", contains, keyRead)
	if !isSet {
		aval := "(array.get " + valArr + " (ref.as_non_null (local.get $vals)) (local.get $i))"
		bval := "(struct.get $zhex_some_" + string(valSpec) + " $value (ref.cast (ref $zhex_some_" + string(valSpec) + ") (call " + lookup + " (local.get $mb) " + keyRead + ")))"
		var cmp string
		switch valSpec {
		case watSpecI64:
			cmp = "(i64.eq " + aval + " " + bval + ")"
		case watSpecI32:
			cmp = "(i32.eq " + aval + " " + bval + ")"
		default:
			cmp = e.watEqExpr(val, e.watCastEqRef(val, aval), e.watCastEqRef(val, bval))
		}
		fmt.Fprintf(&b, "      (if (i32.eqz %s)\n        (then (return (i32.const 0))))\n", cmp)
	}
	b.WriteString("      (local.set $i (i32.add (local.get $i) (i32.const 1)))\n      (br $each)))\n  (i32.const 1))\n")
	out.WriteString(b.String())
}

func watStringExpr(text string) string {
	runes := []rune(text)
	parts := make([]string, len(runes))
	for i, r := range runes {
		parts[i] = fmt.Sprintf("(i32.const %d)", r)
	}
	if len(parts) == 0 {
		return "(array.new_default " + watTypeString + " (i32.const 0))"
	}
	return fmt.Sprintf("(array.new_fixed %s %d %s)", watTypeString, len(runes), strings.Join(parts, " "))
}

func (e *watEmitter) watInlineFieldPrintExpr(access string, typ valueType, pos position) string {
	if isInlineRecordType(typ) {
		return "(call " + watInlinePrintName(typ) + " (ref.as_non_null " + access + "))"
	}
	switch typ {
	case intType:
		return "(call " + watIntToString + " " + access + ")"
	case boolType:
		return "(if (result (ref " + watTypeString + ")) " + access + " (then " + watStringExpr("true") + ") (else " + watStringExpr("false") + "))"
	case stringType:
		return "(call $zhex_quote (ref.as_non_null " + access + "))"
	case bytesType:
		return "(call " + watBytesSummary + " (ref.as_non_null " + access + "))"
	}
	watFence(pos, "print of "+string(typ))
	return ""
}

func (e *watEmitter) watInlinePrintExpr(t valueType, v string) string {
	fields, _ := inlineRecordFields(t)
	name := watInlineName(t)
	pos := e.inlinePrintPos[string(t)]
	parts := []string{watStringExpr("(")}
	for i, field := range fields {
		parts = append(parts, watStringExpr(field.name+": "))
		access := fmt.Sprintf("(struct.get %s $f%d %s)", name, i, v)
		parts = append(parts, e.watInlineFieldPrintExpr(access, field.typ, pos))
		if i < len(fields)-1 {
			parts = append(parts, watStringExpr(", "))
		}
	}
	parts = append(parts, watStringExpr(")"))
	expr := parts[0]
	for _, part := range parts[1:] {
		expr = "(call " + watStrConcat + " " + expr + " " + part + ")"
	}
	return expr
}

func (e *watEmitter) emitInlinePrintHelper(out *strings.Builder, t valueType) {
	name := watInlineName(t)
	fmt.Fprintf(out, "(func %s (param $v (ref %s)) (result (ref %s))\n  %s)\n",
		watInlinePrintName(t), name, watTypeString, e.watInlinePrintExpr(t, "(local.get $v)"))
}

// ---------------------------------------------------------------- functions

func (e *watEmitter) resetFunc(resultType string, inferred bool) {
	e.b.Reset()
	e.locals, e.localCount, e.bindings, e.temps = nil, 0, map[*binding]string{}, map[string]string{}
	e.resultLocal, e.wordInferred, e.cleanups, e.streams = "", inferred, nil, nil
	e.flowCursor, e.flowCursorType = "", unitType
	e.deferFrame = ""
	if resultType != "" {
		e.resultLocal = "$r"
		e.locals = append(e.locals, "$r "+nullableRef(resultType))
	}
}

func (e *watEmitter) funcText(name string, params []string, result string) string {
	head := "(func " + name
	for _, p := range params {
		head += " " + p
	}
	if result != "" {
		head += " (result " + result + ")"
	}
	var h strings.Builder
	h.WriteString(head + "\n")
	for _, l := range e.locals {
		h.WriteString("  (local " + l + ")\n")
	}
	h.WriteString(e.b.String())
	h.WriteString(")\n")
	return h.String()
}

// wordResult is the word's wasm result type; "" means no result.
func (e *watEmitter) wordResult(w *word) string {
	if w.inferred {
		return "(ref " + watTypeResult + ")"
	}
	if w.result == unitType {
		return ""
	}
	return e.watValueType(w.result)
}

func (e *watEmitter) wordFunction(w *word) string {
	e.pos = w.pos
	result := e.wordResult(w)
	e.resetFunc(result, w.inferred)
	var params []string
	for i, p := range w.params {
		name := fmt.Sprintf("$p%d_%s", i, watMangle(p.name))
		if p.typ == unitType {
			params = append(params, fmt.Sprintf("(param %s i32)", name))
			continue
		}
		e.bindings[p.binding] = name
		params = append(params, fmt.Sprintf("(param %s %s)", name, e.watLocalType(p.typ)))
	}
	e.line("call " + watEnter)
	if w.hasDefer {
		// Lazy: the frame local stays null until the first executed defer.
		e.deferFrame = "$defers"
		e.locals = append(e.locals, e.deferFrame+" "+nullableRef("(ref "+watTypeDeferFrame+")"))
	}
	e.line("block $zhex_ret")
	e.depth++
	e.emitTail(w.body, w)
	e.emitDefers()
	e.depth--
	e.line("end")
	e.line("call " + watLeave)
	if result != "" {
		e.line("local.get $r")
		if w.inferred {
			e.line("ref.as_non_null")
		} else {
			e.assertNonNull(w.result)
		}
	}
	return e.funcText(watWordName(w), params, result)
}

// emitTail emits the body block and stores its tail value into $r, wrapping
// a plain success value once for an inferred Result word (eval.call's
// `result.result == nil` wrap, made static: a tail whose type is already a
// Result — ok/err constructor or propagating try — passes through unwrapped).
// A Unit word reads nothing, so every line of its body is ordinary (#226):
// the tail emits for effect, whatever type it ends with. An inferred Unit
// word returns its Result still, so it wraps a Unit success (#276).
func (e *watEmitter) emitTail(body []*statement, w *word) {
	if wordReturnsUnit(w) {
		e.unitTail = e.resultLocal != ""
		e.blockNeutral(body)
		e.unitTail = false
		if e.resultLocal != "" {
			// A tail err(...) has already stored the word's result.
			e.line("local.get $r")
			e.line("ref.is_null")
			e.line("if")
			e.depth++
			e.wrapSuccess(unitType)
			e.line("local.set $r")
			e.depth--
			e.line("end")
		}
		return
	}
	tail := e.blockValueType(body)
	e.blockValue(body)
	if e.resultLocal == "" || tail == neverType {
		return
	}
	if e.wordInferred && !isResult(tail) {
		e.wrapSuccess(tail)
	}
	e.line("local.set $r")
}

func (e *watEmitter) mainFunction() string {
	e.pos = position{}
	e.resetFunc("", false)
	e.line("call " + watEnvInit) // seed the module-side env first (DESIGN-M3 §7)
	if statementsHaveDefer(e.p.body) {
		// Lazy: the frame local stays null until the first executed defer.
		e.deferFrame = "$defers"
		e.locals = append(e.locals, e.deferFrame+" "+nullableRef("(ref "+watTypeDeferFrame+")"))
	}
	e.line("block $zhex_ret")
	e.depth++
	for _, s := range e.p.body {
		e.statementNeutral(s)
	}
	// The reserved entry word (#134): an empty entry body calls main, and a
	// Result return unwraps like a top-level try (fail below; resultLocal "").
	if w := entryMainWord(e.p); w != nil {
		e.pos = w.pos
		e.line("call " + watWordName(w))
		if inner, fallible := resultInner(w.result); fallible {
			res := e.temp("res", "(ref null "+watTypeResult+")")
			e.line("local.set " + res)
			e.emitResultUnwrap(res, inner)
			if !isUnitValue(inner) {
				e.line("drop")
			}
		} else if w.result != unitType {
			e.line("drop")
		}
	}
	e.emitDefers() // top-level defers run at script exit, after main and statements
	e.depth--
	e.line("end")
	return e.funcText("$zhex_main", nil, "")
}

// ------------------------------------------------------------------ locals

// local returns the binding's wasm local; Unit bindings have none ("").
func (e *watEmitter) local(b *binding) string {
	if name, ok := e.bindings[b]; ok {
		return name
	}
	name := ""
	if b.typ != unitType && b.typ != neverType {
		e.localCount++
		name = fmt.Sprintf("$l%d_%s", e.localCount, watMangle(b.name))
		e.locals = append(e.locals, name+" "+e.watLocalType(b.typ))
	}
	e.bindings[b] = name
	return name
}

// temp returns a function-local temporary keyed by purpose; the same key
// always reuses one local, so keys must be unique per purpose.
func (e *watEmitter) temp(key, typ string) string {
	if name, ok := e.temps[key]; ok {
		return name
	}
	name := "$t_" + key
	e.temps[key] = name
	e.locals = append(e.locals, name+" "+typ)
	return name
}

// ------------------------------------------------------------ value types

// watValueType is the WAT type of a Zhex type in params, locals, and block
// results (DESIGN.md §2). Unit has no WAT type; callers treat it specially.
func (e *watEmitter) watValueType(t valueType) string {
	switch t {
	case intType:
		return "i64"
	case boolType:
		return "i32"
	case stringType:
		return "(ref " + watTypeString + ")"
	case bytesType:
		return "(ref " + watTypeBytes + ")"
	case durationType:
		return "i64" // unboxed nanoseconds, Int's repr (DESIGN-M3 §5)
	case bufferType:
		return "(ref " + watTypeBuffer + ")"
	case fileType:
		return "(ref " + watTypeFile + ")"
	case lockType:
		// Never constructed in this build: file.lock fences before any Lock
		// value exists, so the Lock repr shares the File ref struct type and
		// a source that merely annotates Lock still validates.
		return "(ref " + watTypeFile + ")"
	case netListenerType, netRequestType, netResponseWriterType:
		// Never constructed in this build: every net.* word (#341) fences
		// before any of these values exists, so the reprs share the File
		// ref struct type and a source that merely annotates them validates.
		return "(ref " + watTypeFile + ")"
	case procType:
		// Never constructed in this build: the proc words fence before any
		// Proc value exists, so the Proc repr shares the File ref struct
		// type and a source that merely annotates Proc still validates.
		return "(ref " + watTypeFile + ")"
	case errorType:
		// Errors are the caught Result payload, an opaque eq reference in
		// this build (DESIGN-M2 §2d); nothing compiles can read one yet.
		return "(ref null eq)"
	}
	if isResult(t) {
		return "(ref " + watTypeResult + ")"
	}
	if isInlineRecordType(t) {
		return "(ref " + watInlineName(t) + ")"
	}
	if kind, inner, ok := collectionInner(t); ok {
		if kind == "List" {
			return "(ref " + watListType(watSpecOf(inner)) + ")"
		}
		return "(ref " + watArrayType(watSpecOf(inner)) + ")"
	}
	if base, args, applied := typeApplication(t); applied {
		if base == "@function" {
			return "(ref null " + watTypeClosure + ")" // uniform closure repr (§4a)
		}
		if base == "Option" {
			return "(ref null eq)" // Some_X and None share no named supertype
		}
		if base == "Map" && len(args) == 2 {
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecOf(args[1])) + ")"
		}
		if base == "Set" && len(args) == 1 {
			// The degenerate map: the key machinery, no payload (null eq).
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecRef) + ")"
		}
		watFence(e.pos, "generic type "+base)
	}
	if r := e.byID[string(t)]; r != nil {
		if r.choice {
			return "(ref null eq)" // struct-per-variant, so the value is the supertype
		}
		return "(ref " + watRecordName(r) + ")"
	}
	watFence(e.pos, string(t))
	return ""
}

// watSpecOf is the element specialization of a collection or Option payload:
// i64 for Int and Duration (unboxed i64 ns), i32 for Bool, ref for everything
// else including Unit.
func watSpecOf(t valueType) watSpec {
	switch t {
	case intType, durationType:
		return watSpecI64
	case boolType:
		return watSpecI32
	}
	return watSpecRef
}

// nullableRef widens a concrete ref type to its nullable storage form; i64,
// i32, and already-nullable types pass through. Every local, param, record
// field, and temp uses the nullable form: V8 rejects non-defaultable locals
// read after a block end even when set on every path, so no local is ever
// non-defaultable. Values are never actually null — the checker guarantees
// a binding is defined before every read.
func nullableRef(typ string) string {
	if strings.HasPrefix(typ, "(ref null ") {
		return typ
	}
	return strings.Replace(typ, "(ref ", "(ref null ", 1)
}

// watLocalType is a value type's storage form (locals, params, fields).
func (e *watEmitter) watLocalType(t valueType) string {
	return nullableRef(e.watValueType(t))
}

// assertNonNull follows a local.get of concrete ref type t with
// ref.as_non_null, restoring the expression invariant that every pushed
// ref is non-null; eqref values pass through (their consumers are nullable),
// and closures assert too — the callback helpers take them non-null.
func (e *watEmitter) assertNonNull(t valueType) {
	if _, _, isFn := functionTypeParts(t); isFn || nullableRef(e.watValueType(t)) != e.watValueType(t) {
		e.line("ref.as_non_null")
	}
}

// refTarget is the non-null ref type to cast to when a value of type t
// arrives as a plain eq reference (collection read, Result payload); ""
// when the value already is one (choices, Error).
func (e *watEmitter) refTarget(t valueType) string {
	switch t {
	case stringType:
		return "(ref " + watTypeString + ")"
	case bytesType:
		return "(ref " + watTypeBytes + ")"
	case bufferType:
		return "(ref " + watTypeBuffer + ")"
	case fileType:
		return "(ref " + watTypeFile + ")"
	case lockType:
		return "(ref " + watTypeFile + ")" // Lock shares the File ref repr; never constructed (see watValueType)
	case procType:
		return "(ref " + watTypeFile + ")" // Proc shares the File ref repr; never constructed (see watValueType)
	}
	if isResult(t) {
		return "(ref " + watTypeResult + ")"
	}
	if isInlineRecordType(t) {
		return "(ref " + watInlineName(t) + ")"
	}
	if kind, inner, ok := collectionInner(t); ok {
		if kind == "List" {
			return "(ref " + watListType(watSpecOf(inner)) + ")"
		}
		return "(ref " + watArrayType(watSpecOf(inner)) + ")"
	}
	if base, args, applied := typeApplication(t); applied {
		if base == "@function" {
			return "(ref " + watTypeClosure + ")"
		}
		if base == "Option" {
			return ""
		}
		if base == "Map" && len(args) == 2 {
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecOf(args[1])) + ")"
		}
		if base == "Set" && len(args) == 1 {
			return "(ref " + watMapType(mapKeySpec(args[0]), watSpecRef) + ")"
		}
	}
	if r := e.byID[string(t)]; r != nil && !r.choice {
		return "(ref " + watRecordName(r) + ")"
	}
	return ""
}

func (e *watEmitter) castFromEqref(t valueType) {
	if target := e.refTarget(t); target != "" {
		e.line("ref.cast " + target)
	}
}

// wrapSuccess turns a success value on the stack into an ok Result struct
// (§2 as amended: Int payloads box as $zhex_some_i64 because ref.i31 holds
// 31 bits; Bool as i31; Unit is null).
func (e *watEmitter) wrapSuccess(t valueType) {
	if t == unitType {
		e.line("i32.const 0")
		e.line("ref.null eq")
		e.line("struct.new " + watTypeResult)
		return
	}
	typ := e.watLocalType(t)
	if typ == "" {
		// Option and choice success values are erased eq references — the
		// payload local stages them uncast (unboxPayload's default arm).
		typ = "(ref null eq)"
	}
	// The temp key carries the WAT type, not the Zhex type: `Map<String, Int>`
	// and `(Int) -> Int` hold spaces that are not WAT idchars, while the WAT
	// type is identifier-safe and decides the local's declared type anyway.
	tmp := e.temp("wrap_"+watTypeKey(typ), typ)
	e.line("local.set " + tmp)
	e.line("i32.const 0")
	e.line("local.get " + tmp)
	switch t {
	case intType, durationType:
		e.line("struct.new " + watSomeType(watSpecI64))
	case boolType:
		e.line("ref.i31")
	}
	e.line("struct.new " + watTypeResult)
}

// unboxPayload turns a Result payload eq reference on the stack into a value
// of type t (the inverse of wrapSuccess; ref payloads cast back to their
// concrete struct type, choice payloads stay eq references).
func (e *watEmitter) unboxPayload(t valueType) {
	switch t {
	case intType, durationType:
		e.line("ref.cast (ref " + watSomeType(watSpecI64) + ")")
		e.line("struct.get " + watSomeType(watSpecI64) + " $value")
	case boolType:
		e.line("call " + watUnboxI32)
	default:
		e.castFromEqref(t)
	}
}

// --------------------------------------------------------------- statements

// statementValueType is a statement's value type, mirroring the checker:
// expression → its type, if → the matching branch type (neverType when a
// branch only returns), flow → the last step's effective type, everything
// else Unit.
func (e *watEmitter) statementValueType(s *statement) valueType {
	switch s.kind {
	case "expression":
		return s.expr.typ
	case "if":
		left := e.blockValueType(s.body)
		right := unitType
		if s.otherwise != nil {
			right = e.blockValueType(s.otherwise)
		}
		if left == neverType {
			return right
		}
		if right == neverType {
			return left
		}
		return left
	case "flow":
		last := s.steps[len(s.steps)-1]
		if inner, fallible := resultInner(last.typ); fallible && last.propagate {
			return inner
		}
		return last.typ
	case "return", "break", "continue":
		return neverType
	case "while":
		if whileNeverEnds(s) {
			return neverType
		}
	}
	return unitType
}

func (e *watEmitter) blockValueType(body []*statement) valueType {
	if len(body) == 0 {
		return unitType
	}
	return e.statementValueType(body[len(body)-1])
}

// blockValue emits the statements and leaves the last one's value on the
// stack (nothing for Unit), mirroring eval.block.
func (e *watEmitter) blockValue(body []*statement) {
	for i, s := range body {
		if i == len(body)-1 {
			e.statementValue(s)
			return
		}
		e.statementNeutral(s)
	}
}

func (e *watEmitter) statementNeutral(s *statement) {
	// A branch on an ordinary line drops what its arms produce (#226): a
	// plain if or match, each arm dropping its own tail, since the checker
	// lets those arms end with any type.
	if s.kind == "if" {
		e.ifNeutral(s)
		return
	}
	if s.kind == "expression" && s.expr.kind == "match" {
		e.matchExprMode(s.expr, true)
		return
	}
	// err(...) standing in a Unit word's tail is that word's result, not a
	// dropped value (checker: it is only legal in a tail).
	if e.unitTail && s.kind == "expression" && s.expr.kind == "call" && s.expr.text == "err" {
		e.pos = s.pos
		e.expr(s.expr)
		e.line("local.set $r")
		return
	}
	typ := e.statementValueType(s)
	e.statementValue(s)
	if typ != unitType && typ != neverType {
		e.line("drop")
	}
}

// blockNeutral emits every statement for effect, the arm body of a branch
// whose value nothing reads.
func (e *watEmitter) blockNeutral(body []*statement) {
	for _, s := range body {
		e.statementNeutral(s)
	}
}

// ifNeutral emits a statement if with no result type: each arm drops its
// tail value inside the arm, mirroring the checker's ordinary-line rule.
func (e *watEmitter) ifNeutral(s *statement) {
	e.expr(s.expr) // Bool condition
	e.line("if")
	e.depth++
	e.blockNeutral(s.body)
	e.depth--
	if s.otherwise != nil {
		e.line("else")
		e.depth++
		e.blockNeutral(s.otherwise)
		e.depth--
	}
	e.line("end")
}

func (e *watEmitter) statementValue(s *statement) {
	e.pos = s.pos
	switch s.kind {
	case "expression":
		e.expr(s.expr)
	case "return":
		e.returnStatement(s)
	case "pass":
	case "break", "continue":
		e.loopControlStatement(s)
	case "defer":
		e.emitDeferStatement(s)
	case "let", "var", "assign":
		e.expr(s.expr)
		if s.expr.typ != neverType {
			if name := e.local(s.binding); name != "" {
				e.line("local.set " + name)
			}
		}
	case "let-pattern":
		e.emitLetPattern(s)
	case "if":
		e.ifStatement(s)
	case "for":
		e.forRange(s)
	case "for-collection":
		e.forCollection(s)
	case "flow":
		e.flowStatement(s)
	case "for-lines":
		e.forLines(s)
	case "for-console":
		e.forConsole(s)
	case "while":
		e.whileStatement(s)
		if whileNeverEnds(s) {
			// The loop never ends; unreachable satisfies the value a reader
			// expects from this block, as in ifStatement.
			e.line("unreachable")
		}
	default:
		watFence(s.pos, s.kind)
	}
}

// emitLetPattern evaluates the RHS once into a temp and extracts each
// pattern binding's field from the inline record.
func (e *watEmitter) emitLetPattern(s *statement) {
	e.expr(s.expr)
	tmp := e.temp("lp"+e.nextID(), e.watLocalType(s.expr.typ))
	e.line("local.set " + tmp)
	fields, _ := inlineRecordFields(s.expr.typ)
	name := watInlineName(s.expr.typ)
	for i := range s.pattern {
		entry := &s.pattern[i]
		if entry.binding == nil {
			continue
		}
		local := e.local(entry.binding)
		if local == "" || entry.index >= len(fields) {
			continue
		}
		fieldType := fields[entry.index].typ
		e.line("local.get " + tmp)
		e.assertNonNull(s.expr.typ)
		e.linef("struct.get %s $f%d", name, entry.index)
		if fieldType == unitType {
			e.line("drop")
			continue
		}
		e.assertNonNull(fieldType)
		e.line("local.set " + local)
	}
}

// emitExitDrain emits the cleanup every word exit shares: open file.stream
// handles close first (the inner statement defer runs before the outer
// traversal's, LIFO), then each active traversal's counter drops — eval's
// defers run on the return path too, including the failure exit a
// propagating try takes out of the word (emitResultUnwrap's err arm).
func (e *watEmitter) emitExitDrain() {
	// Open file.stream handles close before the traversal counters release —
	// eval's inner statement defer runs before the outer traversal's (LIFO).
	for i := len(e.streams) - 1; i >= 0; i-- {
		e.line("local.get " + e.streams[i])
		e.line("call " + watStreamClose)
	}
	for _, c := range e.cleanups {
		e.bumpActive(c.local, c.structType, -1)
	}
}

// returnStatement stores the value (wrapping it for an inferred word, as
// eval.call does for returnValue), drains the exit path's cleanups
// (emitExitDrain), and exits through the single epilogue.
func (e *watEmitter) returnStatement(s *statement) {
	// The value is evaluated while traversal guards are still held, as in
	// eval, and stored before the exit path releases them.
	typ := unitType
	if s.expr != nil {
		typ = s.expr.typ
		e.expr(s.expr)
	}
	if e.resultLocal != "" {
		if e.wordInferred && !isResult(typ) {
			e.wrapSuccess(typ)
		}
		e.line("local.set $r")
	} else if typ != unitType && typ != neverType {
		e.line("drop")
	}
	e.emitExitDrain()
	e.emitDefers()
	e.line("br $zhex_ret")
}

func (e *watEmitter) ifStatement(s *statement) {
	origTyp := e.statementValueType(s)
	typ := origTyp
	if typ == neverType {
		typ = unitType // both branches diverge; no value crosses
	}
	e.expr(s.expr) // Bool condition
	if typ != unitType {
		e.linef("if (result %s)", e.watValueType(typ))
	} else {
		e.line("if")
	}
	e.depth++
	e.blockValue(s.body)
	e.depth--
	if s.otherwise != nil {
		e.line("else")
		e.depth++
		e.blockValue(s.otherwise)
		e.depth--
	}
	e.line("end")
	if origTyp == neverType {
		// Closing a void if resets the Wasm stack to []; mark unreachable so
		// an enclosing value-producing if/match/catch validates cleanly.
		e.line("unreachable")
	}
}

// nextID mints unique label/temp suffixes.
func (e *watEmitter) nextID() string {
	e.idCount++
	return fmt.Sprintf("%d", e.idCount)
}

// nextIDInt is the numeric mint behind nextID, for the $zjson_schema<N>
// builder and thunk names (watnames_m3).
func (e *watEmitter) nextIDInt() int {
	e.idCount++
	return e.idCount
}

// forRange emits `for n in range(start, end[, step])`: a plain i64 counter
// loop, empty when the step leads away from the end (eval.statement "for").
func (e *watEmitter) forRange(s *statement) {
	e.forRangeBody(s.expr, s.end, s.step, s.binding, loopBodyContinues(s.body), false, func() {
		for _, st := range s.body {
			e.statementNeutral(st)
		}
	})
}

// forRangeBody emits one range loop. transparent is true for a collect
// entry's range loop: it is not a Zhex loop target, so break and continue
// inside it still reach the enclosing Zhex loop.
func (e *watEmitter) forRangeBody(startExpr, endExpr, stepExpr *expression, binding *binding, needsCont, transparent bool, body func()) {
	k := e.nextID()
	n := e.local(binding)
	end := e.temp("end"+k, "i64")
	step := e.temp("step"+k, "i64")
	next := e.temp("next"+k, "i64")
	e.expr(startExpr)
	e.line("local.set " + n)
	e.expr(endExpr)
	e.line("local.set " + end)
	if stepExpr != nil {
		e.expr(stepExpr)
	} else {
		e.line("i64.const 1")
	}
	e.line("local.set " + step)
	e.line("local.get " + step)
	e.line("i64.eqz")
	e.line("if")
	e.depth++
	e.linef("i32.const %d", watFailRangeStep)
	e.line("call " + watFail)
	e.depth--
	e.line("end")
	cont := ""
	if needsCont && !transparent {
		cont = "$cont" + k
	}
	if !transparent {
		e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	}
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	// (step > 0 && n < end) || (step < 0 && n > end)
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.gt_s")
	e.line("local.get " + n)
	e.line("local.get " + end)
	e.line("i64.lt_s")
	e.line("i32.and")
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.lt_s")
	e.line("local.get " + n)
	e.line("local.get " + end)
	e.line("i64.gt_s")
	e.line("i32.and")
	e.line("i32.or")
	e.line("if")
	e.depth++
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	body()
	if cont != "" {
		e.depth--
		e.line("end")
	}
	// Advance by the step; stepping past the edge of Int ends the loop
	// there (n becomes end) instead of wrapping.
	e.line("local.get " + n)
	e.line("local.get " + step)
	e.line("i64.add")
	e.line("local.set " + next)
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.gt_s")
	e.line("local.get " + next)
	e.line("local.get " + n)
	e.line("i64.lt_s")
	e.line("i32.and")
	e.line("local.get " + step)
	e.line("i64.const 0")
	e.line("i64.lt_s")
	e.line("local.get " + next)
	e.line("local.get " + n)
	e.line("i64.gt_s")
	e.line("i32.and")
	e.line("i32.or")
	e.line("if")
	e.depth++
	e.line("local.get " + end)
	e.line("local.set " + n)
	e.line("else")
	e.line("local.get " + next)
	e.line("local.set " + n)
	e.depth--
	e.line("end")
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	if !transparent {
		e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
	}
}

// whileStatement emits `while cond` — a Unit statement supporting break and
// continue (#347). The condition is evaluated before the first pass and again
// after every pass, and the loop consumes no depth budget: the interpreter's
// while touches neither the counter nor any limit (DESIGN-M2 §5). A return
// inside the body branches to $zhex_ret, crossing the loop labels legally.
func (e *watEmitter) whileStatement(s *statement) {
	k := e.nextID()
	c := e.temp("while"+k, "i32")
	e.expr(s.expr)
	e.line("local.set " + c)
	cont := ""
	if loopBodyContinues(s.body) {
		cont = "$cont" + k
	}
	e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + c)
	e.line("i32.eqz")
	e.line("br_if $exit" + k)
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	for _, st := range s.body {
		e.statementNeutral(st)
	}
	if cont != "" {
		e.depth--
		e.line("end")
	}
	e.expr(s.expr)
	e.line("local.set " + c)
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

func (e *watEmitter) bumpActive(local, structType string, delta int) {
	e.line("local.get " + local)
	e.line("local.get " + local)
	e.line("struct.get " + structType + " $active")
	e.line("i32.const 1")
	if delta > 0 {
		e.line("i32.add")
	} else {
		e.line("i32.sub")
	}
	e.line("struct.set " + structType + " $active")
}

// forCollection emits `for v in list|array` (dual bindings included): it
// snapshots the items array, increments the wrapper's $active counter, loops,
// then decrements — mirroring eval's defer, with a counter so nested
// traversals of one collection work. Writes and appends during traversal
// fail 10 inside the prelude helpers.
func (e *watEmitter) forCollection(s *statement) {
	e.forCollectionBody(s.expr, s.pos, s.name, s.secondName, s.binding, s.secondBinding, loopBodyContinues(s.body), false, func() {
		for _, st := range s.body {
			e.statementNeutral(st)
		}
	})
}

// forCollectionBody emits one list/array/map traversal. transparent is true
// for a collect entry's for loop: it is not a Zhex loop target, so break and
// continue inside it still reach the enclosing Zhex loop (draining this
// traversal's guard first).
func (e *watEmitter) forCollectionBody(expr *expression, pos position, name, secondName string, binding, secondBinding *binding, needsCont, transparent bool, body func()) {
	if keyType, valType, isMap := mapTypes(expr.typ); isMap {
		e.forMapBody(expr, pos, name, secondName, binding, secondBinding, keyType, valType, needsCont, transparent, body)
		return
	}
	kind, inner, ok := collectionInner(expr.typ)
	if !ok {
		watFence(pos, string(expr.typ))
	}
	k := e.nextID()
	spec := watSpecOf(inner)
	unit := isUnitValue(inner)
	e.expr(expr)
	recvType := watListType(spec)
	if kind == "Array" {
		recvType = watArrayType(spec)
	}
	recv := e.temp("recv"+k, nullableRef("(ref "+recvType+")"))
	items := e.temp("items"+k, "(ref null "+watArrType(spec)+")")
	itemsLen := e.temp("len"+k, "i32")
	i := e.temp("i"+k, "i32")
	e.line("local.set " + recv)
	e.line("local.get " + recv)
	e.line("struct.get " + recvType + " $items")
	e.line("local.set " + items)
	if kind == "List" {
		// a list's logical length is the $len field (#187); the items
		// array may carry capacity slack beyond it
		e.line("local.get " + recv)
		e.line("struct.get " + recvType + " $len")
		e.line("local.set " + itemsLen)
	} else {
		e.line("local.get " + items)
		e.line("array.len")
		e.line("local.set " + itemsLen)
	}
	e.bumpActive(recv, recvType, 1)
	e.cleanups = append(e.cleanups, watCleanup{recv, recvType})
	cont := ""
	if needsCont && !transparent {
		cont = "$cont" + k
	}
	if !transparent {
		e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	}
	e.line("i32.const 0")
	e.line("local.set " + i)
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + i)
	e.line("local.get " + itemsLen)
	e.line("i32.lt_u")
	e.line("if")
	e.depth++
	if kind == "List" {
		// List dual binding: the first value is the zero-based index.
		e.readElem(items, i, inner)
		if secondBinding != nil {
			e.line("local.get " + i)
			e.line("i64.extend_i32_u")
			e.line("local.set " + e.local(binding))
		}
	} else if secondBinding != nil {
		// Array dual binding: the first value is the coordinates list,
		// rebuilt from the flat index exactly as eval does (axis
		// remainders, last axis first).
		e.emitCoords(recv, recvType, i, k, e.local(binding))
		e.readElem(items, i, inner)
	} else {
		e.readElem(items, i, inner)
	}
	if !unit {
		if secondBinding != nil {
			e.line("local.set " + e.local(secondBinding))
		} else {
			e.line("local.set " + e.local(binding))
		}
	}
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	body()
	if cont != "" {
		e.depth--
		e.line("end")
	}
	e.line("local.get " + i)
	e.line("i32.const 1")
	e.line("i32.add")
	e.line("local.set " + i)
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.cleanups = e.cleanups[:len(e.cleanups)-1]
	e.bumpActive(recv, recvType, -1)
	if !transparent {
		e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
	}
}

// forMap emits `for v in m` (values) and `for k, v in m` (key first, value
// second — eval's asymmetric binding order): snapshot the keys/vals arrays
// into locals, raise the guard counter for the traversal, loop, restore
// (DESIGN-M2 §3d). Mutating helpers fail 10 through the guard.
func (e *watEmitter) forMapBody(expr *expression, pos position, name, secondName string, binding, secondBinding *binding, keyType, valType valueType, needsCont, transparent bool, body func()) {
	k := e.nextID()
	kk, v := mapKeySpec(keyType), watSpecOf(valType)
	mapT := watMapType(kk, v)
	recv := e.temp("recv"+k, nullableRef("(ref "+mapT+")"))
	keys := e.temp("items"+k, "(ref null "+mapKeyArrType(kk)+")")
	vals := e.temp("vals"+k, "(ref null "+watArrType(v)+")")
	i := e.temp("i"+k, "i32")
	e.expr(expr)
	e.line("local.set " + recv)
	e.line("local.get " + recv)
	e.line("struct.get " + mapT + " $keys")
	e.line("local.set " + keys)
	e.line("local.get " + recv)
	e.line("struct.get " + mapT + " $vals")
	e.line("local.set " + vals)
	e.bumpActive(recv, mapT, 1)
	e.cleanups = append(e.cleanups, watCleanup{recv, mapT})
	cont := ""
	if needsCont && !transparent {
		cont = "$cont" + k
	}
	if !transparent {
		e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: cont, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	}
	e.line("i32.const 0")
	e.line("local.set " + i)
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + i)
	e.line("local.get " + recv)
	e.line("struct.get " + mapT + " $len")
	e.line("i32.lt_u")
	e.line("if")
	e.depth++
	if secondBinding != nil {
		// dual: key first (cast out of the keys array), value second
		e.line("local.get " + keys)
		e.line("local.get " + i)
		e.line("array.get " + mapKeyArrType(kk))
		e.castFromEqref(keyType)
		e.line("local.set " + e.local(binding))
		if !isUnitValue(valType) {
			e.line("local.get " + vals)
			e.line("local.get " + i)
			e.line("array.get " + watArrType(v))
			e.castFromEqref(valType)
			e.line("local.set " + e.local(secondBinding))
		}
	} else if !isUnitValue(valType) {
		// single: values only
		e.line("local.get " + vals)
		e.line("local.get " + i)
		e.line("array.get " + watArrType(v))
		e.castFromEqref(valType)
		e.line("local.set " + e.local(binding))
	}
	if cont != "" {
		e.line("block " + cont)
		e.depth++
	}
	body()
	if cont != "" {
		e.depth--
		e.line("end")
	}
	e.line("local.get " + i)
	e.line("i32.const 1")
	e.line("i32.add")
	e.line("local.set " + i)
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.cleanups = e.cleanups[:len(e.cleanups)-1]
	e.bumpActive(recv, mapT, -1)
	if !transparent {
		e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
	}
}

// forLines emits `for line in file.stream(path)`: open once, loop
// $zhex_stream_line until its ok-null payload (clean EOF), close on every
// exit — the loop's own and an early word return (the streams list, which
// returnStatement drains). Open, read, and UTF-8 failures are hard staged
// code-17 errors inside the helpers (DESIGN-M3 §3).
func (e *watEmitter) forLines(s *statement) {
	k := e.nextID()
	handle := e.temp("fh"+k, "i32")
	line := e.temp("fl"+k, "(ref null "+watTypeString+")")
	e.expr(s.expr)
	e.line("call " + watStreamOpen)
	e.line("local.set " + handle)
	e.streams = append(e.streams, handle)
	e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: "$loop" + k, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("local.get " + handle)
	e.line("call " + watStreamLine)
	e.line("struct.get " + watTypeResult + " $payload") // ok-null = EOF, ok-string = the chomped line
	e.line("ref.cast (ref null " + watTypeString + ")")
	e.line("local.set " + line)
	e.line("local.get " + line)
	e.line("ref.is_null")
	e.line("br_if $exit" + k)
	e.line("local.get " + line)
	e.line("ref.as_non_null")
	e.line("local.set " + e.local(s.binding))
	for _, st := range s.body {
		e.statementNeutral(st)
	}
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.line("local.get " + handle)
	e.line("call " + watStreamClose)
	e.streams = e.streams[:len(e.streams)-1]
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

// forConsole emits `for line in console.lines()`: $zhex_console_line until it
// answers null at end of input. There is nothing to close; a failed read or
// invalid UTF-8 is a hard staged code-17 error inside the helper.
func (e *watEmitter) forConsole(s *statement) {
	k := e.nextID()
	line := e.temp("cl"+k, "(ref null "+watTypeString+")")
	e.loopLabels = append(e.loopLabels, watLoopLabel{exit: "$exit" + k, cont: "$loop" + k, cleanupMark: len(e.cleanups), streamMark: len(e.streams)})
	e.line("block $exit" + k)
	e.depth++
	e.line("loop $loop" + k)
	e.depth++
	e.line("call " + watConsoleLine)
	e.line("local.tee " + line)
	e.line("ref.is_null")
	e.line("br_if $exit" + k)
	e.line("local.get " + line)
	e.line("ref.as_non_null")
	e.line("local.set " + e.local(s.binding))
	for _, st := range s.body {
		e.statementNeutral(st)
	}
	e.line("br $loop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.loopLabels = e.loopLabels[:len(e.loopLabels)-1]
}

// loopControlStatement emits break and continue (#347): branch to the
// innermost loop's exit or continue label. Any intervening transparent loops
// (such as a collect entry's for loop) drain their traversal guards and
// streams before branching; the target loop's own epilogue runs after $exit.
func (e *watEmitter) loopControlStatement(s *statement) {
	if len(e.loopLabels) == 0 {
		watFence(s.pos, s.kind) // unreachable: the checker rejects this first
	}
	label := e.loopLabels[len(e.loopLabels)-1]
	for i := len(e.streams) - 1; i >= label.streamMark; i-- {
		e.line("local.get " + e.streams[i])
		e.line("call " + watStreamClose)
	}
	for i := len(e.cleanups) - 1; i >= label.cleanupMark; i-- {
		c := e.cleanups[i]
		e.bumpActive(c.local, c.structType, -1)
	}
	if s.kind == "continue" {
		if label.cont == "" {
			watFence(s.pos, s.kind) // unreachable: the body scan saw the continue
		}
		e.line("br " + label.cont)
		return
	}
	e.line("br " + label.exit)
}

// loopBodyContinues reports whether body contains a continue that targets
// this loop, so the emitter can skip the $cont block when none does. It
// descends into branches, match arms, catch handlers, and statement-values,
// but not into a nested loop's body (its continues target that loop); a
// nested loop's header expressions are still scanned because they are
// evaluated in this loop's scope. Keep it in step with the native scan
// (loopNeedsControl, which also watches break) and the checker's loopDepth;
// a miss here fails loudly in loopControlStatement via watFence.
func loopBodyContinues(body []*statement) bool {
	for _, s := range body {
		if statementContinues(s) {
			return true
		}
	}
	return false
}

func statementContinues(s *statement) bool {
	switch s.kind {
	case "continue":
		return true
	case "for", "for-collection", "for-lines", "for-console", "while":
		return exprContinues(s.expr) || exprContinues(s.end) || exprContinues(s.step)
	case "defer":
		return false
	}
	if exprContinues(s.expr) || exprContinues(s.end) || exprContinues(s.step) ||
		loopBodyContinues(s.body) || loopBodyContinues(s.otherwise) {
		return true
	}
	for _, step := range s.steps {
		if exprContinues(step) {
			return true
		}
	}
	return false
}

func exprContinues(x *expression) bool {
	if x == nil {
		return false
	}
	if exprContinues(x.left) || exprContinues(x.right) {
		return true
	}
	for _, a := range x.args {
		if exprContinues(a) {
			return true
		}
	}
	for i := range x.arms {
		if loopBodyContinues(x.arms[i].body) {
			return true
		}
	}
	if loopBodyContinues(x.handler) {
		return true
	}
	if x.statement != nil && statementContinues(x.statement) {
		return true
	}
	for _, entry := range x.entries {
		if collectEntryContinues(entry) {
			return true
		}
	}
	return false
}

func collectEntryContinues(entry *collectEntry) bool {
	if exprContinues(entry.expr) || exprContinues(entry.rangeEnd) || exprContinues(entry.rangeStep) {
		return true
	}
	for _, e := range entry.body {
		if collectEntryContinues(e) {
			return true
		}
	}
	for _, e := range entry.otherwise {
		if collectEntryContinues(e) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------- defer

// emitDefers drains this invocation's defer frame (#348). It is wired into
// every word exit — the normal tail, an explicit return, and the failing
// Result arm of a propagating try — and into $zhex_main's exits, so the
// registered cleanups run exactly once per path. Loop control never lands
// here: break and continue branch inside the loop, and the epilogues below
// keep the defer drain separate from the loop cleanup stack.
func (e *watEmitter) emitDefers() {
	if e.deferFrame == "" {
		return
	}
	e.line("local.get " + e.deferFrame)
	e.line("call " + watDeferRun)
}

// ensureDeferFrame allocates this invocation's defer frame on the first
// executed defer (#348): a hasDefer word whose defer sits in an untaken
// branch or zero-iteration loop allocates nothing.
func (e *watEmitter) ensureDeferFrame() {
	e.line("local.get " + e.deferFrame)
	e.line("ref.is_null")
	e.line("if")
	e.depth++
	e.line("call " + watDeferFrameNew)
	e.line("local.set " + e.deferFrame)
	e.depth--
	e.line("end")
}

// emitDeferStatement registers one executed defer (#348): the arguments
// evaluate eagerly, boxed into a closure env alongside a captured
// function-value callee and the catch handler's enclosing bindings, and the
// resulting closure pushes onto this invocation's frame. The site-local
// thunk unboxes the env and invokes the target when $zhex_defer_run pops
// it, LIFO.
func (e *watEmitter) emitDeferStatement(s *statement) {
	if e.deferFrame == "" {
		watFence(s.pos, "defer") // unreachable: hasDefer guards the frame local
	}
	call := s.expr
	var catch *expression
	if call != nil && call.kind == "catch" {
		catch = call
		call = call.left
	}
	if call.word != nil && len(call.args) < len(call.word.params) {
		watFence(call.pos, "word parameter defaults")
	}
	if call.binding == nil && call.word == nil && !watDeferableBuiltin(call.text) {
		watFence(call.pos, call.text)
	}
	id := e.nextID()
	env := e.temp("denv"+id, nullableRef("(ref "+watTypeArrRef+")"))
	slots := 0
	if call.binding != nil {
		e.callee(call)
	}
	for _, arg := range call.args {
		e.expr(arg)
		e.boxEnv(arg.typ)
		slots++
	}
	calleeSlot := -1
	if call.binding != nil {
		calleeSlot = slots
		e.line("local.get " + e.local(call.binding))
		e.line("ref.as_non_null")
		slots++
	}
	for _, b := range s.deferCaptures {
		if b.typ == unitType {
			e.line("ref.null eq")
		} else {
			e.line("local.get " + e.local(b))
			e.assertNonNull(b.typ)
			e.boxEnv(b.typ)
		}
		slots++
	}
	if slots == 0 {
		e.line("i32.const 0")
		e.linef("array.new_default %s", watTypeArrRef)
	} else {
		e.linef("array.new_fixed %s %d", watTypeArrRef, slots)
	}
	e.line("local.set " + env)
	thunk := fmt.Sprintf("$zdthunk%s", id)
	e.ensureDeferFrame()
	e.line("local.get " + e.deferFrame)
	e.line("ref.as_non_null")
	e.line("ref.func " + thunk)
	e.line("local.get " + env)
	e.line("ref.as_non_null")
	e.line("struct.new " + watTypeClosure)
	e.line("call " + watDeferPush)
	e.appendDeferThunk(thunk, s, call, catch, calleeSlot)
}

// appendDeferThunk builds the site-local deferred-call thunk (#348): it
// takes the closure, unboxes the env slots — the eager args, an optional
// callee closure, the catch handler's captured bindings — into locals,
// invokes the target, and for a catch runs the handler with the error
// binding and the captured locals. The handler's fallback value drops, like
// the call's own result. A trap inside the thunk aborts without unwinding
// (the documented wasm limitation).
func (e *watEmitter) appendDeferThunk(name string, s *statement, call *expression, catch *expression, calleeSlot int) {
	savedB, savedDepth := e.b, e.depth
	savedLocals, savedCount := e.locals, e.localCount
	savedBindings, savedTemps := e.bindings, e.temps
	savedPos := e.pos
	savedResult, savedInferred := e.resultLocal, e.wordInferred
	savedFrame := e.deferFrame
	savedCleanups, savedStreams, savedLabels := e.cleanups, e.streams, e.loopLabels
	savedCursor, savedCursorType := e.flowCursor, e.flowCursorType
	e.b.Reset()
	e.depth, e.locals, e.localCount = 1, nil, 0
	e.bindings, e.temps = map[*binding]string{}, map[string]string{}
	e.resultLocal, e.wordInferred = "", false
	e.deferFrame = ""
	e.cleanups, e.streams, e.loopLabels = nil, nil, nil
	e.flowCursor, e.flowCursorType = "", unitType
	e.pos = call.pos
	defer func() {
		e.b, e.depth = savedB, savedDepth
		e.locals, e.localCount = savedLocals, savedCount
		e.bindings, e.temps = savedBindings, savedTemps
		e.pos = savedPos
		e.resultLocal, e.wordInferred = savedResult, savedInferred
		e.deferFrame = savedFrame
		e.cleanups, e.streams, e.loopLabels = savedCleanups, savedStreams, savedLabels
		e.flowCursor, e.flowCursorType = savedCursor, savedCursorType
	}()

	params := []string{"(param $clo (ref " + watTypeClosure + "))"}
	envBase := len(call.args)
	if calleeSlot >= 0 {
		envBase++
	}
	// Bind the handler's captured bindings from their env slots.
	for i, b := range s.deferCaptures {
		if b.typ == unitType {
			e.bindings[b] = "" // a Unit binding carries no value
			continue
		}
		local := e.local(b)
		e.envGet(envBase+i, b.typ)
		e.line("local.set " + local)
	}

	resTemp := ""
	// handleResult consumes the call's result: dropped when plain, or — for
	// a catch — staged and its failure arm runs the handler.
	handleResult := func(resultType valueType) {
		if catch == nil {
			if resultType != unitType {
				e.line("drop")
			}
			return
		}
		if resTemp == "" {
			resTemp = e.temp("dres", nullableRef("(ref "+watTypeResult+")"))
		}
		e.line("local.set " + resTemp)
		e.line("local.get " + resTemp)
		e.line("struct.get " + watTypeResult + " $tag")
		e.line("if")
		e.depth++
		if catch.binding != nil {
			// eval's catch binds the err payload — value{fault: ...} — not
			// the Result struct (DESIGN-M2 §2d).
			e.line("local.get " + resTemp)
			e.line("struct.get " + watTypeResult + " $payload")
			e.line("local.set " + e.local(catch.binding))
		}
		e.blockNeutral(catch.handler)
		e.depth--
		e.line("end")
	}
	switch {
	case call.word != nil:
		w := call.word
		for i, p := range w.params {
			if p.typ == unitType {
				e.line("i32.const 0") // Unit parameter placeholder (§2)
				continue
			}
			e.envGet(i, p.typ)
		}
		e.line("call " + watWordName(w))
		handleResult(w.result)
	case call.binding != nil:
		fnParams, fnResult, _ := functionTypeParts(call.binding.typ)
		tgt := e.temp("dtgt", nullableRef("(ref "+watTypeClosure+")"))
		e.line("local.get $clo")
		e.line("struct.get " + watTypeClosure + " $env")
		e.line("ref.as_non_null")
		e.linef("i32.const %d", calleeSlot)
		e.line("array.get " + watTypeArrRef)
		e.line("ref.cast (ref " + watTypeClosure + ")")
		e.line("local.set " + tgt)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		for i, p := range fnParams {
			if isUnitValue(p) {
				e.line("ref.null eq") // Unit has no value; the eq param carries null
				continue
			}
			e.envGet(i, p)
		}
		specs := make([]watSpec, len(fnParams))
		for i, p := range fnParams {
			specs[i] = watSpecOf(p)
		}
		cloSpec := watSpecOf(fnResult)
		if isUnitValue(fnResult) {
			cloSpec = watCloVoid
		}
		cloName := e.cloType(specs, cloSpec)
		e.markInvocation(call.pos)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		e.line("struct.get " + watTypeClosure + " $fn")
		e.line("ref.cast (ref " + cloName + ")")
		e.line("call_ref " + cloName)
		if !isUnitValue(fnResult) {
			e.castFromEqref(fnResult)
		}
		handleResult(fnResult)
	default:
		if !watDeferableBuiltin(call.text) {
			watFence(call.pos, call.text) // unreachable: the statement fenced first
		}
		for i, arg := range call.args {
			if isUnitValue(arg.typ) {
				e.line("ref.null eq")
				continue
			}
			e.envGet(i, arg.typ)
		}
		e.builtinCore(call)
		if isResult(call.typ) {
			e.stamp(call.text, call.pos)
		}
		handleResult(call.typ)
	}
	e.thunks = append(e.thunks, e.funcText(name, params, ""))
	e.thunkNames = append(e.thunkNames, name)
}

// watDeferableBuiltin reports whether a builtin call can run inside a
// deferred thunk (#348): the thunkable builtins (the text family, the
// bytes.* and buffer.* words) plus the cleanup words file.close and
// file.write. Everything else fences by name.
func watDeferableBuiltin(text string) bool {
	if watThunkableBuiltin(text) {
		return true
	}
	switch text {
	case "file.close", "file.write":
		return true
	}
	return false
}

// readElem pushes items[i]; Unit elements push nothing.
func (e *watEmitter) readElem(items, i string, inner valueType) {
	if isUnitValue(inner) {
		return
	}
	e.line("local.get " + items)
	e.line("local.get " + i)
	e.line("array.get " + watArrType(watSpecOf(inner)))
	e.castFromEqref(inner)
}

// emitCoords builds the dual-binding coordinates List<Int> for the flat
// index in local i and stores it into bindingLocal.
func (e *watEmitter) emitCoords(recv, arrayType, i, k, bindingLocal string) {
	coords := e.temp("coords"+k, nullableRef("(ref "+watTypeArrI64+")"))
	n := e.temp("n"+k, "i64")
	axis := e.temp("axis"+k, "i32")
	e.line("local.get " + recv)
	e.line("struct.get " + arrayType + " $shape")
	e.line("array.len")
	e.line("array.new_default " + watTypeArrI64)
	e.line("local.set " + coords)
	e.line("local.get " + i)
	e.line("i64.extend_i32_u")
	e.line("local.set " + n)
	e.line("local.get " + recv)
	e.line("struct.get " + arrayType + " $shape")
	e.line("array.len")
	e.line("i32.const 1")
	e.line("i32.sub")
	e.line("local.set " + axis)
	e.line("block $axexit" + k)
	e.depth++
	e.line("loop $axloop" + k)
	e.depth++
	e.line("local.get " + axis)
	e.line("i32.const 0")
	e.line("i32.lt_s")
	e.line("if")
	e.depth++
	e.line("br $axexit" + k)
	e.depth--
	e.line("end")
	shapeAxis := func() {
		e.line("local.get " + recv)
		e.line("struct.get " + arrayType + " $shape")
		e.line("local.get " + axis)
		e.line("array.get " + watTypeArrI64)
	}
	e.line("local.get " + coords)
	e.line("local.get " + axis)
	e.line("local.get " + n)
	shapeAxis()
	e.line("i64.rem_s")
	e.line("array.set " + watTypeArrI64)
	e.line("local.get " + n)
	shapeAxis()
	e.line("i64.div_s")
	e.line("local.set " + n)
	e.line("local.get " + axis)
	e.line("i32.const 1")
	e.line("i32.sub")
	e.line("local.set " + axis)
	e.line("br $axloop" + k)
	e.depth--
	e.line("end")
	e.depth--
	e.line("end")
	e.line("local.get " + coords)
	e.line("local.get " + coords)
	e.line("array.len")
	e.line("i32.const 0")
	e.line("struct.new " + watListType(watSpecI64))
	e.line("local.set " + bindingLocal)
}

// -------------------------------------------------------------- expressions

func (e *watEmitter) expr(x *expression) {
	if e.defaultRoots[x] {
		if e.expandingDefaults[x] {
			watFence(x.pos, "recursive word defaults")
		}
		e.expandingDefaults[x] = true
		defer delete(e.expandingDefaults, x)
	}
	e.pos = x.pos
	switch x.kind {
	case "int":
		if !x.number.Fits64() {
			// The WAT lane carries Ints as i64; the interpreter's 128-bit
			// width fences here rather than truncating the literal.
			watFence(x.pos, "integers beyond the signed 64-bit range")
		}
		e.linef("i64.const %d", x.number.AsInt64())
	case "bool":
		if x.text == "true" {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
	case "string":
		e.stringConst(x.text)
	case "name":
		e.nameExpr(x)
	case "list":
		e.listLiteral(x)
	case "is":
		e.isExpr(x)
	case "binary":
		e.binaryExpr(x)
	case "unary":
		e.unaryExpr(x)
	case "call":
		e.call(x)
	case "index":
		e.indexExpr(x)
	case "slice":
		e.sliceExpr(x)
	case "field":
		e.fieldExpr(x)
	case "inline-record":
		e.inlineRecordConstructor(x)
	case "record-with":
		e.recordWith(x)
	case "index-write":
		e.indexWrite(x)
	case "match":
		e.matchExpr(x)
	case "try":
		e.tryExpr(x)
	case "catch":
		e.catchExpr(x)
	case "statement-value":
		e.statementValue(x.statement)
	case "collect":
		e.collectExpr(x)
	case "flow-value":
		if e.flowCursor != "" {
			e.line("local.get " + e.flowCursor)
			e.assertNonNull(e.flowCursorType)
		}
	case "default":
		if x.left != nil {
			e.expr(x.left)
		} else {
			e.emitBuiltinDefault(x)
		}
	case "wat-local":
		e.line("local.get " + x.text)
		e.assertNonNull(x.typ)
	case "wat-noop":
	case "map":
		e.mapLiteral(x)
	default:
		watFence(x.pos, x.kind)
	}
}

func (e *watEmitter) collectExpr(x *expression) {
	_, inner, _ := collectionInner(x.typ)
	spec := watSpecOf(inner)
	k := e.nextID()
	b := e.temp("collect"+k, nullableRef("(ref "+watListType(spec)+")"))
	e.line("call " + watListNew(spec))
	e.line("local.set " + b)
	e.collectEntries(x.entries, b, inner)
	e.line("local.get " + b)
	e.line("ref.as_non_null")
}

func (e *watEmitter) collectEntries(entries []*collectEntry, b string, inner valueType) {
	spec := watSpecOf(inner)
	for _, entry := range entries {
		switch entry.kind {
		case "expression":
			e.line("local.get " + b)
			e.line("ref.as_non_null")
			e.expr(entry.expr)
			if isUnitValue(inner) {
				e.line("ref.null eq")
			}
			e.line("call " + watListAppend(spec))
			e.line("local.set " + b)
		case "splice":
			e.line("local.get " + b)
			e.line("ref.as_non_null")
			e.expr(entry.expr)
			e.line("call " + watListSplice(spec))
			e.line("local.set " + b)
		case "if":
			e.expr(entry.expr)
			e.line("if")
			e.depth++
			e.collectEntries(entry.body, b, inner)
			e.depth--
			if len(entry.otherwise) > 0 {
				e.line("else")
				e.depth++
				e.collectEntries(entry.otherwise, b, inner)
				e.depth--
			}
			e.line("end")
		case "for":
			if entry.rangeEnd != nil {
				e.forRangeBody(entry.expr, entry.rangeEnd, entry.rangeStep, entry.binding, false, true, func() {
					e.collectEntries(entry.body, b, inner)
				})
				continue
			}
			e.forCollectionBody(entry.expr, entry.pos, entry.name, entry.secondName, entry.binding, entry.secondBinding, false, true, func() {
				e.collectEntries(entry.body, b, inner)
			})
		}
	}
}

func (e *watEmitter) stringConst(text string) {
	runes := []rune(text)
	if len(runes) > watMaxNewFixed {
		// a passive segment of little-endian code points
		data := make([]byte, 0, 4*len(runes))
		for _, r := range runes {
			data = encodingbinary.LittleEndian.AppendUint32(data, uint32(r))
		}
		seg := e.addBytesData(data)
		e.line("i32.const 0")
		e.linef("i32.const %d", len(runes))
		e.linef("array.new_data %s %s", watTypeString, seg)
		return
	}
	for _, r := range runes {
		e.linef("i32.const %d", r)
	}
	e.linef("array.new_fixed %s %d", watTypeString, len(runes))
}

// inlineRecordConstructor evaluates field expressions in source order into
// temporaries, then builds the canonical struct order.
func (e *watEmitter) inlineRecordConstructor(x *expression) {
	fields, _ := inlineRecordFields(x.typ)
	name := watInlineName(x.typ)
	tmps := make([]string, len(fields))
	for i, arg := range x.args {
		index := i
		if i < len(x.argFields) {
			index = x.argFields[i]
		}
		e.expr(arg)
		if index < 0 || index >= len(fields) {
			continue
		}
		if fields[index].typ == unitType {
			continue
		}
		tmps[index] = e.temp(fmt.Sprintf("ictor%s_%d", e.nextID(), index), e.watLocalType(fields[index].typ))
		e.line("local.set " + tmps[index])
	}
	for i, field := range fields {
		if field.typ == unitType {
			e.line("ref.null eq")
			continue
		}
		e.line("local.get " + tmps[i])
	}
	e.line("struct.new " + name)
}

// recordWith copies the receiver struct with the named fields replaced: the
// receiver evaluates once into a temporary, then each new value in source
// order, and the struct builds in field order, reading unnamed fields off
// the receiver.
func (e *watEmitter) recordWith(x *expression) {
	record := x.left.typ
	var fields []parameter
	var name string
	if inlineFields, ok := inlineRecordFields(record); ok {
		fields, name = inlineFields, watInlineName(record)
	} else {
		r := e.byID[string(record)]
		if r == nil || r.choice {
			watFence(x.pos, "record updates on "+string(record))
		}
		fields, name = r.fields, watRecordName(r)
	}
	id := e.nextID()
	recv := e.temp(fmt.Sprintf("withrecv%s", id), e.watLocalType(record))
	e.expr(x.left)
	e.assertNonNull(record)
	e.line("local.set " + recv)
	tmps := make([]string, len(fields))
	for i, arg := range x.args {
		index := x.argFields[i]
		e.expr(arg)
		if fields[index].typ == unitType {
			continue
		}
		tmps[index] = e.temp(fmt.Sprintf("with%s_%d", id, index), e.watLocalType(fields[index].typ))
		e.line("local.set " + tmps[index])
	}
	for i, field := range fields {
		if field.typ == unitType {
			e.line("ref.null eq")
			continue
		}
		if tmps[i] != "" {
			e.line("local.get " + tmps[i])
			continue
		}
		e.line("local.get " + recv)
		e.assertNonNull(record)
		e.linef("struct.get %s $f%d", name, i)
		e.assertNonNull(field.typ)
	}
	e.line("struct.new " + name)
}

// nameExpr reads a binding (with its field path) or builds a payload-less
// choice value (struct-per-variant; Option.None is the shared empty struct).
func (e *watEmitter) nameExpr(x *expression) {
	if x.record != nil && x.record.choice {
		if x.record == builtinOption {
			if x.variant == 0 {
				e.line("struct.new " + watTypeNone)
				return
			}
			watFence(x.pos, x.text) // Some requires a payload
		}
		e.variantPadding(x.variant)
		e.line("struct.new " + watVariantName(x.record, x.variant))
		return
	}
	if x.constDecl != nil {
		if x.shared {
			e.sharedConst(x)
		} else {
			e.emitConstValue(x.pos, x.constDecl.val, x.constDecl.typ)
		}
		t := x.constDecl.typ
		for at, idx := range x.fields {
			var structName string
			var fieldType valueType
			if fields, ok := inlineRecordFields(t); ok {
				structName = watInlineName(t)
				fieldType = fields[idx].typ
			} else {
				r := e.byID[string(t)]
				if r == nil || r.choice {
					watFence(x.pos, string(t))
				}
				structName = watRecordName(r)
				fieldType = r.fields[idx].typ
			}
			if at == len(x.fields)-1 {
				if fieldType == unitType {
					e.line("drop")
					return // a Unit field carries no value
				}
				e.linef("struct.get %s $f%d", structName, idx)
				e.assertNonNull(fieldType)
				return
			}
			e.linef("struct.get %s $f%d", structName, idx)
			t = fieldType
		}
		return
	}
	name := e.local(x.binding)
	if name == "" {
		return // Unit binding
	}
	e.line("local.get " + name)
	e.assertNonNull(x.binding.typ)
	t := x.binding.typ
	for at, idx := range x.fields {
		var structName string
		var fieldType valueType
		if fields, ok := inlineRecordFields(t); ok {
			structName = watInlineName(t)
			fieldType = fields[idx].typ
		} else {
			r := e.byID[string(t)]
			if r == nil || r.choice {
				watFence(x.pos, string(t))
			}
			structName = watRecordName(r)
			fieldType = r.fields[idx].typ
		}
		if at == len(x.fields)-1 {
			if fieldType == unitType {
				e.line("drop")
				return // a Unit field carries no value
			}
			e.linef("struct.get %s $f%d", structName, idx)
			e.assertNonNull(fieldType)
			return
		}
		e.linef("struct.get %s $f%d", structName, idx)
		t = fieldType
	}
}

// emitConstValue pushes a folded compile-time constant value onto the stack.
func (e *watEmitter) emitConstValue(pos position, v value, typ valueType) {
	if v.function != nil {
		e.expr(v.function.source)
		return
	}
	switch typ {
	case intType:
		if !v.number.Fits64() {
			watFence(pos, "integers beyond the signed 64-bit range")
		}
		e.linef("i64.const %d", v.number.AsInt64())
		return
	case boolType:
		if v.boolean {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
		return
	case stringType:
		e.stringConst(v.text)
		return
	case bytesType:
		if len(v.data) == 0 {
			e.line("i32.const 0")
			e.line("array.new_default " + watTypeBytes)
			return
		}
		seg := e.addBytesData(v.data)
		e.line("i32.const 0")
		e.linef("i32.const %d", len(v.data))
		e.linef("array.new_data %s %s", watTypeBytes, seg)
		return
	}
	if base, args, ok := typeApplication(typ); ok && base == "Option" && len(args) == 1 {
		if v.choice.variant == 0 {
			e.line("struct.new " + watTypeNone)
			return
		}
		e.emitConstValue(pos, v.choice.fields[0], args[0])
		e.line("struct.new " + watSomeType(watSpecOf(args[0])))
		return
	}
	if fields, ok := inlineRecordFields(typ); ok {
		if v.record == nil {
			watFence(pos, string(typ))
		}
		for i, field := range fields {
			e.emitConstValue(pos, v.record.fields[i], field.typ)
		}
		e.line("struct.new " + watInlineName(typ))
		return
	}
	if v.list != nil {
		e.constList(pos, v.list.items, typ)
		return
	}
	if v.mapping != nil {
		e.constMap(pos, v.mapping, typ)
		return
	}
	r := e.byID[string(typ)]
	if r == nil {
		watFence(pos, string(typ))
	}
	if r.choice {
		variant := v.choice.variant
		e.variantPadding(variant)
		for i, f := range r.variants[variant].fields {
			e.emitConstValue(pos, v.choice.fields[i], f.typ)
		}
		e.line("struct.new " + watVariantName(r, variant))
		return
	}
	for i, f := range r.fields {
		e.emitConstValue(pos, v.record.fields[i], f.typ)
	}
	e.line("struct.new " + watRecordName(r))
}

// variantPadding pushes variant i's leading i64 padding and discriminant.
func (e *watEmitter) variantPadding(i int) {
	for d := 0; d < i; d++ {
		e.line("i64.const 0")
	}
	e.linef("i32.const %d", i)
}

func (e *watEmitter) listLiteral(x *expression) {
	_, inner, _ := collectionInner(x.typ)
	unit := isUnitValue(inner)
	e.listOf(len(x.args), inner, func(i int) {
		e.expr(x.args[i])
		if unit {
			e.line("ref.null eq")
		}
	})
}

// listOf builds a list of count elements, each pushed by element.
func (e *watEmitter) listOf(count int, inner valueType, element func(int)) {
	array := watArrType(watSpecOf(inner))
	if count > watMaxNewFixed {
		// Too many to hold on the stack for array.new_fixed: fill one
		// slot at a time. Every element spec is defaultable.
		items := e.temp("list"+e.nextID(), "(ref null "+array+")")
		e.linef("i32.const %d", count)
		e.linef("array.new_default %s", array)
		e.line("local.set " + items)
		for i := 0; i < count; i++ {
			e.line("local.get " + items)
			e.linef("i32.const %d", i)
			element(i)
			e.linef("array.set %s", array)
		}
		e.line("local.get " + items)
		e.line("ref.as_non_null")
	} else {
		for i := 0; i < count; i++ {
			element(i)
		}
		e.linef("array.new_fixed %s %d", array, count)
	}
	e.linef("i32.const %d", count)
	e.line("i32.const 0")
	e.line("struct.new " + watListType(watSpecOf(inner)))
}

// mapKeySpec is a map key's specialization: Int → i64, Bool → i32,
// String → str (DESIGN-M2 §3a); the checker allows only these key types.
func mapKeySpec(t valueType) watMapKey {
	switch t {
	case intType:
		return watMapKeyI64
	case boolType:
		return watMapKeyI32
	}
	return watMapKeyStr
}

// mapKeyArrType is the keys-array type of one key specialization.
func mapKeyArrType(k watMapKey) string {
	if k == watMapKeyStr {
		return watTypeArrStr
	}
	return watArrType(watSpec(k))
}

// mapSpecs is the repr pair of a map.* call's receiver (params[0]).
func (e *watEmitter) mapSpecs(x *expression) (watMapKey, watSpec) {
	keyType, valType, _ := mapTypes(x.inputType)
	return mapKeySpec(keyType), watSpecOf(valType)
}

// setSpecs is the repr pair of a set.* call's receiver: the degenerate
// map, so the payload spec is always ref with null payloads.
func (e *watEmitter) setSpecs(x *expression) (watMapKey, watSpec) {
	elemType, _ := setTypes(x.inputType)
	return mapKeySpec(elemType), watSpecRef
}

// mapLiteral builds an empty map of the contextually checked repr pair,
// then puts each pair left to right — key first, then value — so duplicate
// constant keys behave as put (overwrite in place, DESIGN-M2 §3c).
func (e *watEmitter) mapLiteral(x *expression) {
	keyType, valType, _ := mapTypes(x.typ)
	k, v := mapKeySpec(keyType), watSpecOf(valType)
	m := e.temp("map"+e.nextID(), nullableRef("(ref "+watMapType(k, v)+")"))
	e.line("call " + watMapNew(k, v))
	e.line("local.set " + m)
	for i := 0; i < len(x.args); i += 2 {
		e.line("local.get " + m)
		e.line("ref.as_non_null")
		e.expr(x.args[i])
		e.expr(x.args[i+1])
		if isUnitValue(valType) {
			e.line("ref.null eq")
		}
		e.line("call " + watMapPut(k, v))
		e.line("local.set " + m) // put passes the same map through
	}
	e.line("local.get " + m)
	e.line("ref.as_non_null")
}

func (e *watEmitter) binaryExpr(x *expression) {
	switch x.text {
	case "and", "or":
		// Short-circuit on a tee'd left operand: false and b → 0,
		// true or b → 1 (Bool values are always 0/1 here).
		t := e.temp("bool", "i32")
		e.expr(x.left)
		e.line("local.tee " + t)
		e.line("if (result i32)")
		e.depth++
		if x.text == "or" {
			e.line("i32.const 1") // true or b → true
		} else {
			e.expr(x.right) // true and b → b
		}
		e.depth--
		e.line("else")
		e.depth++
		if x.text == "or" {
			e.expr(x.right) // false or b → b
		} else {
			e.line("i32.const 0") // false and b → false
		}
		e.depth--
		e.line("end")
	case "==", "!=":
		e.expr(x.left)
		e.expr(x.right)
		if hasEqualityHelper(x.left.typ) {
			e.line("call " + watEqName(x.left.typ))
			if x.text == "!=" {
				e.line("i32.eqz")
			}
			return
		}
		switch x.left.typ {
		case intType:
			if x.text == "==" {
				e.line("i64.eq")
			} else {
				e.line("i64.ne")
			}
		case boolType:
			if x.text == "==" {
				e.line("i32.eq")
			} else {
				e.line("i32.ne")
			}
		case stringType:
			e.line("call " + watStrEq)
			if x.text == "!=" {
				e.line("i32.eqz")
			}
		case bytesType:
			e.line("call " + watBytesEq)
			if x.text == "!=" {
				e.line("i32.eqz")
			}
		}
	case "<", "<=", ">", ">=":
		op := map[string]string{"<": "lt_s", "<=": "le_s", ">": "gt_s", ">=": "ge_s"}[x.text]
		e.expr(x.left)
		e.expr(x.right)
		e.line("i64." + op)
	case "+":
		if x.typ == stringType {
			// The string-context Int exception renders an Int operand the
			// way int.to-string does (eval.binary).
			e.expr(x.left)
			if x.left.typ == intType {
				e.line("call " + watIntToString)
			}
			e.expr(x.right)
			if x.right.typ == intType {
				e.line("call " + watIntToString)
			}
			e.line("call " + watStrConcat)
			return
		}
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watAdd)
	case "-":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watSub)
	case "*":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watMul)
	case "/":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watDiv)
	case "%":
		e.expr(x.left)
		e.expr(x.right)
		e.line("call " + watRem)
	default:
		watFence(x.pos, x.text)
	}
}

func (e *watEmitter) unaryExpr(x *expression) {
	e.expr(x.left)
	switch x.text {
	case "not":
		e.line("i32.eqz")
	case "-":
		e.line("call " + watNeg)
	default:
		watFence(x.pos, x.text)
	}
}

// watCarriesChecked lists the checked collection operations compiled
// WebAssembly emits in both forms; the others fence their try/catch form.
func watCarriesChecked(name string) bool {
	switch name {
	case "bytes.at", "bytes.concat", "buffer.line", "buffer.set-line":
		return true
	}
	return false
}

func (e *watEmitter) call(x *expression) {
	e.pos = x.pos
	if x.checkedCollection && !watCarriesChecked(x.text) {
		watFence(x.pos, "checked "+x.text)
	}
	if x.partial {
		e.partialCreation(x)
		return
	}
	if x.binding != nil {
		e.closureInvoke(x)
		return
	}
	if x.normalized && len(x.sourceArgs) > 0 {
		// The same call is written out again wherever a default holds it, so
		// its arguments come back once this one is done.
		placed := x.args
		defer func() { x.args = placed }()
		e.prepareNormalizedCall(x)
	}
	if x.record != nil {
		e.constructorCall(x)
		return
	}
	if x.word != nil {
		e.wordCall(x)
		return
	}
	e.builtinCall(x)
	if isResult(x.typ) || x.checkedCollection {
		e.stamp(x.text, x.pos)
	}
}

// watReprType is the WAT type of one element repr in a closure signature:
// closures are repr-level (DESIGN-M2 §4a), so ref params/results are
// (ref null eq) and the thunk casts to concrete types where types are known.
func watReprType(s watSpec) string {
	switch s {
	case watSpecI64:
		return "i64"
	case watSpecI32:
		return "i32"
	}
	return "(ref null eq)"
}

// boxEnv boxes a captured value for the closure env array: Int as
// $zhex_some_i64, Bool as i31, Unit pushes null (there is no value to box),
// every other repr is the reference itself (DESIGN-M2 §4b, M1 payload boxing).
func (e *watEmitter) boxEnv(t valueType) {
	switch t {
	case intType, durationType:
		e.line("struct.new " + watSomeType(watSpecI64))
	case boolType:
		e.line("ref.i31")
	case unitType:
		e.line("ref.null eq")
	}
}

// envGet pushes env slot i of the closure in $clo and unboxes it to type t.
func (e *watEmitter) envGet(i int, t valueType) {
	e.line("local.get $clo")
	e.line("struct.get " + watTypeClosure + " $env")
	e.line("ref.as_non_null")
	e.linef("i32.const %d", i)
	e.line("array.get " + watTypeArrRef)
	e.unboxPayload(t)
}

func (e *watEmitter) emitBuiltinDefault(arg *expression) {
	d, ok := builtinTrailingDefaults[arg.text]
	if !ok || len(d.values) == 0 {
		watFence(arg.pos, "built-in parameter defaults")
	}
	first := d.arity - len(d.values)
	index := arg.defaultIndex - first
	if index < 0 || index >= len(d.values) {
		watFence(arg.pos, "built-in parameter defaults")
	}
	v := d.values[index]
	switch d.kind {
	case intType:
		if !v.number.Fits64() {
			watFence(arg.pos, "integers beyond the signed 64-bit range")
		}
		e.linef("i64.const %d", v.number.AsInt64())
	case stringType:
		e.stringConst(v.text)
	case errorDetailsType:
		e.line("call $zhex_map_new_str_ref")
	default:
		if v.boolean {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
	}
}

// prepareNormalizedCall evaluates a named call's supplied arguments in
// source order, then its defaults in parameter order, into parameter-order
// locals; the call's arguments are then replaced by loads from those locals so
// every target emitter keeps its parameter-order call shape without changing
// the order of effects.
func (e *watEmitter) prepareNormalizedCall(x *expression) {
	temps := make([]string, len(x.args))
	prefix, ctorID := "narg", ""
	if x.record != nil && !x.record.choice {
		prefix, ctorID = "ctor", e.nextID()
	}
	nextKey := func(i int) string {
		if ctorID != "" {
			return fmt.Sprintf("%s%s_%d", prefix, ctorID, i)
		}
		return fmt.Sprintf("%s%s_%d", prefix, e.nextID(), i)
	}
	for k, src := range x.sourceArgs {
		idx := x.sourceParams[k]
		if src.kind == "hole" {
			continue
		}
		typ := x.args[idx].typ
		if typ == "" {
			typ = src.typ
		}
		e.expr(src)
		if typ == unitType {
			continue
		}
		temp := e.temp(nextKey(idx), e.watLocalType(typ))
		e.line("local.set " + temp)
		temps[idx] = temp
	}
	for i, arg := range x.args {
		if arg.kind != "default" {
			continue
		}
		typ := arg.typ
		if typ == "" {
			typ = x.args[i].typ
		}
		e.expr(arg)
		if typ == unitType {
			continue
		}
		temp := e.temp(nextKey(i), e.watLocalType(typ))
		e.line("local.set " + temp)
		temps[i] = temp
	}
	replaced := make([]*expression, len(x.args))
	for i, arg := range x.args {
		typ := arg.typ
		if temps[i] != "" {
			replaced[i] = &expression{kind: "wat-local", pos: arg.pos, end: arg.end, typ: typ, text: temps[i]}
		} else {
			replaced[i] = &expression{kind: "wat-noop", pos: arg.pos, end: arg.end, typ: typ}
		}
	}
	x.args = replaced
}

// partialCreation emits a closure value at a partial site: the supplied
// arguments evaluate left to right (holes skipped, standing as null slots)
// into an env array of target arity, paired with a site-local thunk
// (DESIGN-M2 §4b). Since M4 the target may be a closure binding
// (re-partial application): the callee evaluates first, the env array gains
// one slot carrying the target closure ref itself, and the thunk
// call_ref's the target through its own signature (DESIGN-M4 §3b). Unit
// results compile — the thunk and the target use the grid's void rows (§3a).
func (e *watEmitter) partialCreation(x *expression) {
	fnParams, fnResult, _ := functionTypeParts(x.typ)
	var paramTypes []valueType
	if x.binding != nil {
		paramTypes, _, _ = functionTypeParts(x.binding.typ)
	} else if x.word != nil {
		// Omitted trailing defaults are not captured in the env: the thunk
		// evaluates them afresh on each invocation (#534).
		for _, p := range x.word.params {
			paramTypes = append(paramTypes, p.typ)
		}
	} else {
		if !watThunkableBuiltin(x.text) {
			watFence(x.pos, x.text)
		}
		for _, a := range x.args {
			paramTypes = append(paramTypes, a.typ)
		}
	}
	id := e.nextID()
	env := e.temp("env"+id, nullableRef("(ref "+watTypeArrRef+")"))
	tgt := ""
	if x.binding != nil {
		// the callee evaluates first; its ref rides the env array's last slot
		tgt = e.temp("envt"+id, nullableRef("(ref "+watTypeClosure+")"))
		clo := e.callee(x)
		e.line("local.get " + clo)
		e.line("ref.as_non_null")
		e.line("local.set " + tgt)
	}
	if x.binding == nil && x.normalized && len(x.sourceArgs) > 0 {
		captured := make([]string, len(x.args))
		for k, src := range x.sourceArgs {
			idx := x.sourceParams[k]
			if src.kind == "hole" || src.kind == "flow-value" {
				continue
			}
			e.expr(src)
			typ := x.args[idx].typ
			if typ == "" {
				typ = src.typ
			}
			if typ == unitType {
				continue
			}
			temp := e.temp(fmt.Sprintf("pcap%s_%d", e.nextID(), idx), e.watLocalType(typ))
			e.line("local.set " + temp)
			captured[idx] = temp
		}
		for i, a := range x.args {
			if a.kind == "hole" || a.kind == "default" || captured[i] == "" {
				e.line("ref.null eq")
				continue
			}
			e.line("local.get " + captured[i])
			e.assertNonNull(a.typ)
			e.boxEnv(a.typ)
		}
	} else {
		for _, a := range x.args {
			if a.kind == "hole" || a.kind == "default" {
				e.line("ref.null eq")
				continue
			}
			e.expr(a)
			e.boxEnv(a.typ)
		}
	}
	if x.binding != nil {
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		e.linef("array.new_fixed %s %d", watTypeArrRef, len(x.args)+1)
	} else {
		e.linef("array.new_fixed %s %d", watTypeArrRef, len(x.args))
	}
	e.line("local.set " + env)
	thunk := fmt.Sprintf("$zcthunk%s", id)
	e.line("ref.func " + thunk)
	e.line("local.get " + env)
	e.line("ref.as_non_null")
	e.line("struct.new " + watTypeClosure)
	e.appendThunk(thunk, x, fnParams, fnResult, paramTypes)
}

// appendThunk builds the site-local thunk function: it takes the closure as
// its first parameter plus one parameter per hole, unboxes the captured env
// slots per the static target signature, and calls the target directly.
// Thunks are plain functions — the target word's own enter/leave keeps depth
// parity, and builtins never counted (DESIGN-M2 §4b).
func (e *watEmitter) appendThunk(name string, x *expression, fnParams []valueType, fnResult valueType, paramTypes []valueType) {
	savedB, savedDepth := e.b, e.depth
	savedLocals, savedCount := e.locals, e.localCount
	savedBindings, savedTemps := e.bindings, e.temps
	e.b.Reset()
	e.depth, e.locals, e.localCount = 1, nil, 0
	e.bindings, e.temps = map[*binding]string{}, map[string]string{}
	defer func() {
		e.b, e.depth = savedB, savedDepth
		e.locals, e.localCount = savedLocals, savedCount
		e.bindings, e.temps = savedBindings, savedTemps
	}()

	holeAt := map[int]int{} // arg index → thunk parameter index
	for i, p := range x.holes {
		holeAt[p] = i
	}
	params := []string{"(param $clo (ref " + watTypeClosure + "))"}
	for i, t := range fnParams {
		params = append(params, fmt.Sprintf("(param $a%d %s)", i, watReprType(watSpecOf(t))))
	}
	result := ""
	if !isUnitValue(fnResult) {
		result = watReprType(watSpecOf(fnResult))
	}
	tgt := ""
	if x.binding != nil {
		// the target closure rides env slot n; call_ref wants it as arg 0
		// ahead of the filled params (DESIGN-M4 §3b)
		tgt = e.temp("rp_tgt", nullableRef("(ref "+watTypeClosure+")"))
		e.line("local.get $clo")
		e.line("struct.get " + watTypeClosure + " $env")
		e.line("ref.as_non_null")
		e.linef("i32.const %d", len(paramTypes))
		e.line("array.get " + watTypeArrRef)
		e.line("ref.cast (ref " + watTypeClosure + ")")
		e.line("local.set " + tgt)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
	}
	for i, t := range paramTypes {
		if at, isHole := holeAt[i]; isHole {
			if t == unitType {
				if x.word != nil {
					e.line("i32.const 0") // the word's Unit placeholder
					continue
				}
				e.line("ref.null eq") // a builtin's Unit argument
				continue
			}
			e.linef("local.get $a%d", at)
			e.castFromEqref(t)
			continue
		}
		if i < len(x.args) && x.args[i].kind == "default" {
			// A named call's omitted default runs when the partial is invoked.
			e.expr(x.args[i])
			if t == unitType {
				if x.word != nil {
					e.line("i32.const 0")
				} else {
					e.line("ref.null eq")
				}
			}
			continue
		}
		if x.word != nil && i >= len(x.args) {
			// An omitted trailing parameter default runs when the partial is
			// invoked, not when it is created (#534).
			def := x.word.params[i].defaultExpr
			if def == nil {
				watFence(x.pos, "word parameter defaults")
			}
			e.expr(def)
			if t == unitType {
				e.line("i32.const 0")
			}
			continue
		}
		if t == unitType {
			if x.word != nil {
				e.line("i32.const 0")
				continue
			}
			e.line("ref.null eq")
			continue
		}
		e.envGet(i, t)
	}
	if x.word != nil {
		e.line("call " + watWordName(x.word))
	} else if x.binding != nil {
		// re-partial: the filled args and the target (arg 0) are on the
		// stack; call_ref through the target's own signature (§3b)
		targetParams, targetResult, _ := functionTypeParts(x.binding.typ)
		specs := make([]watSpec, len(targetParams))
		for i, p := range targetParams {
			specs[i] = watSpecOf(p)
		}
		cloSpec := watSpecOf(targetResult)
		if isUnitValue(targetResult) {
			cloSpec = watCloVoid
		}
		cloName := e.cloType(specs, cloSpec)
		e.line("local.get " + tgt)
		e.line("ref.as_non_null")
		e.line("struct.get " + watTypeClosure + " $fn")
		e.line("ref.cast (ref " + cloName + ")")
		e.line("call_ref " + cloName)
		if !isUnitValue(targetResult) {
			e.castFromEqref(targetResult)
		}
	} else {
		e.partialThunk = true
		e.builtinCore(x)
		if isResult(fnResult) {
			e.stamp(x.text, x.pos)
		}
		e.partialThunk = false
	}
	e.thunks = append(e.thunks, e.funcText(name, params, result))
	e.thunkNames = append(e.thunkNames, name)
}

// cloType names a function value's signature. The preludes hold those of up to
// two parameters; the program writes out the longer ones it uses (#543).
func (e *watEmitter) cloType(params []watSpec, result watSpec) string {
	name := watCloType(params, result)
	if len(params) > 2 && !slices.ContainsFunc(e.cloTypes, func(row string) bool { return strings.HasPrefix(row, "(type "+name+" ") }) {
		row := "(type " + name + " (func (param (ref " + watTypeClosure + "))"
		for _, p := range params {
			row += " (param " + watReprType(p) + ")"
		}
		if result != watCloVoid {
			row += " (result " + watReprType(result) + ")"
		}
		e.cloTypes = append(e.cloTypes, row+"))")
	}
	return name
}

func (e *watEmitter) emitCloTypes(out *strings.Builder) {
	if len(e.cloTypes) > 0 {
		fmt.Fprintf(out, "\n;; function values of three parameters and more\n%s\n", strings.Join(e.cloTypes, "\n"))
	}
}

// closureInvoke emits a fully-applied call of a bound closure: the closure
// itself is argument 0, the args follow, then the typed funcref and call_ref
// (DESIGN-M2 §4c; stack order — the funcref is call_ref's last operand).
// A Unit result casts to the grid's void row and leaves nothing behind
// (DESIGN-M4 §3a).
func (e *watEmitter) closureInvoke(x *expression) {
	fnParams, fnResult, _ := functionTypeParts(x.binding.typ)
	specs := make([]watSpec, len(fnParams))
	for i, p := range fnParams {
		specs[i] = watSpecOf(p)
	}
	cloSpec := watSpecOf(fnResult)
	if isUnitValue(fnResult) {
		cloSpec = watCloVoid
	}
	cloName := e.cloType(specs, cloSpec)
	clo := e.callee(x)
	e.line("local.get " + clo)
	e.line("ref.as_non_null")
	for _, arg := range x.args {
		e.expr(arg)
		if isUnitValue(arg.typ) {
			e.line("ref.null eq") // Unit has no value; the eq param carries null
		}
	}
	e.markInvocation(x.pos)
	e.line("local.get " + clo)
	e.line("struct.get " + watTypeClosure + " $fn")
	e.line("ref.cast (ref " + cloName + ")")
	e.line("call_ref " + cloName)
	if !isUnitValue(fnResult) {
		e.castFromEqref(fnResult)
	}
}

// watThunkableBuiltin reports whether a builtin partial can be thunked: the
// emitter-supported text family plus int.to-string and print (the §3a
// flagship Unit-closure witness `print _`; others fence by name).
func watThunkableBuiltin(text string) bool {
	switch text {
	case "text.reverse", "text.length", "text.slice", "text.index-of", "text.contains",
		"text.upper", "text.lower", "text.trim", "text.split", "text.lines", "text.join", "text.replace",
		"text.replace-once", "text.between",
		"text.starts-with", "text.ends-with", "text.line-count", "text.word-count", "list.contains",
		"text.to-int", "int.to-string", "int.mod-floor", "print", "console.write", "list.slice",
		"bytes.empty", "bytes.from-list", "bytes.to-list", "bytes.length", "bytes.at",
		"bytes.slice", "bytes.concat", "bytes.from-utf8", "bytes.to-utf8", "bytes.to-utf8-lossy",
		"file.write-bytes", "map.get",
		"json.field", "json.at", "json.text", "json.int", "json.bool", "json.list", "json.object",
		"buffer.add-line", "buffer.append", "buffer.append-bytes", "buffer.clear",
		"buffer.line-count", "buffer.line", "buffer.set-line", "buffer.to-text",
		"buffer.to-bytes", "buffer.to-text-lossy", "buffer.byte-length",
		"error.new", "error.wrap", "error.cause", "error.code", "error.message",
		"error.detail", "error.operation", "error.file", "error.line", "error.column",
		"value.show":
		return true
	}
	return false
}

// builtinCore emits a builtin's call lines with every argument already on
// the stack (used by thunk bodies; args were env-unboxed or param-loaded).
func (e *watEmitter) builtinCore(x *expression) {
	switch x.text {
	case "json.field", "json.text", "json.int", "json.bool", "json.list", "json.object":
		e.line("call " + watJsonFieldWords[x.text])
	case "json.at":
		e.line("call " + watJsonAt)
	case "error.new", "error.wrap", "error.cause", "error.code", "error.message",
		"error.detail", "error.operation", "error.file", "error.line", "error.column":
		e.errorWord(x)
	case "text.reverse":
		e.line("call " + watTextReverse)
	case "text.length":
		e.line("array.len")
		e.line("i64.extend_i32_u")
	case "text.slice":
		if len(x.args) == 2 {
			e.line("i64.const 9223372036854775807") // omitted end: the end of the text
		}
		e.line("call " + watTextSlice)
	case "text.index-of":
		e.line("call " + watTextIndexOf)
	case "text.contains":
		e.line("call " + watTextContains)
	case "text.upper":
		e.line("call " + watTextUpper)
	case "text.lower":
		e.line("call " + watTextLower)
	case "text.trim":
		e.line("call " + watTextTrim)
	case "text.split":
		e.line("call " + watTextSplit)
	case "text.lines":
		e.line("call " + watTextLines)
	case "text.join":
		e.line("call " + watTextJoin)
	case "text.replace":
		e.line("call " + watTextReplace)
	case "text.replace-once":
		e.line("call " + watTextReplaceOnce)
	case "text.between":
		e.line("call " + watTextBetween)
	case "map.get":
		k, v := e.mapSpecs(x)
		e.line("call " + watMapGet(k, v))
		if isUnitValue(x.typ) {
			e.line("drop")
		} else if v == watSpecRef {
			e.castFromEqref(x.typ)
		}
	case "text.starts-with":
		e.line("call " + watTextStartsWith)
	case "text.ends-with":
		e.line("call " + watTextEndsWith)
	case "text.line-count":
		e.line("call " + watTextLineCount)
	case "text.word-count":
		e.line("call " + watTextWordCount)
	case "text.to-int":
		e.line("call " + watTextToInt)
	case "int.to-string":
		e.line("call " + watIntToString)
	case "int.mod-floor":
		e.line("call " + watIntModFloor)
	case "list.contains":
		_, inner, _ := collectionInner(x.args[0].typ)
		e.line("call " + watListContains(watSpecOf(inner)))
	case "list.slice":
		_, inner, _ := collectionInner(x.args[0].typ)
		if len(x.args) == 2 {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watListSlice(watSpecOf(inner)))
	case "bytes.empty":
		e.line("call " + watBytesEmpty)
	case "bytes.from-list":
		e.line("call " + watBytesFromList)
	case "bytes.to-list":
		e.line("call " + watBytesToList)
	case "bytes.length":
		e.line("call " + watBytesLength)
	case "bytes.at":
		if x.checkedCollection {
			e.line("call " + watBytesAtChecked)
		} else {
			e.line("call " + watBytesAtPlain)
		}
	case "bytes.slice":
		e.line("call " + watBytesSlice)
	case "bytes.concat":
		if x.checkedCollection {
			e.line("call " + watBytesConcatChecked)
		} else {
			e.line("call " + watBytesConcatPlain)
		}
	case "bytes.from-utf8":
		e.line("call " + watBytesFromUTF8)
	case "bytes.to-utf8":
		e.line("call " + watBytesToUTF8)
	case "bytes.to-utf8-lossy":
		e.line("call " + watBytesToUTF8Lossy)
	case "value.show":
		e.emitShowCore(x)
	case "print":
		e.printCore(x, true)
	case "console.write":
		e.line("call " + watPrintStr)
	case "file.close":
		e.line("call " + watFileClose)
	case "file.write":
		if len(x.args) < 3 {
			e.line("i32.const 0") // omitted append default: false
		}
		e.line("call " + watFileWrite)
	case "file.write-bytes":
		if len(x.args) < 3 {
			e.line("i32.const 0") // omitted append default: false
		}
		e.line("call " + watFileWriteBytes)
	case "buffer.add-line":
		e.line("call " + watBufferAddLine)
	case "buffer.append":
		e.line("call " + watBufferAppend)
	case "buffer.append-bytes":
		e.line("call " + watBufferAppendBytes)
	case "buffer.clear":
		e.line("call " + watBufferClear)
	case "buffer.line-count":
		e.line("call " + watBufferLineCount)
	case "buffer.line":
		if x.checkedCollection {
			e.line("call " + watBufferLine)
		} else {
			e.line("call " + watBufferLinePlain)
		}
	case "buffer.set-line":
		if x.checkedCollection {
			e.line("call " + watBufferSetLine)
		} else {
			e.line("call " + watBufferSetLinePlain)
		}
	case "buffer.to-text":
		e.line("call " + watBufferToText)
	case "buffer.to-bytes":
		e.line("call " + watBufferToBytes)
	case "buffer.to-text-lossy":
		e.line("call " + watBufferToTextLossy)
	case "buffer.byte-length":
		e.line("call " + watBufferByteLength)
	default:
		watFence(x.pos, x.text)
	}
}

func (e *watEmitter) wordCall(x *expression) {
	w := x.word
	// Omitted trailing parameters expand their declared defaults inline at
	// the call site, afresh on each call (#534); the checker guarantees
	// every omitted parameter has one.
	for i, p := range w.params {
		if i < len(x.args) {
			e.expr(x.args[i])
		} else {
			if p.defaultExpr == nil {
				watFence(x.pos, "word parameter defaults")
			}
			e.expr(p.defaultExpr)
		}
		if p.typ == unitType {
			e.line("i32.const 0") // Unit parameter placeholder (§2)
		}
	}
	e.line("call " + watWordName(w))
}

// constructorCall builds records (positional or all-named; named arguments
// evaluate in source order, stored in field order) and choice variants.
func (e *watEmitter) constructorCall(x *expression) {
	r := x.record
	if r.choice {
		if r == builtinOption {
			if x.variant == 0 {
				e.line("struct.new " + watTypeNone)
				return
			}
			payload := x.typeArg
			if payload == "" {
				for _, a := range x.args {
					if a.kind != "flow-value" {
						payload = a.typ
						break
					}
				}
			}
			e.expr(x.args[len(x.args)-1])
			if payload == unitType {
				e.line("ref.null eq")
			}
			e.line("struct.new " + watSomeType(watSpecOf(payload)))
			return
		}
		v := &r.variants[x.variant]
		e.variantPadding(x.variant)
		for i := range v.fields {
			e.expr(x.args[i])
			if v.fields[i].typ == unitType {
				e.line("ref.null eq")
			}
		}
		e.line("struct.new " + watVariantName(r, x.variant))
		return
	}
	// Omitted trailing fields expand their declared defaults inline at the
	// constructor call, afresh per record (#534); inside a json/xml def
	// thunk that expansion is still lazy because the thunk itself is.
	if len(x.argNames) == 0 {
		for i := range r.fields {
			if i < len(x.args) {
				e.expr(x.args[i])
			} else {
				e.expr(r.fields[i].defaultExpr)
			}
			if r.fields[i].typ == unitType {
				e.line("ref.null eq")
			}
		}
		e.line("struct.new " + watRecordName(r))
		return
	}
	// All-named: evaluate in source order into per-field temporaries, then
	// build the struct in declaration order (eval evaluates args, then
	// scatters them through argFields).
	at := make([]int, len(r.fields))
	for j, field := range x.argFields {
		at[field] = j
	}
	tmps := make([]string, len(r.fields))
	for j, arg := range x.args {
		field := x.argFields[j]
		e.expr(arg)
		if r.fields[field].typ == unitType {
			continue
		}
		tmps[field] = e.temp(fmt.Sprintf("ctor%s_%d", e.nextID(), field), e.watLocalType(r.fields[field].typ))
		e.line("local.set " + tmps[field])
	}
	for i := range r.fields {
		if r.fields[i].typ == unitType {
			e.line("ref.null eq")
			continue
		}
		if tmps[i] != "" {
			e.line("local.get " + tmps[i])
		} else {
			e.expr(r.fields[i].defaultExpr)
		}
	}
	e.line("struct.new " + watRecordName(r))
}

func (e *watEmitter) builtinCall(x *expression) {
	switch x.text {
	case "value.show":
		e.emitShowCall(x)
	case "print":
		e.printCall(x)
	case "console.write":
		// Raw stdout text: the existing print staging without the newline.
		e.expr(x.args[0])
		e.line("call " + watPrintStr)
	case "int.to-string":
		e.expr(x.args[0])
		e.line("call " + watIntToString)
	case "int.mod-floor":
		// The prelude helper floors the remainder and fails code 29 on a
		// zero modulus.
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watIntModFloor)
	case "int.and", "int.or", "int.xor":
		// Unchecked limbwise bit ops (#231): inline i64 instructions, the
		// text.length pattern — no prelude helper needed without checks.
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line(map[string]string{
			"int.and": "i64.and",
			"int.or":  "i64.or",
			"int.xor": "i64.xor",
		}[x.text])
	case "int.shift-left", "int.shift-right":
		// The prelude helpers fence the count (int-shift-count, the 64-bit
		// build's int-shift-width) and check shift-left's overflow (#231).
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + map[string]string{
			"int.shift-left":  watIntShl,
			"int.shift-right": watIntShr,
		}[x.text])
	case "duration.new":
		e.expr(x.args[0]) // passthrough: Duration is Int's unboxed i64 repr
	case "duration.from-milliseconds":
		// the prelude range-checks before multiplying (fixed fail code 25);
		// Duration is Int's unboxed i64 repr, so the result flows through
		e.expr(x.args[0])
		e.line("call " + watDurationFromMs)
	case "duration.to-milliseconds":
		// time.Duration.Milliseconds is int64 division truncating toward
		// zero — i64.div_s, also at the MinInt64 edge; no helper needed
		e.expr(x.args[0])
		e.line("i64.const 1000000")
		e.line("i64.div_s")
	case "duration.parse":
		e.expr(x.args[0])
		e.line("call " + watDurationParse)
	case "duration.to-string":
		e.expr(x.args[0])
		e.line("call " + watDurationToString)
	case "read-line":
		e.expr(x.args[0])
		e.line("call " + watReadLine)
	case "console.read-all":
		e.line("call " + watReadAll)
	case "fail":
		// fail(code, message) builds error.new's Error at the fail call
		// and leaves through the same word exit a propagating try takes
		// (the top level traps with the message, as an unhandled try).
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("ref.null $zhex_map_str_ref")
		if e.readsPlace {
			e.stringConst("error.new")
			e.pushPlace(x.pos)
		} else {
			e.line("ref.null $zhex_string")
			e.line("ref.null $zhex_string")
			e.line("i32.const 0")
			e.line("i32.const 0")
		}
		e.line("call $zhex_error_new")
		tmp := e.temp("errarg", e.watLocalType(errorType))
		e.line("local.set " + tmp)
		e.line("i32.const 1")
		e.line("local.get " + tmp)
		e.line("struct.new " + watTypeResult)
		res := e.temp("res", "(ref null "+watTypeResult+")")
		e.line("local.set " + res)
		e.emitResultUnwrap(res, unitType)
		e.line("unreachable") // the unwrap always exits; value positions stay polymorphic
	case "error.new", "error.wrap", "error.cause", "error.code", "error.message",
		"error.detail", "error.operation", "error.file", "error.line", "error.column":
		for _, a := range x.args {
			e.expr(a)
		}
		e.errorWord(x)
	case "file.join":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watPathJoin)
	case "file.base", "file.extension", "file.directory-of":
		e.expr(x.args[0])
		e.line("call " + map[string]string{
			"file.base":         watPathBase,
			"file.extension":    watPathExtension,
			"file.directory-of": watPathDirOf,
		}[x.text])
	case "file.read":
		e.expr(x.args[0])
		e.line("call " + watFileRead)
	case "file.open":
		e.expr(x.args[0])
		e.line("call " + watFileOpen)
	case "file.read-line":
		e.expr(x.args[0])
		e.line("call " + watFileReadLine)
	case "file.close":
		e.expr(x.args[0])
		e.line("call " + watFileClose)
	case "file.write":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) > 2 {
			e.expr(x.args[2]) // an explicit append flag; defaults fill omissions
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileWrite)
	case "file.write-bytes":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) > 2 {
			e.expr(x.args[2])
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileWriteBytes)
	case "file.list":
		e.expr(x.args[0])
		e.line("call " + watFileList)
	case "file.exists":
		// the plain Bool form; the checked try/catch form fences with the
		// other checked collection operations (DESIGN-M3 §8)
		e.expr(x.args[0])
		e.line("call " + watFileExists)
	case "file.size":
		e.expr(x.args[0])
		e.line("call " + watFileSize)
	case "file.modified":
		// Deliberate browser/WASI fence: file.modified returns Instant, and
		// the compiled subset carries no temporal types beyond Duration.
		watFence(x.pos, x.text)
	// #335 byte reads: a deliberate browser/WASI scope fence, spelled out
	// beside the supported file words instead of left to the default. The
	// wasm host subset has no byte-read imports yet (DESIGN-M3 §8), so the
	// four words fail by name like file.free-space, and their Int trailing
	// defaults never reach pushBuiltinDefaults.
	case "file.read-bytes", "file.read-lossy", "file.open-bytes", "file.read-chunk":
		watFence(x.pos, x.text)
	case "file.make-folder":
		e.expr(x.args[0])
		if len(x.args) > 1 {
			e.expr(x.args[1]) // an explicit parents flag; defaults fill omissions
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileMakeFolder)
	case "file.delete":
		e.expr(x.args[0])
		e.line("call " + watFileDelete)
	case "file.delete-tree":
		e.expr(x.args[0])
		e.line("call " + watFileDeleteTree)
	case "file.move":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) > 2 {
			e.expr(x.args[2]) // an explicit overwrite flag; defaults fill omissions
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watFileMove)
	case "file.set-mode", "file.write-private", "file.make-folder-private", "file.make-temp-folder", "file.lock", "file.unlock":
		// Deliberate browser/WASI fence (#340): permission bits and advisory
		// locking ship on the interpreter and native targets only — no
		// fs_chmod/fs_lock host imports are added to this build.
		watFence(x.pos, x.text)
	case "proc.spawn", "proc.write-line", "proc.write-bytes", "proc.close-stdin", "proc.read-line", "proc.wait", "proc.ended", "proc.kill":
		// Deliberate browser/WASI fence (#352): child processes ship on the
		// interpreter and native targets only — no process host imports are
		// added to this build, and no Proc value can exist here.
		watFence(x.pos, x.text)
	case "bytes.empty":
		e.line("call " + watBytesEmpty)
	case "bytes.from-list":
		e.expr(x.args[0])
		e.line("call " + watBytesFromList)
	case "bytes.to-list":
		e.expr(x.args[0])
		e.line("call " + watBytesToList)
	case "bytes.length":
		e.expr(x.args[0])
		e.line("call " + watBytesLength)
	case "bytes.at":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if x.checkedCollection {
			e.line("call " + watBytesAtChecked)
		} else {
			e.line("call " + watBytesAtPlain)
		}
	case "bytes.slice":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.line("call " + watBytesSlice)
	case "bytes.concat":
		e.expr(x.args[0])
		if x.checkedCollection {
			e.line("call " + watBytesConcatChecked)
		} else {
			e.line("call " + watBytesConcatPlain)
		}
	case "bytes.from-utf8":
		e.expr(x.args[0])
		e.line("call " + watBytesFromUTF8)
	case "bytes.to-utf8":
		e.expr(x.args[0])
		e.line("call " + watBytesToUTF8)
	case "bytes.to-utf8-lossy":
		e.expr(x.args[0])
		e.line("call " + watBytesToUTF8Lossy)
	case "buffer.new":
		e.line("call " + watBufferNew)
	case "buffer.add-line":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watBufferAddLine)
	case "buffer.line-count":
		e.expr(x.args[0])
		e.line("call " + watBufferLineCount)
	case "buffer.line":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if x.checkedCollection {
			e.line("call " + watBufferLine)
		} else {
			e.line("call " + watBufferLinePlain)
		}
	case "buffer.set-line":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		if x.checkedCollection {
			e.line("call " + watBufferSetLine)
		} else {
			e.line("call " + watBufferSetLinePlain)
		}
	case "buffer.append":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watBufferAppend)
	case "buffer.append-bytes":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watBufferAppendBytes)
	case "buffer.clear":
		e.expr(x.args[0])
		e.line("call " + watBufferClear)
	case "buffer.byte-length":
		e.expr(x.args[0])
		e.line("call " + watBufferByteLength)
	case "buffer.to-bytes":
		e.expr(x.args[0])
		e.line("call " + watBufferToBytes)
	case "buffer.to-text":
		// the strict Result (#342): try/catch unwrap it like file.read
		e.expr(x.args[0])
		e.line("call " + watBufferToText)
	case "buffer.to-text-lossy":
		e.expr(x.args[0])
		e.line("call " + watBufferToTextLossy)
	case "json.field", "json.text", "json.int", "json.bool", "json.list", "json.object":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.builtinCore(x)
	case "json.at":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.builtinCore(x)
	case "json.parse":
		e.expr(x.args[0])
		e.line("call " + watJsonParse)
	case "json.encode":
		e.expr(x.args[0])
		if x.jsonSchema == nil {
			e.line("ref.null " + watTypeJsonSchema) // Json tree path: no schema
		} else {
			e.boxEnv(x.args[0].typ) // uniform eqref value, M1 boxing
			e.emitSchemaCall(x.jsonSchema)
		}
		e.line("call " + watJsonEncode)
	case "json.decode":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.boxEnv(x.args[1].typ) // uniform eqref defaults, M1 boxing
		e.emitSchemaCall(x.jsonSchema)
		e.line("call " + watJsonDecode)
	case "xml.decode":
		// mirrors json.decode (DESIGN-M4 §2): boxed defaults, the M3 schema
		// builder (which also registers node names for `expected <Type>`),
		// then the pure prelude decode; works as a flow step the same way.
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.boxEnv(x.args[1].typ)
		e.emitSchemaCall(x.jsonSchema)
		e.line("call " + watXmlDecode)
	case "env.get":
		e.expr(x.args[0])
		e.line("call " + watEnvGet) // Option<String> as a plain eq reference
	case "env.load":
		if len(x.args) > 0 { // the only builtin whose default can be the sole argument
			e.expr(x.args[0])
		}
		e.pushBuiltinDefaults(x)
		e.line("call " + watEnvLoad)
	case "ok":
		if len(x.args) == 0 {
			e.wrapSuccess(unitType)
			break
		}
		e.expr(x.args[0])
		e.wrapSuccess(x.args[0].typ)
	case "err":
		e.expr(x.args[0])
		tmp := e.temp("errarg", e.watLocalType(errorType))
		e.line("local.set " + tmp)
		e.line("i32.const 1")
		e.line("local.get " + tmp)
		e.line("struct.new " + watTypeResult)
	case "list.new":
		_, inner, _ := collectionInner(x.typ)
		e.line("call " + watListNew(watSpecOf(inner)))
	case "list.append":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		if isUnitValue(inner) {
			e.line("ref.null eq")
		}
		e.line("call " + watListAppend(watSpecOf(inner)))
	case "list.length":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListLength(watSpecOf(inner)))
	case "list.is-empty":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListLength(watSpecOf(inner)))
		e.line("i64.eqz")
	case "list.contains":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListContains(watSpecOf(inner)))
	case "list.first", "list.last":
		// the end words (plain form only; try/catch fence with the other
		// checked collection operations): first/last read index 0 / len-1
		// through the plain get.
		_, inner, _ := collectionInner(x.inputType)
		spec := watSpecOf(inner)
		e.expr(x.args[0])
		e.line("call " + map[string]string{
			"list.first": watListFirst(spec),
			"list.last":  watListLast(spec),
		}[x.text])
		if spec == watSpecRef && !isUnitValue(inner) {
			e.castFromEqref(inner)
		}
	case "list.slice":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) == 3 {
			e.expr(x.args[2])
		} else {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watListSlice(watSpecOf(inner)))
	case "array.new":
		_, inner, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		if isUnitValue(inner) {
			e.line("ref.null eq")
		}
		e.line("call " + watArrayNew(watSpecOf(inner)))
	case "array.length":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watArrayLength(watSpecOf(inner)))
	case "text.reverse", "text.upper", "text.lower", "text.trim", "text.line-count", "text.word-count":
		e.expr(x.args[0])
		e.line("call " + map[string]string{
			"text.reverse":    watTextReverse,
			"text.upper":      watTextUpper,
			"text.lower":      watTextLower,
			"text.trim":       watTextTrim,
			"text.line-count": watTextLineCount,
			"text.word-count": watTextWordCount,
		}[x.text])
	case "text.length":
		// Inlined: the string is a code-point array (DESIGN-M2 §1).
		e.expr(x.args[0])
		e.line("array.len")
		e.line("i64.extend_i32_u")
	case "text.slice":
		e.expr(x.args[0])
		e.expr(x.args[1])
		if len(x.args) == 3 {
			e.expr(x.args[2])
		} else {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watTextSlice)
	case "text.index-of":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextIndexOf)
	case "text.contains":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextContains)
	case "text.lines":
		e.expr(x.args[0])
		e.line("call " + watTextLines)
	case "text.split":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextSplit)
	case "text.join":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextJoin)
	case "text.replace":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.line("call " + watTextReplace)
	case "text.replace-once":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.builtinCore(x)
	case "text.between":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.builtinCore(x)
	case "text.starts-with":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextStartsWith)
	case "text.ends-with":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watTextEndsWith)
	case "text.to-int":
		e.expr(x.args[0])
		e.line("call " + watTextToInt)
	case "map.length":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapLength(k, v))
	case "map.contains":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapContains(k, v))
	case "map.get":
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		if isUnitValue(x.args[2].typ) {
			e.line("ref.null eq")
		}
		e.builtinCore(x)
	case "map.put":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		if isUnitValue(x.args[2].typ) {
			e.line("ref.null eq")
		}
		e.line("call " + watMapPut(k, v)) // returns the same map (flows)
	case "map.remove":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapRemove(k, v)) // returns the same map (flows)
	case "map.merge":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0]) // target (only the target is guarded)
		e.expr(x.args[1])
		e.line("call " + watMapMerge(k, v)) // returns the target
	case "map.keys":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapKeys(k, v))
	case "map.values":
		k, v := e.mapSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapValues(k, v))
	case "set.new":
		// A zero-arg word has no inputType; the result type names the domain.
		elemType, _ := setTypes(x.typ)
		e.line("call " + watMapNew(mapKeySpec(elemType), watSpecRef)) // the degenerate map: keys, no payload
	case "set.add":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("ref.null eq")             // no payload: the member is the key
		e.line("call " + watMapPut(k, v)) // present member is a payload rewrite
	case "set.remove":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapRemove(k, v)) // returns the same set (flows)
	case "set.contains":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watMapContains(k, v))
	case "set.length":
		k, v := e.setSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watMapLength(k, v))
	case "set.values":
		k, _ := e.setSpecs(x)
		e.expr(x.args[0])
		e.line("call " + watSetValues(k))
	case "list.map":
		if _, cbResult, _ := functionTypeParts(x.args[1].typ); isUnitValue(cbResult) {
			// no void-result row exists in the callback grid (DESIGN-M4 §3a)
			watFence(x.pos, "callbacks with Unit results")
		}
		_, in, _ := collectionInner(x.inputType)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.markInvocation(x.pos)
		e.line("call " + watListMap(watSpecOf(in), watSpecOf(out)))
	case "list.filter":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListFilter(watSpecOf(in)))
	case "list.fold":
		if _, stepResult, _ := functionTypeParts(x.args[2].typ); isUnitValue(stepResult) {
			watFence(x.pos, "callbacks with Unit results") // no void row (§3a)
		}
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.markInvocation(x.pos)
		e.line("call " + watListFold(watSpecOf(in), watSpecOf(x.args[1].typ)))
		e.castFromEqref(x.args[1].typ) // the fold helper returns (ref null eq)
	case "list.find":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListFind(watSpecOf(in)))
	case "list.any":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListAny(watSpecOf(in)))
	case "list.all":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListAll(watSpecOf(in)))
	case "list.sort":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListSort(watSpecOf(in)))
	case "list.sort-by":
		_, in, _ := collectionInner(x.inputType)
		_, key, _ := functionTypeParts(x.args[1].typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListSortBy(watSpecOf(in), watSpecOf(key)))
	case "list.concat":
		_, inner, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.line("call " + watListConcat(watSpecOf(inner)))
	case "list.append-all":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListAppendAll(watSpecOf(inner)))
	case "list.reverse":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListReverse(watSpecOf(inner)))
	case "list.remove-at":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListRemoveAt(watSpecOf(inner)))
	case "list.unique":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListUnique(watSpecOf(inner)))
	case "list.map-indexed":
		if _, cbResult, _ := functionTypeParts(x.args[1].typ); isUnitValue(cbResult) {
			watFence(x.pos, "callbacks with Unit results")
		}
		_, in, _ := collectionInner(x.inputType)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.markInvocation(x.pos)
		e.line("call " + watListMapIndexed(watSpecOf(in), watSpecOf(out)))
	case "list.zip-with":
		if _, cbResult, _ := functionTypeParts(x.args[2].typ); isUnitValue(cbResult) {
			watFence(x.pos, "callbacks with Unit results")
		}
		_, inA, _ := collectionInner(x.args[0].typ)
		_, inB, _ := collectionInner(x.args[1].typ)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.markInvocation(x.pos)
		e.line("call " + watListZipWith(watSpecOf(inA), watSpecOf(inB), watSpecOf(out)))
	case "list.sort-with":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListSortWith(watSpecOf(in)))
	case "list.try-map":
		_, in, _ := collectionInner(x.inputType)
		innerResult, _ := resultInner(x.typ)
		_, out, _ := collectionInner(innerResult)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.markInvocation(x.pos)
		e.line("call " + watListTryMap(watSpecOf(in), watSpecOf(out)))
	case "array.select":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watArraySelect(watSpecOf(in)))
	default:
		watFence(x.pos, x.text)
	}
}

// pushBuiltinDefaults emits the constant trailing defaults a builtin call
// site omitted, mirroring eval's runtime append from builtinTrailingDefaults
// (the values are constants, so emission is static). Each default renders by
// its table row's declared kind: a value struct cannot tell an Int 0 from
// Bool false or an empty String, and guessing from the value once rendered a
// default as a neighbouring argument's type.
func (e *watEmitter) pushBuiltinDefaults(x *expression) {
	d, ok := builtinTrailingDefaults[x.text]
	if !ok || len(x.args) >= d.arity {
		return
	}
	first := len(x.args) - (d.arity - len(d.values))
	for _, v := range d.values[first:] {
		switch d.kind {
		case intType:
			// the WAT lane carries Ints as i64; a default wider than that
			// fences like a wide literal instead of truncating
			if !v.number.Fits64() {
				watFence(x.pos, "integers beyond the signed 64-bit range")
			}
			e.linef("i64.const %d", v.number.AsInt64())
		case stringType:
			e.stringConst(v.text)
		default:
			if v.boolean {
				e.line("i32.const 1")
			} else {
				e.line("i32.const 0")
			}
		}
	}
}

// emitSchemaCall pushes one decode-schema reference for a typed json call
// site — `call $zjson_schema<N>` — and queues the builder function plus the
// make/get thunks its record nodes need: one per call site, no caching
// (DESIGN-M3 §6; the schema's func fields are watnames_m3's flagged
// deviation).
func (e *watEmitter) emitSchemaCall(s *jsonSchema) {
	name := watJsonSchemaBuilder(e.nextIDInt())
	e.appendSchemaFuncs(name, s)
	e.line("call " + name)
}

// appendSchemaFuncs emits the $zjson_schema<N> builder (post-order node
// construction, one local per schema node) and, per record node, the
// $zjson_make<N>/get<N> thunks converting between the record struct and the
// boxed-fields eqref array. Everything lands in the thunks section.
func (e *watEmitter) appendSchemaFuncs(name string, root *jsonSchema) {
	savedB, savedDepth := e.b, e.depth
	savedLocals, savedCount := e.locals, e.localCount
	savedBindings, savedTemps := e.bindings, e.temps
	e.b.Reset()
	e.depth, e.locals, e.localCount = 1, nil, 0
	e.bindings, e.temps = map[*binding]string{}, map[string]string{}
	defer func() {
		e.b, e.depth = savedB, savedDepth
		e.locals, e.localCount = savedLocals, savedCount
		e.bindings, e.temps = savedBindings, savedTemps
	}()

	leafKind := map[string]int{"int": watJsonSchemaInt, "bool": watJsonSchemaBool, "string": watJsonSchemaString}
	innerKind := map[string]int{"list": watJsonSchemaList, "map": watJsonSchemaMap, "option": watJsonSchemaOption}
	var records []struct {
		thunk  string
		isMake bool
		r      *recordType
	}
	// defs are the field defaults the types declare: one thunk each, so a
	// decode fills an omitted field afresh per record (#488).
	var defs []struct {
		thunk string
		expr  *expression
		typ   valueType
	}
	nodes := 0
	newLocal := func(typ string) string {
		local := fmt.Sprintf("$sn%d", nodes)
		nodes++
		e.locals = append(e.locals, local+" (ref null "+typ+")")
		return local
	}
	// Each schema node registers its Zhex type name beside the node ref in
	// the M4 names table (reset per build): the xml decode renders
	// `expected <Type>` failures with the interpreter's jsonSchema.typ
	// string — record names and aliases included — and nothing else reads
	// it (DESIGN-M4 §2b).
	e.locals = append(e.locals, "$zxml_tname (ref null "+watTypeString+")")
	e.line("(global.set " + watXmlNames + " (ref.null " + watTypeArrRef + "))")
	var build func(s *jsonSchema) string
	build = func(s *jsonSchema) string {
		local := newLocal(watTypeJsonSchema)
		switch s.kind {
		case "int", "bool", "string":
			e.linef("i32.const %d", leafKind[s.kind])
			e.line("ref.null " + watTypeJsonSchema)
			e.line("ref.null " + watTypeArrRef)
			e.line("ref.null " + watTypeJsonMakeFn)
			e.line("ref.null " + watTypeJsonGetFn)
		case "list", "map", "option":
			child := build(s.element)
			e.linef("i32.const %d", innerKind[s.kind])
			e.line("local.get " + child)
			e.line("ref.null " + watTypeArrRef)
			e.line("ref.null " + watTypeJsonMakeFn)
			e.line("ref.null " + watTypeJsonGetFn)
		case "record":
			r := e.byID[string(s.typ)]
			if r == nil {
				watFence(e.pos, string(s.typ))
			}
			children := make([]string, len(s.fields))
			for i := range s.fields {
				children[i] = build(s.fields[i].schema)
			}
			for i, f := range s.fields {
				e.stringConst(f.name)
				e.line("local.get " + children[i])
				if f.defExpr != nil {
					defThunk := watJsonDefThunk(e.nextIDInt())
					defs = append(defs, struct {
						thunk string
						expr  *expression
						typ   valueType
					}{defThunk, f.defExpr, r.fields[i].typ})
					e.line("ref.func " + defThunk)
				} else {
					e.line("ref.null " + watTypeJsonDefFn)
				}
				e.line("struct.new " + watTypeJsonField)
			}
			e.linef("array.new_fixed %s %d", watTypeArrRef, len(s.fields))
			arr := newLocal(watTypeArrRef)
			e.line("local.set " + arr)
			id := e.nextIDInt()
			makeName, getName := watJsonMakeThunk(id), watJsonGetThunk(id)
			records = append(records, struct {
				thunk  string
				isMake bool
				r      *recordType
			}{makeName, true, r})
			records = append(records, struct {
				thunk  string
				isMake bool
				r      *recordType
			}{getName, false, r})
			e.linef("i32.const %d", watJsonSchemaRecord)
			e.line("ref.null " + watTypeJsonSchema)
			e.line("local.get " + arr)
			e.line("ref.func " + makeName)
			e.line("ref.func " + getName)
		default:
			watFence(e.pos, "json schema "+s.kind)
		}
		e.line("struct.new " + watTypeJsonSchema)
		e.line("local.set " + local)
		e.stringConst(string(s.typ))
		e.line("local.set $zxml_tname")
		e.line("(global.set " + watXmlNames + " (call $zjson_arr_push (global.get " + watXmlNames + ") (local.get " + local + ")))")
		e.line("(global.set " + watXmlNames + " (call $zjson_arr_push (global.get " + watXmlNames + ") (local.get $zxml_tname)))")
		return local
	}
	rootLocal := build(root)
	e.line("local.get " + rootLocal)
	e.line("ref.as_non_null")
	e.thunks = append(e.thunks, e.funcText(name, nil, "(ref "+watTypeJsonSchema+")"))
	for _, rec := range records {
		// The thunks take everything through their params — no locals of
		// their own, so the builder's $sn locals must not leak into them —
		// and both are declared with the shared functype index: wasm-tools
		// does not match a separately declared, structurally identical
		// signature against the schema field's (ref null $zjson_*_fn).
		e.b.Reset()
		e.locals = nil
		if rec.isMake {
			// make: read the boxed fields in declaration order, unbox, and
			// build the record struct.
			for i, f := range rec.r.fields {
				e.line("local.get $f")
				e.linef("i32.const %d", i)
				e.line("array.get " + watTypeArrRef)
				e.unboxPayload(f.typ)
			}
			e.line("struct.new " + watRecordName(rec.r))
			e.thunks = append(e.thunks, e.funcText(rec.thunk,
				[]string{"(type " + watTypeJsonMakeFn + ")", "(param $f (ref " + watTypeArrRef + "))"}, "(ref null eq)"))
		} else {
			// get: read each field (re-casting the receiver per read), box,
			// and return the fields array.
			for i, f := range rec.r.fields {
				e.line("local.get $v")
				e.linef("ref.cast (ref %s)", watRecordName(rec.r))
				e.linef("struct.get %s $f%d", watRecordName(rec.r), i)
				e.boxEnv(f.typ)
			}
			e.linef("array.new_fixed %s %d", watTypeArrRef, len(rec.r.fields))
			e.thunks = append(e.thunks, e.funcText(rec.thunk,
				[]string{"(type " + watTypeJsonGetFn + ")", "(param $v (ref null eq))"}, "(ref null "+watTypeArrRef+")"))
		}
		e.thunkNames = append(e.thunkNames, rec.thunk) // ref.func targets must be declared
	}
	for _, d := range defs {
		// def: evaluate the type's field default, box it like a get-thunk
		// field, and return it; the decode walk calls it per omitted field.
		e.b.Reset()
		e.locals = nil
		e.bindings, e.temps = map[*binding]string{}, map[string]string{}
		e.expr(d.expr)
		e.boxEnv(d.typ)
		e.thunks = append(e.thunks, e.funcText(d.thunk,
			[]string{"(type " + watTypeJsonDefFn + ")"}, "(ref null eq)"))
		e.thunkNames = append(e.thunkNames, d.thunk)
	}
}

// printCall emits print for the printable types (Int, Bool, String, Unit,
// Duration). Since M3 the module owns the newline: every path composes into
// $zhex_print_line, and the host's print import sends raw bytes
// (DESIGN-M3 §1 Surprises 2).
func (e *watEmitter) printCall(x *expression) {
	e.expr(x.args[0])
	e.printCore(x, false)
}

// printCore emits print's lines with the argument already on the stack —
// shared by direct calls and the `print _` partial's thunk body (DESIGN-M4
// §3a). A thunk's Unit parameter carries a null placeholder the core drops;
// an expression of Unit pushes nothing, so only the thunk drops.
func (e *watEmitter) printCore(x *expression, stackHasArg bool) {
	switch x.inputType {
	case intType:
		e.line("call " + watIntToString)
		e.line("call " + watPrintLine)
	case stringType:
		e.line("call " + watPrintLine)
	case boolType:
		e.line("if")
		e.depth++
		e.stringConst("true")
		e.line("call " + watPrintLine)
		e.depth--
		e.line("else")
		e.depth++
		e.stringConst("false")
		e.line("call " + watPrintLine)
		e.depth--
		e.line("end")
	case bytesType:
		e.line("call " + watBytesSummary)
		e.line("call " + watPrintLine)
	case unitType:
		if stackHasArg {
			e.line("drop")
		}
		e.stringConst("")
		e.line("call " + watPrintLine)
	default:
		if isInlineRecordType(x.inputType) {
			e.line("call " + watInlinePrintName(x.inputType))
			e.line("call " + watPrintLine)
			return
		}
		watFence(x.pos, "print of "+string(x.inputType))
	}
}

// fieldExpr emits the postfix field chain after any postfix receiver —
// xs[0].a.b — walking struct.gets exactly like nameExpr's dotted path.
func (e *watEmitter) fieldExpr(x *expression) {
	e.expr(x.left)
	t := x.left.typ
	for at, idx := range x.fields {
		var structName string
		var fieldType valueType
		if fields, ok := inlineRecordFields(t); ok {
			structName = watInlineName(t)
			fieldType = fields[idx].typ
		} else {
			r := e.byID[string(t)]
			if r == nil || r.choice {
				watFence(x.pos, string(t))
			}
			structName = watRecordName(r)
			fieldType = r.fields[idx].typ
		}
		if at == len(x.fields)-1 {
			if fieldType == unitType {
				e.line("drop")
				return // a Unit field carries no value
			}
			e.linef("struct.get %s $f%d", structName, idx)
			e.assertNonNull(fieldType)
			return
		}
		e.linef("struct.get %s $f%d", structName, idx)
		t = fieldType
	}
}

// indexExpr emits a plain list/array read (or a map lookup returning an
// Option); the checked List read is a Result helper (DESIGN-M4 §4) while
// checked Array reads and all checked writes stay fenced.
func (e *watEmitter) sliceExpr(x *expression) {
	if x.left.typ == bytesType {
		e.expr(x.left)
		if x.args[0] != nil {
			e.expr(x.args[0])
		} else {
			e.line("i64.const 0")
		}
		if x.args[1] != nil {
			e.expr(x.args[1])
		} else {
			e.line("i64.const 9223372036854775807")
		}
		e.line("call " + watBytesSlice)
		return
	}
	_, inner, _ := collectionInner(x.left.typ)
	e.expr(x.left)
	if x.args[0] != nil {
		e.expr(x.args[0])
	} else {
		e.line("i64.const 0")
	}
	if x.args[1] != nil {
		e.expr(x.args[1])
	} else {
		e.line("i64.const 9223372036854775807")
	}
	e.line("call " + watListSlice(watSpecOf(inner)))
}

func (e *watEmitter) indexExpr(x *expression) {
	if x.left.typ == bytesType {
		e.expr(x.left)
		e.expr(x.args[0])
		if x.checkedIndex {
			e.line("call " + watBytesAtChecked)
			e.stamp("bytes.at", x.pos)
		} else {
			e.line("call " + watBytesAtPlain)
		}
		return
	}
	if keyType, valType, isMap := mapTypes(x.left.typ); isMap {
		// a lookup is never checked: a catch behind it takes the Option (#520)
		k, v := mapKeySpec(keyType), watSpecOf(valType)
		e.expr(x.left)
		e.expr(x.args[0])
		e.line("call " + watMapLookup(k, v)) // Option as a plain eq reference
		return
	}
	if x.checkedIndex {
		kind, inner, ok := collectionInner(x.left.typ)
		if !ok {
			watFence(x.pos, string(x.left.typ))
		}
		if kind != "List" {
			watFence(x.pos, "checked index reads") // arrays stay fenced (§4)
		}
		e.expr(x.left)
		e.expr(x.args[0])
		e.line("call " + watListGetChecked(watSpecOf(inner)))
		e.stamp("list.index", x.pos)
		return
	}
	kind, inner, ok := collectionInner(x.left.typ)
	if !ok {
		watFence(x.pos, string(x.left.typ))
	}
	spec := watSpecOf(inner)
	e.expr(x.left)
	if kind == "List" {
		e.expr(x.args[0])
		e.line("call " + watListGet(spec))
	} else {
		for _, a := range x.args {
			e.expr(a)
		}
		e.linef("array.new_fixed %s %d", watTypeArrI64, len(x.args))
		e.line("call " + watArrayGet(spec))
	}
	if spec == watSpecRef && !isUnitValue(inner) {
		e.castFromEqref(inner)
	}
}

// indexWrite emits a plain indexed write (`xs[i] = v` or `m[k] = v`).
func (e *watEmitter) indexWrite(x *expression) {
	idx := x.left
	if keyType, valType, isMap := mapTypes(idx.left.typ); isMap {
		// = put with operation map.set: the helper guards, then overwrites
		// or appends; the write itself is Unit, so put's pass-through map
		// ref is dropped (DESIGN-M2 §3b).
		k, v := mapKeySpec(keyType), watSpecOf(valType)
		e.expr(idx.left)
		e.expr(idx.args[0])
		e.expr(x.right)
		if isUnitValue(valType) {
			e.line("ref.null eq")
		}
		e.line("call " + watMapPut(k, v))
		e.line("drop")
		return
	}
	kind, inner, ok := collectionInner(idx.left.typ)
	if !ok {
		watFence(x.pos, string(idx.left.typ))
	}
	e.expr(idx.left) // receiver, then indices, then the value (eval order)
	if kind == "List" {
		e.expr(idx.args[0])
		e.expr(x.right)
		e.line("call " + watListSet(watSpecOf(inner)))
		return
	}
	for _, a := range idx.args {
		e.expr(a)
	}
	e.linef("array.new_fixed %s %d", watTypeArrI64, len(idx.args))
	e.expr(x.right)
	if isUnitValue(inner) {
		e.line("ref.null eq")
	}
	e.line("call " + watArraySet(watSpecOf(inner)))
}

// matchExpr emits the ref.test if-chain in source arm order; the checker
// guarantees exhaustiveness, so the last arm is the final else (§7).
func (e *watEmitter) matchExpr(x *expression) {
	e.matchExprMode(x, false)
}

// matchExprMode emits a match. withValue=true crosses one result type —
// only sound where the checker made every arm agree (a read position).
// withValue=false, each arm drops its own tail, the ordinary-line rule of
// #226 for a match standing as a statement.
func (e *watEmitter) matchExprMode(x *expression, neutral bool) {
	subject := x.left.typ
	m := e.temp("m_"+watTypeKey(e.subjectLocalType(subject)), e.subjectLocalType(subject))
	e.expr(x.left)
	e.line("local.set " + m)
	withValue := !neutral && x.typ != unitType && x.typ != neverType
	vtype := ""
	if withValue {
		vtype = e.watValueType(x.typ)
	}
	for i := 0; i < len(x.arms)-1; i++ {
		arm := &x.arms[i]
		for pi := range arm.patterns {
			e.patternTest(subject, &arm.patterns[pi], "local.get "+m)
			if pi > 0 {
				e.line("i32.or")
			}
		}
		if withValue {
			e.linef("if (result %s)", vtype)
		} else {
			e.line("if")
		}
		e.depth++
		e.armBody(x, arm, m, neutral)
		e.depth--
		e.line("else")
		e.depth++
	}
	e.armBody(x, &x.arms[len(x.arms)-1], m, neutral)
	for i := 0; i < len(x.arms)-1; i++ {
		e.depth--
		e.line("end")
	}
	if x.typ == neverType {
		e.line("unreachable")
	}
}

// subjectLocalType is the local type a match subject of type t is staged in:
// the unboxed spec for numbers, an eq reference for everything else.
func (e *watEmitter) subjectLocalType(t valueType) string {
	switch t {
	case intType:
		return "i64"
	case boolType:
		return "i32"
	}
	return "(ref null eq)"
}

// patternTest emits instructions leaving one i32 on the stack: whether the
// value where read reads it matches the pattern.
func (e *watEmitter) patternTest(t valueType, p *matchPattern, read string) {
	switch p.kind {
	case "wildcard", "bind":
		e.line("i32.const 1")
	case "text":
		e.line(read)
		e.line("ref.cast (ref " + watTypeString + ")")
		e.stringConst(p.literal)
		e.line("call " + watStrEq)
	case "number":
		if !p.number.Fits64() {
			// The WAT lane carries Ints as i64; the interpreter's 128-bit
			// width fences here rather than truncating the literal.
			watFence(p.pos, "integers beyond the signed 64-bit range")
		}
		e.line(read)
		e.linef("i64.const %d", p.number.AsInt64())
		e.line("i64.eq")
	case "bool":
		e.line(read)
		if p.boolean {
			e.line("i32.const 1")
		} else {
			e.line("i32.const 0")
		}
		e.line("i32.eq")
	default:
		v := e.variantStructFor(t, p)
		e.line(read)
		e.linef("ref.test (ref %s)", v)
		if !patternNeedsFields(p) {
			return
		}
		// the payload tests read the struct, so they run only where the
		// ref.test already matched: a cast of the other variants traps
		e.linef("if (result i32)")
		e.depth++
		holder := e.temp("p"+e.nextID(), "(ref null "+v+")")
		e.line(read)
		e.linef("ref.cast (ref %s)", v)
		e.line("local.set " + holder)
		first := true
		for i := range p.fields {
			field := &p.fields[i]
			if field.kind == "wildcard" || field.kind == "bind" {
				continue
			}
			ft := e.watLocalType(p.types[i])
			if v == watTypeSomeRef {
				ft = "(ref null eq)"
			}
			ftemp := e.temp("f"+e.nextID(), ft)
			e.line("local.get " + holder)
			e.linef("struct.get %s %s", v, payloadFieldName(v, i))
			e.line("local.set " + ftemp)
			e.patternTest(p.types[i], field, "local.get "+ftemp)
			if first {
				first = false
			} else {
				e.line("i32.and")
			}
		}
		e.depth--
		e.line("else")
		e.depth++
		e.line("i32.const 0")
		e.depth--
		e.line("end")
	}
}

// payloadFieldName is the struct field holding payload field i: the Option
// prelude structs name it $value, user variants $f0 and up.
func payloadFieldName(structType string, i int) string {
	if strings.HasPrefix(structType, "$zhex_some_") {
		return "$value"
	}
	return fmt.Sprintf("$f%d", i)
}

// patternNeedsFields reports whether a variant pattern tests any payload
// field, so the condition has to read them.
func patternNeedsFields(p *matchPattern) bool {
	for i := range p.fields {
		if p.fields[i].kind != "wildcard" && p.fields[i].kind != "bind" {
			return true
		}
	}
	return false
}

// patternBinds reports whether a pattern binds a name anywhere inside.
func patternBinds(p *matchPattern) bool {
	switch p.kind {
	case "bind":
		return true
	case "variant":
		for i := range p.fields {
			if patternBinds(&p.fields[i]) {
				return true
			}
		}
	}
	return false
}

// armBody binds the arm's pattern names from the matched subject, then emits
// the arm's block value.
func (e *watEmitter) armBody(x *expression, arm *matchArm, m string, neutral bool) {
	e.bindPattern(x.left.typ, &arm.patterns[0], "local.get "+m, false)
	if neutral {
		e.blockNeutral(arm.body)
		return
	}
	e.blockValue(arm.body)
}

// bindPattern stores every name a matched pattern binds. eqref says the read
// yields a plain eq reference (an Option Some payload) that needs narrowing.
func (e *watEmitter) bindPattern(t valueType, p *matchPattern, read string, eqref bool) {
	switch p.kind {
	case "bind":
		if p.binding == nil {
			return
		}
		e.line(read)
		if eqref {
			e.castFromEqref(p.binding.typ)
		}
		if p.binding.typ == unitType {
			e.line("drop")
		} else {
			e.line("local.set " + e.local(p.binding))
		}
	case "variant":
		if !patternBinds(p) {
			return
		}
		v := e.variantStructFor(t, p)
		holder := e.temp("p"+e.nextID(), "(ref null "+v+")")
		e.line(read)
		e.linef("ref.cast (ref %s)", v)
		e.line("local.set " + holder)
		for i := range p.fields {
			field := &p.fields[i]
			if !patternBinds(field) {
				continue
			}
			ft := e.watLocalType(p.types[i])
			if v == watTypeSomeRef {
				ft = "(ref null eq)"
			}
			ftemp := e.temp("f"+e.nextID(), ft)
			e.line("local.get " + holder)
			e.linef("struct.get %s %s", v, payloadFieldName(v, i))
			e.line("local.set " + ftemp)
			e.bindPattern(p.types[i], field, "local.get "+ftemp, v == watTypeSomeRef)
		}
	}
}

// variantStructFor is the wasm struct type of one pattern's variant: user
// choices are struct-per-variant; Option uses the per-repr Some struct and
// the shared None struct (§2).
func (e *watEmitter) variantStructFor(subject valueType, p *matchPattern) string {
	base, args, applied := typeApplication(subject)
	lookup := string(subject)
	if applied {
		lookup = base
	}
	if lookup == "Option" {
		if p.variant == 0 {
			return watTypeNone
		}
		payload := valueType(unitType)
		if len(args) == 1 {
			payload = args[0]
		} else if len(p.types) > 0 {
			payload = p.types[0]
		}
		return watSomeType(watSpecOf(payload))
	}
	r := e.byID[lookup]
	if r == nil {
		watFence(e.pos, string(subject))
	}
	return watVariantName(r, p.variant)
}

// tryExpr unwraps a Result: the success payload on tag 0, else the failure
// exits here — br $zhex_ret with the struct stored (word) or fail 11 (top
// level), mirroring eval's propagation to the boundary.
func (e *watEmitter) tryExpr(x *expression) {
	res := e.temp("res", "(ref null "+watTypeResult+")")
	e.expr(x.left)
	e.line("local.set " + res)
	e.emitResultUnwrap(res, x.typ)
}

func (e *watEmitter) catchExpr(x *expression) {
	if inner, ok := optionInner(x.left.typ); ok {
		// Some holds the value itself, None has a struct of its own (#520)
		some := watSomeType(watSpecOf(inner))
		opt := e.temp("opt", "(ref null eq)")
		e.expr(x.left)
		e.line("local.set " + opt)
		e.line("local.get " + opt)
		e.line("ref.test (ref " + some + ")")
		if x.typ == unitType {
			e.line("if")
		} else {
			e.linef("if (result %s)", e.watValueType(x.typ))
		}
		e.depth++
		if x.typ != unitType {
			e.line("local.get " + opt)
			e.line("ref.cast (ref " + some + ")")
			e.line("struct.get " + some + " $value")
			if some == watTypeSomeRef {
				e.castFromEqref(inner)
			}
		}
		e.depth--
		e.line("else")
		e.depth++
		e.blockValue(x.handler)
		e.depth--
		e.line("end")
		return
	}
	res := e.temp("res", "(ref null "+watTypeResult+")")
	e.expr(x.left)
	e.line("local.set " + res)
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $tag")
	e.line("i32.eqz")
	if x.typ == unitType {
		e.line("if")
	} else {
		e.linef("if (result %s)", e.watValueType(x.typ))
	}
	e.depth++
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $payload")
	if x.typ != unitType {
		e.unboxPayload(x.typ)
	} else {
		// the result-less if leaves nothing: discard the Unit payload
		e.line("drop")
	}
	e.depth--
	e.line("else")
	e.depth++
	if x.binding != nil {
		// eval's catch binds the err payload — value{fault: v.result.err} —
		// not the Result struct (DESIGN-M2 §2d); it stays opaque here.
		e.line("local.get " + res)
		e.line("struct.get " + watTypeResult + " $payload")
		e.line("local.set " + e.local(x.binding))
	}
	e.blockValue(x.handler)
	e.depth--
	e.line("end")
}

// emitResultUnwrap leaves the unwrapped success value on the stack, or exits
// on a failure payload; shared by try and fallible flow steps. The word exit
// stages the failing Result in $r, drains streams and traversal counters
// (emitExitDrain — eval's defers run on this path too), then branches to
// the epilogue; the top-level exit traps instead.
func (e *watEmitter) emitResultUnwrap(res string, inner valueType) {
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $tag")
	e.line("i32.eqz")
	if isUnitValue(inner) {
		e.line("if")
	} else {
		e.linef("if (result %s)", e.watValueType(inner))
	}
	e.depth++
	e.line("local.get " + res)
	e.line("struct.get " + watTypeResult + " $payload")
	if !isUnitValue(inner) {
		e.unboxPayload(inner)
	} else {
		// the result-less if leaves nothing: discard the Unit payload
		e.line("drop")
	}
	e.depth--
	e.line("else")
	e.depth++
	if e.resultLocal != "" {
		e.line("local.get " + res)
		e.line("local.set $r")
		e.emitExitDrain() // streams and counters release on this exit too
		e.emitDefers()    // and word defers run before the failing Result returns
		e.line("br $zhex_ret")
	} else {
		// Top level: a real err value stages its message for the runner
		// (fail 16 since M3 — 12 stays the to-int mint; anything else keeps
		// M1's generic unhandled failure, the defensive err() case,
		// DESIGN-M2 §2d amended by DESIGN-M3 §8).
		e.emitExitDrain() // release active traversal guards and streams before top-level defers run
		e.emitDefers()    // top-level defers drain before the unhandled failure traps
		e.line("local.get " + res)
		e.line("struct.get " + watTypeResult + " $payload")
		e.line("ref.test (ref " + watTypeErr + ")")
		e.line("if")
		e.depth++
		e.linef("i32.const %d", watFailUnhandledResult)
		e.line("local.get " + res)
		e.line("struct.get " + watTypeResult + " $payload")
		e.line("ref.cast (ref " + watTypeErr + ")")
		e.line("struct.get " + watTypeErr + " " + watErrFieldMessage)
		e.line("ref.as_non_null")
		e.line("call " + watFailMsg)
		e.line("unreachable")
		e.depth--
		e.line("else")
		e.depth++
		e.linef("i32.const %d", watFailUnhandled)
		e.line("call " + watFail)
		e.line("unreachable") // the trap never returns; satisfy the result type
		e.depth--
		e.line("end")
		e.line("unreachable") // both inner paths trap; the outer arm never falls through
	}
	e.depth--
	e.line("end")
}

// flowStatement runs the seed into a cursor local, then each call-shaped
// step with the cursor as its first argument (args[0] is the tree's
// incoming-value slot); the last step's value is the flow's value. A with
// block is the same shape with a cursor that never updates: every step
// reads the seed local, and non-final step values drop. A closure binding
// is a legal step — e.call routes it to closureInvoke with the cursor
// already in args[0], and steps whose extra args hold holes route to
// partialCreation (DESIGN-M4 §3c).
func (e *watEmitter) flowStatement(s *statement) {
	prevCursor, prevType := e.flowCursor, e.flowCursorType
	defer func() { e.flowCursor, e.flowCursorType = prevCursor, prevType }()
	fid := e.nextID()
	curType := s.expr.typ
	cur := ""
	e.expr(s.expr)
	if !isUnitValue(curType) {
		cur = e.temp("c"+fid+"_0", e.watLocalType(curType))
		e.line("local.set " + cur)
	}
	for idx, step := range s.steps {
		if step.checkedCollection && !watCarriesChecked(step.text) {
			watFence(step.pos, "checked "+step.text)
		}
		e.flowCursor, e.flowCursorType = cur, curType
		e.call(step)
		nextType := step.typ
		if step.propagate {
			if inner, fallible := resultInner(nextType); fallible {
				res := e.temp("res", "(ref null "+watTypeResult+")")
				e.line("local.set " + res)
				e.emitResultUnwrap(res, inner)
				nextType = inner
			}
		}
		if idx == len(s.steps)-1 {
			return // the last step's value is the flow's value
		}
		if s.with != "" {
			if !isUnitValue(nextType) {
				e.line("drop")
			}
			continue
		}
		if !isUnitValue(nextType) {
			next := e.temp("c"+fid+"_"+fmt.Sprint(idx+1), e.watLocalType(nextType))
			e.line("local.set " + next)
			cur, curType = next, nextType
		} else {
			cur, curType = "", unitType
		}
	}
}

// addBytesData interns a non-empty const Bytes payload into a passive data
// segment and returns its WAT identifier.
func (e *watEmitter) addBytesData(data []byte) string {
	if e.bytesDataIdx == nil {
		e.bytesDataIdx = map[string]string{}
	}
	key := string(data)
	if name, ok := e.bytesDataIdx[key]; ok {
		return name
	}
	name := fmt.Sprintf("$zbytes_%d", len(e.bytesData))
	e.bytesDataIdx[key] = name
	e.bytesData = append(e.bytesData, watBytesSeg{name: name, data: append([]byte(nil), data...)})
	return name
}

// watQuoteBytes formats raw bytes as a WAT byte string literal.
func watQuoteBytes(data []byte) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	b.Grow(len(data) + 2)
	b.WriteByte('"')
	for _, c := range data {
		if c >= 0x20 && c <= 0x7e && c != '"' && c != '\\' {
			b.WriteByte(c)
		} else {
			b.WriteByte('\\')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0f])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// isUnitValue reports whether t is Unit (no WAT value).
func isUnitValue(t valueType) bool { return t == unitType }
