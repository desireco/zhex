package lang

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"zhex/internal/zhexrt"
)

type position struct {
	file         string
	line, column int
	source       *string
}

type diagnostic struct {
	pos        position
	code       Code
	severity   string
	message    string
	hint       string
	line       string
	spanStart  position
	spanEnd    position
	operation  string
	details    map[string]string
	cause      *diagnostic
	occurrence *errorOccurrence
	// caller is the call, outside the standard modules, that an error from
	// inside one of them came back to (#401). Only reports read it.
	caller *position
}

// Error keeps the first line stable — file:line:column: message — so
// scripts and agents parsing it keep working; the source excerpt with a
// caret, the hint, and the learn URL are additive lines. The formatting
// lives in zhexrt (RenderDiag) so the native target's runtime diagnostics
// render byte-identically.
func (d *diagnostic) Error() string {
	spanStart, spanEnd := 0, 0
	if d.spanStart.line == d.spanEnd.line {
		spanStart, spanEnd = d.spanStart.column, d.spanEnd.column
	}
	message := d.message
	if d.severity != "" && d.severity != "error" {
		// A warning says so in its first line; the JSON report keeps the
		// severity in its own field instead.
		message = d.severity + ": " + message
	}
	called := ""
	if c := d.caller; c != nil {
		source := ""
		if c.source != nil {
			source = zhexrt.SourceLine(*c.source, c.line)
		}
		called = zhexrt.RenderCalled(c.file, c.line, c.column, source)
	}
	return zhexrt.RenderDiag(d.pos.file, d.pos.line, d.pos.column, message, d.hint, d.line, spanStart, spanEnd, called, d.code.DocsURL())
}

// printed is the diagnostic as an Error value renders it — printed, echoed,
// or traced — without the caller block, which belongs to the report of a
// failure.
func printed(err error) string {
	if d, ok := err.(*diagnostic); ok && d.caller != nil {
		value := *d
		value.caller = nil
		return value.Error()
	}
	return err.Error()
}

// loopKinds are the statement kinds that repeat their body. A loop form
// added to the parser joins this list.
var loopKinds = []string{"while", "for", "for-collection", "for-lines", "for-console"}

func errorAt(pos position, code Code, format string, args ...any) error {
	return &diagnostic{pos: pos, code: code, severity: "error", message: fmt.Sprintf(format, args...)}
}

// Report renders err as the machine-readable diagnostic report — one JSON
// object per run, per the contract in docs/diagnostics-plan.md. ok is false
// when err did not come from this package.
func Report(err error) (string, bool) {
	d, ok := err.(*diagnostic)
	if !ok {
		return "", false
	}
	report := struct {
		Code            string `json:"code"`
		Severity        string `json:"severity"`
		File            string `json:"file"`
		Line            int    `json:"line"`
		Column          int    `json:"column"`
		Message         string `json:"message"`
		Hint            string `json:"hint"`
		SpanStartColumn int    `json:"span_start_column,omitempty"`
		SpanEndColumn   int    `json:"span_end_column,omitempty"`
		URL             string `json:"url,omitempty"`
		CallerFile      string `json:"caller_file,omitempty"`
		CallerLine      int    `json:"caller_line,omitempty"`
		CallerColumn    int    `json:"caller_column,omitempty"`
	}{Code: string(d.code), Severity: d.severity, File: d.pos.file, Line: d.pos.line, Column: d.pos.column, Message: d.message, Hint: d.hint, SpanStartColumn: d.spanStart.column, SpanEndColumn: d.spanEnd.column, URL: d.code.DocsURL()}
	if c := d.caller; c != nil {
		report.CallerFile, report.CallerLine, report.CallerColumn = c.file, c.line, c.column
	}
	out, err := json.Marshal(report)
	if err != nil {
		return "", false
	}
	return string(out), true
}

// annotate attaches the source line so Error can point at the mistake.
func annotate(err error, source string) error {
	d, ok := err.(*diagnostic)
	if !ok || d.line != "" {
		return err
	}
	if d.pos.source != nil {
		source = *d.pos.source
	}
	lines := strings.Split(source, "\n")
	if d.pos.line >= 1 && d.pos.line <= len(lines) {
		d.line = strings.TrimSuffix(lines[d.pos.line-1], "\r")
	}
	return d
}

func withHint(err error, hint string) error {
	if d, ok := err.(*diagnostic); ok && hint != "" {
		d.hint = hint
	}
	return err
}

