package lang

import (
	"fmt"
	"strings"
)

// Law selects a checked word and the predicates for its inputs and result.
// Requires takes the same arguments as Word; Expects takes those arguments
// followed by the returned value. Unqualified names select entry words.
type Law struct {
	Word, Requires, Expects string
}

// ExportLeanLaw translates the selected definitions and emits a Prop
// named Goal. Checking a proof of Goal is a separate step.
func (p *Program) ExportLeanLaw(law Law) (string, error) {
	var roots []*word
	for _, name := range []string{law.Word, law.Requires, law.Expects} {
		w := p.lawWord(name)
		if w == nil {
			return "", fmt.Errorf("laws: cannot find word %q", name)
		}
		roots = append(roots, w)
	}
	target, requires, expects := roots[0], roots[1], roots[2]
	if !lawPredicate(target, requires, false) || !lawPredicate(target, expects, true) {
		return "", fmt.Errorf("laws: requires must take the target's arguments and expects must take those arguments followed by its result; both must return Bool")
	}
	records := collectRecords(p.modules)
	for _, record := range p.records {
		records[record.id()] = record
	}
	e := leanLawEmitter{
		records:   records,
		typeState: make(map[*recordType]uint8),
	}
	sccs, edgeSet := lawCallSCCs(roots)
	for _, scc := range sccs {
		if err := e.emitSCC(scc, edgeSet); err != nil {
			return "", annotateSource(err, p.sources)
		}
	}
	e.emitGoal(target, requires, expects)
	var out strings.Builder
	out.WriteString("import Laws\n\nnamespace ZhexLaw\n\n")
	out.WriteString(e.decls.String())
	out.WriteString(e.defs.String())
	out.WriteString(e.goal.String())
	out.WriteString("\nend ZhexLaw\n")
	return out.String(), nil
}

func (p *Program) lawWord(name string) *word {
	module, member, qualified := strings.Cut(name, ".")
	if qualified {
		if m := p.moduleNamed(module); m != nil && !strings.HasPrefix(member, "_") {
			return m.words[member]
		}
		return nil
	}
	for _, w := range p.words {
		if w.name == name {
			return w
		}
	}
	return nil
}

func lawPredicate(target, predicate *word, withResult bool) bool {
	count := len(target.params)
	if withResult {
		count++
	}
	if predicate.result != boolType || len(predicate.params) != count {
		return false
	}
	for i, param := range target.params {
		if predicate.params[i].typ != param.typ {
			return false
		}
	}
	if !withResult {
		return true
	}
	last := predicate.params[count-1].typ
	if inner, ok := resultInner(target.result); ok {
		return last == inner || last == valueType("Option<"+string(inner)+">")
	}
	return last == target.result
}

type leanLawEmitter struct {
	decls      strings.Builder
	defs       strings.Builder
	goal       strings.Builder
	records    map[string]*recordType
	typeState  map[*recordType]uint8
	currentSCC map[*word]bool
	next       int
}

func leanWordName(w *word) string {
	if w.module == "" {
		return "«word:" + w.name + "»"
	}
	return "«word:" + w.origin() + "." + w.name + "»"
}

func leanScalarType(typ valueType) string {
	switch typ {
	case intType:
		return "Int"
	case boolType:
		return "Bool"
	default:
		return ""
	}
}

func lawUnsupported(pos position, format string, args ...any) error {
	return errorAt(pos, CodeUnsupportedCode, "laws: "+format, args...)
}

func wrapWordResult(w *word, body string) string {
	if w.inferred {
		return "(Laws.finishInferredResult " + body + ")"
	}
	if isResult(w.result) {
		return "(Laws.finishExplicitResult " + body + ")"
	}
	return body
}

