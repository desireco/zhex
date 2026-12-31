package lang

import (
	"fmt"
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
	b := &binding{name: name, pos: pos, namePos: namePos, typ: typ, mutable: mutable, slot: -1}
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
	slotCount      *int  // active dense slot counter while checking a word or program body; nil for REPL/defaults
	blockDepth     int
	loopDepth      int    // enclosing while/for count; break and continue need one
	inDefer        int    // enclosing defer count; return/break/continue/try cannot escape one
	inDefault      string // "word" or "record" while checking a default expression; no propagation allowed
	inCollect      int    // enclosing collect count; return cannot leave a word from inside one
	inOneLineIf    int    // enclosing one-line if value count; fail cannot leave a word from one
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
	"error.new":  {arity: 3, values: []value{mapVal(&mapValue{keyType: stringType})}, kind: errorDetailsType},
	"error.wrap": {arity: 4, values: []value{mapVal(&mapValue{keyType: stringType})}, kind: errorDetailsType},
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

// checkWordDefaults checks omitted-argument expressions in the declaration's
// module scope, before any user code executes.
func (c *checker) checkWordDefaults(words []*word) error {
	previousResult, previousExpected, previousDefault := c.wordResult, c.blockExpected, c.inDefault
	c.wordResult, c.blockExpected, c.inDefault = "", "", "word"
	defer func() { c.wordResult, c.blockExpected, c.inDefault = previousResult, previousExpected, previousDefault }()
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

// typeHasPointers reports whether runtime values of typ store a Go pointer in
// value.text or value.obj; frames without pointer slots skip clear() on pop.
func typeHasPointers(typ valueType) bool {
	switch typ {
	case intType, boolType, unitType, durationType, neverType:
		return false
	}
	return true
}

// allocSlot assigns the next dense frame slot to b when checking a word or
// program body; bindings checked outside one (REPL top-level, defaults) keep -1.
func (c *checker) allocSlot(b *binding) {
	if c.slotCount != nil {
		b.slot = *c.slotCount
		*c.slotCount++
		if c.word != nil && typeHasPointers(b.typ) {
			c.word.hasPtrSlots = true
		}
	} else {
		b.slot = -1
	}
}

// define binds a local name in s, rejecting shadowing of any module constant.
func (c *checker) define(s *scope, pos, namePos position, name string, typ valueType, mutable bool) (*binding, error) {
	if c.consts[name] != nil {
		return nil, errorAt(pos, CodeDuplicateName, "name %q is already defined as a constant", name)
	}
	b, err := s.define(pos, namePos, name, typ, mutable)
	if err == nil {
		c.allocSlot(b)
	}
	return b, err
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
	defer func() {
		c.wordResult = ""
		c.word = nil
		c.blockExpected = ""
		c.slotCount = nil
	}()
	for _, w := range words {
		expectedResult := w.result
		if w.inferred {
			expectedResult = w.success
		}
		c.wordResult = w.result
		c.word = w
		c.blockExpected = expectedResult
		w.slotCount = 0
		w.hasPtrSlots = false
		c.slotCount = &w.slotCount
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