// withSpanRange attaches a same-line caret span wider than one token; the
// first line keeps reporting its own position regardless.
func withSpanRange(err error, start, end position) error {
	if d, ok := err.(*diagnostic); ok && start.line == end.line && end.column > start.column {
		d.spanStart, d.spanEnd = start, end
	}
	return err
}

// withSpan spans the whole expression: from the leftmost operand (or the
// leading operator, for unary) to its end.
func withSpan(err error, x *expression) error {
	start := x.pos
	for left := x.left; left != nil; left = left.left {
		if left.pos.line < start.line || left.pos.line == start.line && left.pos.column < start.column {
			start = left.pos
		}
	}
	return withSpanRange(err, start, x.end)
}

func isResult(t valueType) bool { return strings.HasPrefix(string(t), "Result<") }

// resultInner maps a Result type to its success type; ok is false for
// non-Result types. The one mapping behind try, traceValue, and the hint.
func resultParts(t valueType) (valueType, string, bool) {
	base, args, ok := typeApplication(t)
	if !ok || base != "Result" || len(args) != 2 {
		return "", "", false
	}
	return args[0], string(args[1]), true
}
func resultInner(t valueType) (valueType, bool) { inner, _, ok := resultParts(t); return inner, ok }
func resultFamily(t valueType) string           { _, family, _ := resultParts(t); return family }

func collectionInner(typ valueType) (string, valueType, bool) {
	text := string(typ)
	for _, kind := range []string{"List", "Array"} {
		prefix := kind + "<"
		if strings.HasPrefix(text, prefix) && strings.HasSuffix(text, ">") {
			return kind, valueType(text[len(prefix) : len(text)-1]), true
		}
	}
	return "", "", false
}

// originOf reports the word a value's binding was defined from, for
// provenance narration.
func originOf(x *expression) string {
	switch x.kind {
	case "call":
		return x.text
	case "try":
		return originOf(x.left)
	case "name":
		if x.binding != nil {
			return x.binding.origin
		}
	}
	return ""
}

// narrate explains where a mismatched value came from, for the first named
// operand whose binding has a known origin.
func narrate(xs ...*expression) string {
	for _, x := range xs {
		if x.kind == "name" && x.binding != nil && x.binding.origin != "" {
			return fmt.Sprintf("%s comes from %s", x.text, x.binding.origin)
		}
	}
	return ""
}

// narrated appends the provenance clause to a diagnostic message.
func narrated(msg, narration string) string {
	if narration != "" {
		return msg + "; " + narration
	}
	return msg
}

type valueType string

const (
	intType                  valueType = "Int"
	boolType                 valueType = "Bool"
	stringType               valueType = "String"
	bytesType                valueType = "Bytes"
	unitType                 valueType = "Unit"
	valueTypeResultUnitError valueType = "Result<Unit, Error>"
	bufferType               valueType = "Buffer"
	fileType                 valueType = "File"
	netResponseType          valueType = "NetResponse"
	netStreamType            valueType = "NetStream"
	errorType                valueType = "Error"
	jsonType                 valueType = "Json"
	dateType                 valueType = "Date"
	timeType                 valueType = "Time"
	durationType             valueType = "Duration"
	instantType              valueType = "Instant"
	timezoneType             valueType = "TimeZone"
	zonedType                valueType = "ZonedDateTime"
	neverType                valueType = "<never>"
	intResultType            valueType = "Result<Int, Error>"
	stringResultType         valueType = "Result<String, Error>"
	bytesResultType          valueType = "Result<Bytes, Error>"
	bytesStringResultType    valueType = "Result<String, Error>"
	intParseResultType       valueType = "Result<Int, Error>"
	// inputResult is the runtime repr for every Result, whatever its error type.
	stringBufferResultType    valueType = "Result<String, Error>"
	unitBufferResultType      valueType = "Result<Unit, Error>"
	bufferBufferResultType    valueType = "Result<Buffer, Error>"
	stringFileResultType      valueType = "Result<String, Error>"
	unitFileResultType        valueType = "Result<Unit, Error>"
	fileResultType            valueType = "Result<File, Error>"
	lockType                  valueType = "Lock"
	procType                  valueType = "Proc"
	lockFileResultType        valueType = "Result<Lock, Error>"
	boolFileResultType        valueType = "Result<Bool, Error>"
	intFileResultType         valueType = "Result<Int, Error>"
	instantFileResultType     valueType = "Result<Instant, Error>"
	stringListFileResultType  valueType = "Result<List<String>, Error>"
	terminalReadKeyResultType valueType = "Result<Option<String>, Error>"
	procResultType            valueType = "Result<Proc, Error>"
	terminalSizeResultType    valueType = "Result<(cols: Int, rows: Int), Error>"
	// optionBytesFileResultType is file.read-chunk: Option.None at end of file.
	optionBytesFileResultType valueType = "Result<Option<Bytes>, Error>"

	// netHeadersType is net.fetch's request and net.headers' response
	// header map: Map<String, List<String>> over multi-value headers.
	netHeadersType        valueType = "Map<String, List<String>>"
	netResponseResultType valueType = "Result<NetResponse, Error>"

	// Net server seam (#341): the listener/request/writer resources,
	// distinct from each other so wrong-direction calls fail at check time.
	netListenerType            valueType = "NetListener"
	netRequestType             valueType = "NetRequest"
	netResponseWriterType      valueType = "NetResponseWriter"
	netListenerResultType      valueType = "Result<NetListener, Error>"
	netRequestOptionResultType valueType = "Result<Option<NetRequest>, Error>"
	netWriterResultType        valueType = "Result<NetResponseWriter, Error>"
)

