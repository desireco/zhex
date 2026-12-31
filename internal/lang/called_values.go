package lang

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// A word can be called straight out of a list, a record or a call (#540):
// fs[0](2), op.run(2), pick()(2). Such a call keeps the value it calls in left
// and its spelling in text. Checking gives it a binding of its own, so that
// every later pass sees the call of a word that is held in a name; the targets
// work the value out first and keep it under that binding.

// calledValue makes the call of a value the parser has read, whose arguments
// begin at the current parenthesis.
func (p *parser) calledValue(callee *expression) *expression {
	start := unusedExpressionStart(callee)
	x := &expression{kind: "call", text: p.spelling(start, callee.end), pos: start, left: callee}
	p.require("(")
	p.callArguments(x)
	return p.checkDepth(x)
}

// callsValue reports a parenthesis that calls the value before it: one in the
// same line, so that a line that begins with one is never a call.
func (p *parser) callsValue(x *expression) bool {
	switch x.kind {
	case "index", "field", "call":
		return p.at("(") && !x.fieldWord && p.current().pos.line == x.end.line
	}
	return false
}

// spelling is what stands in the source between two places of one line.
func (p *parser) spelling(start, end position) string {
	const long = "this value"
	lines := p.lines()
	if start.line != end.line || start.line < 1 || start.line > len(lines) {
		return long
	}
	line := []rune(lines[start.line-1])
	if start.column < 1 || end.column > len(line)+1 || start.column >= end.column || end.column-start.column > 40 {
		return long
	}
	return string(line[start.column-1 : end.column-1])
}

// callsField turns the call op.run(2) into the call of the field run, where op
// is a local name or a constant and no word of a namespace or module is called
// that.
func (c *checker) callsField(x *expression, env passedScope) {
	first, _, dotted := strings.Cut(x.text, ".")
	constant, _, _ := c.resolveConst(x.text)
	if x.left != nil || !dotted && constant == nil || env.has(x.text) || HostWord(x.text) {
		return
	}
	if w, _ := c.resolveWord(x.text); w != nil {
		return
	}
	if choice, _ := c.resolveVariant(x.text); choice != nil || c.types.visible[x.text] != nil {
		return
	}
	if constant == nil && !env.has(first) {
		return
	}
	end := x.pos
	end.column += utf8.RuneCountInString(x.text)
	x.left = &expression{kind: "name", text: x.text, pos: x.pos, end: end}
}

// misspelled reports text.uper(text) as an unknown word, though a local name
// text stands before the dot: whoever writes the name of a namespace or module
// there and no field of the value means one of its words.
func (c *checker) misspelled(x *expression, err error, local func(string) bool) error {
	first, _, dotted := strings.Cut(x.text, ".")
	if err == nil || !dotted || x.left.kind != "name" || !reservedModule(first) && !c.used(first) && shippedModuleHint(first) == "" {
		return err
	}
	return withSpan(withHint(errorAt(x.pos, CodeUnknownWord, "unknown word %q", x.text), c.unknownWordHint(x.text, local)), x)
}

// fieldType is the type at the end of a field path, "" when there is none.
func (c *checker) fieldType(typ valueType, path string) valueType {
	for _, name := range strings.Split(path, ".") {
		_, field, _, ok := c.lookupField(typ, name)
		if !ok {
			return ""
		}
		typ = field
	}
	return typ
}

// calledType is what the pass over bare names knows of a called value's type.
func (c *checker) calledType(callee *expression, env passedScope) valueType {
	if callee.kind != "name" {
		return ""
	}
	if typ, ok := env[callee.text]; ok {
		return typ
	}
	first, rest, _ := strings.Cut(callee.text, ".")
	if env[first] == "" || rest == "" {
		return ""
	}
	return c.fieldType(env[first], rest)
}

func notCallable(x *expression, typ string) error {
	err := withSpanRange(errorAt(x.pos, CodeArgumentType, "%s has type %s, and only a word can be called", x.text, typ), x.pos, x.left.end)
	if inner, ok := optionInner(valueType(typ)); ok {
		if _, _, word := functionTypeParts(inner); word {
			return withHint(err, fmt.Sprintf("take the word out first, as in let f = %s catch ...", x.text))
		}
	}
	return err
}

// called gives the scope in which a call of a value finds it.
func (c *checker) called(x *expression, env *scope) (*scope, error) {
	if x.left == nil || x.binding != nil && env.bindings[x.text] == x.binding {
		return env, nil
	}
	typ, err := c.expressionExpected(x.left, env, "")
	if err != nil {
		return nil, c.misspelled(x, err, env.has)
	}
	if _, _, ok := functionTypeParts(typ); !ok {
		return nil, notCallable(x, string(typ))
	}
	inner := newScope(env)
	x.binding = &binding{name: "called", pos: x.pos, typ: typ, slot: -1}
	c.allocSlot(x.binding)
	inner.bindings[x.text] = x.binding
	return inner, nil
}

// called gives the inference the scope in which a call of a value finds it.
func (s *returnInference) called(x *expression, env inferScope) inferScope {
	if x.left == nil {
		return env
	}
	before := s.err
	callee := s.expr(x.left, env, false)
	if before == nil {
		s.err = s.checker.misspelled(x, s.err, func(name string) bool { return env[name] != nil })
	}
	if name := callee.root().name; name != "" && name != "@function" && s.err == nil {
		s.err = notCallable(x, displayConstraintType(callee.root()))
	}
	inner := copyInferScope(env)
	inner[x.text] = callee
	return inner
}

// callee works out the value a call calls and keeps it under its binding.
func (r *runtime) callee(x *expression, env *frame) error {
	if x.left == nil || x.binding == nil {
		return nil
	}
	v, err := r.expression(x.left, env)
	if err != nil {
		return err
	}
	env.set(x.binding, v)
	return nil
}

// calleeRef is the Go expression of the function value a call calls.
func (e *nativeEmitter) calleeRef(x *expression) string {
	if x.left == nil {
		return e.bindingRef(x.binding)
	}
	temp := e.temp()
	e.pre("%s := %s", temp, e.expr(x.left))
	return temp
}

// callee is the local that holds the function value a call calls.
func (e *watEmitter) callee(x *expression) string {
	local := e.local(x.binding)
	if x.left != nil {
		e.expr(x.left)
		e.line("local.set " + local)
	}
	return local
}
