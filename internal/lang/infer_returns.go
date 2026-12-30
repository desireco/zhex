package lang

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// returnInference collects constraints on fresh terms, leaving the checked AST
// untouched until all omitted signatures have concrete solutions.
type returnInference struct {
	names inferScope // where the names of `is` in a condition go (#547)
	// callScope is the scope of the call being typed, for its hint.
	callScope     inferScope
	checker       *checker
	results       map[*word]*typeConstraint
	params        map[*word][]*typeConstraint
	entry         []*statement
	entryScope    *scope
	views         map[*word]*checker
	entryView     *checker
	families      map[*word]*typeConstraint
	fallible      map[*word]bool
	partialTerms  map[*expression]*typeConstraint
	current       *word
	err           error
	pending       []func() bool
	allowed       []allowedTypes
	valueReads    bool // the statement or expression being inferred feeds a reader
	wordTail      bool // the statement being inferred is the word's answer
	emptyCollects []emptyCollectRef
	returns       map[*word]resultSite // each word's first return, to name both places of a mismatch
}

// resultSite is one place a word gives its result.
type resultSite struct {
	line int
	bare bool
}

type emptyCollectRef struct {
	element *typeConstraint
	pos     position
}
type allowedTypes struct {
	value *typeConstraint
	names []string
	pos   position
}
type inferScope map[string]*typeConstraint

func freshType() *typeConstraint { return &typeConstraint{} }
func namedType(name string, args ...*typeConstraint) *typeConstraint {
	return &typeConstraint{name: name, args: args}
}
func copyInferScope(env inferScope) inferScope {
	out := make(inferScope, len(env))
	for k, v := range env {
		out[k] = v
	}
	return out
}
func termFromType(typ valueType) *typeConstraint {
	if fields, ok := inlineRecordFields(typ); ok {
		sort.Slice(fields, func(i, j int) bool { return fields[i].name < fields[j].name })
		names := make([]string, len(fields))
		values := make([]*typeConstraint, len(fields))
		for i, field := range fields {
			names[i] = field.name
			values[i] = termFromType(field.typ)
		}
		return namedType("@record:"+strings.Join(names, ","), values...)
	}
	if base, args, ok := typeApplication(typ); ok {
		values := make([]*typeConstraint, len(args))
		for i, arg := range args {
			values[i] = termFromType(arg)
		}
		return namedType(base, values...)
	}
	return namedType(string(typ))
}
func templateTerm(typ valueType, name string, param *typeConstraint) *typeConstraint {
	if string(typ) == name {
		return param
	}
	if fields, ok := inlineRecordFields(typ); ok {
		sort.Slice(fields, func(i, j int) bool { return fields[i].name < fields[j].name })
		names := make([]string, len(fields))
		values := make([]*typeConstraint, len(fields))
		for i, field := range fields {
			names[i] = field.name
			values[i] = templateTerm(field.typ, name, param)
		}
		return namedType("@record:"+strings.Join(names, ","), values...)
	}
	if base, args, ok := typeApplication(typ); ok {
		values := make([]*typeConstraint, len(args))
		for i, arg := range args {
			values[i] = templateTerm(arg, name, param)
		}
		return namedType(base, values...)
	}
	return termFromType(typ)
}

// findSite walks a term's link chain for the first recorded origin.
func (t *typeConstraint) findSite() (position, string, bool) {
	for n := t; n != nil; n = n.link {
		if n.site.line > 0 {
			return n.site, n.siteKind, true
		}
	}
	return position{}, "", false
}

// stampSite records a term's origin on the term itself, unless its chain
// already carries one: the first place a type comes from wins.
func stampSite(t *typeConstraint, pos position, kind string) {
	if t == nil || pos.line == 0 {
		return
	}
	if _, _, ok := t.findSite(); ok {
		return
	}
	t.site, t.siteKind = pos, kind
}

// mismatchType names a term's type as far as it is known: the full type
// when it renders, else its head (List<_> for a still-open element).
func mismatchType(t *typeConstraint) string {
	if typ, ok := constraintType(t); ok {
		return string(typ)
	}
	if root := t.root(); root.name != "" {
		return displayConstraintType(root)
	}
	return "an unbound type"
}

// describeSide renders one side of a mismatch: its type and, where the
// origin is known, its line — the word's declaration, a parameter, an
// annotation, a value — else the line the caller is at.
func describeSide(t *typeConstraint, fallback position) string {
	typ := mismatchType(t)
	if pos, kind, ok := t.findSite(); ok {
		switch kind {
		case "declared":
			return fmt.Sprintf("the word declares %s at line %d", typ, pos.line)
		case "annotation":
			return fmt.Sprintf("%s declared at line %d", typ, pos.line)
		case "parameter":
			return fmt.Sprintf("%s required at line %d", typ, pos.line)
		default:
			return fmt.Sprintf("%s at line %d", typ, pos.line)
		}
	}
	if fallback.line > 0 {
		return fmt.Sprintf("%s at line %d", typ, fallback.line)
	}
	return typ
}

// resultOfOther reports whether one type is the Result of the other,
// naming that Result type.
func resultOfOther(a, b valueType) (valueType, bool) {
	if inner, ok := resultInner(a); ok && inner == b {
		return a, true
	}
	if inner, ok := resultInner(b); ok && inner == a {
		return b, true
	}
	return "", false
}

// mismatchHint picks the hint for a generic inference mismatch (#529):
// try or catch when one side is the other's Result, as elsewhere; a
// signature or annotation fix when a declared type is a side; otherwise
// the annotation hint the pass has always given.
func (s *returnInference) mismatchHint(a, b *typeConstraint) string {
	ta, aok := constraintType(a)
	tb, bok := constraintType(b)
	if aok && bok {
		if result, ok := resultOfOther(ta, tb); ok {
			return tryHint(result)
		}
	}
	for _, t := range []*typeConstraint{a, b} {
		if _, kind, ok := t.findSite(); ok && kind == "list.concat" {
			return "list.concat takes one list of lists, as in list.concat([a, b])"
		}
		if t.root().name == "List" && len(t.root().args) == 1 {
			if _, kind, ok := t.root().args[0].findSite(); ok && kind == "list.concat" {
				return "list.concat takes one list of lists, as in list.concat([a, b])"
			}
		}
	}
	for _, t := range []*typeConstraint{a, b} {
		if _, kind, ok := t.findSite(); ok {
			if kind == "declared" {
				return "make the last statement's type match the signature, or fix the signature"
			}
		}
	}
	for _, t := range []*typeConstraint{a, b} {
		if _, kind, ok := t.findSite(); ok {
			if kind == "annotation" {
				return "make the value's type match the annotation, or fix the annotation"
			}
		}
	}
	return "add an explicit return annotation or correct the conflicting values"
}

func (s *returnInference) equal(a, b *typeConstraint, pos position) {
	if s.err == nil && !unifyTypes(a, b) {
		s.err = withHint(errorAt(pos, CodeWordResult, "incompatible inferred types: %s and %s",
			describeSide(a, position{}), describeSide(b, pos)), s.mismatchHint(a, b))
	}
}

// optionAgainstPlain reports Option.None compared with a value that is not
// an Option, where the Option side has no full type to name yet.
func (s *returnInference) optionAgainstPlain(x *expression, left, right *typeConstraint) {
	a, b := left.root().name, right.root().name
	if s.err != nil || a == "" || b == "" || (a == "Option") == (b == "Option") || a == string(neverType) || b == string(neverType) {
		return
	}
	name := func(t *typeConstraint) string {
		if typ, ok := constraintType(t); ok {
			return string(typ)
		}
		return t.root().name
	}
	s.err = valueError(x.pos, x, CodeOperandTypes, fmt.Sprintf("operator %q has incompatible operand types %s and %s", x.text, name(left), name(right)), "", x.left, x.right)
}

// equalAnswer joins a branch whose value a reader consumes. When the
// branch is the word's own answer — the word has no declared result and
// its last line is an if or match with arms of different types — the hint
// is the owner's wording (#229); any other read keeps the plain
// annotation hint, since the mismatch is inside the word, not its answer.
func (s *returnInference) equalAnswer(a, b *typeConstraint, pos position, tail bool) {
	if s.err == nil && !unifyTypes(a, b) {
		hint := "add an explicit return annotation or correct the conflicting values"
		if ta, aok := constraintType(a); aok {
			if tb, bok := constraintType(b); bok {
				if result, ok := resultOfOther(ta, tb); ok {
					hint = tryHint(result)
				}
			}
		}
		if hint == "add an explicit return annotation or correct the conflicting values" && tail {
			hint = "if this word returns nothing, declare `-> Unit`; otherwise give both arms the same type"
		}
		s.err = withHint(errorAt(pos, CodeWordResult, "incompatible inferred types: %s and %s",
			describeSide(a, position{}), describeSide(b, pos)), hint)
	}
}

// lastValuePos is where a block's value comes from: its last line,
// descending into a final if, match, or catch to the arm that gives it.
func lastValuePos(body []*statement) position {
	if len(body) == 0 {
		return position{}
	}
	return stmtValuePos(body[len(body)-1])
}

func stmtValuePos(s *statement) position {
	if s == nil {
		return position{}
	}
	switch s.kind {
	case "expression":
		return exprValuePos(s.expr)
	case "return":
		if s.expr != nil {
			return exprValuePos(s.expr)
		}
		return s.pos
	case "if":
		if len(s.otherwise) > 0 {
			return lastValuePos(s.otherwise)
		}
		return lastValuePos(s.body)
	}
	return s.pos
}

func exprValuePos(x *expression) position {
	if x == nil {
		return position{}
	}
	switch x.kind {
	case "match":
		if len(x.arms) > 0 {
			return lastValuePos(x.arms[len(x.arms)-1].body)
		}
	case "statement-value":
		return stmtValuePos(x.statement)
	case "catch":
		if len(x.handler) > 0 {
			return lastValuePos(x.handler)
		}
	}
	return x.pos
}

func (s *returnInference) joinAnswer(a, b *typeConstraint, pos position, tail bool) *typeConstraint {
	if a.root().name == string(neverType) {
		return b
	}
	if b.root().name == string(neverType) {
		return a
	}
	s.equalAnswer(a, b, pos, tail)
	return a
}
func (s *returnInference) constrain(t *typeConstraint, pos position, names ...string) {
	s.allowed = append(s.allowed, allowedTypes{value: t, pos: pos, names: names})
}
func (s *returnInference) wordResult(w *word) *typeConstraint {
	if result := s.results[w]; result != nil {
		if w.result != "" {
			stampSite(result, w.pos, "declared")
		}
		if s.fallible[w] {
			return namedType("Result", result, s.families[w])
		}
		return result
	}
	term := termFromType(w.result)
	if w.result != "" {
		stampSite(term, w.pos, "declared")
	}
	return term
}

