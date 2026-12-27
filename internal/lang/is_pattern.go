package lang

import (
	"fmt"
	"strings"
)

// `value is pattern` (#547) is true when the pattern fits, and the names in
// the pattern can then be used: after `and` in the same condition, and in the
// body of that if, elif or while. It is an expression with one arm that has a
// pattern and no body, so everything that walks a match knows its pattern.

// startsPattern reports whether the `is` the parser stands on is followed by
// a pattern. `is` is no reserved word: `double is` passes a value called is.
func (p *parser) startsPattern() bool {
	t := p.current()
	if t.kind != "name" || t.text != "is" {
		return false
	}
	next := p.tokens[p.index+1]
	switch next.kind {
	case "string", "number", "$open":
		return true
	case "name":
		return next.text == "true" || next.text == "false" || !Reserved(next.text)
	}
	return next.text == "-" && p.tokens[p.index+2].kind == "number"
}

func (p *parser) isPattern(left *expression) *expression {
	t := p.take()
	if next := p.current(); next.kind == "name" && next.text == "_" {
		panic(withHint(errorAt(next.pos, CodeArgumentType, "_ fits every value, so this is always true"), "write the form to look for, as in x is Option.Some(_)"))
	}
	pattern := p.parsePattern(false)
	x := &expression{kind: "is", text: "is", pos: t.pos, end: p.tokens[p.index-1].end, left: left}
	x.arms = []matchArm{{pos: pattern.pos, patterns: []matchPattern{pattern}, variant: -1}}
	return p.checkDepth(x)
}

// firstName is the first name a pattern gives, nil when it gives none.
func (p *matchPattern) firstName() *matchPattern {
	if p.kind == "bind" {
		return p
	}
	for i := range p.fields {
		if name := p.fields[i].firstName(); name != nil {
			return name
		}
	}
	return nil
}

// checkIs checks `value is pattern`; names is where its names go, nil where
// nothing could use them.
func (c *checker) checkIs(x *expression, env, names *scope) (valueType, error) {
	subject, err := c.expressionExpected(x.left, env, "")
	if err != nil {
		return "", err
	}
	base, typeArgs, applied := typeApplication(subject)
	if !applied {
		base = string(subject)
	}
	choice := c.types.all[base]
	if subject != stringType && subject != intType && subject != boolType && (choice == nil || !choice.choice) {
		return "", valueError(x.pos, x.left, CodeArgumentType, fmt.Sprintf("is requires a choice, String, Int, or Bool value, found %s", subject), tryHint(subject), x.left)
	}
	arm := &x.arms[0]
	pattern := &arm.patterns[0]
	if name := pattern.firstName(); name != nil && names == nil {
		return "", withHint(errorAt(name.pos, CodeArgumentType, "nothing can use the name %q here", name.name),
			"write _ for it, or test it in an if or while, where the names hold after `and` and in the body")
	}
	if hint := formHint(pattern, choice); hint != "" {
		return "", withHint(errorAt(pattern.pos, CodeArgumentType, "pattern %s is not a variant of %s", pattern.spelling(), subject), hint)
	}
	if names == nil {
		names = newScope(env)
	}
	arm.bindings, arm.variant = nil, -1
	if err := c.checkPattern(pattern, subject, typeArgs, names, false, arm); err != nil {
		if d, ok := err.(*diagnostic); ok {
			d.message = strings.Replace(strings.Replace(d.message, "case patterns", "patterns", 1), "case ", "pattern ", 1)
			d.hint = strings.Replace(d.hint, "case ", "", 1)
		}
		return "", err
	}
	arm.variant = pattern.variant
	return boolType, nil
}

// formHint helps where a pattern is a name without the choice it belongs to.
func formHint(p *matchPattern, choice *recordType) string {
	if p.kind != "variant" || strings.Contains(p.name, ".") {
		return ""
	}
	if choice != nil && choice.choice {
		for _, variant := range choice.variants {
			if variant.name == p.name {
				return fmt.Sprintf("write %s.%s", choice.sourceName(), p.spelling())
			}
		}
	}
	return "to compare with a value, write =="
}