func (e *leanLawEmitter) emitNonRecursiveWord(w *word) error {
	if inline, ok := inlineRecordInType(w.result); ok {
		return lawUnsupported(w.pos, "inline named record type %s in return of %s", inline, w.name)
	}
	result := e.leanType(w.result)
	if result == "" {
		return lawUnsupported(w.pos, "return type %s in %s", w.result, w.name)
	}
	env := make(map[*binding]string)
	var params strings.Builder
	for i, param := range w.params {
		if inline, ok := inlineRecordInType(param.typ); ok {
			return lawUnsupported(param.pos, "inline named record type %s in parameter of %s", inline, w.name)
		}
		typ := e.leanType(param.typ)
		if typ == "" {
			return lawUnsupported(param.pos, "parameter type %s in %s", param.typ, w.name)
		}
		name := fmt.Sprintf("_arg%d", i)
		env[param.binding] = name
		fmt.Fprintf(&params, " (%s : %s)", name, typ)
	}
	body, err := e.block(w.body, env, w.pos)
	if err != nil {
		return err
	}
	body = wrapWordResult(w, body)
	fmt.Fprintf(&e.defs, "def %s (depth : Nat)%s : Laws.Outcome %s :=\n  Laws.enter depth (fun _activeDepth =>\n    %s)\n\n", leanWordName(w), params.String(), result, body)
	return nil
}

func (e *leanLawEmitter) temporary() string {
	e.next++
	return fmt.Sprintf("v%d", e.next)
}

func leanBind(computation, name, body string) string {
	return fmt.Sprintf("(Laws.bind %s (fun %s => %s))", computation, name, body)
}

func leanOK(value string) string { return "(Except.ok " + value + ")" }

func (e *leanLawEmitter) block(block []*statement, env map[*binding]string, site position) (string, error) {
	if len(block) == 0 {
		return "", lawUnsupported(site, "a value-producing block needs a result")
	}
	s := block[0]
	if s.kind == "for-console" {
		return "", lawUnsupported(s.pos, "console.lines reads standard input, which laws cannot model")
	}
	if len(block) > 1 {
		switch s.kind {
		case "pass":
			return e.block(block[1:], env, site)
		case "return":
			return "", lawUnsupported(s.pos, "early return")
		case "let", "var", "assign":
			value, err := e.expression(s.expr, env)
			if err != nil {
				return "", err
			}
			name := e.temporary()
			prev, hadPrev := env[s.binding]
			env[s.binding] = name
			body, err := e.block(block[1:], env, site)
			if hadPrev {
				env[s.binding] = prev
			} else {
				delete(env, s.binding)
			}
			return leanBind(value, name, body), err
		case "if":
			mutated := outerAssignedBindings([]*statement{s}, env)
			comp, err := e.emitStateIf(s, mutated, env)
			if err != nil {
				return "", err
			}
			return e.bindStateTuple(comp, mutated, env, func() (string, error) {
				return e.block(block[1:], env, site)
			})
		case "for":
			mutated := outerAssignedBindings(s.body, env)
			comp, err := e.emitForRange(s, mutated, env)
			if err != nil {
				return "", err
			}
			return e.bindStateTuple(comp, mutated, env, func() (string, error) {
				return e.block(block[1:], env, site)
			})
		case "expression":
			value, err := e.expression(s.expr, env)
			if err != nil {
				return "", err
			}
			body, err := e.block(block[1:], env, site)
			return leanBind(value, "_", body), err
		case "defer":
			return "", lawUnsupported(s.pos, "defer statement")
		case "let-pattern":
			if inline, ok := inlineRecordInType(s.expr.typ); ok {
				return "", lawUnsupported(s.pos, "inline named record type %s in destructuring", inline)
			}
			return "", lawUnsupported(s.pos, "statement %q here", s.kind)
		}
	}
	if len(block) == 1 {
		switch s.kind {
		case "expression", "return":
			if s.expr == nil {
				return "", lawUnsupported(s.pos, "a return without a value")
			}
			return e.expression(s.expr, env)
		case "defer":
			return "", lawUnsupported(s.pos, "defer statement")
		case "if":
			condition, err := e.expression(s.expr, env)
			if err != nil {
				return "", err
			}
			yes, err := e.block(s.body, env, s.pos)
			if err != nil {
				return "", err
			}
			no, err := e.block(s.otherwise, env, s.pos)
			name := e.temporary()
			return leanBind(condition, name, "if "+name+" then "+yes+" else "+no), err
		case "flow":
			return e.emitFlow(s, env)
		}
	}
	return "", lawUnsupported(s.pos, "statement %q here", s.kind)
}