func (s *returnInference) prepareEffects(words []*word) {
	s.families = map[*word]*typeConstraint{}
	s.fallible = map[*word]bool{}
	for _, w := range words {
		if !hasPropagation(w.body) {
			continue
		}
		if w.inferred {
			s.families[w] = namedType(resultFamily(w.result))
			s.fallible[w] = true
		} else if isResult(w.result) {
			s.families[w] = namedType(resultFamily(w.result))
		} else {
			s.families[w] = freshType()
			s.fallible[w] = true
		}
	}
}
func (s *returnInference) recordEffect(family *typeConstraint, pos position) {
	if s.current == nil || s.families[s.current] == nil {
		return
	}
	prior, previousKnown := constraintType(s.families[s.current])
	next, nextKnown := constraintType(family)
	if previousKnown && nextKnown && prior != next && s.err == nil {
		s.err = errorAt(pos, CodeTryInput, "word %q propagates multiple error families %s and %s; handle or convert them explicitly", s.current.name, prior, next)
		return
	}
	s.equal(s.families[s.current], family, pos)
}

// block infers one block under the shared ordinary-line law (#226): a
// statement's value is read only when it is the last statement of a block
// whose own value a reader consumes — the same readsValue the checking
// pass uses — and answer marks the word body whose last statement is the
// word's answer.
func (s *returnInference) block(body []*statement, env inferScope, reads bool, answer bool) *typeConstraint {
	previousReads, previousTail := s.valueReads, s.wordTail
	defer func() { s.valueReads, s.wordTail = previousReads, previousTail }()
	result := namedType(string(unitType))
	for i, stmt := range body {
		s.valueReads = readsValue(body, i, reads)
		s.wordTail = answer && s.valueReads
		result = s.statement(stmt, env)
	}
	stampSite(result, lastValuePos(body), "value")
	return result
}
func (s *returnInference) statement(stmt *statement, env inferScope) *typeConstraint {
	switch stmt.kind {
	case "let", "var":
		value := s.expr(stmt.expr, env, false)
		if stmt.annotation != "" {
			typ, ok := s.checker.normalizeType(stmt.annotation)
			if ok {
				if value.root().name == string(neverType) {
					value = termFromType(typ)
				} else {
					if stmt.expr != nil && stmt.expr.kind == "inline-record" && isInlineRecordType(typ) {
						s.validateInlineLiteralTerm(stmt.expr, value, typ)
					}
					annotated := termFromType(typ)
					stampSite(annotated, stmt.pos, "annotation")
					s.equal(value, annotated, stmt.pos)
				}
			}
		}
		env[stmt.name] = value
		if stmt.expr != nil && stmt.expr.kind == "name" && env["\x00error:"+stmt.expr.text] != nil {
			env["\x00error:"+stmt.name] = env["\x00error:"+stmt.expr.text]
		}
		return namedType(string(unitType))
	case "let-pattern":
		value := s.expr(stmt.expr, env, false)
		s.destructurePattern(stmt, value, env)
		return namedType(string(unitType))
	case "assign":
		value := s.expr(stmt.expr, env, false)
		if target := env[stmt.name]; target != nil && value.root().name != string(neverType) {
			s.equal(target, value, stmt.pos)
		}
		return namedType(string(unitType))
	case "expression":
		return s.expr(stmt.expr, env, false)
	case "defer":
		s.expr(stmt.expr, env, false)
		return namedType(string(unitType))
	case "break", "continue":
		return namedType(string(neverType))
	case "pass":
		return namedType(string(unitType))
	case "return":
		s.returnStatement(stmt, env)
		return namedType(string(neverType))
	case "if":
		holds := copyInferScope(env)
		s.names = holds
		condition := s.expr(stmt.expr, holds, false)
		s.names = nil
		if typ, ok := constraintType(condition); ok && typ != boolType && s.err == nil {
			err := withHint(errorAt(stmt.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(stmt.expr))), tryHint(typ))
			s.err = withSpan(err, stmt.expr)
		}
		s.equal(condition, namedType("Bool"), stmt.pos)
		reads, tail := s.valueReads, s.wordTail
		left := s.block(stmt.body, copyInferScope(holds), reads, false)
		right := s.block(stmt.otherwise, copyInferScope(env), reads, false)
		if !reads {
			// An ordinary line: the arms' values drop, so they may end
			// with any type (#226).
			return namedType(string(unitType))
		}
		before := s.err
		second := stmt.pos
		if len(stmt.otherwise) > 0 {
			second = lastValuePos(stmt.otherwise)
		} else {
			second = lastValuePos(stmt.body)
		}
		joined := s.joinAnswer(left, right, second, tail)
		if endsInPass(stmt.body) {
			s.passAware(before, true, right)
		} else {
			s.passAware(before, endsInPass(stmt.otherwise), left)
		}
		return joined
	case "flow":
		return s.flowSteps(stmt, stmt.steps, env)
	case "while":
		holds := copyInferScope(env)
		s.names = holds
		condition := s.expr(stmt.expr, holds, false)
		s.names = nil
		if typ, ok := constraintType(condition); ok && typ != boolType && s.err == nil {
			err := withHint(errorAt(stmt.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(stmt.expr))), tryHint(typ))
			s.err = withSpan(err, stmt.expr)
		}
		s.equal(condition, namedType("Bool"), stmt.pos)
		s.block(stmt.body, copyInferScope(holds), false, false)
		if whileNeverEnds(stmt) {
			return namedType(string(neverType))
		}
		return namedType(string(unitType))
	case "for", "for-lines", "for-collection", "for-console":
		var first *typeConstraint
		if stmt.kind != "for-console" {
			first = s.expr(stmt.expr, env, false)
		}
		nested := copyInferScope(env)
		switch stmt.kind {
		case "for":
			s.equal(first, namedType("Int"), stmt.pos)
			s.equal(s.expr(stmt.end, env, false), namedType("Int"), stmt.pos)
			if stmt.step != nil {
				s.equal(s.expr(stmt.step, env, false), namedType("Int"), stmt.pos)
			}
			nested[stmt.name] = namedType("Int")
		case "for-console":
			nested[stmt.name] = namedType("String")
		case "for-lines":
			s.equal(first, namedType("String"), stmt.pos)
			nested[stmt.name] = namedType("String")
		default:
			element := freshType()
			positionType := freshType()
			s.collectionParts(first, element, positionType, stmt.pos)
			if stmt.secondName == "" {
				nested[stmt.name] = element
			} else {
				nested[stmt.name] = positionType
				nested[stmt.secondName] = element
			}
		}
		s.block(stmt.body, nested, false, false)
		return namedType(string(unitType))
	}
	s.err = errorAt(stmt.pos, CodeUnsupportedCode, "unsupported inference statement %q", stmt.kind)
	return freshType()
}

// returnStatement constrains the word's success type by an early exit. A
// word declaring Result<T, Error> builds its Result with ok or err, and the
// checking pass names every other shape there.
func (s *returnInference) returnStatement(stmt *statement, env inferScope) {
	x := stmt.expr
	if s.current == nil {
		if x != nil {
			s.expr(x, env, false)
		}
		return
	}
	declared := isResult(s.current.result)
	success := func() *typeConstraint {
		if declared {
			inner, _ := resultInner(s.current.result)
			return termFromType(inner)
		}
		return s.results[s.current]
	}
	flowOk := x != nil && x.kind == "statement-value" && x.statement.kind == "flow" && len(x.statement.steps) > 0 && x.statement.steps[len(x.statement.steps)-1].text == "ok"
	switch {
	case x == nil:
		if !declared {
			s.giveResult(namedType(string(unitType)), stmt.pos, true)
		}
	case x.kind == "call" && x.text == "err":
		family := namedType("Error")
		for _, arg := range x.args {
			s.expr(arg, env, false)
			if arg.kind == "name" && env["\x00error:"+arg.text] != nil {
				family = env["\x00error:"+arg.text]
			}
		}
		s.recordEffect(family, stmt.pos)
	case x.kind == "call" && x.text == "ok" && len(x.args) <= 1:
		value := namedType(string(unitType))
		if len(x.args) == 1 {
			value = s.expr(x.args[0], env, false)
		}
		if declared {
			// ok around a call that itself returns a Result names the call
			// and the missing try, the checking pass's diagnostic (#490).
			if s.err == nil && len(x.args) == 1 && callsFallible(x.args[0]) && value.root().name == "Result" && success().root().name != "Result" {
				s.err = okOfFallibleCall(x, x.args[0])
				return
			}
			s.equal(value, success(), stmt.pos)
		} else {
			s.giveResult(value, stmt.pos, false)
		}
	case flowOk:
		flow := x.statement
		value := s.flowSteps(flow, flow.steps[:len(flow.steps)-1], env)
		if declared {
			s.equal(value, success(), stmt.pos)
		} else {
			s.giveResult(value, stmt.pos, false)
		}
	default:
		value := s.expr(x, env, false)
		if !declared && value.root().name != string(neverType) {
			s.giveResult(value, stmt.pos, false)
		}
	}
}

// giveResult joins one place's value into the current word's success type.
// Two places that disagree are named together for a word with no declared
// result; for a declared one the checking pass names the return.
func (s *returnInference) giveResult(value *typeConstraint, pos position, bare bool) {
	result := s.results[s.current]
	if s.err != nil || result == nil {
		return
	}
	given, known := constraintType(value)
	want, decided := constraintType(result)
	differ := known && decided && given != want
	if s.current.result != "" {
		a, b := value.root().name, result.root().name
		if differ || a != "" && b != "" && a != b {
			return
		}
	}
	first, seen := s.returns[s.current]
	if differ && seen {
		hint := "give every return and the last line the same type"
		describe := func(typ valueType, bare bool) string {
			if bare || typ == unitType {
				return "no value"
			}
			return string(typ)
		}
		if inner, ok := resultInner(given); ok && inner == want {
			hint = tryHint(given)
		} else if !bare && given == unitType {
			// The last line is the result, and this one has none to give.
			hint = "end the word with a value, or declare `-> Unit` and use a bare `return`"
		} else if first.bare || bare {
			hint = "give every return a value, or declare `-> Unit` and use a bare `return`"
		}
		s.err = withHint(errorAt(pos, CodeWordResult, "word %q gives %s at line %d and %s at line %d",
			s.current.name, describe(want, first.bare), first.line, describe(given, bare), pos.line), hint)
		return
	}
	if !seen {
		if s.returns == nil {
			s.returns = map[*word]resultSite{}
		}
		s.returns[s.current] = resultSite{line: pos.line, bare: bare}
		stampSite(result, pos, "value")
	}
	s.equal(result, value, pos)
}

// passAware renames the hint of a new mismatch when one side of it is a
// block ending in pass, which gives no value.
func (s *returnInference) passAware(before error, passes bool, other *typeConstraint) {
	if before != nil || s.err == nil || !passes {
		return
	}
	want := valueType("the other branch gives")
	if typ, ok := constraintType(other); ok && typ != unitType {
		want = typ
	}
	s.err = withHint(s.err, passHint(want))
}

func (s *returnInference) callableBinding(env inferScope) func(string) bool {
	return func(name string) bool {
		t := env[name]
		if t == nil {
			return false
		}
		root := t.root()
		if root.name == "@function" {
			return true
		}
		if root.name == "" {
			word, _ := s.checker.resolveWord(name)
			return word == nil && !HostWord(name)
		}
		return false
	}
}