func (s *returnInference) is(x *expression, env, names inferScope) *typeConstraint {
	subject := s.expr(x.left, env, false)
	pattern := &x.arms[0].patterns[0]
	if names == nil {
		names = copyInferScope(env)
	}
	switch pattern.kind {
	case "text":
		s.equal(subject, namedType(string(stringType)), pattern.pos)
	case "number":
		s.equal(subject, namedType(string(intType)), pattern.pos)
	case "bool":
		s.equal(subject, namedType(string(boolType)), pattern.pos)
	case "variant":
		s.bindPatternNames(pattern, subject, names)
	}
	return namedType(string(boolType))
}

// passCondition walks a condition for the names of words; env receives the
// names its patterns give.
func (c *checker) passCondition(x *expression, env passedScope, result valueType) error {
	switch {
	case x == nil:
		return nil
	case x.kind == "binary" && x.text == "and":
		if err := c.passCondition(x.left, env, result); err != nil {
			return err
		}
		return c.passCondition(x.right, env, result)
	case x.kind == "is":
		if err := c.passExpr(x.left, env, wantsNothing, result); err != nil {
			return err
		}
		bindPassedPattern(&x.arms[0].patterns[0], env)
		return nil
	}
	return c.passExpr(x, env, wantsNothing, result)
}

// isExpr emits `value is pattern` for the native target. Its names are
// variables of the whole Go function, set where the pattern fits.
func (e *nativeEmitter) isExpr(x *expression) string {
	pattern := &x.arms[0].patterns[0]
	subject := e.temp()
	value := e.expr(x.left)
	e.pre("%s := %s", subject, value)
	cond := e.patternCond(x.left.typ, pattern, subject)
	if !e.usesNames(pattern) {
		return cond
	}
	fits := e.temp()
	e.pre("%s := %s", fits, cond)
	e.pre("if %s {", fits)
	e.patternNames(x.left.typ, pattern, subject, func(b *binding, read string) {
		e.pre("%s = %s", e.bindingName(b), read)
	})
	e.pre("}")
	return fits
}

func (e *nativeEmitter) usesNames(p *matchPattern) bool {
	if p.binding != nil && e.fn.refs[p.binding] {
		return true
	}
	for i := range p.fields {
		if e.usesNames(&p.fields[i]) {
			return true
		}
	}
	return false
}

// declareIsNames writes the variables for the names of every `is` in the
// function that starts here.
func (e *nativeEmitter) declareIsNames(names []*binding) {
	for _, b := range names {
		if !e.fn.refs[b] {
			continue
		}
		if e.isNames == nil {
			e.isNames = map[*binding]string{}
		}
		e.isNames[b] = e.localName(fmt.Sprintf("%s-is-%d", b.name, len(e.isNames)+1))
		e.linef("var %s %s", e.isNames[b], e.goType(b.pos, b.typ))
		e.linef("_ = %s", e.isNames[b])
	}
}

// bindingName is the Go name of a local.
func (e *nativeEmitter) bindingName(b *binding) string {
	if name := e.isNames[b]; name != "" {
		return name
	}
	return e.localName(b.name)
}

// isExpr emits `value is pattern` for WebAssembly.
func (e *watEmitter) isExpr(x *expression) {
	subject := x.left.typ
	pattern := &x.arms[0].patterns[0]
	m := e.temp("is"+e.nextID(), e.subjectLocalType(subject))
	e.expr(x.left)
	e.line("local.set " + m)
	e.patternTest(subject, pattern, "local.get "+m)
	if !patternBinds(pattern) {
		return
	}
	e.line("if (result i32)")
	e.depth++
	e.bindPattern(subject, pattern, "local.get "+m, false)
	e.line("i32.const 1")
	e.depth--
	e.line("else")
	e.depth++
	e.line("i32.const 0")
	e.depth--
	e.line("end")
}