func (e *leanLawEmitter) expression(x *expression, env map[*binding]string) (string, error) {
	if x.kind == "collect" {
		return "", lawUnsupported(x.pos, "expression %q", x.kind)
	}
	if inline, ok := inlineRecordInType(x.typ); ok {
		return "", lawUnsupported(x.pos, "inline named record type %s in expression", inline)
	}
	if e.leanType(x.typ) == "" {
		return "", lawUnsupported(x.pos, "expression type %s", x.typ)
	}
	switch x.kind {
	case "int":
		return leanOK("(" + x.number.String() + " : Int)"), nil
	case "bool":
		return leanOK(x.text), nil
	case "string":
		return leanOK(leanStringLiteral(x.text)), nil
	case "list":
		return e.operands(x.args, env, func(values []string) string {
			return leanOK("([" + strings.Join(values, ", ") + "] : " + e.leanType(x.typ) + ")")
		})
	case "index":
		// A checked read (xs[i] under try or catch) selects a Result; the
		// checker marks it on the index itself, and only calls carry the
		// collection flag. The model's list failures are uncatchable faults,
		// so it is refused like a checked list.first.
		if _, _, ok := collectionInner(x.left.typ); ok && len(x.args) == 1 && !x.checkedIndex {
			return e.operands([]*expression{x.left, x.args[0]}, env, func(values []string) string {
				return "(Laws.listGet " + values[0] + " " + values[1] + ")"
			})
		}
		return "", lawUnsupported(x.pos, "index on %s", x.left.typ)
	case "try":
		left, err := e.expression(x.left, env)
		if err != nil {
			return "", err
		}
		name := e.temporary()
		return leanBind(left, name, "(Laws.tryResult "+name+")"), nil
	case "catch":
		left, err := e.expression(x.left, env)
		if err != nil {
			return "", err
		}
		resVar := e.temporary()
		errVar := "_"
		var prev string
		var hadPrev bool
		if x.binding != nil {
			errVar = e.temporary()
			prev, hadPrev = env[x.binding]
			env[x.binding] = errVar
		}
		handlerBody, err := e.block(x.handler, env, x.pos)
		if x.binding != nil {
			if hadPrev {
				env[x.binding] = prev
			} else {
				delete(env, x.binding)
			}
		}
		if err != nil {
			return "", err
		}
		if _, ok := optionInner(x.left.typ); ok {
			return leanBind(left, resVar, "(match "+resVar+" with | .none => "+handlerBody+" | .some value => "+leanOK("value")+")"), nil
		}
		return leanBind(left, resVar, "(Laws.catchResult "+resVar+" (fun "+errVar+" => "+handlerBody+"))"), nil
	case "name":
		if x.record == builtinOption && x.variant == 0 {
			return leanOK("(Option.none : " + e.leanType(x.typ) + ")"), nil
		}
		if x.record != nil && x.record.choice && !x.record.builtin && x.variant >= 0 && x.variant < len(x.record.variants) {
			return leanOK(leanChoiceName(x.record) + "." + leanVariantName(x.record.variants[x.variant])), nil
		}
		if x.constDecl != nil {
			lit, err := e.constLiteral(x.constDecl.val, x.constDecl.typ, x.pos)
			if err != nil {
				return "", err
			}
			projected, err := e.recordFields(lit, x.constDecl.typ, x.fields, x.pos)
			return leanOK(projected), err
		}
		if name := env[x.binding]; name != "" {
			projected, err := e.recordFields(name, x.binding.typ, x.fields, x.pos)
			return leanOK(projected), err
		}
	case "match":
		return e.choiceMatch(x, env)
	case "statement-value":
		if x.statement != nil {
			return e.block([]*statement{x.statement}, env, x.pos)
		}
	case "field":
		base, err := e.expression(x.left, env)
		if err != nil {
			return "", err
		}
		name := e.temporary()
		projected, err := e.recordFields(name, x.left.typ, x.fields, x.pos)
		return leanBind(base, name, leanOK(projected)), err
	case "default":
		return "", lawUnsupported(x.pos, "default left out before a named argument")
	case "call":
		if pos, moved := x.namedOutOfOrder(); moved {
			return "", lawUnsupported(pos, "named argument out of the parameters' order")
		}
		return e.emitCall(x, "", env)
	case "unary":
		if x.text != "not" && x.text != "-" {
			return "", lawUnsupported(x.pos, "operator %q", x.text)
		}
		return e.operands([]*expression{x.left}, env, func(values []string) string {
			if x.text == "not" {
				return leanOK("(!" + values[0] + ")")
			}
			return "(Laws.sub 0 " + values[0] + ")"
		})
	case "binary":
		switch x.text {
		case "and", "or":
			left, err := e.expression(x.left, env)
			if err != nil {
				return "", err
			}
			right, err := e.expression(x.right, env)
			name := e.temporary()
			if x.text == "and" {
				return leanBind(left, name, "if "+name+" then "+right+" else "+leanOK("false")), err
			}
			return leanBind(left, name, "if "+name+" then "+leanOK("true")+" else "+right), err
		case "<", "<=", ">", ">=", "==", "!=", "+", "-", "*", "/", "%":
			return e.operands([]*expression{x.left, x.right}, env, func(values []string) string {
				a, b := values[0], values[1]
				switch x.text {
				case "+":
					if x.left.typ == stringType && x.right.typ == stringType {
						return "(Laws.textConcat " + a + " " + b + ")"
					}
					if x.left.typ == stringType && x.right.typ == intType {
						return "(Laws.textConcat " + a + " (toString " + b + "))"
					}
					if x.left.typ == intType && x.right.typ == stringType {
						return "(Laws.textConcat (toString " + a + ") " + b + ")"
					}
					return "(Laws.add " + a + " " + b + ")"
				case "-":
					return "(Laws.sub " + a + " " + b + ")"
				case "*":
					return "(Laws.mul " + a + " " + b + ")"
				case "/":
					return "(Laws.div " + a + " " + b + ")"
				case "%":
					return "(Laws.rem " + a + " " + b + ")"
				case "==":
					return leanOK("(decide (" + a + " = " + b + "))")
				case "!=":
					return leanOK("(decide (" + a + " ≠ " + b + "))")
				default:
					return leanOK("(decide (" + a + " " + x.text + " " + b + "))")
				}
			})
		default:
			return "", lawUnsupported(x.pos, "operator %q", x.text)
		}
	}
	if x.kind == "record-with" {
		return "", lawUnsupported(x.pos, "changing a record with record.with(...)")
	}
	return "", lawUnsupported(x.pos, "expression %q", x.kind)
}

