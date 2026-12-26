package lang

import "fmt"

// A constant can hold a word (#542): a partial with constant arguments, the
// bare name of a word where a word type is declared, or a record or choice
// with one inside. Constants are worked out before types are inferred, so the
// types of such a word have to be written: at the word, or where the constant
// says its type. constWords are checked against the words once those are.

// constWord is a word a constant holds: the partial that makes it, the type
// the constant gave it, and where it stands.
type constWord struct {
	partial *expression
	typ     valueType
	at      *expression
}

// writtenResult is the type a call of w gives, "" when it is not written. A
// word that can fail gives a Result, though its header names the success type.
func (c *checker) writtenResult(w *word) valueType {
	if w.result == "" || w.inferred || isResult(w.result) {
		return w.result
	}
	typ, ok := c.normalizeType(w.result)
	if !ok {
		return ""
	}
	if hasPropagation(w.body) {
		return valueType("Result<" + string(typ) + ", Error>")
	}
	return typ
}

// evalConstWord works out a partial in a constant.
func (c *checker) evalConstWord(x *expression, expected valueType, depth int) (value, valueType, error) {
	partial := *x
	partial.args = append([]*expression(nil), x.args...)
	partial.partial, partial.holes = true, nil
	wantParams, wantResult, declared := functionTypeParts(expected)
	w, private := c.resolveWord(x.text)
	if w == nil {
		return c.evalConstBuiltin(x, &partial, expected, depth)
	}
	if private != nil {
		return value{}, "", withHint(errorAt(x.pos, CodePrivateUse, "%q is private to module %q", w.name, private.name), fmt.Sprintf("remove the leading underscore in %s to export it", private.path))
	}
	minimum := len(w.params)
	for minimum > 0 && w.params[minimum-1].defaultExpr != nil {
		minimum--
	}
	if len(x.args) < minimum || len(x.args) > len(w.params) {
		return value{}, "", argumentCountError(x, minimum, len(w.params), len(x.args), false)
	}
	values := make([]value, len(x.args))
	var open []valueType
	untyped := func() error {
		hint := "declare the constant's type, as in const f: (Int) -> Int = ..."
		if w.field == "" {
			hint = fmt.Sprintf("write them at word %s, or %s", spelled(x.text), hint)
		}
		return withSpan(withHint(errorAt(x.pos, CodeConstType, "a constant needs the types of %s, and they are not written", spelled(x.text)), hint), x)
	}
	for i, arg := range x.args {
		typ, ok := c.normalizeType(w.params[i].typ)
		if arg.kind == "hole" {
			if w.params[i].typ == "" || !ok {
				if !declared || len(open) >= len(wantParams) {
					return value{}, "", untyped()
				}
				typ = wantParams[len(open)]
				if w.field != "" {
					w.params[i].typ = typ
				}
			}
			hole := *arg
			hole.typ = typ
			partial.args[i] = &hole
			partial.holes = append(partial.holes, i)
			open = append(open, typ)
			continue
		}
		if arg.kind == "default" {
			held := *arg
			if held.typ == "" {
				held.typ = typ
			}
			partial.args[i] = &held
			continue
		}
		v, found, err := c.evalConstExpr(arg, typ, depth+1)
		if err != nil {
			return value{}, "", err
		}
		if w.params[i].typ == "" {
			return value{}, "", untyped()
		}
		if found != typ {
			return value{}, "", valueError(x.pos, arg, CodeArgumentType, fmt.Sprintf("%s of %s requires type %s, found %s", argumentLabel(x, i), spelled(x.text), typ, found), argumentHint(x.text, typ, found), arg)
		}
		values[i] = v
		partial.args[i] = constantExpression(arg, v, typ)
	}
	result := c.writtenResult(w)
	if result == "" {
		if !declared {
			return value{}, "", untyped()
		}
		result = wantResult
	}
	partial.word = w
	return c.constWordValue(x, &partial, values, functionType(open, result))
}

func (c *checker) evalConstBuiltin(x, partial *expression, expected valueType, depth int) (value, valueType, error) {
	values := make([]value, len(x.args))
	held := make([]*expression, len(x.args))
	for i, arg := range x.args {
		if arg.kind == "hole" || arg.kind == "default" {
			open := *arg
			partial.args[i] = &open
			continue
		}
		v, typ, err := c.evalConstExpr(arg, "", depth+1)
		if err != nil {
			return value{}, "", err
		}
		values[i] = v
		held[i] = constantExpression(arg, v, typ)
	}
	previous := c.expected
	c.expected = expected
	typ, handled, err := c.checkBuiltinPartial(partial, newScope(nil))
	c.expected = previous
	if err != nil {
		return value{}, "", err
	}
	if !handled {
		return value{}, "", withSpan(errorAt(x.pos, CodeConstExpr, "constant expression cannot call %q", x.text), x)
	}
	for i, arg := range held {
		if arg != nil {
			partial.args[i] = arg
		}
	}
	return c.constWordValue(x, partial, values, typ)
}