func (s *returnInference) flowSteps(stmt *statement, steps []*expression, env inferScope) *typeConstraint {
	seed := s.expr(stmt.expr, env, false)
	value := seed
	for _, step := range steps {
		if stmt.with != "" {
			if err := s.checker.checkWithStep(step, stmt.with, func(name string) bool { return env[name] != nil }); err != nil {
				if s.err == nil {
					s.err = err
				}
				return freshType()
			}
		}
		scope := s.called(step, env)
		if err := s.checker.normalizeFlowStep(step, s.callableBinding(scope)); err != nil {
			if s.err == nil {
				s.err = err
			}
			return freshType()
		}
		// A with block pins the seed as every step's first argument;
		// a threaded flow hands each step the previous result.
		first := value
		if stmt.with != "" {
			first = seed
		}
		if step.normalized {
			args := make([]*typeConstraint, len(step.args))
			for i, arg := range step.args {
				if arg.kind == "flow-value" {
					args[i] = first
					continue
				}
				args[i] = s.expr(arg, env, false)
			}
			value = s.termCall(step, args, scope, step.propagate, 0)
		} else {
			args := []*typeConstraint{first}
			for _, arg := range step.args {
				args = append(args, s.expr(arg, env, false))
			}
			value = s.termCall(step, args, scope, step.propagate, 1)
		}
		if step.propagate {
			var family *typeConstraint
			value, family = s.unwrapParts(value, step.pos, nil, "try")
			s.recordEffect(family, step.pos)
		}
	}
	return value
}

// unwrapParts splits a Result into its success and failure types. An
// operand of a concrete type that is not a Result is the checking pass's
// try-input diagnostic (#286): inference runs first, and its own mismatch
// used to arrive there instead. form is "try" or "catch"; x supplies the
// caret span of the whole expression, and is nil for a flow step, which
// the checking pass reports at one column.
// catchesOption reports a catch whose left side is an Option. A parameter
// whose type is still open is one too: it can never be a Result.
func (s *returnInference) catchesOption(x *expression, typ *typeConstraint) bool {
	name := typ.root().name
	return name == "Option" || name == "" && x.kind == "name"
}

// fallback joins the handler of a catch with the value it stands for.
func (s *returnInference) fallback(x *expression, inner *typeConstraint, env inferScope) *typeConstraint {
	if inner.root().name == string(unitType) {
		// A handler for a Unit Result gives no value, as the checker has
		// it: its last line is an ordinary line, of any type.
		s.block(x.handler, env, false, false)
		return inner
	}
	fallback := s.block(x.handler, env, true, false)
	if fallback.root().name != string(neverType) {
		before := s.err
		s.equal(inner, fallback, lastValuePos(x.handler))
		s.passAware(before, endsInPass(x.handler), inner)
	}
	return inner
}

func (s *returnInference) unwrapParts(result *typeConstraint, pos position, x *expression, form string) (*typeConstraint, *typeConstraint) {
	inner, family := freshType(), freshType()
	stampSite(inner, pos, "value")
	stampSite(family, pos, "value")
	if s.err == nil {
		if typ, ok := constraintType(result); ok && !isResult(typ) {
			err := tryInputError(pos, form, typ)
			if x != nil {
				err = withSpan(err, x)
			}
			s.err = err
			return inner, family
		}
	}
	s.equal(result, namedType("Result", inner, family), pos)
	return inner, family
}
func (s *returnInference) infer(words []*word) error {
	for _, w := range words {
		if view := s.views[w]; view != nil {
			s.checker = view
		}
		s.current = w
		if result := s.results[w]; result != nil && w.result != "" {
			stampSite(result, w.pos, "declared")
		}
		env := inferScope{}
		for i, param := range w.params {
			if terms := s.params[w]; i < len(terms) {
				stampSite(terms[i], param.pos, "parameter")
				env[param.name] = terms[i]
			} else {
				env[param.name] = termFromType(param.typ)
			}
			if param.defaultExpr != nil {
				s.equal(env[param.name], s.expr(param.defaultExpr, inferScope{}, false), param.pos)
			}
		}
		value := s.block(w.body, env, wordBodyReads(w), true)
		if _, gives := s.returns[w]; !gives && w.result == "" && value.root().name == string(neverType) && endsInEndlessLoop(w.body) {
			// No return gives a value, so the word gives none: a server's
			// loop needs no annotation (#492).
			value = namedType(string(unitType))
		}
		if value.root().name != string(neverType) && wordBodyReads(w) {
			if w.result != "" && isInlineRecordType(w.result) && len(w.body) > 0 && w.body[len(w.body)-1].kind == "expression" {
				if tail := w.body[len(w.body)-1].expr; tail != nil && tail.kind == "inline-record" {
					s.validateInlineLiteralTerm(tail, value, w.result)
				}
			}
			// A Unit word's body value drops, so it never constrains the
			// declared Unit (#226).
			tailPos := w.pos
			if len(w.body) > 0 {
				tailPos = lastValuePos(w.body)
			}
			if typ, ok := constraintType(value); ok && s.err == nil && w.result != "" && s.results[w] != nil {
				if declared, dok := constraintType(s.results[w]); dok && typ != declared {
					hint := "make the last statement's type match the signature, or fix the signature"
					switch {
					case isSuccessOf(typ, declared):
						hint = successValueHint(typ)
					case endsInPass(w.body):
						hint = passHint(declared)
					default:
						if inner, iok := resultInner(typ); iok && inner == declared {
							hint = tryHint(typ)
						}
					}
					s.err = withHint(errorAt(tailPos, CodeWordResult, "this gives %s, and the word declares %s at line %d", typ, declared, w.pos.line), hint)
				}
			}
			before := s.err
			if _, early := s.returns[w]; early && !isResult(w.result) {
				s.giveResult(value, tailPos, false)
			} else {
				s.equal(s.results[w], value, tailPos)
				s.passAware(before, endsInPass(w.body), s.results[w])
			}
		}
	}
	if len(s.entry) > 0 {
		s.current = nil
		if s.entryView != nil {
			s.checker = s.entryView
		}
		env := inferScope{}
		for scope := s.entryScope; scope != nil; scope = scope.parent {
			for name, b := range scope.bindings {
				if env[name] == nil {
					env[name] = termFromType(b.typ)
				}
			}
		}
		s.block(s.entry, env, false, false)
	}
	if s.err != nil {
		return s.err
	}
	for len(s.pending) > 0 {
		remaining := s.pending[:0]
		for _, rule := range s.pending {
			if !rule() {
				remaining = append(remaining, rule)
			}
		}
		if len(remaining) == len(s.pending) && s.err == nil {
			for _, w := range words {
				if w.field == "" {
					continue
				}
				for _, param := range s.params[w] {
					if _, ok := constraintType(param); !ok {
						return fieldWordType(w)
					}
				}
			}
			pos := position{}
			if s.current != nil {
				pos = s.current.pos
			} else if len(s.entry) > 0 {
				pos = s.entry[0].pos
			}
			return withHint(errorAt(pos, CodeWordResult, "cannot infer a type"), "add an explicit type annotation")
		}
		s.pending = remaining
		if s.err != nil {
			break
		}
	}
	if s.err != nil {
		return s.err
	}
	for _, ec := range s.emptyCollects {
		if _, ok := constraintType(ec.element); !ok {
			return errorAt(ec.pos, CodeArgumentType, "collect requires an expected List type")
		}
	}
	for _, rule := range s.allowed {
		concrete, ok := constraintType(rule.value)
		if !ok {
			return withHint(errorAt(rule.pos, CodeWordResult, "cannot infer an overloaded type"), "add an explicit type annotation")
		}
		found := false
		for _, name := range rule.names {
			if string(concrete) == name {
				found = true
				break
			}
		}
		if !found {
			err := errorAt(rule.pos, CodeArgumentType, "type %s is not supported", concrete)
			if strings.HasPrefix(string(concrete), "List<") && len(rule.names) == 2 && rule.names[0] == "Int" && rule.names[1] == "String" {
				return withHint(err, "lists are joined with list.concat([a, b])")
			}
			return err
		}
	}
	for x, term := range s.partialTerms {
		if typ, ok := constraintType(term); ok {
			x.inferredPartial = typ
		}
	}
	for _, w := range words {
		for i := range w.params {
			param := &w.params[i]
			if param.typ != "" {
				continue
			}
			typ, ok := constraintType(s.params[w][i])
			if (!ok || typ == neverType || containsResultType(typ)) && w.field != "" {
				return fieldWordType(w)
			}
			if !ok || typ == neverType || containsResultType(typ) {
				return withHint(errorAt(param.pos, CodeArgumentType, "cannot infer type of parameter %q", param.name), "add an explicit parameter annotation")
			}
			if w.module != "" && !strings.HasPrefix(w.name, "_") && (privateTypeInModule(typ, w.origin()) || privateInferredType(typ, s.checker.types.all)) {
				return privateTypeLeak(param.pos, typ)
			}
			param.typ = typ
			param.inferredType = true
		}
		if w.result != "" && !s.fallible[w] {
			continue
		}
		result, ok := constraintType(s.results[w])
		if !ok || result == neverType {
			return withHint(errorAt(w.pos, CodeWordResult, "cannot infer return type of %q", w.name), "add an explicit return annotation")
		}
		if w.module != "" && !strings.HasPrefix(w.name, "_") && (privateTypeInModule(result, w.origin()) || privateInferredType(result, s.checker.types.all)) {
			return privateTypeLeak(w.pos, result)
		}
		if w.result == "" {
			w.inferredReturnType = true
		}
		w.result = result
		if s.fallible[w] {
			family, known := constraintType(s.families[w])
			if !known {
				return withHint(errorAt(w.pos, CodeTryInput, "cannot infer error family of %q", w.name), "add an explicit Result return annotation")
			}
			w.success, w.result, w.inferred = result, valueType("Result<"+string(result)+", "+string(family)+">"), true
		}
	}
	return nil
}
func (s *returnInference) fail(pos position, format string, args ...any) {
	if s.err == nil {
		s.err = errorAt(pos, CodeWordResult, format, args...)
	}
}