func (e *leanLawEmitter) emitFlow(s *statement, env map[*binding]string) (string, error) {
	seed, err := e.expression(s.expr, env)
	if err != nil {
		return "", err
	}
	if len(s.steps) == 0 {
		return seed, nil
	}
	seedVar := e.temporary()
	body, err := e.emitFlowSteps(s.steps, seedVar, seedVar, s.with != "", env)
	if err != nil {
		return "", err
	}
	return leanBind(seed, seedVar, body), nil
}

func (e *leanLawEmitter) emitFlowSteps(steps []*expression, seedVar, curVar string, isWith bool, env map[*binding]string) (string, error) {
	step := steps[0]
	if step.partial || step.binding != nil {
		return "", lawUnsupported(step.pos, "flow step %s", step.text)
	}
	firstArg := curVar
	if isWith {
		firstArg = seedVar
	}
	term, err := e.emitCall(step, firstArg, env)
	if err != nil {
		return "", err
	}
	if step.propagate {
		resVar := e.temporary()
		term = leanBind(term, resVar, "(Laws.tryResult "+resVar+")")
	}
	if len(steps) == 1 {
		return term, nil
	}
	nextVar := e.temporary()
	rest, err := e.emitFlowSteps(steps[1:], seedVar, nextVar, isWith, env)
	if err != nil {
		return "", err
	}
	return leanBind(term, nextVar, rest), nil
}