type binding struct {
	name        string
	pos         position
	namePos     position // the name token, for the unread-name caret span
	typ         valueType
	mutable     bool
	errorFamily string // concrete Result error family for a catch binding
	origin      string // defining word for provenance narration, e.g. read-line
	slot        int    // dense frame slot index (>= 0 in checked word/program body, -1 otherwise)
}

type parameter struct {
	name         string
	typ          valueType
	inferredType bool
	pos          position
	binding      *binding
	defaultExpr  *expression
	doc          string // the ## lines above a record's field
}

type word struct {
	name               string
	module             string // owning module's bound name; "" in the entry file and the REPL
	std                bool   // true when declared in an embedded std/<module> module
	originKey          string // canonical module origin when different from std/module or module
	pos                position
	params             []parameter
	result             valueType
	inferredReturnType bool
	success            valueType // declared success type of an inferred fallible word
	inferred           bool
	body               []*statement
	source             string   // the definition's source slice, for Session.Export
	doc                string   // ## doc lines directly above the word, for Words
	host               hostFunc // per-run host-evaluated word (the #65 repl seam); nil for program words
	hasDefer           bool     // the body contains a defer statement (#348)
	constructor        bool     // the checker made this word of a constructor (#541); field is its name
	field              string   // "_.name" when the parser made this word of it (#536); "" for a written word
	slotCount          int      // number of local frame slots assigned to this word's bindings
	hasPtrSlots        bool     // true if any local frame slot holds a pointer-bearing valueType
}

// shown is the name to tell people: a word made of `_.name` shows what stands
// in the program, not the key that keeps it apart from its like.
func (w *word) shown() string {
	if w.field != "" {
		return w.field
	}
	return w.name
}

// origin returns the word's unique module origin ("std/<name>" for embedded
// standard modules, "<name>" for sibling modules, "" for entry/REPL).
func (w *word) origin() string {
	if w.originKey != "" {
		return w.originKey
	}
	if w.std {
		return "std/" + w.module
	}
	return w.module
}

// hostFunc evaluates a per-run registered word; the runtime calls it instead
// of a body. It never joins hostWords, so the shipped vocabulary is unchanged.
type hostFunc func(r *runtime, x *expression, args []value) (value, error)

type recordType struct {
	module        string
	std           bool   // true when declared in an embedded std/<module> module
	originKey     string // canonical module origin when different from std/module or module
	name          string
	pos           position
	fields        []parameter
	choice        bool
	builtin       bool // host-predeclared; recursion visits skip it
	typeParam     string
	alias         bool
	aliasTarget   valueType
	aliasSource   valueType
	aliasResolved bool
	variants      []choiceVariant
	source        string // the declaration's source slice, for Session.Export
}

type choiceVariant struct {
	name   string
	pos    position
	fields []parameter
}

// matchPattern is one pattern in a case: a wildcard (`_`), a binding name,
// a literal (text, number, or Bool), or a variant with a pattern per payload
// field (#531).
type matchPattern struct {
	pos     position
	kind    string // "wildcard", "bind", "text", "number", "bool", "variant"
	name    string // variant name, or a binding's name
	literal string // text literal
	number  i128   // number literal
	boolean bool   // Bool literal
	fields  []matchPattern
	variant int         // resolved variant index
	types   []valueType // resolved payload field types
	binding *binding    // the name a bind pattern defines
}