func (s *returnInference) expr(x *expression, env inferScope, checked bool) (result *typeConstraint) {
	if x == nil {
		return namedType(string(unitType))
	}
	namesHere := s.names
	defer func() { s.names = namesHere }()
	switch {
	case x.kind == "is":
		s.names = nil
		return s.is(x, env, namesHere)
	case x.kind == "binary" && x.text == "and":
		if namesHere == nil {
			env = copyInferScope(env)
			s.names = env
		}
	default:
		s.names = nil
	}
	defer func() {
		if result != nil && x.kind != "name" && x.kind != "hole" {
			stampSite(result, x.pos, "value")
		}
	}()
	switch x.kind {
	case "flow-value":
		return termFromType(x.typ)
	case "hole":
		return freshType()
	case "default":
		if x.typ != "" {
			return termFromType(x.typ)
		}
		return freshType()
	case "inline-record":
		terms := make(map[string]*typeConstraint, len(x.args))
		names := make([]string, 0, len(x.args))
		for i, arg := range x.args {
			name := x.argNames[i]
			terms[name] = s.expr(arg, env, false)
			names = append(names, name)
		}
		sort.Strings(names)
		values := make([]*typeConstraint, len(names))
		for i, name := range names {
			values[i] = terms[name]
		}
		return namedType("@record:"+strings.Join(names, ","), values...)
	case "int":
		return namedType("Int")
	case "string":
		return namedType("String")
	case "bool":
		return namedType("Bool")
	case "statement-value":
		previousReads, previousTail := s.valueReads, s.wordTail
		s.valueReads, s.wordTail = true, false // a binding right-hand side is read
		out := s.statement(x.statement, env)
		s.valueReads, s.wordTail = previousReads, previousTail
		return out
	case "name":
		if choice, index := s.checker.resolveVariant(x.text); choice != nil && len(choice.variants[index].fields) == 0 {
			if choice.typeParam != "" {
				return namedType(choice.id(), freshType())
			}
			return namedType(choice.id())
		}
		if value := env[x.text]; value != nil {
			return value
		}
		parts := strings.Split(x.text, ".")
		if len(parts) > 1 && env[parts[0]] != nil {
			result, before := env[parts[0]], s.err
			for _, field := range parts[1:] {
				result = s.recordField(result, field, x.pos)
			}
			if before == nil {
				s.err = s.checker.hiddenWordHint(s.err, x.text)
			}
			return result
		}
		if cd, fields, priv := s.checker.resolveConst(x.text); cd != nil {
			if priv != nil {
				if s.err == nil {
					s.err = withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", cd.name, priv.name), fmt.Sprintf("remove the leading underscore in %s to export it", priv.path))
				}
				return freshType()
			}
			result := termFromType(cd.typ)
			for _, field := range fields {
				result = s.recordField(result, field, x.pos)
			}
			return result
		}
		if s.err == nil {
			var names []string
			for name := range env {
				names = append(names, name)
			}
			hint := s.checker.unknownNameHint(x.text, names)
			s.err = withSpan(withHint(errorAt(x.pos, CodeUnknownName, "unknown name %q", x.text), hint), x)
		}
		return freshType()
	case "list":
		element := freshType()
		for i, arg := range x.args {
			term := s.expr(arg, env, false)
			if i == 0 {
				stampSite(element, arg.pos, "value")
			}
			s.equal(element, term, arg.pos)
		}
		return namedType("List", element)
	case "map":
		key, value := freshType(), freshType()
		for i := 0; i+1 < len(x.args); i += 2 {
			keyTerm := s.expr(x.args[i], env, false)
			valueTerm := s.expr(x.args[i+1], env, false)
			if i == 0 {
				stampSite(key, x.args[i].pos, "value")
				stampSite(value, x.args[i+1].pos, "value")
			}
			s.equal(key, keyTerm, x.args[i].pos)
			s.equal(value, valueTerm, x.args[i+1].pos)
		}
		s.constrain(key, x.pos, "Int", "String", "Bool")
		return namedType("Map", key, value)
	case "call":
		scope := s.called(x, env)
		if s.err != nil {
			return freshType()
		}
		if err := s.checker.normalizeCall(x, s.callableBinding(scope)); err != nil {
			s.err = err
			return freshType()
		}
		args := make([]*typeConstraint, len(x.args))
		for i, arg := range x.args {
			args[i] = s.expr(arg, env, false)
		}
		return s.termCall(x, args, scope, checked, 0)
	case "try":
		inner, family := s.unwrapParts(s.expr(x.left, env, true), x.pos, x, "try")
		s.recordEffect(family, x.pos)
		return inner
	case "catch":
		left := s.expr(x.left, env, true)
		if s.catchesOption(x.left, left) {
			// None has no error to name; the checker says so (#520).
			inner := freshType()
			s.equal(left, namedType("Option", inner), x.pos)
			return s.fallback(x, inner, copyInferScope(env))
		}
		inner, family := s.unwrapParts(left, x.pos, x, "catch")
		nested := copyInferScope(env)
		if x.text != "" {
			nested[x.text] = namedType("Error")
			nested["\x00error:"+x.text] = family
		}
		return s.fallback(x, inner, nested)
	case "index":
		receiver := s.expr(x.left, env, false)
		indexes := make([]*typeConstraint, len(x.args))
		for i, arg := range x.args {
			indexes[i] = s.expr(arg, env, false)
		}
		return s.index(receiver, indexes, x.pos, checked, false)
	case "slice":
		receiver := s.expr(x.left, env, false)
		for _, arg := range x.args {
			if arg != nil {
				s.equal(s.expr(arg, env, false), namedType("Int"), arg.pos)
			}
		}
		result := freshType()
		s.equal(result, receiver, x.pos)
		resolve := func() bool {
			root := receiver.root()
			if root.name == "" {
				return false
			}
			if root.name == "Bytes" {
				return true
			}
			element := freshType()
			s.equal(receiver, namedType("List", element), x.pos)
			return true
		}
		if !resolve() {
			s.pending = append(s.pending, resolve)
		}
		return result
	case "field":
		result := s.expr(x.left, env, false)
		for _, part := range strings.Split(x.text, ".") {
			result = s.recordField(result, part, x.pos)
		}
		return result
	case "record-with":
		receiver := s.expr(x.left, env, false)
		recordOK := true
		if root := receiver.root(); root.name != "" && !strings.HasPrefix(root.name, "@record:") {
			if _, inline := inlineRecordFields(valueType(root.name)); !inline {
				r := s.checker.types.all[root.name]
				if r == nil || r.choice || r.alias {
					recordOK = false
					if s.err == nil {
						s.err = withOnNonRecord(x.left.pos, displayConstraintType(root))
					}
				}
			}
		}
		for i, arg := range x.args {
			argTerm := s.expr(arg, env, false)
			if !recordOK {
				continue
			}
			field := s.recordField(receiver, x.argNames[i], x.argNamePos[i])
			if s.err == nil {
				found, foundOK := constraintType(argTerm)
				required, requiredOK := constraintType(field)
				if foundOK && requiredOK && found != required {
					s.err = withFieldType(arg, x.argNames[i], required, found)
				}
			}
			s.equal(field, argTerm, arg.pos)
		}
		result := freshType()
		s.equal(result, receiver, x.pos)
		return result
	case "index-write":
		receiver := s.expr(x.left.left, env, false)
		indexes := make([]*typeConstraint, len(x.left.args))
		for i, arg := range x.left.args {
			indexes[i] = s.expr(arg, env, false)
		}
		element := s.index(receiver, indexes, x.pos, false, true)
		s.equal(element, s.expr(x.right, env, false), x.pos)
		result := freshType()
		resolve := func() bool {
			root := receiver.root()
			if root.name == "" {
				return false
			}
			s.equal(result, namedType("Unit"), x.pos)
			return true
		}
		if !resolve() {
			s.pending = append(s.pending, resolve)
		}
		return result
	case "unary":
		required := "Int"
		if x.text == "not" {
			required = "Bool"
		}
		s.equal(s.expr(x.left, env, false), namedType(required), x.pos)
		return namedType(required)
	case "binary":
		left, right := s.expr(x.left, env, false), s.expr(x.right, env, false)
		leftType, leftOK := constraintType(left)
		rightType, rightOK := constraintType(right)
		// The string-context Int exception, as in the checker: with both
		// operand types concrete, one Int and one String concatenates.
		if x.text == "+" && leftOK && rightOK && leftType != rightType && (leftType == intType || leftType == stringType) && (rightType == intType || rightType == stringType) {
			return namedType("String")
		}
		if leftOK && rightOK && s.err == nil {
			s.err = textValueError(x, leftType, rightType)
		}
		if leftOK {
			if rightOK && leftType != rightType && s.err == nil {
				nLeft, nRight := x.left, x.right
				if isResult(rightType) && !isResult(leftType) {
					nLeft, nRight = nRight, nLeft
				}
				s.err = valueError(x.pos, x, CodeOperandTypes, fmt.Sprintf("operator %q has incompatible operand types %s and %s", x.text, leftType, rightType), operandHint(x, leftType, rightType), nLeft, nRight)
			}
		}
		if x.text == "==" || x.text == "!=" {
			s.optionAgainstPlain(x, left, right)
		}
		s.equal(left, right, x.pos)
		switch x.text {
		case "and", "or":
			s.equal(left, namedType("Bool"), x.pos)
			return namedType("Bool")
		case "==", "!=":
			// Equality capability (scalars, Bytes, and recursively equality-capable
			// inline records) is enforced by check.go once operand types settle.
			return namedType("Bool")
		case "<", "<=", ">", ">=":
			s.equal(left, namedType("Int"), x.pos)
			return namedType("Bool")
		case "+":
			s.constrain(left, x.pos, "Int", "String")
			return left
		default:
			s.equal(left, namedType("Int"), x.pos)
			return namedType("Int")
		}
	case "match":
		return s.match(x, env)
	case "collect":
		element := freshType()
		if len(x.entries) == 0 {
			s.emptyCollects = append(s.emptyCollects, emptyCollectRef{element, x.pos})
		}
		s.collectEntries(x.entries, env, element)
		return namedType("List", element)
	}
	s.fail(x.pos, "unsupported inference expression %q", x.kind)
	return freshType()
}

func (s *returnInference) collectEntries(entries []*collectEntry, env inferScope, element *typeConstraint) {
	for _, e := range entries {
		switch e.kind {
		case "expression":
			term := s.expr(e.expr, env, false)
			stampSite(element, e.expr.pos, "value")
			s.equal(element, term, e.expr.pos)
		case "splice":
			s.equal(s.expr(e.expr, env, false), namedType("List", element), e.expr.pos)
		case "if":
			holds := copyInferScope(env)
			s.names = holds
			cond := s.expr(e.expr, holds, false)
			s.names = nil
			if typ, ok := constraintType(cond); ok && typ != boolType && s.err == nil {
				err := withHint(errorAt(e.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(e.expr))), tryHint(typ))
				s.err = withSpan(err, e.expr)
			}
			s.equal(cond, namedType("Bool"), e.expr.pos)
			s.collectEntries(e.body, copyInferScope(holds), element)
			if len(e.otherwise) > 0 {
				s.collectEntries(e.otherwise, copyInferScope(env), element)
			}
		case "for":
			source := s.expr(e.expr, env, false)
			nested := copyInferScope(env)
			if e.rangeEnd != nil {
				s.equal(source, namedType("Int"), e.pos)
				s.equal(s.expr(e.rangeEnd, env, false), namedType("Int"), e.pos)
				if e.rangeStep != nil {
					s.equal(s.expr(e.rangeStep, env, false), namedType("Int"), e.pos)
				}
				nested[e.name] = namedType("Int")
				s.collectEntries(e.body, nested, element)
				continue
			}
			elementType, positionType := freshType(), freshType()
			s.collectionParts(source, elementType, positionType, e.pos)
			if e.secondName == "" {
				nested[e.name] = elementType
			} else {
				nested[e.name] = positionType
				nested[e.secondName] = elementType
			}
			s.collectEntries(e.body, nested, element)
		}
	}
}