func (e *leanLawEmitter) emitCall(x *expression, pipedFirst string, env map[*binding]string) (string, error) {
	if x.record != nil {
		return e.constructor(x, pipedFirst, env)
	}
	if x.word == nil && x.binding == nil && !x.partial {
		if res, ok, err := e.emitBuiltinCall(x, pipedFirst, env); ok || err != nil {
			return res, err
		}
	}
	if x.word != nil && x.word.host == nil && x.binding == nil && !x.partial && len(x.args) <= len(x.word.params) {
		// Verify all omitted trailing parameters have defaults.
		omitted := x.word.params[len(x.args):]
		for _, p := range omitted {
			if p.defaultExpr == nil {
				return "", lawUnsupported(x.pos, "call to %s", x.text)
			}
		}
		explicitArgs := x.args
		if pipedFirst != "" {
			explicitArgs = x.args[1:]
		}
		var terms []string
		var values []string
		if pipedFirst != "" {
			values = append(values, pipedFirst)
		}
		for _, arg := range explicitArgs {
			t, err := e.expression(arg, env)
			if err != nil {
				return "", err
			}
			v := e.temporary()
			terms = append(terms, t)
			values = append(values, v)
		}
		// Omitted trailing defaults evaluate in declaring-module scope (no caller locals).
		emptyEnv := map[*binding]string{}
		for _, p := range omitted {
			t, err := e.expression(p.defaultExpr, emptyEnv)
			if err != nil {
				return "", err
			}
			v := e.temporary()
			terms = append(terms, t)
			values = append(values, v)
		}
		calleeName := leanWordName(x.word)
		depthArg := "_activeDepth"
		if e.currentSCC[x.word] {
			calleeName = leanWordFuelName(x.word)
			depthArg = "_fuel"
		}
		body := "(" + strings.Join(append([]string{calleeName, depthArg}, values...), " ") + ")"
		// Wrap terms in reverse order around body.
		valOffset := 0
		if pipedFirst != "" {
			valOffset = 1
		}
		for i := len(terms) - 1; i >= 0; i-- {
			body = leanBind(terms[i], values[i+valOffset], body)
		}
		return body, nil
	}
	return "", lawUnsupported(x.pos, "call to %s", x.text)
}

func (e *leanLawEmitter) emitBuiltinCall(x *expression, pipedFirst string, env map[*binding]string) (string, bool, error) {
	var fn string
	var arity int
	wrapOK := false
	switch x.text {
	case "int.mod-floor":
		fn, arity = "Laws.modFloor", 2
	case "int.and":
		fn, arity = "Laws.bitAnd", 2
	case "int.or":
		fn, arity = "Laws.bitOr", 2
	case "int.xor":
		fn, arity = "Laws.bitXor", 2
	case "int.shift-left":
		fn, arity = "Laws.shiftLeft", 2
	case "int.shift-right":
		fn, arity = "Laws.shiftRight", 2
	case "int.popcount":
		fn, arity = "Laws.popcount", 1
	case "int.count-trailing-zeros":
		fn, arity = "Laws.countTrailingZeros", 1
	case "ok":
		fn, arity, wrapOK = "Laws.Result.ok", 1, true
	case "err":
		fn, arity, wrapOK = "Laws.Result.err", 1, true
	case "error.new":
		fn, arity, wrapOK = "Laws.ZError.mk", 2, true
	case "error.code":
		fn, arity, wrapOK = "Laws.ZError.code", 1, true
	case "error.message":
		fn, arity, wrapOK = "Laws.ZError.message", 1, true
	case "list.length", "array.length":
		fn, arity = "Laws.listLength", 1
	case "list.first":
		if x.checkedCollection {
			return "", false, nil
		}
		fn, arity = "Laws.listFirst", 1
	case "list.last":
		if x.checkedCollection {
			return "", false, nil
		}
		fn, arity = "Laws.listLast", 1
	case "list.slice":
		if len(x.args) == 2 {
			fn, arity = "Laws.listSliceFrom", 2
		} else {
			fn, arity = "Laws.listSlice", 3
		}
	case "list.contains":
		fn, arity = "Laws.listContains", 2
	case "text.length":
		fn, arity = "Laws.textLength", 1
	case "text.reverse":
		fn, arity = "Laws.textReverse", 1
	case "text.contains":
		fn, arity = "Laws.textContains", 2
	case "text.starts-with":
		fn, arity = "Laws.textStartsWith", 2
	case "text.ends-with":
		fn, arity = "Laws.textEndsWith", 2
	case "text.join":
		fn, arity = "Laws.textJoin", 2
	case "int.to-string":
		fn, arity = "Laws.intToString", 1
	default:
		return "", false, nil
	}
	// The Lean ZError model carries no details (#396).
	if x.text == "error.new" && len(x.args) > arity {
		return "", true, lawUnsupported(x.pos, "call to error.new with details")
	}
	if len(x.args) != arity {
		return "", false, nil
	}
	format := func(all []string) string {
		call := "(" + strings.Join(all, " ") + ")"
		if wrapOK {
			return leanOK(call)
		}
		return call
	}
	if pipedFirst != "" {
		res, err := e.operands(x.args[1:], env, func(rest []string) string {
			return format(append([]string{fn, pipedFirst}, rest...))
		})
		return res, true, err
	}
	res, err := e.operands(x.args, env, func(values []string) string {
		return format(append([]string{fn}, values...))
	})
	return res, true, err
}

