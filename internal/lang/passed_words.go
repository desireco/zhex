package lang

import (
	"fmt"
	"strings"
)

// A word's name alone stands for the word itself (#538, #539, #546): as an
// argument, an element or a field, in a binding or an assignment, and where a
// word type is declared. A line that only names a word is refused. This pass knows the local names and turns such a name into the
// partial that `word(_)` makes, with as many holes as are asked for, so that
// inference, checking and every target see what they know. A word without
// parameters becomes a partial without holes.

// wanted says what a place asks for.
type wanted struct {
	typ   valueType // "" when the pass cannot know it
	arity int       // how many arguments a function there takes; -1 when unknown
	slot  bool      // a value passed on: an argument, an element or a field
	kept  bool      // a value of any type that is kept under a name (#546)
}

var wantsNothing = wanted{arity: -1}

var wantsAny = wanted{arity: -1, kept: true}

func want(typ valueType, slot bool) wanted {
	w := wanted{typ: typ, arity: -1, slot: slot}
	if params, _, ok := functionTypeParts(typ); ok {
		w.arity = len(params)
	}
	return w
}

// passedScope maps each local name to its type, "" when it is not yet known.
type passedScope map[string]valueType

func (s passedScope) copy() passedScope {
	out := make(passedScope, len(s))
	for name, typ := range s {
		out[name] = typ
	}
	return out
}

func (s passedScope) has(name string) bool {
	_, ok := s[name]
	return ok
}

// callbackArity is how many arguments the function takes that a built-in is
// given, for those that ask for more or fewer than one.
var callbackArity = map[string]int{
	"list.fold": 2, "list.map-indexed": 2, "list.zip-with": 2, "list.sort-with": 2,
}

// notPassed are the built-ins that belong to a loop header, leave the word or
// the program, or check a test: none of them can be a value.
var notPassed = map[string]bool{
	"range": true, "file.stream": true, "console.lines": true, "ok": true, "err": true, "fail": true,
	"console.exit": true, "console.fail": true, "check.equal": true, "check.not-equal": true,
	"check.true": true, "check.false": true, "check.fail": true, "check.clock": true, "check.files": true, "check.fail-next-write": true,
}

// passWords runs the pass over the given words and the top level of a file.
func (c *checker) passWords(words []*word, entry []*statement, top *scope) error {
	for _, w := range words {
		env := passedScope{}
		for _, param := range w.params {
			env[param.name] = param.typ
			if err := c.passExpr(param.defaultExpr, passedScope{}, want(param.typ, false), ""); err != nil {
				return err
			}
		}
		result := w.result
		if w.inferred {
			result = w.success
		}
		if err := c.passBlock(w.body, env, want(result, false), result); err != nil {
			return err
		}
	}
	env := passedScope{}
	for ; top != nil; top = top.parent {
		for name, b := range top.bindings {
			if !env.has(name) {
				env[name] = b.typ
			}
		}
	}
	return c.passBlock(entry, env, wantsNothing, "")
}