// constantExpression stands for a value that is already worked out.
func constantExpression(x *expression, v value, typ valueType) *expression {
	return &expression{kind: "name", text: x.text, pos: x.pos, end: x.end, typ: typ, constDecl: &constDecl{name: x.text, pos: x.pos, typ: typ, val: v, state: 2}}
}

func (c *checker) constWordValue(x, partial *expression, values []value, typ valueType) (value, valueType, error) {
	// Named arguments are in their places, and nothing is left to work out.
	partial.sourceArgs, partial.sourceParams, partial.sourceNames, partial.sourceNamePos = nil, nil, nil, nil
	partial.typ = typ
	target := *partial
	target.partial = false
	if _, result, ok := functionTypeParts(typ); ok {
		target.typ = result
	}
	x.word, x.partial, x.holes, x.typ = partial.word, true, partial.holes, typ
	if partial.word != nil {
		c.constWords = append(c.constWords, constWord{partial: partial, typ: typ, at: x})
	}
	return value{function: &partialValue{target: &target, values: values, holes: partial.holes, source: partial}}, typ, nil
}

// bareConst passes the bare names of words in a constant on, and refuses one
// that nothing says the type of: a bare name in a binding calls.
func (c *checker) bareConst(x *expression, expected valueType) error {
	env := passedScope{}
	if x.kind == "name" && expected == "" {
		if w, minimum, _, ok := c.passable(x.text, env); ok {
			return withSpan(withHint(errorAt(x.pos, CodeConstExpr, "a constant cannot call %s", x.text),
				fmt.Sprintf("to keep the word itself, declare its type, as in const f: %s = %s", c.exampleType(w, minimum), x.text)), x)
		}
	}
	return c.passExpr(x, env, want(expected, false), "")
}

// exampleType is a type to show in a hint: the word's own as far as it is
// written.
func (c *checker) exampleType(w *word, count int) string {
	params, result := make([]valueType, count), unitType
	for i := range params {
		params[i], result = intType, intType
		if w != nil && w.params[i].typ != "" {
			params[i] = w.params[i].typ
		}
	}
	if w != nil && c.writtenResult(w) != "" {
		result = c.writtenResult(w)
	}
	return string(functionType(params, result))
}

// checkConstWords holds the types that constants gave to words against the
// words, whose types are known by now.
func checkConstWords(consts []*constDecl) error {
	for _, cd := range consts {
		if err := checkHeldWords(cd.words); err != nil {
			return err
		}
	}
	return nil
}

func checkHeldWords(words []constWord) error {
	for _, held := range words {
		w := held.partial.word
		open := make([]valueType, len(held.partial.holes))
		for i, at := range held.partial.holes {
			open[i] = w.params[at].typ
		}
		if actual := functionType(open, w.result); actual != held.typ {
			return withSpan(withHint(errorAt(held.at.pos, CodeConstType, "%s has type %s, and the constant has %s", spelled(held.at.text), actual, held.typ),
				"make the constant's type match the word"), held.at)
		}
	}
	return nil
}

// constValueWords visits the partials of the words a constant holds.
func constValueWords(v value, visit func(*expression)) {
	switch {
	case v.function != nil && v.function.source != nil:
		visit(v.function.source)
	case v.record != nil:
		for _, field := range v.record.fields {
			constValueWords(field, visit)
		}
	case v.choice != nil:
		for _, field := range v.choice.fields {
			constValueWords(field, visit)
		}
	}
}

// constHasFunction reports a constant that holds a word, for the inference.
func (c *checker) constHasFunction() bool {
	for _, cd := range c.consts {
		found := false
		constValueWords(cd.val, func(*expression) { found = true })
		if found {
			return true
		}
	}
	for _, name := range c.uses {
		if m := c.usedModule(name); m != nil {
			for _, cd := range m.constOrder {
				found := false
				constValueWords(cd.val, func(*expression) { found = true })
				if found {
					return true
				}
			}
		}
	}
	return false
}