func (e *leanLawEmitter) operands(args []*expression, env map[*binding]string, apply func([]string) string) (string, error) {
	values, terms := make([]string, len(args)), make([]string, len(args))
	for i, arg := range args {
		term, err := e.expression(arg, env)
		if err != nil {
			return "", err
		}
		values[i], terms[i] = e.temporary(), term
	}
	body := apply(values)
	for i := len(values) - 1; i >= 0; i-- {
		body = leanBind(terms[i], values[i], body)
	}
	return body, nil
}

func (e *leanLawEmitter) emitGoal(target, requires, expects *word) {
	e.goal.WriteString("def Goal : Prop :=\n")
	arguments := []string{"0"}
	var ranges []string
	for i, param := range target.params {
		name := fmt.Sprintf("input%d", i)
		fmt.Fprintf(&e.goal, "  ∀ (%s : %s),\n", name, e.leanType(param.typ))
		arguments = append(arguments, name)
		ranges = append(ranges, e.inputRanges(param.typ, name)...)
	}
	if len(ranges) > 0 {
		fmt.Fprintf(&e.goal, "  (%s) →\n", strings.Join(ranges, " ∧ "))
	}
	args := strings.Join(arguments, " ")
	if inner, ok := resultInner(target.result); ok {
		last := expects.params[len(expects.params)-1].typ
		if last == inner {
			fmt.Fprintf(&e.goal, "  ∃ eligible : Bool,\n    %s %s = .ok eligible ∧\n    (eligible = true → ∃ result : %s,\n      %s %s = .ok (.ok result) ∧ %s %s result = .ok true)\n", leanWordName(requires), args, e.leanType(inner), leanWordName(target), args, leanWordName(expects), args)
			return
		}
		fmt.Fprintf(&e.goal, "  ∃ eligible : Bool,\n    %s %s = .ok eligible ∧\n    (eligible = true → ∃ result : %s,\n      %s %s = .ok result ∧ %s %s result.toOption = .ok true)\n", leanWordName(requires), args, e.leanType(target.result), leanWordName(target), args, leanWordName(expects), args)
		return
	}
	fmt.Fprintf(&e.goal, "  ∃ eligible : Bool,\n    %s %s = .ok eligible ∧\n    (eligible = true → ∃ result : %s,\n      %s %s = .ok result ∧ %s %s result = .ok true)\n", leanWordName(requires), args, e.leanType(target.result), leanWordName(target), args, leanWordName(expects), args)
}