// spelling returns the pattern as it is written in a diagnostic: the literal,
// the name with its payload patterns, or `_`.
func (p *matchPattern) spelling() string {
	switch p.kind {
	case "text":
		return strconv.Quote(p.literal)
	case "number":
		return p.number.String()
	case "bool":
		if p.boolean {
			return "true"
		}
		return "false"
	case "variant":
		if len(p.fields) == 0 {
			return p.name
		}
		parts := make([]string, len(p.fields))
		for i := range p.fields {
			parts[i] = p.fields[i].spelling()
		}
		return p.name + "(" + strings.Join(parts, ", ") + ")"
	}
	return p.name
}

// givesNames reports whether the pattern binds a name anywhere inside, which
// keeps it alone in its case.
func (p *matchPattern) givesNames() bool {
	switch p.kind {
	case "bind":
		return true
	case "variant":
		for i := range p.fields {
			if p.fields[i].givesNames() {
				return true
			}
		}
	}
	return false
}

// equal reports whether two patterns match exactly the same values; the
// checker refuses the same pattern twice in one match.
func (p *matchPattern) equal(q *matchPattern) bool {
	if p.kind != q.kind || p.variant != q.variant {
		return false
	}
	switch p.kind {
	case "text":
		return p.literal == q.literal
	case "number":
		return p.number == q.number
	case "bool":
		return p.boolean == q.boolean
	case "variant":
		if len(p.fields) != len(q.fields) {
			return false
		}
		for i := range p.fields {
			if !p.fields[i].equal(&q.fields[i]) {
				return false
			}
		}
	}
	return true
}

type matchArm struct {
	pos      position
	patterns []matchPattern
	bindings []*binding
	variant  int
	body     []*statement
}

// origin returns the record's unique module origin ("std/<name>" for embedded
// standard modules, "<name>" for sibling modules, "" for entry/REPL).
func (r *recordType) origin() string {
	if r.originKey != "" {
		return r.originKey
	}
	if r.std {
		return "std/" + r.module
	}
	return r.module
}

// sourceName returns the record's Zhex source spelling (<module>.<name>, or
// <name> for top-level/built-in types).
func (r *recordType) sourceName() string {
	if r.module == "" {
		return r.name
	}
	return r.module + "." + r.name
}

// id returns the record's unique canonical type identity across origins.
func (r *recordType) id() string {
	if r.module == "" {
		return r.name
	}
	return r.origin() + "." + r.name
}

// A use directive imports a module: use math, use std/math, use ui/screen,
// optionally renamed with `as alias`, and optionally capability-limited with
// `needs ...`. name is the local bound name in all forms.
type use struct {
	name        string      // local bound name (last path segment, or `as` alias)
	importPath  string      // full path such as "ui/screen" or "std/math" ("" for plain use <name>)
	resolvedKey string      // canonical loaded module origin set by loadModules
	std         bool        // use std/<name> rather than a project or package module
	needs       *needsLimit // optional per-import capability allowance (`use pkg needs net`)
	pos         position    // the use token
	end         position    // end of the module path/alias, for the caret span
}

// target returns the raw import path (e.g. "ui/screen", "std/math", or "math").
func (u use) target() string {
	if u.importPath != "" {
		return u.importPath
	}
	if u.std {
		return "std/" + u.name
	}
	return u.name
}

// baseName returns the last segment of the import path (the module's own name).
func (u use) baseName() string {
	t := u.target()
	if i := strings.LastIndex(t, "/"); i >= 0 {
		return t[i+1:]
	}
	return t
}

// key identifies the import source for dedup and collision checks: std/math,
// math, and ui/math are distinct origins even when bound under the same name.
func (u use) key() string {
	if u.resolvedKey != "" {
		return u.resolvedKey
	}
	return u.target()
}

type constDecl struct {
	name       string
	module     string // owning module's bound name; "" in the entry file and the REPL
	std        bool   // true when declared in an embedded std/<module> module
	originKey  string // canonical module origin when different from std/module or module
	pos        position
	end        position
	annotation valueType
	typ        valueType
	expr       *expression
	val        value
	copies     bool        // it holds a list or map, so each use gets a copy (#545)
	words      []constWord // the words it holds, to be checked once theirs are (#542)
	state      int         // 0=unvisited, 1=visiting, 2=done (for cycle detection)
	source     string      // the declaration's source slice, for Session.Export
	doc        string      // ## doc lines directly above the const
}