func (s *returnInference) recordField(record *typeConstraint, name string, pos position) *typeConstraint {
	out := freshType()
	resolve := func() bool {
		root := record.root()
		if root.name == "" {
			return false
		}
		if strings.HasPrefix(root.name, "@record:") {
			names := strings.Split(strings.TrimPrefix(root.name, "@record:"), ",")
			for i, fieldName := range names {
				if fieldName == name {
					if i < len(root.args) {
						s.equal(out, root.args[i], pos)
					}
					return true
				}
			}
			if s.err == nil {
				s.err = withHint(errorAt(pos, CodeUnknownName, "type %s has no field %q", displayConstraintType(root), name), suggestHint(name, names))
			}
			return true
		}
		declaration := s.checker.types.all[root.name]
		if declaration == nil || declaration.choice || declaration.alias {
			if s.err == nil {
				s.err = errorAt(pos, CodeUnknownName, "type %s has no field %q", displayConstraintType(root), name)
			}
			return true
		}
		names := make([]string, len(declaration.fields))
		for i, field := range declaration.fields {
			names[i] = field.name
			if field.name == name {
				s.equal(out, termFromType(field.typ), pos)
				return true
			}
		}
		if s.err == nil {
			s.err = withHint(errorAt(pos, CodeUnknownName, "type %s has no field %q", root.name, name), suggestHint(name, names))
		}
		return true
	}
	if !resolve() {
		s.pending = append(s.pending, resolve)
	}
	return out
}

// validateInlineLiteralTerm checks an inline record literal's field names and
// field types against an expected inline record type with the checker's
// diagnostics, so an inference-triggering probe cannot preempt them.
func (s *returnInference) validateInlineLiteralTerm(x *expression, term *typeConstraint, expected valueType) {
	if s.err != nil || x == nil || x.kind != "inline-record" {
		return
	}
	fields, ok := inlineRecordFields(expected)
	if !ok {
		return
	}
	expectedFields := make(map[string]valueType, len(fields))
	expectedNames := make([]string, 0, len(fields))
	for _, field := range fields {
		expectedFields[field.name] = field.typ
		expectedNames = append(expectedNames, field.name)
	}
	seen := map[string]bool{}
	for _, name := range x.argNames {
		if _, ok := expectedFields[name]; !ok {
			s.err = withHint(errorAt(x.pos, CodeArgumentType, "inline record has no field %q", name), suggestHint(name, expectedNames))
			return
		}
		seen[name] = true
	}
	for _, field := range fields {
		if !seen[field.name] {
			s.err = withHint(errorAt(x.pos, CodeArgumentType, "inline record is missing field %q", field.name), fmt.Sprintf("inline record requires field %q", field.name))
			return
		}
	}
	root := term.root()
	if root.name == "" || !strings.HasPrefix(root.name, "@record:") {
		return
	}
	termNames := strings.Split(strings.TrimPrefix(root.name, "@record:"), ",")
	termFields := make(map[string]*typeConstraint, len(termNames))
	for i, name := range termNames {
		if i < len(root.args) {
			termFields[name] = root.args[i]
		}
	}
	for i, arg := range x.args {
		name := x.argNames[i]
		want, ok := expectedFields[name]
		if !ok {
			continue
		}
		fieldTerm := termFields[name]
		if fieldTerm == nil {
			continue
		}
		found, concrete := constraintType(fieldTerm)
		if !concrete || found == want {
			continue
		}
		msg := fmt.Sprintf("field %q requires type %s, found %s", name, want, found)
		s.err = valueError(arg.pos, arg, CodeArgumentType, msg, tryHint(found), arg)
		return
	}
}

// destructurePattern binds a let destructuring pattern's names to the RHS
// inline record's field terms, deferring when the RHS root is still unbound.
func (s *returnInference) destructurePattern(stmt *statement, value *typeConstraint, env inferScope) {
	root := value.root()
	if root.name == "" {
		terms := make([]*typeConstraint, len(stmt.pattern))
		for i, entry := range stmt.pattern {
			terms[i] = freshType()
			env[entry.name] = terms[i]
		}
		s.pending = append(s.pending, func() bool {
			root := value.root()
			if root.name == "" {
				return false
			}
			s.resolveDestructure(stmt, root, env, terms)
			return true
		})
		return
	}
	s.resolveDestructure(stmt, root, env, nil)
}

