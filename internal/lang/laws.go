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
		states:  make(map[*word]uint8),
		records: records,
		emitted: make(map[*recordType]bool),
	}
	for _, w := range roots {
		if err := e.emitWord(w, w.pos); err != nil {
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
		if m := p.modules[module]; m != nil && !strings.HasPrefix(member, "_") {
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
	return !withResult || predicate.params[count-1].typ == target.result
}

type leanLawEmitter struct {
	decls   strings.Builder
	defs    strings.Builder
	goal    strings.Builder
	states  map[*word]uint8
	records map[string]*recordType
	emitted map[*recordType]bool
	next    int
}

func leanWordName(w *word) string {
	if w.module == "" {
		return "«word:" + w.name + "»"
	}
	return "«word:" + w.module + "." + w.name + "»"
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

func (e *leanLawEmitter) emitWord(w *word, site position) error {
	switch e.states[w] {
	case 1:
		return lawUnsupported(site, "recursive call to %s", w.name)
	case 2:
		return nil
	}
	e.states[w] = 1
	result := e.leanType(w.result)
	if result == "" {
		return lawUnsupported(w.pos, "return type %s in %s", w.result, w.name)
	}
	env := make(map[*binding]string)
	var params strings.Builder
	for i, param := range w.params {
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
	fmt.Fprintf(&e.defs, "def %s (depth : Nat)%s : Laws.Outcome %s :=\n  Laws.enter depth (fun _activeDepth =>\n    %s)\n\n", leanWordName(w), params.String(), result, body)
	e.states[w] = 2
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
	if s.kind == "let" && len(block) > 1 {
		value, err := e.expression(s.expr, env)
		if err != nil {
			return "", err
		}
		name := e.temporary()
		env[s.binding] = name
		body, err := e.block(block[1:], env, site)
		delete(env, s.binding)
		return leanBind(value, name, body), err
	}
	if len(block) == 1 {
		switch s.kind {
		case "expression", "return":
			if s.expr.kind == "match" {
				return e.optionMatch(s.expr, env)
			}
			return e.expression(s.expr, env)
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
		}
	}
	return "", lawUnsupported(s.pos, "statement %q here", s.kind)
}

func (e *leanLawEmitter) expression(x *expression, env map[*binding]string) (string, error) {
	if e.leanType(x.typ) == "" {
		return "", lawUnsupported(x.pos, "expression type %s", x.typ)
	}
	switch x.kind {
	case "int":
		return leanOK("(" + x.number.String() + " : Int)"), nil
	case "bool":
		return leanOK(x.text), nil
	case "name":
		if x.record == builtinOption && x.variant == 0 {
			return leanOK("(Option.none : " + e.leanType(x.typ) + ")"), nil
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
	case "call":
		if x.record != nil {
			return e.constructor(x, env)
		}
		if x.word == nil && x.text == "int.mod-floor" && len(x.args) == 2 {
			return e.operands(x.args, env, func(values []string) string {
				return "(Laws.modFloor " + values[0] + " " + values[1] + ")"
			})
		}
		if x.word != nil && x.word.host == nil && x.binding == nil && !x.partial && len(x.args) == len(x.word.params) {
			if err := e.emitWord(x.word, x.pos); err != nil {
				return "", err
			}
			name := leanWordName(x.word)
			return e.operands(x.args, env, func(values []string) string {
				return "(" + strings.Join(append([]string{name, "_activeDepth"}, values...), " ") + ")"
			})
		}
		return "", lawUnsupported(x.pos, "call to %s", x.text)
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
	return "", lawUnsupported(x.pos, "expression %q", x.kind)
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
	fmt.Fprintf(&e.goal, "  ∃ eligible : Bool,\n    %s %s = .ok eligible ∧\n    (eligible = true → ∃ result : %s,\n      %s %s = .ok result ∧ %s %s result = .ok true)\n", leanWordName(requires), args, e.leanType(target.result), leanWordName(target), args, leanWordName(expects), args)
}