// passBlock walks a block whose last line gives tail; result is what the
// enclosing word declares, for return.
func (c *checker) passBlock(body []*statement, env passedScope, tail wanted, result valueType) error {
	for i, s := range body {
		at := wantsNothing
		if i == len(body)-1 {
			at = tail
		}
		if err := c.passStatement(s, env, at, result); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) passStatement(s *statement, env passedScope, tail wanted, result valueType) error {
	at := wantsNothing
	bound := valueType("")
	switch s.kind {
	case "let", "var":
		at = wantsAny
		if s.annotation != "" {
			if typ, ok := c.normalizeType(s.annotation); ok {
				at, bound = want(typ, false), typ
			}
		}
	case "assign":
		at = want(env[s.name], false)
		at.kept = true
	case "return":
		at = want(result, false)
	case "expression":
		at = tail
		if at.typ == unitType {
			at = wantsNothing // the line runs, and gives nothing
		}
		if err := c.namesOnly(s.expr, env, at); err != nil {
			return err
		}
	}
	if err := c.passExpr(s.end, env, wantsNothing, result); err != nil {
		return err
	}
	if err := c.passExpr(s.step, env, wantsNothing, result); err != nil {
		return err
	}
	if err := c.passExpr(s.source, env, wantsNothing, result); err != nil {
		return err
	}
	var inner passedScope
	if s.kind == "if" || s.kind == "while" {
		inner = env.copy()
		if err := c.passCondition(s.expr, inner, result); err != nil {
			return err
		}
	} else if err := c.passExpr(s.expr, env, at, result); err != nil {
		return err
	}
	for _, step := range s.steps {
		if s.with != "" {
			c.qualifyWithStep(step, s.with)
		}
		if err := c.passArguments(step, env, 1, result); err != nil {
			return err
		}
	}
	switch s.kind {
	case "let", "var":
		env[s.name] = bound
	case "let-pattern":
		for _, entry := range s.pattern {
			env[entry.name] = ""
		}
	}
	if s.kind != "if" {
		tail = wantsNothing
	}
	if len(s.body) > 0 {
		if inner == nil {
			inner = env.copy()
		}
		switch s.kind {
		case "for", "for-lines", "for-collection", "for-console":
			inner[s.name] = ""
			if s.secondName != "" {
				inner[s.secondName] = ""
			}
		}
		if err := c.passBlock(s.body, inner, tail, result); err != nil {
			return err
		}
	}
	if len(s.otherwise) > 0 {
		return c.passBlock(s.otherwise, env.copy(), tail, result)
	}
	return nil
}

func (c *checker) passExpr(x *expression, env passedScope, at wanted, result valueType) error {
	if x == nil {
		return nil
	}
	element := func(typ valueType) wanted { return want(typ, true) }
	switch x.kind {
	case "name":
		return c.passName(x, env, at)
	case "call":
		if x.passed {
			// A session or a second pass over the same tree sees it again.
			return c.passName(x, env, at)
		}
		return c.passArguments(x, env, 0, result)
	case "list", "map":
		_, parts, ok := typeApplication(at.typ)
		for i, arg := range x.args {
			var typ valueType
			if ok && len(parts) == 1 && x.kind == "list" {
				typ = parts[0]
			} else if ok && len(parts) == 2 && x.kind == "map" {
				typ = parts[i%2]
			}
			if err := c.passExpr(arg, env, element(typ), result); err != nil {
				return err
			}
		}
		return nil
	case "inline-record", "record-with":
		if err := c.passExpr(x.left, env, wantsNothing, result); err != nil {
			return err
		}
		fields, _ := inlineRecordFields(at.typ)
		for i, arg := range x.args {
			var typ valueType
			for _, field := range fields {
				if i < len(x.argNames) && field.name == x.argNames[i] {
					typ = field.typ
				}
			}
			if err := c.passExpr(arg, env, element(typ), result); err != nil {
				return err
			}
		}
		return nil
	case "is":
		return c.passCondition(x, env.copy(), result)
	case "binary":
		if x.text == "and" {
			return c.passCondition(x, env.copy(), result)
		}
	case "statement-value":
		return c.passStatement(x.statement, env.copy(), at, result)
	case "match":
		if err := c.passExpr(x.left, env, wantsNothing, result); err != nil {
			return err
		}
		for i := range x.arms {
			inner := env.copy()
			for j := range x.arms[i].patterns {
				bindPassedPattern(&x.arms[i].patterns[j], inner)
			}
			if err := c.passBlock(x.arms[i].body, inner, at, result); err != nil {
				return err
			}
		}
		return nil
	case "catch":
		if err := c.passExpr(x.left, env, wantsNothing, result); err != nil {
			return err
		}
		if len(x.handler) == 0 {
			return nil
		}
		inner := env.copy()
		if x.text != "" {
			inner[x.text] = ""
		}
		return c.passBlock(x.handler, inner, at, result)
	case "collect":
		var typ valueType
		if _, parts, ok := typeApplication(at.typ); ok && len(parts) == 1 {
			typ = parts[0]
		}
		return c.passEntries(x.entries, env, element(typ), result)
	}
	if err := c.passExpr(x.left, env, wantsNothing, result); err != nil {
		return err
	}
	if err := c.passExpr(x.right, env, wantsNothing, result); err != nil {
		return err
	}
	for _, part := range x.args {
		if err := c.passExpr(part, env, wantsNothing, result); err != nil {
			return err
		}
	}
	return nil
}

func (c *checker) passEntries(entries []*collectEntry, env passedScope, at wanted, result valueType) error {
	for _, e := range entries {
		var inner passedScope
		place := wantsNothing
		if e.kind == "expression" {
			place = at
		}
		if e.kind == "if" {
			inner = env.copy()
			if err := c.passCondition(e.expr, inner, result); err != nil {
				return err
			}
		} else if err := c.passExpr(e.expr, env, place, result); err != nil {
			return err
		}
		if err := c.passExpr(e.rangeEnd, env, wantsNothing, result); err != nil {
			return err
		}
		if err := c.passExpr(e.rangeStep, env, wantsNothing, result); err != nil {
			return err
		}
		if len(e.body) > 0 {
			if inner == nil {
				inner = env.copy()
			}
			if e.kind == "for" {
				inner[e.name] = ""
				if e.secondName != "" {
					inner[e.secondName] = ""
				}
			}
			if err := c.passEntries(e.body, inner, at, result); err != nil {
				return err
			}
		}
		if len(e.otherwise) > 0 {
			if err := c.passEntries(e.otherwise, env.copy(), at, result); err != nil {
				return err
			}
		}
	}
	return nil
}

func bindPassedPattern(p *matchPattern, env passedScope) {
	if p.kind == "bind" {
		env[p.name] = ""
	}
	for i := range p.fields {
		bindPassedPattern(&p.fields[i], env)
	}
}

// passArguments walks a call's arguments; offset is 1 for a flow step, whose
// first argument is the value that flows.
func (c *checker) passArguments(x *expression, env passedScope, offset int, result valueType) error {
	c.callsField(x, env)
	if err := c.passExpr(x.left, env, wantsNothing, result); err != nil {
		return err
	}

	types, names := c.passedParameters(x.text, env)
	if x.left != nil {
		types, _, _ = functionTypeParts(c.calledType(x.left, env))
		names = nil
	}
	walk := func(arg *expression, index int) error {
		at := want("", true)
		if x.text == "print" && !env.has(x.text) {
			at.typ = stringType
		}
		if index >= 0 && index < len(types) {
			at = want(types[index], true)
		}
		if at.typ == "" && !env.has(x.text) {
			at.arity = -1
			if _, ok := inferenceArities[x.text]; ok {
				at.arity = 1
				if n, ok := callbackArity[x.text]; ok {
					at.arity = n
				}
			}
		}
		return c.passExpr(arg, env, at, result)
	}
	if len(x.sourceArgs) > 0 {
		for k, arg := range x.sourceArgs {
			if err := walk(arg, x.sourceParams[k]); err != nil {
				return err
			}
		}
		return nil
	}
	flows := offset
	if len(x.args) > 0 && x.args[0].kind == "flow-value" {
		offset = 0 // the value that flows stands in its place already
	}
	for i, arg := range x.args {
		index := i + offset
		if i < len(x.argNames) && x.argNames[i] != "" {
			index = -1
			for k, name := range names {
				if name == x.argNames[i] {
					index = k
				}
			}
		}
		if err := walk(arg, index); err != nil {
			return err
		}
	}
	if env.has(x.text) || offset != flows {
		return nil
	}
	return c.constructorPartial(x, offset)
}

// passedParameters gives the parameter types and names of what a call
// applies, as far as they are known before inference.
func (c *checker) passedParameters(name string, env passedScope) ([]valueType, []string) {
	if env.has(name) {
		params, _, _ := functionTypeParts(env[name])
		return params, nil
	}
	var types []valueType
	var names []string
	add := func(fields []parameter, param string) {
		for _, field := range fields {
			typ := field.typ
			if param != "" {
				typ = "" // the type argument is not known here
			}
			types, names = append(types, typ), append(names, field.name)
		}
	}
	if choice, index := c.resolveVariant(name); choice != nil {
		add(choice.variants[index].fields, choice.typeParam)
	} else if record := c.types.visible[name]; record != nil {
		add(record.fields, "")
	} else if w, _ := c.resolveWord(name); w != nil {
		for _, param := range w.params {
			types, names = append(types, param.typ), append(names, param.name)
		}
	} else {
		types, names = inferenceBuiltins[name].params, builtinParams[name]
	}
	return types, names
}

// passable reports the range of arguments of the word a name stands for, and
// whether it stands for one at all: a local name, a constant and a choice
// come first.
func (c *checker) passable(name string, env passedScope) (w *word, minimum, maximum int, ok bool) {
	first, rest, _ := strings.Cut(name, ".")
	if env.has(name) {
		return nil, 0, 0, false
	}
	if env.has(first) {
		// `text.trim` beside a String called text: a value whose type is known
		// to have no such field leaves the word, as in the call text.trim(x).
		field, _, _ := strings.Cut(rest, ".")
		if env[first] == "" {
			return nil, 0, 0, false
		}
		if _, _, _, found := c.lookupField(env[first], field); found {
			return nil, 0, 0, false
		}
	}
	if fields, _, _, found := c.constructor(name); found {
		return nil, neededFields(fields), len(fields), true
	}
	if choice, _ := c.resolveVariant(name); choice != nil {
		return nil, 0, 0, false
	}
	if constant, _, _ := c.resolveConst(name); constant != nil {
		return nil, 0, 0, false
	}
	if w, _ = c.resolveWord(name); w != nil {
		maximum = len(w.params)
		for minimum = maximum; minimum > 0 && w.params[minimum-1].defaultExpr != nil; minimum-- {
		}
		return w, minimum, maximum, true
	}
	if !HostWord(name) {
		return nil, 0, 0, false
	}
	minimum, maximum = builtinCallArity(name)
	return nil, minimum, maximum, true
}

func (c *checker) passName(x *expression, env passedScope, at wanted) error {
	function := at.arity >= 0 && at.typ != ""
	w, minimum, maximum, ok := c.passable(x.text, env)
	if !ok {
		return nil
	}
	if !at.slot && !function && !(at.kept && at.typ == "") {
		if w == nil && notPassed[x.text] {
			return nil // its own diagnostic knows where it belongs
		}
		return c.passedToValue(x, minimum, at.typ)
	}
	if at.typ != "" && !function {
		return c.passedToValue(x, minimum, at.typ)
	}
	if notPassed[x.text] && w == nil {
		return withSpan(withHint(errorAt(x.pos, CodeArgumentType, "%s cannot be passed on as a value", x.text), fmt.Sprintf("write a word that calls %s, and pass that one", x.text)), x)
	}
	count := minimum
	if at.arity > minimum && at.arity <= maximum {
		count = at.arity
	}
	x.kind, x.passed = "call", true
	x.args = make([]*expression, count)
	for i := range x.args {
		x.args[i] = &expression{kind: "hole", text: "_", pos: x.pos, end: x.end}
	}
	if fields, typeParam, result, found := c.constructor(x.text); found {
		given := make([]int, count)
		for i := range given {
			given[i] = i
		}
		c.constructorWord(x, fields, given, typeParam, result)
	}
	return nil
}

// passedToValue reports a word given where a plain value belongs.
func (c *checker) passedToValue(x *expression, minimum int, typ valueType) error {
	noun := "word"
	if _, _, _, ok := c.constructor(x.text); ok {
		noun = "constructor"
	}
	if typ == "" {
		hint := callHint(x.text, minimum)
		if minimum > 0 {
			hint += fmt.Sprintf(", or write %s(%s) for the %s itself", x.text, holesFor(minimum), noun)
		}
		return withSpan(withHint(errorAt(x.pos, CodeArgumentType, "%s is a %s, and a value belongs here", x.text, noun), hint), x)
	}
	return withSpan(withHint(errorAt(x.pos, CodeArgumentType, "%s is a %s, and a value of type %s belongs here", x.text, noun, typ), callHint(x.text, minimum)), x)
}

func callHint(name string, minimum int) string {
	if minimum == 0 {
		return fmt.Sprintf("call %s()", name)
	}
	return fmt.Sprintf("call %s(...)", name)
}

// namesOnly refuses a line that only names a word: the name alone is the word
// and does not call it.
func (c *checker) namesOnly(x *expression, env passedScope, at wanted) error {
	if x == nil || x.kind != "name" || at.typ != "" || at.kept || at.slot {
		return nil
	}
	_, minimum, _, ok := c.passable(x.text, env)
	if !ok {
		return nil
	}
	return withSpan(withHint(errorAt(x.pos, CodeUnusedValue, "this line names %s and does not call it", x.text), "to call it, write "+strings.TrimPrefix(callHint(x.text, minimum), "call ")), x)
}

// hiddenWordHint says how to reach a word whose namespace a local name hides.
func (c *checker) hiddenWordHint(err error, name string) error {
	w, private := c.resolveWord(name)
	if err == nil || private != nil || (w == nil && !HostWord(name)) {
		return err
	}
	first, _, _ := strings.Cut(name, ".")
	return withHint(err, fmt.Sprintf("%s is a local name here; write %s(_) for the word", first, name))
}

func holesFor(n int) string {
	return strings.TrimSuffix(strings.Repeat("_, ", n), ", ")
}