// origin returns the constant's unique module origin ("std/<name>" for
// embedded standard modules, "<name>" for sibling modules, "" for entry/REPL).
func (c *constDecl) origin() string {
	if c.originKey != "" {
		return c.originKey
	}
	if c.std {
		return "std/" + c.module
	}
	return c.module
}

// wordReturnsUnit reports whether a word succeeds with Unit: its declared
// result, or for an inferred Result word the success type that Result
// wraps. Such a word reads nothing, so every line of its body is ordinary
// whatever type it ends with (#226, #276).
func wordReturnsUnit(w *word) bool {
	if w.inferred {
		return w.success == unitType
	}
	return w.result == unitType
}

// Program is a checked source file. Syntax, type checking, and execution are separate stages.
type Program struct {
	words     []*word
	records   []*recordType
	consts    []*constDecl
	uses      []use
	needs     *needsLimit // the file's needs line, nil without one
	body      []*statement
	slotCount int                // number of local frame slots assigned to top-level body bindings
	sources   map[string]string  // every file in the program, keyed by path, for annotated errors
	modules   map[string]*module // every loaded module, keyed by import origin (use.key)
}

// collectEntry is one entry in a collect block: a value expression, a
// splice, an if/elif/else chain, or a for loop over a collection or a range.
// A range entry keeps its start in expr and its end (and optional step) in
// rangeEnd and rangeStep; a collection entry leaves both nil.
type collectEntry struct {
	kind          string // "expression", "splice", "if", "for"
	pos           position
	expr          *expression
	rangeEnd      *expression
	rangeStep     *expression
	body          []*collectEntry
	otherwise     []*collectEntry
	name          string
	namePos       position
	secondName    string
	secondNamePos position
	binding       *binding
	secondBinding *binding
}

type stmtOp uint8

const (
	stmtUnresolved stmtOp = iota
	stmtExpression
	stmtLet
	stmtVar
	stmtAssign
	stmtLetPattern
	stmtReturn
	stmtIf
	stmtFor
	stmtForCollection
	stmtForLines
	stmtForConsole
	stmtWhile
	stmtFlow
	stmtDefer
	stmtBreak
	stmtContinue
	stmtPass
)

func stmtOpFor(kind string) stmtOp {
	switch kind {
	case "expression":
		return stmtExpression
	case "let":
		return stmtLet
	case "var":
		return stmtVar
	case "assign":
		return stmtAssign
	case "let-pattern":
		return stmtLetPattern
	case "return":
		return stmtReturn
	case "if":
		return stmtIf
	case "for":
		return stmtFor
	case "for-collection":
		return stmtForCollection
	case "for-lines":
		return stmtForLines
	case "for-console":
		return stmtForConsole
	case "while":
		return stmtWhile
	case "flow":
		return stmtFlow
	case "defer":
		return stmtDefer
	case "break":
		return stmtBreak
	case "continue":
		return stmtContinue
	case "pass":
		return stmtPass
	default:
		return stmtUnresolved
	}
}

type exprOp uint8

const (
	exprUnresolved exprOp = iota
	exprInt
	exprBoolTrue
	exprBoolFalse
	exprString
	exprName
	exprField
	exprCall
	exprBinary
	exprUnaryNot
	exprUnaryNeg
	exprIndex
	exprIndexWrite
	exprSlice
	exprList
	exprMap
	exprInlineRecord
	exprRecordWith
	exprMatch
	exprIs
	exprTry
	exprCatch
	exprCollect
	exprStatementValue
)

func exprOpFor(kind, text string) exprOp {
	switch kind {
	case "int":
		return exprInt
	case "bool":
		if text == "true" {
			return exprBoolTrue
		}
		return exprBoolFalse
	case "string":
		return exprString
	case "name":
		return exprName
	case "field":
		return exprField
	case "call":
		return exprCall
	case "binary":
		return exprBinary
	case "unary":
		if text == "not" {
			return exprUnaryNot
		}
		return exprUnaryNeg
	case "index":
		return exprIndex
	case "index-write":
		return exprIndexWrite
	case "slice":
		return exprSlice
	case "list":
		return exprList
	case "map":
		return exprMap
	case "inline-record":
		return exprInlineRecord
	case "record-with":
		return exprRecordWith
	case "match":
		return exprMatch
	case "is":
		return exprIs
	case "try":
		return exprTry
	case "catch":
		return exprCatch
	case "collect":
		return exprCollect
	case "statement-value":
		return exprStatementValue
	default:
		return exprUnresolved
	}
}