func displayConstraintType(root *typeConstraint) string {
	if typ, ok := constraintType(root); ok {
		return string(typ)
	}
	if strings.HasPrefix(root.name, "@record:") {
		names := strings.Split(strings.TrimPrefix(root.name, "@record:"), ",")
		parts := make([]string, len(names))
		for i, name := range names {
			field := "_"
			if i < len(root.args) {
				if ft, ok := constraintType(root.args[i]); ok {
					field = string(ft)
				}
			}
			parts[i] = name + ": " + field
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	if root.name == "@function" {
		if len(root.args) == 0 {
			return "function"
		}
		render := func(t *typeConstraint) string {
			if ft, ok := constraintType(t); ok {
				return string(ft)
			}
			if r := t.root(); r.name != "" {
				return displayConstraintType(r)
			}
			return "_"
		}
		params := make([]string, len(root.args)-1)
		for i, arg := range root.args[:len(root.args)-1] {
			params[i] = render(arg)
		}
		return "(" + strings.Join(params, ", ") + ") -> " + render(root.args[len(root.args)-1])
	}
	return root.name
}

func (s *returnInference) resolveDestructure(stmt *statement, root *typeConstraint, env inferScope, bound []*typeConstraint) {
	if root.name == "Result" {
		if s.err == nil {
			s.err = withHint(errorAt(stmt.pos, CodeUnhandledResult, "cannot destructure a Result"), "handle the Result with try or catch first")
		}
		return
	}
	if !strings.HasPrefix(root.name, "@record:") {
		if s.err == nil {
			s.err = errorAt(stmt.pos, CodeArgumentType, "cannot destructure %s as an inline named record", displayConstraintType(root))
		}
		return
	}
	names := strings.Split(strings.TrimPrefix(root.name, "@record:"), ",")
	byName := make(map[string]int, len(names))
	for i, name := range names {
		byName[name] = i
	}
	seenField := map[string]bool{}
	seenName := map[string]bool{}
	for i, entry := range stmt.pattern {
		if seenField[entry.field] {
			if s.err == nil {
				s.err = errorAt(entry.fieldPos, CodeDuplicateName, "field %q is defined more than once", entry.field)
			}
			return
		}
		seenField[entry.field] = true
		if seenName[entry.name] {
			if s.err == nil {
				s.err = errorAt(entry.bindingPos, CodeDuplicateName, "name %q is bound more than once", entry.name)
			}
			return
		}
		seenName[entry.name] = true
		idx, ok := byName[entry.field]
		if !ok {
			if s.err == nil {
				s.err = withHint(errorAt(entry.fieldPos, CodeArgumentType, "inline record has no field %q", entry.field), suggestHint(entry.field, names))
			}
			return
		}
		if bound == nil {
			if idx < len(root.args) {
				env[entry.name] = root.args[idx]
			}
		} else if i < len(bound) && idx < len(root.args) {
			s.equal(bound[i], root.args[idx], stmt.pos)
		}
	}
	for _, name := range names {
		if !seenField[name] {
			if s.err == nil {
				s.err = withHint(errorAt(stmt.pos, CodeArgumentType, "destructuring is missing field %q", name), fmt.Sprintf("inline record requires field %q", name))
			}
			return
		}
	}
}

func (s *returnInference) index(receiver *typeConstraint, indexes []*typeConstraint, pos position, checked, write bool) *typeConstraint {
	element := freshType()
	result := freshType()
	resolve := func() bool {
		root := receiver.root()
		if root.name == "" {
			return false
		}
		switch root.name {
		case "List", "Array":
			if len(root.args) != 1 {
				s.fail(pos, "invalid collection type")
				return true
			}
			s.equal(element, root.args[0], pos)
			for _, idx := range indexes {
				s.equal(idx, namedType("Int"), pos)
			}
			if checked {
				s.equal(result, namedType("Result", element, namedType("Error")), pos)
			} else {
				s.equal(result, element, pos)
			}
		case "Bytes":
			for _, idx := range indexes {
				s.equal(idx, namedType("Int"), pos)
			}
			if write {
				if s.err == nil {
					s.err = withHint(errorAt(pos, CodeArgumentType, "Bytes is immutable and cannot be assigned by index"), "build a new Bytes with bytes.concat or bytes.slice")
				}
				return true
			}
			if checked {
				s.equal(result, namedType("Result", namedType("Int"), namedType("Error")), pos)
			} else {
				s.equal(result, namedType("Int"), pos)
			}
		case "Map":
			if len(root.args) != 2 {
				s.fail(pos, "invalid map type")
				return true
			}
			for _, idx := range indexes {
				s.equal(idx, root.args[0], pos)
			}
			if write {
				s.equal(result, root.args[1], pos)
			} else {
				s.equal(result, namedType("Option", root.args[1]), pos)
			}
		default:
			s.fail(pos, "indexing requires a collection")
		}
		return true
	}
	if !resolve() {
		s.pending = append(s.pending, resolve)
	}
	return result
}

func (s *returnInference) collectionParts(collection, element, index *typeConstraint, pos position) {
	resolve := func() bool {
		root := collection.root()
		if root.name == "" {
			return false
		}
		switch root.name {
		case "List":
			if len(root.args) == 1 {
				s.equal(element, root.args[0], pos)
				s.equal(index, namedType("Int"), pos)
				return true
			}
		case "Array":
			if len(root.args) == 1 {
				s.equal(element, root.args[0], pos)
				s.equal(index, namedType("List", namedType("Int")), pos)
				return true
			}
		case "Map":
			if len(root.args) == 2 {
				s.equal(index, root.args[0], pos)
				s.equal(element, root.args[1], pos)
				return true
			}
		}
		s.fail(pos, "loop requires a collection")
		return true
	}
	if !resolve() {
		s.pending = append(s.pending, resolve)
	}
}

func (s *returnInference) match(x *expression, env inferScope) *typeConstraint {
	reads, tail := s.valueReads, s.wordTail
	subject := s.expr(x.left, env, false)
	result := freshType()
	normal := false
	for _, arm := range x.arms {
		nested := copyInferScope(env)
		for pi := range arm.patterns {
			pattern := &arm.patterns[pi]
			switch pattern.kind {
			case "text":
				s.equal(subject, namedType(string(stringType)), pattern.pos)
			case "number":
				s.equal(subject, namedType(string(intType)), pattern.pos)
			case "bool":
				s.equal(subject, namedType(string(boolType)), pattern.pos)
			case "variant":
				s.bindPatternNames(pattern, subject, nested)
			}
		}
		branch := s.block(arm.body, nested, reads, false)
		if branch.root().name != string(neverType) && reads {
			normal = true
			stampSite(result, lastValuePos(arm.body), "value")
			s.equalAnswer(result, branch, lastValuePos(arm.body), tail)
		}
	}
	if !reads {
		// An ordinary line's arms drop their values (#226).
		return namedType(string(unitType))
	}
	if !normal {
		return namedType(string(neverType))
	}
	return result
}

// bindPatternNames constrains the pattern's subject to the variant it names
// and registers the names its fields bind, so a case body infers through them.
func (s *returnInference) bindPatternNames(pattern *matchPattern, subject *typeConstraint, nested inferScope) {
	switch pattern.kind {
	case "bind":
		nested[pattern.name] = subject
		return
	case "variant":
	default:
		return
	}
	choice, index := s.checker.resolveVariant(pattern.name)
	if choice == nil {
		s.fail(pattern.pos, "unknown choice variant %q", pattern.name)
		return
	}
	param := freshType()
	expected := namedType(choice.id())
	if choice.typeParam != "" {
		expected = namedType(choice.id(), param)
	}
	s.equal(subject, expected, pattern.pos)
	for i := range pattern.fields {
		if i < len(choice.variants[index].fields) {
			s.bindPatternNames(&pattern.fields[i], templateTerm(choice.variants[index].fields[i].typ, choice.typeParam, param), nested)
		}
	}
}

// fieldWordType reports a `_.name` whose value nothing gives a type.
func fieldWordType(w *word) error {
	if w.constructor {
		return constructorType(w)
	}
	end := w.pos
	end.column += utf8.RuneCountInString(w.field)
	return withHint(withSpanRange(errorAt(w.pos, CodeArgumentType, "nothing tells which type %s reads", w.field), w.pos, end),
		fmt.Sprintf("give the type where the function is kept, as in let key: (Ticket) -> Int = %s", w.field))
}

// termCall carries callable terms through inference without creating a runtime
// Result: a partial's Result, if any, is its future invocation contract.
func (s *returnInference) termCall(x *expression, args []*typeConstraint, env inferScope, checked bool, offset int) *typeConstraint {
	s.callScope = env
	var holes []*typeConstraint
	for i, arg := range x.args {
		if arg.kind == "hole" && i+offset < len(args) {
			holes = append(holes, args[i+offset])
		}
	}
	if len(holes) > 0 || x.passed {
		checked = false
		if !s.partialArity(x, args, env, offset) {
			return freshType()
		}
	}
	if x.text == "fail" && len(holes) == 0 && !x.passed && env[x.text] == nil {
		// fail leaves the word with an Error, like return err(...): the
		// enclosing word's effective signature is fallible (#521).
		s.recordEffect(namedType("Error"), x.pos)
	}
	var result *typeConstraint
	if binding := env[x.text]; binding != nil {
		root := binding.root()
		word, _ := s.checker.resolveWord(x.text)
		if root.name == "@function" || (root.name == "" && word == nil && !HostWord(x.text)) {
			result = freshType()
			if count := len(root.args) - 1; root.name == "@function" && count != len(args) && s.err == nil {
				s.err = argumentCountError(x, count, count, len(args), false)
				return result
			}
			params := append(append([]*typeConstraint{}, args...), result)
			// A binding with declared parameter types narrates a mismatched
			// argument as the checking pass's function-value call does, instead
			// of failing the unify below with the generic inference message.
			for i := range args {
				if i+1 < len(root.args) {
					s.callArgument(x, args, i, root.args[i], offset)
				}
			}
			s.equal(binding, namedType("@function", params...), x.pos)
		} else if root.name == "" {
			// A later call site may establish that this binding is callable.
			// Until then, guessing the same-named word changes the program.
			result = freshType()
			view, current := s.checker, s.current
			deferred := result
			s.pending = append(s.pending, func() bool {
				resolved := binding.root()
				if resolved.name == "" {
					return false
				}
				if resolved.name == "@function" {
					params := append(append([]*typeConstraint{}, args...), deferred)
					s.equal(binding, namedType("@function", params...), x.pos)
				} else {
					previous, previousWord := s.checker, s.current
					s.checker, s.current = view, current
					target := s.call(x, args, checked, offset)
					s.checker, s.current = previous, previousWord
					s.equal(deferred, target, x.pos)
				}
				return true
			})
		}
	}
	if result == nil {
		result = s.call(x, args, checked, offset)
	}
	if len(holes) == 0 && !x.passed {
		return result
	}
	partial := namedType("@function", append(holes, result)...)
	if s.partialTerms == nil {
		s.partialTerms = map[*expression]*typeConstraint{}
	}
	s.partialTerms[x] = partial
	return partial
}

// partialArity reports a partial that does not name every argument of what
// it applies — one hole or value per parameter, with a defaulted one allowed
// to be left out — and says whether inference may go on. The checking pass
// reports the same diagnostic, but it runs after inference: a partial that
// is short would leave with a function type of one parameter per hole and
// fail at the first use of the value, away from the partial (#285). A range
// inference does not know is left to the checking pass.
func (s *returnInference) partialArity(x *expression, args []*typeConstraint, env inferScope, offset int) bool {
	if s.err != nil {
		return true
	}
	minimum, maximum := -1, -1
	if binding := env[x.text]; binding != nil && binding.root().name == "@function" {
		if count := len(binding.root().args) - 1; count > 0 {
			minimum, maximum = count, count
		}
	} else if word, _ := s.checker.resolveWord(x.text); word != nil {
		maximum = len(word.params)
		for minimum = maximum; minimum > 0 && word.params[minimum-1].defaultExpr != nil; minimum-- {
		}
	} else if signature, ok := inferenceBuiltins[x.text]; ok {
		maximum = len(signature.params)
		minimum = maximum
		if d := builtinTrailingDefaults[x.text]; len(d.values) > 0 {
			minimum = d.arity - len(d.values)
		}
	} else if bounds, ok := inferenceArities[x.text]; ok {
		minimum, maximum = bounds[0], bounds[1]
	}
	if minimum < 0 || (minimum <= len(args) && len(args) <= maximum) {
		return true
	}
	if x.text == "list.slice" || x.text == "text.slice" {
		s.err = withSpan(errorAt(x.pos, CodeArgumentCount, "%s requires 2 or 3 arguments, found %d", x.text, len(args)), x)
	} else {
		s.err = argumentCountError(x, minimum, maximum, len(args), hasFlowLeadingHole(x, offset))
	}
	return false
}

// inferenceArities gives the argument range of the built-ins that call
// handles by name instead of through a table signature. The checking pass
// owns each range; TestPartialsArityMatchesTheCheckingPass pins that a
// partial and a plain call report the same diagnostic for every entry.
var inferenceArities = map[string][2]int{
	"print":       {1, 1},
	"value.show":  {1, 1},
	"list.append": {2, 2}, "list.length": {1, 1}, "list.is-empty": {1, 1},
	"list.concat": {1, 1}, "list.append-all": {2, 2}, "list.reverse": {1, 1},
	"list.remove-at": {2, 2}, "buffer.line": {2, 2}, "buffer.set-line": {3, 3}, "list.unique": {1, 1},
	"list.map": {2, 2}, "list.filter": {2, 2}, "list.find": {2, 2},
	"list.any": {2, 2}, "list.all": {2, 2}, "list.fold": {3, 3},
	"list.map-indexed": {2, 2}, "list.zip-with": {3, 3}, "list.sort-with": {2, 2},
	"list.try-map": {2, 2},
	"array.select": {2, 2}, "list.contains": {2, 2}, "list.insert": {3, 3},
	"list.first": {1, 1}, "list.last": {1, 1}, "list.slice": {2, 3}, "text.slice": {2, 3},
	"list.sort": {1, 1}, "list.sort-by": {2, 2}, "file.exists": {1, 1},
	"bytes.at": {2, 2}, "bytes.concat": {1, 1},
	"array.new": {2, 2}, "array.resize": {3, 3},
	"array.shape": {1, 1}, "array.rank": {1, 1}, "array.length": {1, 1},
	"map.length": {1, 1}, "map.keys": {1, 1}, "map.values": {1, 1},
	"map.contains": {2, 2}, "map.get": {3, 3}, "map.remove": {2, 2}, "map.merge": {2, 2}, "map.put": {3, 3},
	"set.add": {2, 2}, "set.remove": {2, 2}, "set.contains": {2, 2},
	"set.length": {1, 1}, "set.values": {1, 1},
	"json.parse": {1, 1}, "json.encode": {1, 1},
	"json.field": {2, 2}, "json.at": {2, 2}, "json.text": {2, 2}, "json.int": {2, 2}, "json.bool": {2, 2}, "json.list": {2, 2}, "json.object": {2, 2}, "json.decode": {2, 2}, "console.options": {2, 2}, "console.usage": {2, 2}, "xml.decode": {2, 2},
}

type inferenceSignature struct {
	params []valueType
	result valueType
}

var inferenceBuiltins = func() map[string]inferenceSignature {
	table := map[string]inferenceSignature{}
	add := func(names string, result valueType, params ...valueType) {
		for _, name := range strings.Fields(names) {
			table[name] = inferenceSignature{params: params, result: result}
		}
	}
	add("int.to-string", stringType, intType)
	add("int.mod-floor", intType, intType, intType)
	add("int.and int.or int.xor int.shift-left int.shift-right", intType, intType, intType)
	add("int.popcount int.count-trailing-zeros", intType, intType)
	add("text.reverse text.upper text.lower text.trim", stringType, stringType)
	add("text.to-int", intParseResultType, stringType)
	add("text.length text.line-count text.word-count", intType, stringType)
	add("text.contains", boolType, stringType, stringType)
	add("text.index-of", intType, stringType, stringType)
	add("text.code-at", intType, stringType, intType)
	add("text.replace", stringType, stringType, stringType, stringType)
	add("text.replace-once", stringResultType, stringType, stringType, stringType)
	add("text.between", "Option<String>", stringType, stringType, stringType)
	add("text.split", "List<String>", stringType, stringType)
	add("text.lines", "List<String>", stringType)
	add("text.join", stringType, "List<String>", stringType)
	add("text.to-code-points", "List<Int>", stringType)
	add("text.from-code-points", stringType, "List<Int>")
	add("text.starts-with text.ends-with", boolType, stringType, stringType)
	add("text.repeat", stringType, stringType, intType)
	add("text.pad-left text.pad-right", stringType, stringType, intType, stringType)
	add("text.wrap", "List<String>", stringType, intType)
	add("text.insert", stringType, stringType, intType, stringType)
	add("text.remove", stringType, stringType, intType, intType)
	add("text.sentences", "List<String>", stringType)
	add("bytes.empty", bytesType)
	add("bytes.from-list", bytesResultType, "List<Int>")
	add("bytes.to-list", "List<Int>", bytesType)
	add("bytes.length", intType, bytesType)
	add("bytes.slice", bytesType, bytesType, intType, intType)
	add("bytes.from-utf8", bytesType, stringType)
	add("bytes.to-utf8", bytesStringResultType, bytesType)
	add("bytes.to-utf8-lossy", stringType, bytesType)
	add("encoding.base64-encode encoding.base64url-encode encoding.hex-encode", stringType, bytesType)
	add("encoding.base64-decode encoding.base64url-decode encoding.hex-decode", bytesResultType, stringType)
	add("encoding.url-encode encoding.form-encode", stringType, stringType)
	add("encoding.url-decode encoding.form-decode", stringResultType, stringType)
	add("hash.sha256", bytesType, bytesType)
	add("hash.hmac-sha256", bytesType, bytesType, bytesType)
	add("random.secure-bytes", bytesResultType, intType)
	add("random.secure-int", intResultType, intType, intType)
	add("random.uuid", stringResultType)
	add("buffer.new", bufferType)
	add("buffer.add-line", bufferType, bufferType, stringType)
	add("buffer.line-count", intType, bufferType)
	add("buffer.to-text", stringBufferResultType, bufferType)
	add("buffer.append", bufferType, bufferType, stringType)
	add("buffer.append-bytes", bufferType, bufferType, bytesType)
	add("buffer.clear", bufferType, bufferType)
	add("buffer.byte-length", intType, bufferType)
	add("buffer.to-bytes", bytesType, bufferType)
	add("buffer.to-text-lossy", stringType, bufferType)
	add("file.read", stringFileResultType, stringType)
	add("file.read-bytes", bytesResultType, stringType, intType)
	add("file.read-lossy", stringFileResultType, stringType)
	add("file.open", fileResultType, stringType)
	add("file.open-bytes", fileResultType, stringType)
	add("file.read-line", terminalReadKeyResultType, fileType)
	add("file.read-chunk", optionBytesFileResultType, fileType, intType)
	add("file.close", unitType, fileType)
	add("file.write", unitFileResultType, stringType, stringType, boolType)
	add("file.write-bytes", unitFileResultType, bytesType, stringType, boolType)
	add("file.list", stringListFileResultType, stringType)
	add("file.size file.free-space", intFileResultType, stringType)
	add("file.modified", instantFileResultType, stringType)
	add("file.join", stringType, stringType, stringType)
	add("file.base file.extension file.directory-of", stringType, stringType)
	add("file.delete file.delete-tree", unitFileResultType, stringType)
	add("file.make-folder", unitFileResultType, stringType, boolType)
	add("file.make-temp-folder", stringFileResultType, stringType)
	add("file.move", unitFileResultType, stringType, stringType, boolType)
	add("file.sync", unitFileResultType, stringType)
	add("file.set-mode", unitFileResultType, stringType, intType)
	add("file.write-private", unitFileResultType, stringType, stringType)
	add("file.make-folder-private", unitFileResultType, stringType, boolType)
	add("file.lock", lockFileResultType, stringType, boolType, boolType)
	add("net.listen", netListenerResultType, stringType, intType)
	add("net.port", intType, netListenerType)
	add("net.accept", netRequestOptionResultType, netListenerType, intType)
	add("net.method net.request-url", stringType, netRequestType)
	add("net.request-headers", netHeadersType, netRequestType)
	add("net.request-stream", netStreamType, netRequestType)
	add("net.respond", valueTypeResultUnitError, netRequestType, intType, stringType, netHeadersType, bytesType)
	add("net.respond-stream", netWriterResultType, netRequestType, intType, stringType, netHeadersType)
	add("net.write-chunk", valueTypeResultUnitError, netResponseWriterType, bytesType)
	add("net.finish-response", valueTypeResultUnitError, netResponseWriterType)
	add("net.close-request", unitType, netRequestType)
	add("net.close-listener", unitType, netListenerType)
	add("file.unlock", unitType, lockType)
	add("read-line", stringResultType, stringType)
	add("console.arg", stringResultType, intType)
	add("console.read-all", stringResultType)
	add("console.args", listOfStrings)
	add("console.args-count", intType)
	add("fail", neverType, stringType, stringType)
	add("console.exit", neverType, intType)
	add("console.fail", neverType, stringType)
	add("check.true check.false", unitType, boolType, stringType)
	add("check.fail", unitType, stringType)
	add("check.clock", unitType, instantType)
	add("check.files", unitType)
	add("check.fail-next-write", unitType, stringType)
	add("env.get", "Option<String>", stringType)
	add("env.load", valueTypeResultUnitError, stringType)
	add("env.all", "Map<String, String>")
	add("proc.open-url", valueTypeResultUnitError, stringType)
	add("proc.run", "Result<Json, Error>", "List<String>", stringType, intType, stringType, intType, boolType, boolType, "Map<String, String>")
	add("proc.spawn", procResultType, "List<String>", stringType, boolType, "Map<String, String>", stringType)
	add("proc.write-line", valueTypeResultUnitError, procType, stringType)
	add("proc.write-bytes", valueTypeResultUnitError, procType, bytesType)
	add("proc.close-stdin", unitType, procType)
	add("proc.read-line", terminalReadKeyResultType, procType, intType, intType)
	add("proc.wait", intResultType, procType, intType)
	add("proc.ended", "Option<Int>", procType)
	add("proc.kill", unitType, procType)
	add("json.field", "Option<Json>", jsonType, stringType)
	add("json.at", "Option<Json>", jsonType, "List<String>")
	for name, word := range jsonFieldWords {
		add(name, word.result, jsonType, stringType)
	}
	add("error.new", errorType, stringType, stringType, errorDetailsType)
	add("error.wrap", errorType, stringType, stringType, errorType, errorDetailsType)
	add("error.cause", "Option<Error>", errorType)
	add("error.code error.message error.operation error.file", stringType, errorType)
	add("error.line error.column", intType, errorType)
	add("error.detail", stringType, errorType, stringType)
	add("date.new", dateType, intType, intType, intType)
	add("time.new", timeType, intType, intType, intType)
	add("date.parse", "Result<Date, Error>", stringType)
	add("time.parse", "Result<Time, Error>", stringType)
	add("duration.parse", "Result<Duration, Error>", stringType)
	add("date.to-string", stringType, dateType)
	add("time.to-string", stringType, timeType)
	add("duration.to-string", stringType, durationType)
	add("date.add-days", dateType, dateType, intType)
	add("date.today", dateType, timezoneType)
	add("duration.new", durationType, intType)
	add("duration.from-milliseconds", durationType, intType)
	add("duration.between", durationType, instantType, instantType)
	add("duration.to-milliseconds", intType, durationType)
	add("duration.sleep", valueTypeResultUnitError, durationType)
	add("console.err console.write console.err-write", unitType, stringType)
	add("terminal.stdin-is-tty terminal.stdout-is-tty terminal.stderr-is-tty", boolType)
	add("terminal.enter-raw", valueTypeResultUnitError)
	add("terminal.leave-raw", unitType)
	add("terminal.read-key", terminalReadKeyResultType, intType)
	add("terminal.size", terminalSizeResultType)
	add("net.fetch", netResponseResultType, stringType, stringType, netHeadersType, bytesType, intType)
	add("net.status", intType, netResponseType)
	add("net.status-text net.url", stringType, netResponseType)
	add("net.headers", netHeadersType, netResponseType)
	add("net.response-stream", netStreamType, netResponseType)
	add("net.close-response", unitType, netResponseType)
	add("net.read-line", terminalReadKeyResultType, netStreamType, intType, intType)
	add("net.read-chunk", optionBytesFileResultType, netStreamType, intType, intType)
	add("net.used", boolType, netStreamType)
	add("net.close", unitType, netStreamType)
	add("instant.now", instantType)
	add("instant.parse", "Result<Instant, Error>", stringType)
	add("instant.to-string", stringType, instantType)
	add("instant.add-duration", instantType, instantType, durationType)
	add("timezone.load", "Result<TimeZone, Error>", stringType)
	add("timezone.system", "Result<TimeZone, Error>")
	add("timezone.name", stringType, timezoneType)
	add("zoned.new", zonedType, dateType, timeType, timezoneType)
	add("zoned.to-string", stringType, zonedType)
	add("zoned.instant", instantType, zonedType)
	add("zoned.in-zone", zonedType, zonedType, timezoneType)
	add("zoned.add-days", zonedType, zonedType, intType)
	add("zoned.add-duration", zonedType, zonedType, durationType)
	return table
}()

// callArgument unifies one argument with its expected term, narrating a
// mismatch between two concrete types as the checking pass's call does. A
// flow step's leading argument is the passing value, which has no written
// expression yet (offset 1); the checking pass spans the whole step there,
// so inference does too.
func (s *returnInference) callArgument(x *expression, args []*typeConstraint, i int, expected *typeConstraint, offset int) {
	actual := args[i]
	if s.err == nil {
		found, foundOK := constraintType(actual)
		required, requiredOK := constraintType(expected)
		if requiredOK && isInlineRecordType(required) && i >= offset && i-offset < len(x.args) && x.args[i-offset].kind == "inline-record" {
			s.validateInlineLiteralTerm(x.args[i-offset], actual, required)
		}
		if s.err == nil && foundOK && requiredOK && found != required {
			span := x
			if i >= offset && i-offset < len(x.args) {
				span = x.args[i-offset]
			}
			msg := fmt.Sprintf("%s of %s requires type %s, found %s", argumentLabel(x, i), spelled(x.text), required, found)
			s.err = valueError(x.pos, span, CodeArgumentType, msg, argumentHint(x.text, required, found), span)
		}
	}
	s.equal(actual, expected, x.pos)
}

func (s *returnInference) call(x *expression, args []*typeConstraint, checked bool, offset int) *typeConstraint {
	if choice, index := s.checker.resolveVariant(x.text); choice != nil {
		param := freshType()
		result := namedType(choice.id())
		if choice.typeParam != "" {
			result = namedType(choice.id(), param)
		}
		fields := choice.variants[index].fields
		for i, arg := range args {
			if i < len(fields) {
				s.equal(arg, templateTerm(fields[i].typ, choice.typeParam, param), x.pos)
			}
		}
		return result
	}
	if record := s.checker.types.visible[x.text]; record != nil && !record.alias && !record.choice {
		for i, arg := range args {
			index := i
			if len(x.argNames) > i {
				index = -1
				for j, field := range record.fields {
					if field.name == x.argNames[i] {
						index = j
						break
					}
				}
			}
			if index >= 0 && index < len(record.fields) {
				s.equal(arg, termFromType(record.fields[index].typ), x.pos)
			}
		}
		return namedType(record.id())
	}
	if word, private := s.checker.resolveWord(x.text); word != nil {
		if private != nil {
			if s.err == nil {
				s.err = withHint(withSpan(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", word.name, private.name), x), fmt.Sprintf("remove the leading underscore in %s to export it", private.path))
			}
			return freshType()
		}
		if len(args) > len(word.params) {
			if s.err == nil {
				minimum := len(word.params)
				for minimum > 0 && word.params[minimum-1].defaultExpr != nil {
					minimum--
				}
				s.err = argumentCountError(x, minimum, len(word.params), len(args), hasFlowLeadingHole(x, offset))
			}
			return freshType()
		}
		for i := range args {
			if i < len(word.params) {
				expected := termFromType(word.params[i].typ)
				if terms := s.params[word]; i < len(terms) {
					expected = terms[i]
				}
				s.callArgument(x, args, i, expected, offset)
			}
		}
		return s.wordResult(word)
	}
	if signature, ok := inferenceBuiltins[x.text]; ok {
		if len(args) > len(signature.params) {
			if s.err == nil {
				minimum := len(signature.params)
				if d := builtinTrailingDefaults[x.text]; len(d.values) > 0 {
					minimum = d.arity - len(d.values)
				}
				s.err = argumentCountError(x, minimum, len(signature.params), len(args), hasFlowLeadingHole(x, offset))
			}
			return freshType()
		}
		for i := range args {
			if i < len(signature.params) {
				s.callArgument(x, args, i, termFromType(signature.params[i]), offset)
			}
		}
		return termFromType(signature.result)
	}
	switch x.text {
	case "check.equal", "check.not-equal":
		if len(args) >= 2 {
			s.equal(args[0], args[1], x.pos)
		}
		if len(args) >= 3 {
			s.callArgument(x, args, 2, namedType("String"), offset)
		}
		return namedType("Unit")
	case "print":
		// The checking pass owns print's rejection (printAccepts and the
		// print-type diagnostic in call); constraining the argument here would
		// preempt it and drift from the Set shapes it accepts.
		return namedType("Unit")
	case "value.show":
		// Any type shows, so the argument carries no constraint; the
		// checking pass owns the arity. The result is String.
		return namedType("String")
	case "ok", "err":
		if s.current == nil {
			s.fail(x.pos, "%s requires a Result word context", x.text)
			return freshType()
		}
		result := s.wordResult(s.current)
		inner, family := freshType(), freshType()
		s.equal(result, namedType("Result", inner, family), x.pos)
		if len(args) == 0 && x.text == "ok" {
			s.equal(inner, namedType(string(unitType)), x.pos)
		}
		if len(args) > 0 {
			if x.text == "ok" {
				// ok around a call that itself returns a Result names the
				// call and the missing try, the checking pass's diagnostic (#490).
				if s.err == nil && offset == 0 && len(x.args) > 0 && callsFallible(x.args[0]) && args[0].root().name == "Result" && inner.root().name != "Result" {
					s.err = okOfFallibleCall(x, x.args[0])
				} else {
					s.equal(args[0], inner, x.pos)
				}
			} else {
				s.equal(args[0], namedType("Error"), x.pos)
			}
		}
		return result
	case "bytes.at":
		if len(args) > 0 {
			s.equal(args[0], namedType("Bytes"), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], namedType("Int"), x.pos)
		}
		if checked {
			return namedType("Result", namedType("Int"), namedType("Error"))
		}
		return namedType("Int")
	case "bytes.concat":
		if len(args) > 0 {
			s.equal(args[0], namedType("List", namedType("Bytes")), x.pos)
		}
		if checked {
			return namedType("Result", namedType("Bytes"), namedType("Error"))
		}
		return namedType("Bytes")
	case "list.new":
		return namedType("List", freshType())
	case "list.concat":
		if len(args) != 1 {
			if s.err == nil {
				s.err = withHint(errorAt(x.pos, CodeArgumentCount, "list.concat requires 1 argument, found %d", len(args)),
					"list.concat takes one list of lists, as in list.concat([a, b])")
			}
			return namedType("List", freshType())
		}
		element := freshType()
		expected := namedType("List", namedType("List", element))
		expected.site, expected.siteKind = x.pos, "list.concat"
		expected.args[0].site, expected.args[0].siteKind = x.pos, "list.concat"
		s.equal(args[0], expected, x.pos)
		if checked {
			return namedType("Result", namedType("List", element), namedType("Error"))
		}
		return namedType("List", element)
	case "list.append-all":
		element := freshType()
		list := namedType("List", element)
		if len(args) > 0 {
			s.equal(args[0], list, x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], list, x.pos)
		}
		if checked {
			return namedType("Result", list, namedType("Error"))
		}
		return list
	case "list.reverse":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		return namedType("List", element)
	case "list.remove-at":
		element := freshType()
		list := namedType("List", element)
		if len(args) > 0 {
			s.equal(args[0], list, x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], namedType("Int"), x.pos)
		}
		if checked {
			return namedType("Result", list, namedType("Error"))
		}
		return list
	case "buffer.line", "buffer.set-line":
		if len(args) > 0 {
			s.equal(args[0], namedType(string(bufferType)), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], namedType("Int"), x.pos)
		}
		result := namedType("String")
		if x.text == "buffer.set-line" {
			if len(args) > 2 {
				s.equal(args[2], namedType("String"), x.pos)
			}
			result = namedType(string(bufferType))
		}
		if checked {
			return namedType("Result", result, namedType("Error"))
		}
		return result
	case "list.unique":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		return namedType("List", element)
	case "list.map":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			mapped := freshType()
			s.equal(args[1], namedType("@function", element, mapped), x.pos)
			return namedType("List", mapped)
		}
		return freshType()
	case "list.map-indexed":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			mapped := freshType()
			s.equal(args[1], namedType("@function", namedType("Int"), element, mapped), x.pos)
			return namedType("List", mapped)
		}
		return freshType()
	case "list.zip-with":
		a := freshType()
		b := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", a), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], namedType("List", b), x.pos)
		}
		if len(args) > 2 {
			c := freshType()
			s.equal(args[2], namedType("@function", a, b, c), x.pos)
			return namedType("List", c)
		}
		return freshType()
	case "list.try-map":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			mapped := freshType()
			s.equal(args[1], namedType("@function", element, namedType("Result", mapped, namedType("Error"))), x.pos)
			return namedType("Result", namedType("List", mapped), namedType("Error"))
		}
		return namedType("Result", namedType("List", freshType()), namedType("Error"))
	case "list.filter", "list.find", "list.any", "list.all":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], namedType("@function", element, namedType("Bool")), x.pos)
		}
		switch x.text {
		case "list.filter":
			return namedType("List", element)
		case "list.find":
			return namedType("Option", element)
		default:
			return namedType("Bool")
		}
	case "array.select":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("Array", element), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], namedType("@function", namedType("List", element), namedType("Bool")), x.pos)
		}
		return namedType("Array", element)
	case "list.contains":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], element, x.pos)
		}
		return namedType("Bool")
	case "list.sort":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		return namedType("List", element)
	case "list.sort-by":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			// The key's result is open between Int and String; the checking
			// pass gates it, so no allowed-types rule is recorded here.
			s.equal(args[1], namedType("@function", element, freshType()), x.pos)
		}
		return namedType("List", element)
	case "list.sort-with":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			// The comparator's result is gated to Int by the checking pass,
			// so inference leaves it open like list.sort-by's key.
			s.equal(args[1], namedType("@function", element, element, freshType()), x.pos)
		}
		return namedType("List", element)
	case "list.fold":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) < 2 {
			return freshType()
		}
		// shortcut: a Result accumulator that resolves later than this point
		// fails as an inference conflict instead of the checking pass's
		// callback rejection; revisit if inference gains late Result checks.
		if typ, known := constraintType(args[1]); known && isResult(typ) {
			return args[1]
		}
		if len(args) > 2 {
			s.equal(args[2], namedType("@function", args[1], element, args[1]), x.pos)
		}
		return args[1]
	case "file.exists":
		if len(args) > 0 {
			s.equal(args[0], namedType("String"), x.pos)
		}
		if checked {
			return termFromType(boolFileResultType)
		}
		return namedType("Bool")
	case "list.length", "list.is-empty", "list.append", "list.insert":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if x.text == "list.length" {
			return namedType("Int")
		}
		if x.text == "list.is-empty" {
			return namedType("Bool")
		}
		if x.text == "list.insert" {
			if len(args) > 1 {
				s.equal(args[1], namedType("Int"), x.pos)
			}
			if len(args) > 2 {
				s.equal(args[2], element, x.pos)
			}
		} else if len(args) > 1 {
			s.equal(args[1], element, x.pos)
		}
		if checked {
			return namedType("Result", namedType("List", element), namedType("Error"))
		}
		return namedType("List", element)

	case "list.first", "list.last":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if checked {
			return namedType("Result", element, namedType("Error"))
		}
		return element
	case "text.slice":
		for i, arg := range args {
			want := "Int"
			if i == 0 {
				want = "String"
			}
			s.equal(arg, namedType(want), x.pos)
		}
		return namedType("String")
	case "list.slice":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", element), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], namedType("Int"), x.pos)
		}
		if len(args) > 2 {
			s.equal(args[2], namedType("Int"), x.pos)
		}
		return namedType("List", element)
	case "array.new":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("List", namedType("Int")), x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], element, x.pos)
		}
		result := namedType("Array", element)
		if checked {
			return namedType("Result", result, namedType("Error"))
		}
		return result
	case "array.resize", "array.shape", "array.rank", "array.length":
		element := freshType()
		if len(args) > 0 {
			s.equal(args[0], namedType("Array", element), x.pos)
		}
		switch x.text {
		case "array.resize":
			if len(args) > 1 {
				s.equal(args[1], namedType("List", namedType("Int")), x.pos)
			}
			if len(args) > 2 {
				s.equal(args[2], element, x.pos)
			}
			if checked {
				return namedType("Result", namedType("Array", element), namedType("Error"))
			}
			return namedType("Array", element)
		case "array.shape":
			return namedType("List", namedType("Int"))
		default:
			return namedType("Int")
		}
	case "map.length", "map.contains", "map.get", "map.remove", "map.put", "map.merge", "map.keys", "map.values":
		key, value := freshType(), freshType()
		collection := namedType("Map", key, value)
		if len(args) > 0 {
			s.equal(args[0], collection, x.pos)
		}
		if x.text == "map.merge" {
			if len(args) > 1 {
				s.equal(args[1], collection, x.pos)
			}
			return collection
		}
		if len(args) > 1 {
			s.equal(args[1], key, x.pos)
		}
		if (x.text == "map.put" || x.text == "map.get") && len(args) > 2 {
			s.equal(args[2], value, x.pos)
		}
		switch x.text {
		case "map.length":
			return namedType("Int")
		case "map.contains":
			return namedType("Bool")
		case "map.put", "map.remove":
			return collection
		case "map.get":
			return value
		case "map.keys":
			return namedType("List", key)
		case "map.values":
			return namedType("List", value)
		default:
			return namedType("Unit")
		}
	case "set.new":
		return namedType("Set", freshType())
	case "set.add", "set.remove", "set.contains", "set.length", "set.values":
		elem := freshType()
		collection := namedType("Set", elem)
		if len(args) > 0 {
			s.equal(args[0], collection, x.pos)
		}
		if len(args) > 1 {
			s.equal(args[1], elem, x.pos)
		}
		switch x.text {
		case "set.add", "set.remove":
			return collection
		case "set.contains":
			return namedType("Bool")
		case "set.length":
			return namedType("Int")
		case "set.values":
			return namedType("List", elem)
		default:
			return namedType("Unit")
		}
	case "console.usage":
		if len(args) > 0 {
			s.equal(args[0], namedType("String"), x.pos)
		}
		return namedType("String")
	case "console.options":
		target := freshType()
		if len(args) > 0 {
			s.equal(args[0], termFromType(listOfStrings), x.pos)
		}
		if len(args) > 1 {
			s.equal(target, args[1], x.pos)
		}
		return namedType("Result", namedType("@record:options,rest", target, termFromType(listOfStrings)), namedType("Error"))
	case "json.decode":
		if len(args) > 0 {
			s.equal(args[0], namedType("String"), x.pos)
		}
		target := freshType()
		if len(args) > 1 {
			s.equal(target, args[1], x.pos)
		}
		return namedType("Result", target, namedType("Error"))
	case "xml.decode":
		if len(args) > 0 {
			s.equal(args[0], namedType("String"), x.pos)
		}
		target := freshType()
		if len(args) > 1 {
			s.equal(target, args[1], x.pos)
		}
		return namedType("Result", target, namedType("Error"))
	case "json.encode":
		return namedType("Result", namedType("String"), namedType("Error"))
	case "json.parse":
		if len(args) > 0 {
			s.equal(args[0], namedType("String"), x.pos)
		}
		return namedType("Result", namedType("Json"), namedType("Error"))
	}
	if s.err == nil {
		s.err = withSpan(withHint(errorAt(x.pos, CodeUnknownWord, "unknown word %q", x.text), s.checker.unknownWordHint(x.text, func(name string) bool { return s.callScope[name] != nil })), x)
	}
	return freshType()
}
