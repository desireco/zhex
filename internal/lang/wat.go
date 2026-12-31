package lang

import (
	"fmt"
	"strings"
	"sync"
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
	usesEnv        bool // program calls or references env.*; only then does $zhex_main call $zhex_env_init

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

const watIndentSpaces = "                                                                "

// line writes one WAT line at the current depth. text is written verbatim:
// it is never a format, so a "%" in emitted code needs no escaping.
func (e *watEmitter) line(text string) {
	if e.depth > 0 {
		if n := e.depth * 2; n <= len(watIndentSpaces) {
			e.b.WriteString(watIndentSpaces[:n])
		} else {
			e.b.WriteString(strings.Repeat("  ", e.depth))
		}
	}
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
	if x.word == nil && x.binding == nil && strings.HasPrefix(x.text, "env.") {
		e.usesEnv = true
	}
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

// watFullPrelude caches the seam-stripped concatenation of all runtime
// preludes once on first Wasm emit, avoiding ~600 KiB of string copying and
// seam scanning on every compilation (and zero work when Wasm is not used).
var (
	watFullPreludeOnce sync.Once
	watFullPreludeVal  string
)

func watFullPrelude() string {
	watFullPreludeOnce.Do(func() {
		watFullPreludeVal = watStripSeamDefs(watPrelude + watPreludeM2() + watPreludeM3() + watPreludeM4() + watPreludeDefer + watPreludeM7() + watPreludeM8() + watPreludeShow())
	})
	return watFullPreludeVal
}

func (e *watEmitter) emit() string {
	e.collect()
	var user strings.Builder
	user.WriteString("\n;; program types\n")
	e.emitProgramTypesTopo(&user)
	if len(e.showOrder) > 0 {
		user.WriteString("\n;; value.show helpers\n")
		e.emitShowHelpers(&user)
	}
	if len(e.inlineEqOrder) > 0 || len(e.inlinePrintOrd) > 0 {
		user.WriteString("\n;; equality and inline record print helpers\n")
		for _, t := range e.inlineEqOrder {
			e.emitEqHelper(&user, t)
		}
		for _, t := range e.inlinePrintOrd {
			e.emitInlinePrintHelper(&user, t)
		}
	}
	user.WriteString("\n;; words\n")
	for _, w := range e.words {
		user.WriteString(e.wordFunction(w))
	}
	user.WriteString(e.mainFunction())
	if len(e.thunks) > 0 {
		user.WriteString("\n;; closure thunks\n")
		for _, t := range e.thunks {
			user.WriteString(t)
		}
		fmt.Fprintf(&user, "(elem declare func %s)\n", strings.Join(e.thunkNames, " "))
	}
	e.emitCloTypes(&user)
	if len(e.sharedDecls) > 0 {
		user.WriteString("\n;; constants that are only read\n" + strings.Join(e.sharedDecls, "\n") + "\n")
	}
	if len(e.bytesData) > 0 {
		user.WriteString("\n;; const bytes data\n")
		for _, seg := range e.bytesData {
			fmt.Fprintf(&user, "(data %s %s)\n", seg.name, watQuoteBytes(seg.data))
		}
	}
	user.WriteString(`
	(export "memory" (memory $zhex_mem))
(export "zhex_main" (func $zhex_main))
(export "zhex_last_error" (func $zhex_last_error))
`)
	userWat := user.String()

	var out strings.Builder
	// Imports precede every definition (wasm-tools rule); only the prelude
	// and host definitions reachable from userWat and pinned exports are
	// emitted, preserving their original declaration order.
	out.WriteString(watHostImports(e.skin))
	watPreludeIndexFor(e.skin).shake(&out, userWat)
	out.WriteString(userWat)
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
	leaf := wordIsLeaf(w)
	if leaf {
		e.line("(if (i32.ge_s (global.get $zhex_depth) (i32.const 256)) (then (call $zhex_fail (i32.const 2))))")
	} else {
		e.line("call " + watEnter)
	}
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
	if !leaf {
		e.line("call " + watLeave)
	}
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
	if e.usesEnv {
		e.line("call " + watEnvInit) // seed the module-side env first (DESIGN-M3 §7)
	}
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