type binOp uint8

const (
	binUnresolved binOp = iota
	binAddInt
	binAddStr
	binAddStrMixed
	binSub
	binMul
	binDiv
	binMod
	binLt
	binLtEq
	binGt
	binGtEq
	binEqInt
	binNotEqInt
	binEqStr
	binNotEqStr
	binEqBool
	binNotEqBool
	binEq
	binNotEq
	binAnd
	binOr
)

func binOpFor(x *expression) binOp {
	switch x.text {
	case "+":
		if x.typ == stringType {
			if x.left != nil && x.right != nil && x.left.typ == stringType && x.right.typ == stringType {
				return binAddStr
			}
			return binAddStrMixed
		}
		return binAddInt
	case "-":
		return binSub
	case "*":
		return binMul
	case "/":
		return binDiv
	case "%":
		return binMod
	case "<":
		return binLt
	case "<=":
		return binLtEq
	case ">":
		return binGt
	case ">=":
		return binGtEq
	case "==":
		if x.left != nil {
			switch x.left.typ {
			case intType:
				return binEqInt
			case stringType:
				return binEqStr
			case boolType:
				return binEqBool
			}
		}
		return binEq
	case "!=":
		if x.left != nil {
			switch x.left.typ {
			case intType:
				return binNotEqInt
			case stringType:
				return binNotEqStr
			case boolType:
				return binNotEqBool
			}
		}
		return binNotEq
	case "and":
		return binAnd
	case "or":
		return binOr
	default:
		return binUnresolved
	}
}

type expression struct {
	kind                 string
	op                   exprOp
	bop                  binOp
	callFast             bool // plain positional user-word call; writes directly into frameStack
	pos                  position
	end                  position // exclusive, one past the last rune
	namePos              position // a catch binding's name token
	text                 string
	number               i128
	depth                int
	textValue            position // where a value inside a $ text begins; unset elsewhere
	left, right          *expression
	args                 []*expression
	argNames             []string
	argNamePos           []position // call argument name positions
	argFields            []int
	sourceArgs           []*expression // normalized named call: supplied arguments in source order
	sourceParams         []int         // parameter index filled by each sourceArgs entry
	sourceNames          []string      // original source argument names ("" when positional)
	sourceNamePos        []position    // original source argument name positions
	fieldWord            bool          // a `_.name` the parser turned into a partial (#536)
	normalized           bool          // call arguments already ordered into parameters
	defaultIndex         int           // built-in parameter index of a default placeholder
	typ                  valueType
	inputType            valueType
	binding              *binding
	constDecl            *constDecl
	shared               bool // a use of a constant that only reads its list or map (#545)
	word                 *word
	record               *recordType
	fields               []int
	arms                 []matchArm
	entries              []*collectEntry
	comprehension        bool // source form was [expr for ...], lowered to collect
	variant              int
	typeArg              valueType
	handler              []*statement
	propagate            bool
	checkedIndex         bool
	checkedCollection    bool
	builtinOp            builtinID // pre-resolved builtin dispatch ID (0 = unresolved)
	builtinHasDefaults   bool      // builtin has trailing defaults in builtinTrailingDefaults
	builtinUnwrapChecked bool      // isCheckedCollectionOperation(text) && !checkedCollection
	grouped              bool
	update               bool // the sum or difference of a += or -= (#544)
	partial              bool
	passed               bool // a word's bare name, turned into a partial (#538, #539)
	inferredPartial      valueType
	holes                []int
	jsonSchema           *jsonSchema
	optionFields         []zhexrt.OptionField // console.options and console.usage
	statement            *statement
}

type patternField struct {
	field, name          string
	fieldPos, bindingPos position
	index                int
	binding              *binding
}

type statement struct {
	kind            string
	op              stmtOp
	pos             position
	name            string
	namePos         position
	secondName      string
	secondNamePos   position
	secondBinding   *binding
	annotation      valueType
	expr, end       *expression
	step            *expression // a range loop's optional step; nil means 1
	body, otherwise []*statement
	steps           []*expression
	source          *expression // a for-console loop's console.lines(), for waits
	with            string      // a with block's namespace; "" for a threaded flow
	withPos         position    // the with token
	binding         *binding
	pattern         []patternField // let-pattern destructuring fields
	deferCaptures   []*binding     // enclosing bindings a defer's catch handler reads (#348)
	oneLine         bool           // an if value written `if c then a else b` (#525)
}
