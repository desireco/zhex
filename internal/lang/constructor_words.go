package lang

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// A constructor with `_`, or its bare name where a value is passed on, is a
// function of the fields left open (#541). The checker makes a word of it, as
// the parser does of `_.name`: one parameter for each field that is given or
// left open, and a body with the full constructor call. The place then holds a
// partial of that word, which inference and every target know.

const constructorKey = "_@"

// spelled is the name of a call as it stands in the program: the words the
// parser and the checker make carry their place in their key.
func spelled(text string) string {
	text = strings.TrimPrefix(text, constructorKey)
	shown, _, _ := strings.Cut(text, "@")
	return shown
}

// constructor gives the fields of the record or the choice alternative a name
// constructs, and the name of its type parameter.
func (c *checker) constructor(name string) (fields []parameter, typeParam string, result valueType, ok bool) {
	if choice, index := c.resolveVariant(name); choice != nil {
		fields = choice.variants[index].fields
		if choice.typeParam == "" {
			result = valueType(choice.id())
		}
		return fields, choice.typeParam, result, len(fields) > 0
	}
	if record := c.types.visible[name]; record != nil && !record.alias && !record.choice {
		return record.fields, "", valueType(record.id()), true
	}
	return nil, "", "", false
}

// neededFields is how many fields have to be given by position.
func neededFields(fields []parameter) int {
	for i := len(fields); i > 0; i-- {
		if fields[i-1].defaultExpr == nil {
			return i
		}
	}
	return 0
}

// constructorPartial turns Point(_, 0) into a partial of a word of its own.
// offset is 1 for a flow step, whose first argument is the value that flows.
func (c *checker) constructorPartial(x *expression, offset int) error {
	if !expressionHasHole(x) || x.passed || x.normalized {
		return nil
	}
	fields, typeParam, result, ok := c.constructor(x.text)
	if !ok {
		return nil
	}
	if len(x.argNames) == 0 {
		count := offset + len(x.args)
		if minimum := neededFields(fields); count < minimum || count > len(fields) {
			return argumentCountError(x, minimum, len(fields), count, false)
		}
		given := make([]int, count)
		for i := range given {
			given[i] = i
		}
		c.constructorWord(x, fields, given, typeParam, result)
		return nil
	}
	target, err := c.namedCallTarget(x)
	if err != nil {
		return err
	}
	placed := *x
	var flow *expression
	if offset == 1 {
		flow = &expression{kind: "flow-value", pos: x.pos, end: x.end}
	}
	if err := normalizeNamedCallTo(&placed, target, offset, flow); err != nil {
		return err
	}
	// What is left to its default is no parameter of the word: the constructor
	// call in its body works it out.
	var args []*expression
	var given []int
	at := make([]int, len(placed.args))
	for i, arg := range placed.args {
		if arg.kind == "default" {
			continue
		}
		at[i] = len(args)
		args, given = append(args, arg), append(given, i)
	}
	for k, index := range placed.sourceParams {
		placed.sourceParams[k] = at[index]
	}
	placed.args = args
	*x = placed
	c.constructorWord(x, fields, given, typeParam, result)
	return nil
}

// constructorWord makes the word for a constructor given the fields at the
// places in given, and makes x call it.
func (c *checker) constructorWord(x *expression, fields []parameter, given []int, typeParam string, result valueType) *word {
	origin := strings.TrimPrefix(c.module, "std/")
	w := &word{
		name: fmt.Sprintf("%s%s@%d:%d", constructorKey, x.text, x.pos.line, x.pos.column), field: x.text, pos: x.pos,
		constructor: true, module: origin, std: origin != c.module, result: result,
	}
	end := x.pos
	end.column += utf8.RuneCountInString(x.text)
	call := &expression{kind: "call", text: x.text, pos: x.pos, end: end}
	named := false
	for i, index := range given {
		field := fields[index]
		param := parameter{name: fmt.Sprintf("given-%d@", index+1), pos: x.pos, typ: field.typ}
		if typeParam != "" && typeContainsParam(field.typ, typeParam) {
			param.typ = ""
		}
		w.params = append(w.params, param)
		call.args = append(call.args, &expression{kind: "name", text: param.name, pos: x.pos, end: end})
		call.argNames = append(call.argNames, field.name)
		call.argNamePos = append(call.argNamePos, x.pos)
		named = named || index != i
	}
	if !named {
		call.argNames, call.argNamePos = nil, nil
	}
	w.body = []*statement{{kind: "expression", pos: x.pos, expr: call}}
	c.words[w.name] = w
	c.made = append(c.made, w)
	x.text = w.name
	return w
}

// takeMade gives the words made since the last time, and adds them to the file
// they belong to.
func (c *checker) takeMade() []*word {
	made := c.made
	c.made = nil
	if c.keepMade != nil {
		c.keepMade(made)
	}
	return made
}

// constructorType reports a constructor whose fields nothing gives a type.
func constructorType(w *word) error {
	end := w.pos
	end.column += utf8.RuneCountInString(w.field)
	return withHint(withSpanRange(errorAt(w.pos, CodeArgumentType, "nothing tells which types %s takes", w.field), w.pos, end),
		"give the type where the word is kept, as in let f: (Int) -> Option<Int> = Option.Some")
}
