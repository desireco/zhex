package lang

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"zhex/internal/zhexrt"
)

type parser struct {
	tokens       []token
	index, depth int
	collectDepth int
	sourceLines  []string
	// pendingTypeHint rides the next failing require: parseType defers the
	// bracket-form hint (#223) because only the caller knows which token
	// was expected there.
	pendingTypeHint string
	fieldWords      []*word // the words made of `_.name` (#536)
}

func (p *parser) lines() []string {
	if p.sourceLines == nil && len(p.tokens) > 0 && p.tokens[0].pos.source != nil {
		p.sourceLines = strings.Split(*p.tokens[0].pos.source, "\n")
	}
	return p.sourceLines
}

func parse(file, source string) (program *Program, err error) {
	tokens, err := lex(file, source)
	if err != nil {
		return nil, err
	}
	// Positions retain their own source because REPL definitions outlive the
	// entry that created them, while subsequent entries also use the name repl.
	for i := range tokens {
		tokens[i].pos.source = &source
		tokens[i].end.source = &source
	}
	// Syntax failures unwind recursive descent; programming errors are never swallowed.
	defer func() {
		if caught := recover(); caught != nil {
			if d, ok := caught.(*diagnostic); ok {
				program = nil
				err = d
			} else {
				panic(caught)
			}
		}
	}()
	p := parser{tokens: tokens}
	program = &Program{}
	late := position{}
	for !p.at("eof") {
		top := len(program.records)+len(program.words)+len(program.consts)+len(program.body) == 0
		if top && p.needsAhead() {
			if program.needs != nil {
				panic(withHint(errorAt(p.current().pos, CodeNeedsService, "a file has one needs line"), "write all services in the first one"))
			}
			program.needs = p.parseNeeds()
			continue
		}
		if late.line == 0 && p.lateNeeds() {
			late = p.current().pos
		}
		if p.at("type") {
			program.records = append(program.records, p.parseRecord())
		} else if p.at("word") {
			program.words = append(program.words, p.parseWord())
		} else if p.at("const") {
			program.consts = append(program.consts, p.parseConst())
		} else if p.at("use") && p.depth == 0 {
			program.uses = append(program.uses, p.parseUse())
		} else {
			program.body = append(program.body, p.parseStatement())
		}
	}
	if late.line != 0 && !slices.ContainsFunc(program.words, func(w *word) bool { return w.name == "needs" }) {
		return nil, needsLocation(late)
	}
	program.words = append(program.words, p.fieldWords...)
	return program, nil
}

// lastEnd is the last consumed significant token's end position, skipping the
// position-less indent, dedent, newline, and eof tokens.
func (p *parser) lastEnd() position {
	for i := p.index - 1; i >= 0; i-- {
		t := p.tokens[i]
		if t.end.line == 0 {
			continue
		}
		return t.end
	}
	return position{}
}

// definitionSource slices the entry's source lines a declaration spans, so
// Session.Export can re-emit the definition verbatim.
func (p *parser) definitionSource(start position, end position) string {
	if start.source == nil || start.line < 1 || end.line < start.line {
		return ""
	}
	lines := p.lines()
	if lines == nil {
		lines = strings.Split(*start.source, "\n")
	}
	if end.line > len(lines) {
		end.line = len(lines)
	}
	slice := append([]string(nil), lines[start.line-1:end.line]...)
	return strings.Join(slice, "\n") + "\n"
}

// wordDoc captures the contiguous full-line ## comments directly above the
// word keyword as the word's doc and returns the position of the first doc
// line — the widened slice start that keeps Session.Export reproducing the
// doc. A line that is blank, indented, or a plain # comment detaches them,
// and indented ## lines never match so a previous word's body is not swallowed.
func (p *parser) wordDoc(pos position) (string, position) {
	if pos.source == nil || pos.line < 2 {
		return "", pos
	}
	lines := p.lines()
	if lines == nil {
		lines = strings.Split(*pos.source, "\n")
	}
	var doc []string
	for i := pos.line - 2; i >= 0; i-- {
		line := strings.TrimSuffix(lines[i], "\r")
		if pos.column > 1 {
			line = strings.TrimLeft(line, " ")
		}
		if !strings.HasPrefix(line, "##") {
			break
		}
		doc = append(doc, strings.TrimPrefix(line[2:], " "))
	}
	if len(doc) == 0 {
		return "", pos
	}
	for i, j := 0, len(doc)-1; i < j; i, j = i+1, j-1 {
		doc[i], doc[j] = doc[j], doc[i]
	}
	start := pos
	start.line -= len(doc)
	return strings.Join(doc, "\n"), start
}

// docAbove is the text of the ## lines right above a record's field.
func (p *parser) docAbove(pos position) string {
	doc, _ := p.wordDoc(pos)
	return doc
}

func (p *parser) current() token { return p.tokens[p.index] }

// at matches the current token's kind; keyword-like kinds (word, match, ...)
// also match a name token spelling them. Pseudo-kinds — indent, dedent,
// newline, eof — have no name spelling: a binding named eof is a plain name.
func (p *parser) at(kind string) bool {
	t := p.current()
	if t.kind == kind {
		return true
	}
	switch kind {
	case "indent", "dedent", "newline", "eof", "name", "number", "string":
		return false
	}
	return t.kind == "name" && t.text == kind
}
func (p *parser) take() token {
	t := p.current()
	p.index++
	p.pendingTypeHint = ""
	return t
}
func (p *parser) accept(kind string) bool {
	if p.at(kind) {
		p.take()
		return true
	}
	return false
}
func (p *parser) require(kind string) token {
	if !p.at(kind) {
		// A |> reached a grammar point that expected something else: the
		// pipe sits where only a block flow may stand, so name that.
		if p.current().kind == "|>" {
			panic(p.pipeLocation())
		}
		d := errorAt(p.current().pos, CodeExpectedToken, "expected %s, found %q", kind, foundText(p.current()))
		if p.pendingTypeHint != "" {
			d = withHint(d, p.pendingTypeHint)
		}
		panic(d)
	}
	return p.take()
}

// foundText names the token the parser found: newline, indent, and dedent
// tokens end a line and the eof token ends the input, and all four carry
// empty text, so they render plainly instead of as "".
func foundText(t token) string {
	switch t.kind {
	case "newline", "indent", "dedent":
		return "end of line"
	case "eof":
		return "end of file"
	}
	return t.text
}

// pipeLocation is the flow-location diagnostic: a |> where no one-line
// flow may start.
func (p *parser) pipeLocation() error {
	t := p.current()
	return withHint(
		errorAt(t.pos, CodeFlowLocation, "a one-line flow cannot stand unparenthesized here"),
		"parenthesize the flow like (x |> step), or move it to its own line, a binding, a return, or a call argument",
	)
}

// startsLine reports whether tokens[i] is the first token on its line —
// newline, indent, and dedent tokens end every logical line before it.
func (p *parser) startsLine(i int) bool {
	if i == 0 {
		return true
	}
	switch p.tokens[i-1].kind {
	case "newline", "indent", "dedent", "eof":
		return true
	}
	return false
}

// Reserved reports whether name is a Zhex keyword.
func Reserved(name string) bool {
	switch name {
	case "word", "type", "record", "choice", "match", "case", "use", "const", "let", "var", "if", "then", "elif", "else", "for", "while", "in", "flow", "with", "try", "catch", "return", "break", "continue", "defer", "pass", "and", "or", "not", "true", "false", "collect":
		return true
	}
	return false
}

func (p *parser) name() token {
	t := p.require("name")
	if Reserved(t.text) {
		panic(withHint(errorAt(t.pos, CodeExpectedName, "expected a name, found keyword %q", t.text),
			fmt.Sprintf("%q is a keyword; take another name", t.text)))
	}
	return t
}

// fieldName reads a record field's name. A keyword is a fine field name
// (#397): after a dot or before a colon it cannot be read as anything else.
func (p *parser) fieldName() token {
	return p.require("name")
}

// parseUse reads a top-level import:
//
//	use math
//	use std/math
//	use ui/screen
//	use ui/screen as scr
//	use weather needs net
//	use md needs nothing
func (p *parser) parseUse() use {
	t := p.take()
	first := p.name()
	if strings.Contains(first.text, ".") {
		panic(withHint(errorAt(first.pos, CodeExpectedName, "expected a module name, found %q", first.text),
			"module names cannot contain dots; use the module's name, as in use math"))
	}
	isStd := false
	segments := []string{first.text}
	end := first.end
	if first.text == "std" && p.accept("/") {
		isStd = true
		if p.at("newline") || p.at("eof") {
			panic(withHint(errorAt(p.current().pos, CodeExpectedName, "expected a module name, found %s", foundText(p.current())),
				"write use std/<name>, as in use std/math"))
		}
		n := p.name()
		if strings.Contains(n.text, ".") {
			panic(withHint(errorAt(n.pos, CodeExpectedName, "expected a module name, found %q", n.text),
				"module names cannot contain dots; use the module's name, as in use std/math"))
		}
		if p.at("/") {
			panic(withHint(errorAt(p.current().pos, CodeExpectedName, "expected a module name, found %q", "/"),
				"standard module names are one segment; write use std/<name>"))
		}
		segments = []string{"std", n.text}
		end = n.end
	} else {
		for p.accept("/") {
			if p.at("newline") || p.at("eof") {
				panic(withHint(errorAt(p.current().pos, CodeExpectedName, "expected a module name after %q, found %s", "/", foundText(p.current())),
					"write a module segment after /, as in use ui/screen"))
			}
			seg := p.name()
			if strings.Contains(seg.text, ".") {
				panic(withHint(errorAt(seg.pos, CodeExpectedName, "expected a module name, found %q", seg.text),
					"module paths cannot contain dots; write slash segments such as use ui/screen"))
			}
			segments = append(segments, seg.text)
			end = seg.end
		}
	}
	bound := segments[len(segments)-1]
	importPath := strings.Join(segments, "/")
	if len(segments) == 1 {
		importPath = ""
	}
	if isStd {
		importPath = ""
	}
	// Optional local alias: `as <name>` (context-sensitive, not a reserved keyword).
	if p.current().kind == "name" && p.current().text == "as" {
		p.take()
		alias := p.name()
		if strings.Contains(alias.text, ".") {
			panic(withHint(errorAt(alias.pos, CodeExpectedName, "expected a module alias, found %q", alias.text),
				"module aliases are simple names without dots, as in use ui/screen as scr"))
		}
		if importPath == "" {
			importPath = strings.Join(segments, "/")
		}
		bound = alias.text
		end = alias.end
	}
	// Optional per-import capability allowance: `needs nothing` or `needs file, net`.
	var limit *needsLimit
	if p.at("needs") {
		needsTok := p.take()
		limit = p.parseNeedsServices(needsTok.pos)
		end = limit.end
	}
	if !p.at("eof") {
		p.require("newline")
	}
	return use{
		name:       bound,
		importPath: importPath,
		std:        isStd,
		needs:      limit,
		pos:        t.pos,
		end:        end,
	}
}

// parseConst reads a top-level constant declaration: const name [: Type] = expr.
func (p *parser) parseConst() *constDecl {
	start := p.require("const")
	doc, sliceStart := p.wordDoc(start.pos)
	n := p.name()
	var annotation valueType
	if p.accept(":") {
		annotation = p.parseType()
	}
	p.require("=")
	expr := p.statementExpression(false)
	expr = p.fusedWithStatementValue(expr)
	end := p.lastEnd()
	return &constDecl{
		name:       n.text,
		pos:        n.pos,
		end:        end,
		annotation: annotation,
		expr:       expr,
		source:     p.definitionSource(sliceStart, end),
		doc:        doc,
	}
}

// atInlineRecordField reports whether the current token starts a named field
// `name :` inside an inline named record type or literal.
func (p *parser) atInlineRecordField() bool {
	return p.current().kind == "name" && p.tokens[p.index+1].kind == ":"
}

func (p *parser) inlineRecordFieldName() token {
	t := p.fieldName()
	if strings.Contains(t.text, ".") {
		panic(errorAt(t.pos, CodeExpectedName, "field name %q cannot contain dots", t.text))
	}
	return t
}

func inlineRecordArityError(pos position) error {
	return withHint(errorAt(pos, CodeInlineRecordArity, "inline named records require at least two fields"),
		"write grouping (x) for a value, or add a second named field such as (cols: Int, rows: Int)")
}

// builtinTypeNames are the predeclared type names, including the generic
// collection and result types. A destructuring rename cannot bind one
// because `field: Name` would be indistinguishable from a type annotation.
var builtinTypeNames = map[string]bool{
	"Int": true, "Bool": true, "String": true, "Unit": true,
	"Buffer": true, "File": true, "Lock": true, "Proc": true,
	"NetResponse": true, "NetStream": true, "NetListener": true, "NetRequest": true, "NetResponseWriter": true,
	"Error": true, "Json": true,
	"Date": true, "Time": true, "Duration": true, "Instant": true,
	"TimeZone": true, "ZonedDateTime": true,
	"List": true, "Array": true, "Map": true, "Set": true,
	"Option": true, "Result": true, "Bytes": true,
}

func (p *parser) parseType() valueType {
	return p.parseTypeMode(true)
}

// parseTypeMode parses a type expression. allowInlineArrow is false for
// unparenthesized short-form word parameters (`word f size: (a: Int, b: Int) -> Int`)
// so a trailing `->` stays the word's return annotation instead of turning the
// inline record parameter type into a function type.
func (p *parser) parseTypeMode(allowInlineArrow bool) valueType {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(p.current().pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	if p.current().kind == "(" {
		open := p.current()
		// `(name: Type, ...)` is an inline named record type. A bare `()`
		// is an inline record arity error unless it is the existing empty
		// function parameter list `() -> T`.
		if p.tokens[p.index+1].kind == "name" && p.tokens[p.index+2].kind == ":" || p.tokens[p.index+1].kind == ")" {
			p.take()
			if p.at(")") {
				close := p.take()
				if p.at("->") {
					p.take()
					return functionType(nil, p.parseTypeMode(allowInlineArrow))
				}
				panic(inlineRecordArityError(close.pos))
			}
			var fields []parameter
			seen := map[string]bool{}
			for {
				n := p.inlineRecordFieldName()
				if seen[n.text] {
					panic(errorAt(n.pos, CodeDuplicateName, "field %q is defined more than once", n.text))
				}
				seen[n.text] = true
				p.require(":")
				fields = append(fields, parameter{name: n.text, pos: n.pos, typ: p.parseType()})
				if !p.accept(",") {
					break
				}
				if p.at(")") {
					break
				}
			}
			p.require(")")
			if len(fields) < 2 {
				panic(inlineRecordArityError(open.pos))
			}
			rec := inlineRecordType(fields)
			if allowInlineArrow && p.accept("->") {
				return functionType([]valueType{rec}, p.parseTypeMode(allowInlineArrow))
			}
			return rec
		}
		p.take()
		var args []valueType
		if !p.at(")") {
			for {
				args = append(args, p.parseType())
				if !p.accept(",") {
					break
				}
				// A trailing comma before the closer is allowed. #311
				if p.at(")") {
					break
				}
			}
		}
		p.require(")")
		p.require("->")
		return functionType(args, p.parseTypeMode(allowInlineArrow))
	}
	t := p.require("name")
	if p.accept("<") {
		args := []string{string(p.parseType())}
		for p.accept(",") {
			// A trailing comma before the closer is allowed. #311
			if p.at(">") {
				break
			}
			args = append(args, string(p.parseType()))
		}
		p.require(">")
		return valueType(t.text + "<" + strings.Join(args, ", ") + ">")
	}
	if p.at("[") {
		p.pendingTypeHint = p.bracketTypeHint(t.text)
	}
	return valueType(t.text)
}

// genericTypeNames are the built-in generic types whose bracket
// misspelling earns the #223 hint.
var genericTypeNames = map[string]bool{
	"List":   true,
	"Array":  true,
	"Map":    true,
	"Set":    true,
	"Option": true,
	"Result": true,
}

// bracketTypeHint names the #223 mistake: a type annotation written with
// square brackets after a generic name, as in List[Int]. It reads the
// bracketed source verbatim and rewrites it with angle brackets; the
// lexer has already rejected unbalanced brackets by parse time, so a
// miss here just leaves the diagnostic hintless as before.
func (p *parser) bracketTypeHint(name string) string {
	if !genericTypeNames[name] {
		return ""
	}
	depth, end := 0, -1
	for i := p.index; i < len(p.tokens); i++ {
		switch p.tokens[i].kind {
		case "[":
			depth++
		case "]":
			depth--
			if depth == 0 {
				end = i
			}
		case "eof":
			return ""
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return ""
	}
	text := strings.Join(strings.Fields(p.sourceSlice(p.tokens[p.index].pos, p.tokens[end].end)), " ")
	if text == "" {
		return ""
	}
	swap := strings.NewReplacer("[", "<", "]", ">")
	return fmt.Sprintf("types use angle brackets — write %s, not %s", name+swap.Replace(text), name+text)
}

// sourceSlice cuts the entry's source between two positions; columns are
// 1-based rune counts and the end position points past the token's last
// rune. It returns "" for positions the source cannot satisfy.
func (p *parser) sourceSlice(start, end position) string {
	lines := p.lines()
	if lines == nil || start.line < 1 || end.line < start.line || start.line > len(lines) || end.line > len(lines) {
		return ""
	}
	first := []rune(strings.TrimSuffix(lines[start.line-1], "\r"))
	last := []rune(strings.TrimSuffix(lines[end.line-1], "\r"))
	if start.column-1 > len(first) || end.column-1 > len(last) {
		return ""
	}
	if start.line == end.line {
		if end.column < start.column {
			return ""
		}
		return string(first[start.column-1 : end.column-1])
	}
	mid := append([]string{string(first[start.column-1:])}, lines[start.line:end.line-1]...)
	return strings.Join(append(mid, string(last[:end.column-1])), "\n")
}

func (p *parser) parseRecord() *recordType {
	start := p.require("type")
	name := p.name()
	param := ""
	if p.accept("<") {
		param = p.name().text
		p.require(">")
	}
	p.require("=")
	if p.accept("alias") {
		d := errorAt(name.pos, CodeUnknownType, "the alias keyword is not part of type declarations")
		panic(withHint(d, "write the target type directly: type "+name.text+" = List<String>"))
	}
	choice := p.accept("choice")
	if param != "" && !choice {
		panic(errorAt(name.pos, CodeUnknownType, "type parameters require a choice declaration"))
	}
	if !choice && !p.at("record") {
		// A transparent alias names its target type directly.
		target := p.parseType()
		p.require("newline")
		return &recordType{name: name.text, pos: name.pos, alias: true, aliasTarget: target, aliasSource: target, source: p.definitionSource(start.pos, p.lastEnd())}
	}
	if !choice {
		p.require("record")
	}
	p.require("newline")
	if !p.at("indent") {
		panic(errorAt(p.current().pos, CodeExpectedIndent, "expected an indented block"))
	}
	p.require("indent")
	result := &recordType{name: name.text, pos: name.pos, choice: choice, typeParam: param}
	for !p.at("dedent") && !p.at("eof") {
		var field token
		if choice {
			field = p.name()
		} else {
			field = p.fieldName()
		}
		if choice {
			variant := choiceVariant{name: field.text, pos: field.pos}
			if p.accept("(") {
				if !p.at(")") {
					for {
						n := p.name()
						p.require(":")
						variant.fields = append(variant.fields, parameter{name: n.text, pos: n.pos, typ: p.parseType()})
						if !p.accept(",") {
							break
						}
						// A trailing comma before the closer is allowed. #311
						if p.at(")") {
							break
						}
					}
				}
				p.require(")")
			}
			result.variants = append(result.variants, variant)
		} else {
			p.require(":")
			f := parameter{name: field.text, pos: field.pos, doc: p.docAbove(field.pos)}
			f.typ = p.parseType()
			if p.accept("=") {
				f.defaultExpr = p.expression(0)
			} else if len(result.fields) > 0 && result.fields[len(result.fields)-1].defaultExpr != nil {
				panic(errorAt(field.pos, CodeArgumentCount, "required fields must precede fields with defaults"))
			}
			result.fields = append(result.fields, f)
		}
		p.require("newline")
	}
	p.require("dedent")
	if len(result.fields) == 0 && len(result.variants) == 0 {
		panic(errorAt(name.pos, CodeEmptyBlock, "record requires at least one field"))
	}
	result.source = p.definitionSource(start.pos, p.lastEnd())
	return result
}

func (p *parser) parseWord() *word {
	start := p.require("word")
	doc, sliceStart := p.wordDoc(start.pos)
	t := p.name()
	w := &word{name: t.text, pos: t.pos, doc: doc}
	parenthesized := p.accept("(")
	if (parenthesized && !p.at(")")) || (!parenthesized && p.current().kind == "name" && !p.at("newline")) {
		for {
			n := p.name()
			param := parameter{name: n.text, pos: n.pos}
			if p.accept(":") {
				param.typ = p.parseTypeMode(parenthesized)
			}
			if p.accept("=") {
				param.defaultExpr = p.expression(0)
			} else if len(w.params) > 0 && w.params[len(w.params)-1].defaultExpr != nil {
				panic(errorAt(n.pos, CodeArgumentCount, "required parameters must precede parameters with defaults"))
			}
			w.params = append(w.params, param)
			if !p.accept(",") {
				break
			}
			// A trailing comma before the closer (or, in the short form,
			// before the newline) is allowed. #311
			if p.at(")") || p.current().kind == "newline" {
				break
			}
		}
	}
	if parenthesized {
		p.require(")")
	}
	if !p.accept("->") {
		w.body = p.block()
		w.source = p.definitionSource(sliceStart, p.lastEnd())
		return w
	}
	if p.at("Result") {
		name := p.take()
		if p.at("[") {
			p.pendingTypeHint = p.bracketTypeHint(name.text)
		}
		p.require("<")
		inner := p.parseType()
		p.require(",")
		family := p.require("name")
		switch family.text {
		case "Error":
		default:
			panic(errorAt(family.pos, CodeUnknownType, "unknown error type %q", family.text))
		}
		p.require(">")
		w.result = valueType("Result<" + string(inner) + ", " + family.text + ">")
	} else {
		w.result = p.parseType()
	}
	w.body = p.block()
	w.source = p.definitionSource(sliceStart, p.lastEnd())
	return w
}

func (p *parser) block() []*statement {
	return p.blockWithHint("")
}

func (p *parser) blockWithHint(hint string) []*statement {
	p.require("newline")
	if !p.at("indent") {
		d := errorAt(p.current().pos, CodeExpectedIndent, "expected an indented block")
		if hint != "" {
			d = withHint(d, hint)
		}
		panic(d)
	}
	p.take()
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(p.current().pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	var body []*statement
	for !p.at("dedent") && !p.at("eof") {
		body = append(body, p.parseStatement())
	}
	p.require("dedent")
	if len(body) == 0 {
		panic(errorAt(p.current().pos, CodeEmptyBlock, "expected a nonempty indented block"))
	}
	return body
}

func (p *parser) parseStatement() *statement {
	t := p.current()
	if p.at("use") {
		err := withHint(errorAt(t.pos, CodeUseLocation, "use is only allowed at the top level"),
			"move the use statement to the top level of the file")
		if next := p.tokens[p.index+1]; next.kind == "name" {
			err = withSpanRange(err, t.pos, next.end)
		}
		panic(err)
	}
	if p.at("const") {
		err := withHint(errorAt(t.pos, CodeConstLocation, "const is only allowed at the top level"),
			"move the const declaration to the top level of the file, or use let for a local binding")
		if next := p.tokens[p.index+1]; next.kind == "name" {
			err = withSpanRange(err, t.pos, next.end)
		}
		panic(err)
	}
	if p.at("with") {
		panic(p.orphanWith())
	}
	s := &statement{pos: t.pos}
	switch {
	case p.at("let") || p.at("var"):
		kw := p.take()
		s.kind = kw.text
		if kw.text == "let" && p.at("(") {
			open := p.take()
			if p.at(")") {
				panic(inlineRecordArityError(p.current().pos))
			}
			s.kind = "let-pattern"
			seenField := map[string]bool{}
			seenName := map[string]bool{}
			for {
				fieldTok := p.inlineRecordFieldName()
				bindingTok := fieldTok
				if Reserved(fieldTok.text) && !p.at(":") {
					panic(withHint(
						errorAt(fieldTok.pos, CodeExpectedName, "expected a name, found keyword %q", fieldTok.text),
						fmt.Sprintf("bind the field to another name, as in let (%s: newName, ...) = value", fieldTok.text)))
				}
				if p.accept(":") {
					bindingTok = p.name()
					if builtinTypeNames[bindingTok.text] {
						panic(withHint(
							errorAt(bindingTok.pos, CodeExpectedName, "pattern binding %q cannot be a built-in type name", bindingTok.text),
							"rename with field: newName, not field: Type — for example let (cols: w, rows: h) = size"))
					}
					if strings.Contains(bindingTok.text, ".") {
						panic(errorAt(bindingTok.pos, CodeExpectedName, "pattern binding %q must be a plain local name", bindingTok.text))
					}
				}
				if bindingTok.text == "_" {
					panic(withHint(
						errorAt(bindingTok.pos, CodeExpectedName, "pattern binding cannot be \"_\""),
						"bind every field to a local name; wildcard _ is not supported in destructuring"))
				}
				if seenField[fieldTok.text] {
					panic(errorAt(fieldTok.pos, CodeDuplicateName, "field %q is defined more than once", fieldTok.text))
				}
				seenField[fieldTok.text] = true
				if seenName[bindingTok.text] {
					panic(errorAt(bindingTok.pos, CodeDuplicateName, "name %q is bound more than once", bindingTok.text))
				}
				seenName[bindingTok.text] = true
				s.pattern = append(s.pattern, patternField{
					field: fieldTok.text, name: bindingTok.text,
					fieldPos: fieldTok.pos, bindingPos: bindingTok.pos,
				})
				if !p.accept(",") {
					break
				}
				if p.at(")") {
					break
				}
			}
			p.require(")")
			if len(s.pattern) < 2 {
				panic(inlineRecordArityError(open.pos))
			}
			p.require("=")
			s.expr = p.statementExpression(false)
			s.expr = p.fusedWithStatementValue(s.expr)
			break
		}
		nameTok := p.name()
		s.name, s.namePos = nameTok.text, nameTok.pos
		if p.accept(":") {
			s.annotation = p.parseType()
		}
		p.require("=")
		s.expr = p.statementExpression(false)
		s.expr = p.fusedWithStatementValue(s.expr)
	case p.accept("return"):
		// A bare return carries no expression: it leaves a Unit word.
		s.kind = "return"
		if p.accept("newline") {
			break
		}
		s.expr = p.expression(0)
		if p.at("|>") {
			s.expr = p.inlinePipeFlow(s.expr, true)
		}
		p.require("newline")
	case p.accept("pass"):
		s.kind = "pass"
		p.require("newline")
	case p.accept("break"):
		s.kind = "break"
		p.require("newline")
	case p.accept("continue"):
		s.kind = "continue"
		p.require("newline")
	case p.accept("defer"):
		// Statement-only: one cleanup call, optionally with a catch handler;
		// the checker rejects anything but a call (defer-location).
		s.kind = "defer"
		if p.at("newline") || p.at("eof") {
			panic(withHint(errorAt(p.current().pos, CodeExpectedExpression, "expected an expression, found %q", "end of line"),
				"write one cleanup call after defer, such as defer file.close(f); use one defer per cleanup or a helper word"))
		}
		s.expr = p.statementExpression(false)
	case p.at("if"):
		s := p.parseIf()
		if s.oneLine {
			// A one-line if is an expression: it consumes its own
			// trailing newline where the block form's blocks would, and
			// it can seed a one-line flow like any expression.
			if p.at("|>") {
				seed := &expression{kind: "statement-value", pos: s.pos, end: inlineIfEnd(s), statement: s}
				flow := &statement{kind: "flow", pos: s.pos, expr: seed}
				flow.steps = p.pipeSteps()
				return flow
			}
			p.require("newline")
		}
		return s
	case p.accept("for"):
		s.kind = "for"
		nameTok := p.name()
		s.name, s.namePos = nameTok.text, nameTok.pos
		if p.accept(",") {
			secondTok := p.name()
			s.secondName, s.secondNamePos = secondTok.text, secondTok.pos
		}
		p.require("in")
		// range, file.stream, and console.lines are loop-only forms, but a binding
		// spelled that way is a legal name, so the keyword form is taken
		// only when the name is followed by `(` — one token of lookahead.
		if s.secondName == "" && p.at("range") && p.tokens[p.index+1].kind == "(" {
			p.take()
			p.require("(")
			s.expr = p.expression(0)
			p.require(",")
			s.end = p.expression(0)
			if p.accept(",") {
				s.step = p.expression(0)
			}
			p.require(")")
		} else if s.secondName == "" && p.at("file.stream") && p.tokens[p.index+1].kind == "(" {
			p.take()
			s.kind = "for-lines"
			p.require("(")
			s.expr = p.expression(0)
			p.require(")")
		} else if s.secondName == "" && p.at("console.lines") && p.tokens[p.index+1].kind == "(" {
			t := p.take()
			s.kind = "for-console"
			s.source = &expression{kind: "call", text: "console.lines", pos: t.pos}
			p.require("(")
			if !p.at(")") {
				panic(errorAt(p.current().pos, CodeArgumentCount, "console.lines takes no arguments"))
			}
			p.require(")")
		} else {
			s.kind = "for-collection"
			s.expr = p.expression(0)
		}
		s.body = p.block()
	case p.accept("while"):
		// Statement-only: no elif/else and no binding-RHS form; the loop is Unit.
		s.kind = "while"
		s.expr = p.expression(0)
		s.body = p.block()
	case p.accept("flow"):
		s.kind = "flow"
		s.expr = p.wholeExpression()
		p.require("newline")
		if w := p.current(); w.kind == "name" && w.text == "with" {
			if w.pos.line != s.expr.end.line+1 {
				panic(p.orphanWith())
			}
			p.parseWithClause(s)
			break
		}
		if !p.at("indent") {
			panic(errorAt(p.current().pos, CodeExpectedIndent, "expected an indented flow"))
		}
		s.steps = p.flowSteps()
		if len(s.steps) == 0 {
			panic(errorAt(s.pos, CodeFlowStep, "flow requires a step"))
		}
	case t.kind == "name" && !Reserved(t.text) && p.tokens[p.index+1].kind == "=":
		s.kind = "assign"
		s.name = p.take().text
		p.require("=")
		s.expr = p.statementExpression(false)
		s.expr = p.fusedWithStatementValue(s.expr)
	case t.kind == "name" && !Reserved(t.text) && (p.tokens[p.index+1].kind == "+=" || p.tokens[p.index+1].kind == "-="):
		s.kind = "assign"
		name := p.take()
		s.name = name.text
		s.expr = p.updatedValue(&expression{kind: "name", text: name.text, pos: name.pos, end: name.end})
	default:
		s.kind = "expression"
		s.expr = p.statementExpression(true)
		if s.expr.kind == "statement-value" {
			// A one-line flow on its own line is the flow statement itself,
			// the node a flow block on its own line builds.
			s = s.expr.statement
			break
		}
		if p.atWithFuse(s.expr) {
			s = p.fusedWithFlow(s.expr, s.pos)
		}
	}
	return s
}

// orphanWith is the with-location diagnostic: a with line with no fusable
// expression line directly above it.
func (p *parser) orphanWith() error {
	w := p.current()
	return withHint(errorAt(w.pos, CodeWithLocation, "with must directly follow the expression line above it"),
		"put with on the line directly below the seed expression, at the same indentation, with no blank line between; in the REPL, write the explicit `flow` form — `flow` on the seed line with `with` directly below it — because the REPL submits a bare seed line as its own entry")
}

// atWithFuse reports a with line that fuses x as its fixed seed: same
// indentation (no indent token intervenes) on the line right after x ends.
// Blank and comment lines emit no tokens, so adjacency is a line-number check.
// A statement-value never fuses: its block form consumed its own with clause
// already, and a one-line flow's steps end at the newline — a with line under
// a pipe is an orphan.
func (p *parser) atWithFuse(x *expression) bool {
	if x.kind == "index-write" || x.kind == "catch" || x.kind == "match" || x.kind == "statement-value" {
		return false
	}
	t := p.current()
	return t.kind == "name" && t.text == "with" && t.pos.line == x.end.line+1
}

// fusedWithFlow builds the flow statement a fused with line names, keeping
// the seed expression's position as the statement's own.
func (p *parser) fusedWithFlow(seed *expression, pos position) *statement {
	s := &statement{kind: "flow", pos: pos, expr: seed}
	p.parseWithClause(s)
	return s
}

// fusedWithStatementValue wraps a fused with block as a binding or
// assignment right-hand side; block values and statement-shaped expressions
// never fuse.
func (p *parser) fusedWithStatementValue(x *expression) *expression {
	if !p.atWithFuse(x) {
		return x
	}
	s := p.fusedWithFlow(x, x.pos)
	return &expression{kind: "statement-value", pos: x.pos, end: s.steps[len(s.steps)-1].end, statement: s}
}

// parseWithClause reads `with <namespace>` plus its indented steps; every
// step receives the seed, never the previous step's result.
func (p *parser) parseWithClause(s *statement) {
	t := p.take()
	name := p.name()
	s.with, s.withPos = name.text, t.pos
	p.require("newline")
	if !p.at("indent") {
		panic(errorAt(p.current().pos, CodeExpectedIndent, "expected an indented with block"))
	}
	s.steps = p.flowSteps()
	if len(s.steps) == 0 {
		panic(errorAt(s.withPos, CodeFlowStep, "with block requires a step"))
	}
}

// flowSteps reads the block's step lines inside an already-verified indent
// token, through the matching dedent.
func (p *parser) flowSteps() []*expression {
	p.take()
	var steps []*expression
	for !p.at("dedent") && !p.at("eof") {
		steps = append(steps, p.stepLine()...)
		p.require("newline")
	}
	p.require("dedent")
	return steps
}

// stepLine reads one step line of a flow or with block: one or more
// call-shaped steps separated by |> — a leading |> allowed — every segment
// an ordinary step of the block, exactly as if it stood on its own line.
func (p *parser) stepLine() []*expression {
	var steps []*expression
	pipe := p.accept("|>")
	for {
		if pipe && !p.at("name") {
			panic(p.danglingPipe())
		}
		steps = append(steps, p.flowStep(true))
		pipe = p.accept("|>")
		if !pipe {
			return steps
		}
	}
}

// flowStep reads one call-shaped step — a name, arguments in parentheses or
// bare, and an optional trailing try — the shape every flow step line and
// every |> step shares. Inside a parenthesized call's argument list
// (allowBareComma == false), a bare argument stops before `,` so the outer
// call's comma separator stays unambiguous.
func (p *parser) flowStep(allowBareComma bool) *expression {
	if p.at("with") {
		panic(withHint(errorAt(p.current().pos, CodeExpectedName, "expected a name, found keyword %q", "with"),
			`a record update is an expression: write name.with(field: value), not a flow step`))
	}
	step := p.name()
	if strings.HasPrefix(step.text, "_.") {
		field := strings.TrimPrefix(step.text, "_.")
		panic(withHint(withSpanRange(errorAt(step.pos, CodeArgumentType, "%s is a function and not a step", step.text), step.pos, step.end),
			fmt.Sprintf("name the value and read its field, as in value.%s", field)))
	}
	x := &expression{kind: "call", text: step.text, pos: step.pos, end: step.end}
	if p.accept("(") {
		p.callArguments(x)
	} else if p.bareArgumentStart() && p.current().pos.line == x.end.line && p.current().pos.column > x.end.column {
		p.rejectBareNamedArg()
		if allowBareComma {
			x.args = p.bareArguments()
		} else {
			x.args = []*expression{p.argument()}
		}
	}
	x.propagate = p.accept("try") || x.propagate
	if !x.propagate && len(x.args) > 0 && literalTry(x.args[len(x.args)-1]) {
		// `json.object "message" try`: a literal is never a Result, so a
		// try after a bare step's last literal is the step's own (#397).
		x.args[len(x.args)-1] = x.args[len(x.args)-1].left
		x.propagate = true
	}
	return x
}

// literalTry reports an unparenthesized `"text" try`, `1 try`, or `true try`.
func literalTry(x *expression) bool {
	if x.kind != "try" || x.grouped || x.left.grouped {
		return false
	}
	switch x.left.kind {
	case "string", "int", "bool":
		return true
	}
	return false
}

// danglingPipe is the flow-step diagnostic a |> without a following step
// name raises — on a one-line flow and on a block step line alike.
func (p *parser) danglingPipe() error {
	return errorAt(p.current().pos, CodeFlowStep, "expected a step after |>")
}

// pipeStepsInline reads `|> step` per separator without consuming the
// terminating token (newline, `)`, or `,`).
func (p *parser) pipeStepsInline(allowBareComma bool) []*expression {
	var steps []*expression
	for p.accept("|>") {
		if !p.at("name") {
			panic(p.danglingPipe())
		}
		steps = append(steps, p.flowStep(allowBareComma))
	}
	return steps
}

// pipeSteps reads a one-line flow's steps: `|> step` per separator through
// the end of the line. The seed was parsed as a whole expression already.
func (p *parser) pipeSteps() []*expression {
	steps := p.pipeStepsInline(true)
	p.require("newline")
	return steps
}

// inlinePipeFlow wraps x followed by one or more `|> step` segments into a
// flow statement-value without consuming a trailing newline.
func (p *parser) inlinePipeFlow(x *expression, allowBareComma bool) *expression {
	if !p.at("|>") {
		return x
	}
	s := &statement{kind: "flow", pos: x.pos, expr: x}
	s.steps = p.pipeStepsInline(allowBareComma)
	return &expression{kind: "statement-value", pos: x.pos, end: s.steps[len(s.steps)-1].end, statement: s}
}

// pipeFlow builds the one-line flow statement for a seed followed by |>,
// or returns nil when x ends a plain expression line.
func (p *parser) pipeFlow(x *expression) *statement {
	if !p.at("|>") {
		return nil
	}
	s := &statement{kind: "flow", pos: x.pos, expr: x}
	s.steps = p.pipeSteps()
	return s
}

// Bare calls occur only at a complete statement-value boundary. Argument
// expressions keep the existing precedence and nesting rules.
func (p *parser) bareArgumentStart() bool {
	t := p.current()
	return t.kind == "number" || t.kind == "string" || t.kind == "$open" || t.kind == "name" && (!Reserved(t.text) || t.text == "true" || t.text == "false" || t.text == "not")
}

// oneLineCatch wraps x in a catch whose fallback is the rest of the enclosing
// boundary's expression (next comma, closing paren, or statement newline).
// The statement-level block forms — a catch directly before the newline, or
// its lone-name error binding — defer to statementExpression.
func (p *parser) oneLineCatch(x *expression) *expression {
	if !p.at("catch") {
		return x
	}
	saved := p.index
	t := p.take()
	if p.current().kind == "newline" || p.atErrorBinding() {
		p.index = saved
		return x
	}
	fallback := p.expression(0)
	return &expression{kind: "catch", pos: t.pos, end: t.end, left: x,
		handler: []*statement{{kind: "expression", pos: fallback.pos, expr: fallback}}}
}

// atErrorBinding reports the block form's `catch name` before its newline.
// true and false are never names, so `catch false` is a fallback (#397).
func (p *parser) atErrorBinding() bool {
	t := p.current()
	return t.kind == "name" && t.text != "true" && t.text != "false" && p.tokens[p.index+1].kind == "newline"
}

func (p *parser) argument() *expression {
	if p.at("_") {
		next := p.tokens[p.index+1]
		if next.kind == "," || next.kind == ")" || next.kind == "newline" || next.kind == "|>" || next.text == "try" || next.text == "catch" {
			t := p.take()
			return &expression{kind: "hole", text: "_", pos: t.pos, end: t.end}
		}
	}
	return p.oneLineCatch(p.expression(0))
}
func (p *parser) rejectBareNamedArg() {
	if p.current().kind == "name" && p.tokens[p.index+1].kind == ":" {
		panic(withHint(errorAt(p.current().pos, CodeArgumentType, "named arguments require parentheses"),
			`write the call with parentheses, as in greet("Ada", mark: "?")`))
	}
}

func (p *parser) bareArguments() []*expression {
	var args []*expression
	for {
		p.rejectBareNamedArg()
		args = append(args, p.argument())
		if !p.accept(",") {
			break
		}
	}
	return args
}
func (p *parser) wholeExpression() *expression {
	x := p.expression(0)
	if x.kind == "name" && p.bareArgumentStart() && p.current().pos.line == x.end.line && p.current().pos.column > x.end.column {
		x.kind = "call"
		x.args = p.bareArguments()
		last := x.args[len(x.args)-1]
		x.end = last.end
		if p.at("try") {
			t := p.take()
			x = p.checkDepth(&expression{kind: "try", pos: t.pos, end: t.end, left: p.checkDepth(x)})
		}
		return p.checkDepth(x)
	}
	return x
}

// statementExpression accepts a catch as the whole statement value: an
// indented handler block, or a fallback expression on the same line.
func (p *parser) statementExpression(allowAssignment bool) *expression {
	if p.at("match") {
		return p.parseMatch()
	}
	if p.at("collect") {
		return p.parseCollect()
	}
	if !allowAssignment && (p.at("if") || p.at("flow")) {
		t := p.current()
		st := p.parseStatement()
		x := &expression{kind: "statement-value", pos: t.pos, end: t.end, statement: st}
		if st.kind == "if" && st.oneLine {
			// parseStatement consumed the one-line if's trailing newline.
			x.end = inlineIfEnd(st)
		} else if st.kind == "flow" && len(st.steps) > 0 {
			x.end = st.steps[len(st.steps)-1].end
		}
		return x
	}
	x := p.wholeExpression()
	if s := p.pipeFlow(x); s != nil {
		// A one-line flow as a binding or assignment right-hand side wraps
		// the flow statement the way let n = flow ... does.
		return &expression{kind: "statement-value", pos: x.pos, end: s.steps[len(s.steps)-1].end, statement: s}
	}
	if allowAssignment && x.kind == "index" && p.atUpdate() {
		right := p.updatedValue(placeCopy(x))
		return p.checkDepth(&expression{kind: "index-write", pos: x.pos, end: right.end, left: x, right: right})
	}
	if allowAssignment && p.accept("=") {
		if x.kind == "slice" {
			panic(errorAt(x.pos, CodeExpectedExpression, "cannot assign to a slice"))
		}
		if x.kind != "index" {
			panic(errorAt(x.pos, CodeExpectedExpression, "assignment requires an indexed collection"))
		}
		// An assignment to a place takes the same right side as one to a
		// name (#523): catch with a fallback or handler block, if, match,
		// flow, collect, and the fused with block.
		right := p.statementExpression(false)
		right = p.fusedWithStatementValue(right)
		return p.checkDepth(&expression{kind: "index-write", pos: x.pos, end: right.end, left: x, right: right})
	}
	if p.at("catch") {
		t := p.take()
		name := ""
		var namePos position
		// A lone name before the newline stays the block form's error binding;
		// any other same-line content is a one-line fallback expression.
		if p.atErrorBinding() {
			n := p.name()
			name, namePos = n.text, n.pos
		} else if p.current().kind != "newline" {
			fallback := p.expression(0)
			p.require("newline")
			return &expression{kind: "catch", pos: t.pos, end: t.end, left: x,
				handler: []*statement{{kind: "expression", pos: fallback.pos, expr: fallback}}}
		}
		hint := ""
		if name != "" {
			hint = "parenthesize a lone identifier fallback: catch (" + name + ")"
		}
		return &expression{kind: "catch", pos: t.pos, end: t.end, namePos: namePos, text: name, left: x, handler: p.blockWithHint(hint)}
	}
	p.require("newline")
	return x
}

func (p *parser) parseCollect() *expression {
	t := p.require("collect")
	x := &expression{kind: "collect", pos: t.pos, end: t.end}
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(t.pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	p.require("newline")
	if p.at("indent") {
		x.entries = p.collectIndentedEntries(t.pos)
	} else if p.replCollectHeaderOpen() {
		panic(errorAt(p.current().pos, CodeExpectedIndent, "expected an indented collect block"))
	}
	if end := p.lastEnd(); end.line != 0 {
		x.end = end
	}
	return x
}

// replCollectHeaderOpen reports a collect header with no body in a REPL
// entry that has not ended with a blank line. REPL drivers append a trailing
// blank line when the user submits a blank line, which turns the same header
// into the empty collect block.
func (p *parser) replCollectHeaderOpen() bool {
	if len(p.tokens) == 0 || p.tokens[0].pos.file != "repl" || p.tokens[0].pos.source == nil {
		return false
	}
	if p.current().kind != "eof" {
		return false
	}
	source := strings.ReplaceAll(*p.tokens[0].pos.source, "\r\n", "\n")
	return !strings.HasSuffix(source, "\n\n")
}

func (p *parser) collectIndentedBlock(header position) []*collectEntry {
	p.require("newline")
	if !p.at("indent") {
		panic(errorAt(p.current().pos, CodeExpectedIndent, "expected an indented collect block"))
	}
	return p.collectIndentedEntries(header)
}

func (p *parser) collectIndentedEntries(header position) []*collectEntry {
	p.take() // indent
	p.collectDepth++
	defer func() { p.collectDepth-- }()
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(header, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	var entries []*collectEntry
	for !p.at("dedent") && !p.at("eof") {
		entries = append(entries, p.parseCollectEntry())
	}
	p.require("dedent")
	if len(entries) == 0 {
		panic(errorAt(header, CodeEmptyBlock, "collect block requires at least one entry"))
	}
	return entries
}

func (p *parser) parseCollectEntry() *collectEntry {
	t := p.current()
	if p.at("collect") {
		panic(errorAt(t.pos, CodeArgumentType, "collect cannot be nested inside collect"))
	}
	if p.at("pass") {
		panic(withHint(errorAt(t.pos, CodeExpectedExpression, "collect entries must be expressions, not statements"),
			"leave the entry out; an `if` without `else` adds nothing when its condition is false"))
	}
	if p.at("let") || p.at("var") || p.at("while") || p.at("return") ||
		p.at("const") || p.at("use") || p.at("with") || p.at("flow") || p.at("break") || p.at("continue") || p.at("defer") {
		panic(errorAt(t.pos, CodeExpectedExpression, "collect entries must be expressions, not statements"))
	}
	if p.at("if") {
		return p.parseCollectIfFrom(p.take())
	}
	if p.at("for") {
		return p.parseCollectFor()
	}
	if p.at("...") {
		dots := p.take()
		if p.at("newline") || p.at("dedent") || p.at("eof") {
			panic(errorAt(p.current().pos, CodeExpectedExpression, "expected an expression after ..."))
		}
		e, ownLine := p.parseCollectValue()
		if !ownLine {
			p.require("newline")
		}
		return &collectEntry{kind: "splice", pos: dots.pos, expr: e}
	}
	e, ownLine := p.parseCollectValue()
	if p.at("=") {
		panic(errorAt(p.current().pos, CodeExpectedExpression, "collect entries cannot assign; write a plain expression"))
	}
	if !ownLine {
		p.require("newline")
	}
	return &collectEntry{kind: "expression", pos: e.pos, expr: e}
}

func (p *parser) parseCollectIfFrom(t token) *collectEntry {
	entry := &collectEntry{kind: "if", pos: t.pos, expr: p.expression(0)}
	entry.body = p.collectIndentedBlock(t.pos)
	if p.at("elif") {
		entry.otherwise = []*collectEntry{p.parseCollectIfFrom(p.take())}
	} else if p.at("else") {
		e := p.take()
		entry.otherwise = p.collectIndentedBlock(e.pos)
	}
	return entry
}

type forHeader struct {
	pos           position
	name          string
	namePos       position
	secondName    string
	secondNamePos position
	expr          *expression
	end           *expression
	step          *expression
	isRange       bool
}

func (p *parser) parseForHeader() forHeader {
	t := p.require("for")
	h := forHeader{pos: t.pos}
	nameTok := p.name()
	h.name, h.namePos = nameTok.text, nameTok.pos
	if p.accept(",") {
		secondTok := p.name()
		h.secondName, h.secondNamePos = secondTok.text, secondTok.pos
	}
	p.require("in")
	if h.secondName == "" && p.at("range") && p.tokens[p.index+1].kind == "(" {
		p.take()
		p.require("(")
		h.isRange = true
		h.expr = p.expression(0)
		p.require(",")
		h.end = p.expression(0)
		if p.accept(",") {
			h.step = p.expression(0)
		}
		p.require(")")
		return h
	}
	if h.secondName == "" && p.at("file.stream") && p.tokens[p.index+1].kind == "(" {
		panic(errorAt(p.current().pos, CodeRangeType, "collection loop requires a List, Array, or Map"))
	}
	if h.secondName == "" && p.at("console.lines") && p.tokens[p.index+1].kind == "(" {
		panic(errorAt(p.current().pos, CodeRangeType, "collection loop requires a List, Array, or Map"))
	}
	h.expr = p.expression(0)
	return h
}

func (p *parser) parseCollectFor() *collectEntry {
	h := p.parseForHeader()
	entry := &collectEntry{
		kind: "for", pos: h.pos, name: h.name, namePos: h.namePos,
		secondName: h.secondName, secondNamePos: h.secondNamePos, expr: h.expr,
		rangeEnd: h.end, rangeStep: h.step,
	}
	entry.body = p.collectIndentedBlock(h.pos)
	return entry
}

func (p *parser) parseComprehension(start position, first *expression, splice bool) *expression {
	type clause struct {
		kind             string
		pos              position
		name, secondName string
		namePos          position
		secondNamePos    position
		expr             *expression
		end, step        *expression
	}
	var clauses []clause
	for p.at("for") {
		h := p.parseForHeader()
		clauses = append(clauses, clause{
			kind: "for", pos: h.pos, name: h.name, namePos: h.namePos,
			secondName: h.secondName, secondNamePos: h.secondNamePos, expr: h.expr,
			end: h.end, step: h.step,
		})
		if p.depth+len(clauses) > 256 {
			panic(errorAt(start, CodeNestingLimit, "syntax nesting limit exceeded"))
		}
		for p.at("if") {
			it := p.require("if")
			clauses = append(clauses, clause{kind: "if", pos: it.pos, expr: p.expression(0)})
			if p.depth+len(clauses) > 256 {
				panic(errorAt(start, CodeNestingLimit, "syntax nesting limit exceeded"))
			}
		}
	}
	x := &expression{kind: "collect", pos: start, comprehension: true}
	if p.at("catch") || p.at("try") {
		tok := p.current()
		panic(withHint(errorAt(tok.pos, CodeExpectedToken, "expected ], found %s", foundText(tok)),
			"bind the value on a line before, or use map.get(m, key, fallback)"))
	}
	x.end = p.require("]").end
	kind := "expression"
	if splice {
		kind = "splice"
	}
	body := []*collectEntry{{kind: kind, pos: first.pos, expr: first}}
	for i := len(clauses) - 1; i >= 0; i-- {
		c := clauses[i]
		if c.kind == "if" {
			body = []*collectEntry{{kind: "if", pos: c.pos, expr: c.expr, body: body}}
			continue
		}
		body = []*collectEntry{{
			kind: "for", pos: c.pos, name: c.name, namePos: c.namePos,
			secondName: c.secondName, secondNamePos: c.secondNamePos, expr: c.expr,
			rangeEnd: c.end, rangeStep: c.step, body: body,
		}}
	}
	x.entries = body
	return p.checkDepth(x)
}

// parseCollectValue parses one entry expression and reports whether it
// consumed its own line through a match or block catch.
func (p *parser) parseCollectValue() (*expression, bool) {
	if p.at("match") {
		return p.parseMatch(), true
	}
	x := p.wholeExpression()
	if p.at("|>") {
		x = p.inlinePipeFlow(x, true)
	}
	if p.at("catch") {
		t := p.take()
		name := ""
		var namePos position
		if p.atErrorBinding() {
			n := p.name()
			name, namePos = n.text, n.pos
		} else if p.current().kind != "newline" && p.current().kind != "dedent" && p.current().kind != "eof" {
			fallback := p.expression(0)
			return &expression{kind: "catch", pos: t.pos, end: t.end, left: x,
				handler: []*statement{{kind: "expression", pos: fallback.pos, expr: fallback}}}, false
		}
		hint := ""
		if name != "" {
			hint = "parenthesize a lone identifier fallback: catch (" + name + ")"
		}
		return &expression{kind: "catch", pos: t.pos, end: t.end, namePos: namePos, text: name, left: x,
			handler: p.blockWithHint(hint)}, true
	}
	return x, false
}

func (p *parser) parseMatch() *expression {
	t := p.require("match")
	x := &expression{kind: "match", pos: t.pos, left: p.expression(0)}
	p.require("newline")
	if !p.at("indent") {
		panic(errorAt(p.current().pos, CodeExpectedIndent, "expected an indented match"))
	}
	p.require("indent")
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(t.pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	for !p.at("dedent") && !p.at("eof") {
		c := p.require("case")
		arm := matchArm{pos: c.pos}
		arm.patterns = append(arm.patterns, p.parsePattern(false))
		for p.accept(",") {
			if p.at("newline") || p.at("dedent") {
				panic(errorAt(p.current().pos, CodeExpectedToken, "expected pattern after comma"))
			}
			arm.patterns = append(arm.patterns, p.parsePattern(false))
		}
		for i := range arm.patterns {
			pattern := &arm.patterns[i]
			if pattern.kind == "wildcard" && len(arm.patterns) > 1 {
				panic(errorAt(pattern.pos, CodeArgumentType, "case _ already takes everything"))
			}
			if pattern.givesNames() && len(arm.patterns) > 1 {
				panic(errorAt(pattern.pos, CodeArgumentType, "a pattern that gives names stands alone in its case"))
			}
		}
		arm.body = p.block()
		x.arms = append(x.arms, arm)
	}
	p.require("dedent")
	if len(x.arms) == 0 {
		panic(errorAt(t.pos, CodeEmptyBlock, "match requires at least one case"))
	}
	return x
}

// parsePattern reads one case pattern (#531): a wildcard, a binding name, a
// text, number, or Bool literal, or a variant with a pattern per payload
// field. Inside a payload, a simple name binds the field and a dotted name
// names a variant; at the top of a case every name is a variant.
func (p *parser) parsePattern(inField bool) matchPattern {
	if p.current().kind == "$open" {
		panic(withHint(errorAt(p.current().pos, CodeTextValue, "a case cannot be a text with values"), "write the text without $, or compare with == in an if"))
	}
	if p.at("-") && p.tokens[p.index+1].kind == "number" {
		t := p.take()
		n := p.take()
		n.text = "-" + n.text
		n.pos = t.pos
		return p.numberPattern(n)
	}
	if p.current().kind == "number" {
		return p.numberPattern(p.take())
	}
	if p.current().kind == "string" {
		t := p.take()
		return matchPattern{pos: t.pos, kind: "text", literal: t.text}
	}
	if p.at("true") || p.at("false") {
		t := p.take()
		return matchPattern{pos: t.pos, kind: "bool", boolean: t.text == "true"}
	}
	t := p.name()
	if t.text == "_" {
		return matchPattern{pos: t.pos, kind: "wildcard"}
	}
	if inField && !strings.Contains(t.text, ".") {
		return matchPattern{pos: t.pos, kind: "bind", name: t.text}
	}
	pattern := matchPattern{pos: t.pos, kind: "variant", name: t.text}
	if p.accept("(") {
		if !p.at(")") {
			for {
				pattern.fields = append(pattern.fields, p.parsePattern(true))
				if !p.accept(",") {
					break
				}
			}
		}
		p.require(")")
	}
	return pattern
}

// numberPattern parses a number token into a number pattern, minus and all.
func (p *parser) numberPattern(t token) matchPattern {
	text, ok := normalizeIntLiteral(t.text)
	if !ok {
		panic(errorAt(t.pos, CodeIntegerLiteralRange, "integer literal is outside the signed 128-bit range"))
	}
	n, ok := zhexrt.Parse(text)
	if !ok {
		panic(errorAt(t.pos, CodeIntegerLiteralRange, "integer literal is outside the signed 128-bit range"))
	}
	return matchPattern{pos: t.pos, kind: "number", number: n}
}

func (p *parser) parseIf() *statement {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(p.current().pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	t := p.take()
	s := &statement{kind: "if", pos: t.pos, expr: p.expression(0)}
	if p.at("then") {
		p.parseIfValues(s)
		return s
	}
	s.body = p.block()
	if p.at("elif") {
		s.otherwise = []*statement{p.parseIf()}
	} else if p.accept("else") {
		if p.at("if") {
			panic(withHint(errorAt(p.current().pos, CodeExpectedToken, "expected newline, found %q", "if"), "write `elif` for another condition"))
		}
		s.otherwise = p.block()
	}
	return s
}

// parseIfValues reads the `then value else value` of a one-line if (#525)
// into the two one-statement arms the block form already has.
func (p *parser) parseIfValues(s *statement) {
	p.require("then")
	thenVal := p.expression(0)
	refuseInlineTry(thenVal)
	if !p.at("else") {
		panic(withHint(errorAt(p.current().pos, CodeExpectedToken, "expected else, found %q", foundText(p.current())),
			"write both values: if condition then value else value"))
	}
	p.take()
	elseVal := p.expression(0)
	refuseInlineTry(elseVal)
	s.oneLine = true
	s.body = []*statement{{kind: "expression", pos: thenVal.pos, expr: thenVal}}
	s.otherwise = []*statement{{kind: "expression", pos: elseVal.pos, expr: elseVal}}
}

// refuseInlineTry refuses a one-line if value that ends in try: only the
// block form ends a value in try (#525).
func refuseInlineTry(x *expression) {
	if x.kind == "try" && !x.grouped {
		panic(withHint(errorAt(x.pos, CodeIfLocation, "a one-line if value cannot end in try"),
			"write the block form to end a value in try"))
	}
}

// inlineIfEnd is where a one-line if ends: the last rune of its else value.
func inlineIfEnd(s *statement) position {
	if n := len(s.otherwise); n > 0 && s.otherwise[n-1].expr != nil {
		return s.otherwise[n-1].expr.end
	}
	return s.pos
}

// inlineIfValue parses a one-line if where an expression may stand (#525).
// Beside an operator or inside another one it needs parentheses.
func (p *parser) inlineIfValue() *expression {
	t := p.current()
	if p.index > 0 {
		prev := p.tokens[p.index-1]
		if prev.text == "then" || prev.text == "else" || prev.text == "if" {
			panic(withHint(errorAt(t.pos, CodeIfLocation, "an if value cannot nest without parentheses"),
				"parenthesize the inner if value, as in if a then (if b then c else d) else e"))
		}
		if precedence(prev.text) >= 0 || prev.text == "not" {
			panic(withHint(errorAt(t.pos, CodeIfLocation, "an if value cannot stand beside an operator without parentheses"),
				"parenthesize the if value, as in 1 + (if a then b else c)"))
		}
	}
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(t.pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	p.take()
	s := &statement{kind: "if", pos: t.pos, expr: p.expression(0)}
	if !p.at("then") {
		panic(withHint(errorAt(p.current().pos, CodeExpectedToken, "expected then, found %q", foundText(p.current())),
			"write a one-line if value: if condition then value else value"))
	}
	p.parseIfValues(s)
	return &expression{kind: "statement-value", pos: t.pos, end: inlineIfEnd(s), statement: s}
}

func precedence(op string) int {
	switch op {
	case "or":
		return 1
	case "and":
		return 2
	case "==", "!=":
		return 3
	case "<", "<=", ">", ">=":
		return 4
	case "+", "-":
		return 5
	case "*", "/", "%":
		return 6
	}
	return -1
}

func (p *parser) expression(minimum int) *expression {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		panic(errorAt(p.current().pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	left := p.checkDepth(p.unary())
	if left.fieldWord && minimum > 0 {
		panic(fieldWordEnds(left))
	}
	for {
		if minimum <= 3 && p.startsPattern() {
			if left.fieldWord {
				panic(fieldWordEnds(left))
			}
			if left.kind == "unary" && left.text == "not" && !left.grouped {
				panic(withHint(errorAt(left.pos, CodeArgumentType, "not stands with the value alone here, and not with the test"), "put the test in parentheses, as in not (x is Option.Some(_))"))
			}
			left = p.isPattern(left)
			continue
		}
		t := p.current()
		level := precedence(t.text)
		if left.fieldWord && level >= 0 && t.kind != "string" && t.kind != "field" {
			panic(fieldWordEnds(left))
		}
		if level < minimum {
			break
		}
		p.take()
		right := p.expression(level + 1)
		left = p.checkDepth(&expression{kind: "binary", text: t.text, pos: t.pos, end: right.end, left: left, right: right})
	}
	return left
}

func (p *parser) checkDepth(x *expression) *expression {
	depth := 0
	if x.left != nil && x.left.depth > depth {
		depth = x.left.depth
	}
	if x.right != nil && x.right.depth > depth {
		depth = x.right.depth
	}
	for _, child := range x.args {
		if child != nil && child.depth > depth {
			depth = child.depth
		}
	}
	x.depth = depth + 1
	if x.depth > 256 {
		panic(errorAt(x.pos, CodeNestingLimit, "syntax nesting limit exceeded"))
	}
	return x
}

func (p *parser) unary() *expression {
	if p.at("-") || p.at("not") {
		t := p.take()
		if t.text == "-" && p.at("number") {
			n := p.take()
			n.text = "-" + n.text
			n.pos = t.pos
			return p.number(n)
		}
		// Route through expression to include the nesting limit for repeated unary operators.
		u := &expression{kind: "unary", text: t.text, pos: t.pos, left: p.expression(7)}
		u.end = u.left.end
		return u
	}
	x := p.primary()
	if x.fieldWord && (p.at("[") || p.at("field")) {
		panic(fieldWordEnds(x))
	}
	for p.at("[") || p.at("field") || p.callsValue(x) {
		if p.at("(") {
			x = p.calledValue(x)
			continue
		}
		if p.at("field") {
			t := p.take()
			if t.text == "with" && p.current().kind == "(" {
				x = p.recordWith(x)
				continue
			}
			x = p.checkDepth(&expression{kind: "field", pos: t.pos, end: t.end, text: t.text, left: x})
			continue
		}
		t := p.take()
		if p.accept(":") {
			var end *expression
			if !p.at("]") {
				end = p.expression(0)
			}
			slice := &expression{kind: "slice", pos: t.pos, left: x, args: []*expression{nil, end}}
			slice.end = p.require("]").end
			x = p.checkDepth(slice)
			continue
		}
		index := &expression{kind: "index", pos: t.pos, left: x}
		if !p.at("]") {
			first := p.expression(0)
			if p.accept(":") {
				var end *expression
				if !p.at("]") {
					end = p.expression(0)
				}
				slice := &expression{kind: "slice", pos: t.pos, left: x, args: []*expression{first, end}}
				slice.end = p.require("]").end
				x = p.checkDepth(slice)
				continue
			}
			index.args = append(index.args, first)
			for p.accept(",") {
				index.args = append(index.args, p.expression(0))
			}
		}
		index.end = p.require("]").end
		x = p.checkDepth(index)
	}
	for p.at("try") {
		t := p.take()
		x = p.checkDepth(&expression{kind: "try", pos: t.pos, end: t.end, left: x})
	}
	return x
}

func (p *parser) number(t token) *expression {
	text, ok := normalizeIntLiteral(t.text)
	if !ok {
		panic(errorAt(t.pos, CodeIntegerLiteralRange, "integer literal is outside the signed 128-bit range"))
	}
	n, ok := zhexrt.Parse(text)
	if !ok {
		panic(errorAt(t.pos, CodeIntegerLiteralRange, "integer literal is outside the signed 128-bit range"))
	}
	return &expression{kind: "int", number: n, pos: t.pos, end: t.end}
}

// normalizeIntLiteral turns a literal token's text into the signed decimal
// spelling zhexrt.Parse accepts: base prefixes and _ separators are lexer
// sugar (#346), stripped here so text.to-int and the JSON/XML codecs — the
// other zhexrt.Parse callers — stay decimal-only. The lexer has already
// rejected malformed spellings; ok stays false only past the signed
// 128-bit range.
func normalizeIntLiteral(text string) (string, bool) {
	neg := strings.HasPrefix(text, "-")
	body := strings.TrimPrefix(text, "-")
	base := 10
	if len(body) > 2 && body[0] == '0' {
		switch body[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 10 {
			body = body[2:]
		}
	}
	digits := strings.ReplaceAll(body, "_", "")
	if base == 10 {
		if neg {
			return "-" + digits, true
		}
		return digits, true
	}
	n, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return "", false
	}
	if neg {
		return "-" + n.Text(10), true
	}
	return n.Text(10), true
}

func (p *parser) primary() *expression {
	t := p.current()
	// A |> starting a line is a one-line flow split across lines; the
	// message names the two places a pipe may stand.
	if t.kind == "|>" && p.startsLine(p.index) {
		panic(p.pipeLocation())
	}
	if p.accept("{") {
		x := &expression{kind: "map", pos: t.pos}
		if !p.at("}") {
			for {
				x.args = append(x.args, p.expression(0))
				p.require(":")
				x.args = append(x.args, p.expression(0))
				if !p.accept(",") {
					break
				}
				// A trailing comma before the closer is allowed. #311
				if p.at("}") {
					break
				}
			}
		}
		x.end = p.require("}").end
		return p.checkDepth(x)
	}
	if p.accept("[") {
		if p.at("]") {
			end := p.take()
			return &expression{kind: "list", pos: t.pos, end: end.end}
		}
		var first *expression
		splice := false
		if p.at("...") {
			dots := p.take()
			if p.at("]") || p.at("for") {
				panic(errorAt(dots.pos, CodeExpectedExpression, `expected an expression, found "..."`))
			}
			first = p.expression(0)
			if !p.at("for") {
				panic(errorAt(dots.pos, CodeExpectedExpression, `expected an expression, found "..."`))
			}
			splice = true
		} else {
			first = p.expression(0)
		}
		if p.at("for") {
			return p.parseComprehension(t.pos, first, splice)
		}
		if p.at("catch") || p.at("try") {
			tok := p.current()
			panic(withHint(errorAt(tok.pos, CodeExpectedToken, "expected ], found %s", foundText(tok)),
				"bind the value on a line before, or use map.get(m, key, fallback)"))
		}
		x := &expression{kind: "list", pos: t.pos, args: []*expression{first}}
		for p.accept(",") {
			// A trailing comma before the closer is allowed. #311
			if p.at("]") {
				break
			}
			x.args = append(x.args, p.expression(0))
		}
		if p.at("catch") || p.at("try") {
			tok := p.current()
			panic(withHint(errorAt(tok.pos, CodeExpectedToken, "expected ], found %s", foundText(tok)),
				"bind the value on a line before, or use map.get(m, key, fallback)"))
		}
		x.end = p.require("]").end
		return x
	}
	if p.accept("(") {
		if p.atInlineRecordField() {
			x := &expression{kind: "inline-record", pos: t.pos}
			var names []string
			seen := map[string]bool{}
			for {
				n := p.inlineRecordFieldName()
				if seen[n.text] {
					panic(errorAt(n.pos, CodeDuplicateName, "field %q is supplied more than once", n.text))
				}
				seen[n.text] = true
				p.require(":")
				x.args = append(x.args, p.expression(0))
				names = append(names, n.text)
				if !p.accept(",") {
					break
				}
				if p.at(")") {
					break
				}
			}
			x.end = p.require(")").end
			if len(x.args) < 2 {
				panic(inlineRecordArityError(t.pos))
			}
			x.argNames = names
			x.argFields = make([]int, len(names))
			for i, name := range names {
				x.argFields[i] = inlineRecordCanonicalIndex(names, name)
			}
			return p.checkDepth(x)
		}
		x := p.oneLineCatch(p.expression(0))
		if p.at("|>") {
			x = p.inlinePipeFlow(x, true)
		}
		if p.accept("=") {
			// The parenthesized checked write is gone (#312): an indexed
			// assignment is a statement, never an expression.
			d := errorAt(x.pos, CodeExpectedExpression, "indexed assignment is a statement, not an expression")
			panic(withHint(d, "write the assignment as its own line: values[i] = v"))
		}
		p.require(")")
		x.grouped = true
		return x
	}
	if t.kind == "number" {
		p.take()
		return p.number(t)
	}
	if t.kind == "$open" {
		return p.textWithValues()
	}
	if t.kind == "string" {
		p.take()
		return &expression{kind: "string", text: t.text, pos: t.pos, end: t.end}
	}
	if p.at("true") || p.at("false") {
		p.take()
		return &expression{kind: "bool", text: t.text, pos: t.pos, end: t.end}
	}
	if t.kind == "name" && t.text == "if" {
		return p.inlineIfValue()
	}
	if t.kind == "name" && t.text == "collect" {
		if p.collectDepth > 0 {
			panic(errorAt(t.pos, CodeArgumentType, "collect cannot be nested inside collect"))
		}
		panic(errorAt(t.pos, CodeExpectedExpression, "expected an expression, found %q", "collect"))
	}
	if t.kind == "name" && !Reserved(t.text) {
		p.take()
		x := &expression{kind: "name", text: t.text, pos: t.pos, end: t.end}
		// `at.with(...)` lexes as one dotted name; the update form takes
		// the parentheses, while `at.with` alone still reads a field.
		if strings.HasSuffix(t.text, ".with") && p.current().kind == "(" {
			receiver := strings.TrimSuffix(t.text, ".with")
			if receiver == "_" {
				panic(p.partialWith(t.pos))
			}
			recv := &expression{kind: "name", text: receiver, pos: t.pos,
				end: position{file: t.end.file, line: t.end.line, column: t.end.column - len(".with")}}
			return p.recordWith(recv)
		}
		if strings.HasPrefix(t.text, "_.") {
			x = p.fieldWord(t)
			if p.at("(") {
				panic(fieldWordEnds(x))
			}
			return x
		}
		if p.accept("(") {
			x.kind = "call"
			p.callArguments(x)
		}
		return x
	}
	// Field tokens carry their name without the leading dot; the message
	// quotes source text, so put the dot back.
	found := foundText(t)
	if t.kind == "field" {
		found = "." + found
	}
	err := errorAt(t.pos, CodeExpectedExpression, "expected an expression, found %q", found)
	previous := token{}
	if p.index > 0 {
		previous = p.tokens[p.index-1]
	}
	switch {
	case (t.text == "+" && previous.text == "+" || t.kind == "newline" && previous.text == "-" && p.index > 1 && p.tokens[p.index-2].text == "-") && t.kind != "string":
		err = withHint(err, "add one with count += 1, and take one away with count -= 1")
	case t.kind == "+=" || t.kind == "-=":
		err = withHint(err, fmt.Sprintf("%s is a statement: write it on its own line, as in count %s 1", t.kind, t.kind))
	case t.kind == "=" && (previous.text == "*" || previous.text == "/" || previous.text == "%"):
		err = withHint(err, fmt.Sprintf("only += and -= exist; write count = count %s 2", previous.text))
	case t.kind == "name" && t.text == "pass":
		err = withHint(err, "`pass` is a statement and gives no value; write a value here")
	case t.kind == "name" && t.text == "return":
		err = withHint(err, "`return` is a statement; write it on its own line")
	case t.kind == "name" && (t.text == "then" || t.text == "else"):
		err = withHint(err, "write a value between then and else, as in if a then b else c")
	case p.goesOnInNextLine():
		err = withHint(err, "an expression goes on in the next line only inside parentheses, as in (ready and checked)")
	}
	panic(err)
}

// fieldWord makes a function of `_.name`: a word with one parameter without a
// type, whose body reads the field, and a partial of it in its place (#536).
// Inference then finds the type as it does for any word, and every target
// compiles what it knows. The key carries the place, so that each stands for
// a type of its own.
func (p *parser) fieldWord(t token) *expression {
	const value = "value"
	w := &word{name: fmt.Sprintf("%s@%d:%d", t.text, t.pos.line, t.pos.column), field: t.text, pos: t.pos}
	w.params = []parameter{{name: value, pos: t.pos}}
	read := &expression{kind: "name", text: value + strings.TrimPrefix(t.text, "_"), pos: t.pos, end: t.end}
	w.body = []*statement{{kind: "expression", pos: t.pos, expr: read}}
	p.fieldWords = append(p.fieldWords, w)
	return &expression{kind: "call", text: w.name, pos: t.pos, end: t.end, fieldWord: true,
		args: []*expression{{kind: "hole", text: "_", pos: t.pos, end: t.end}}}
}

// fieldWordEnds refuses what goes on from a `_.name`.
func fieldWordEnds(x *expression) error {
	shown, _, _ := strings.Cut(x.text, "@")
	return withHint(withSpan(errorAt(x.pos, CodeArgumentType, "%s is a function and stands alone as an argument or a value", shown), x),
		fmt.Sprintf("write a word that takes the value and does the rest, and give its name with _, as in is-open(_) for %s", shown))
}

// goesOnInNextLine reports an expression that somebody went on writing in the
// next line: the operator ends the line above, or begins the one below.
func (p *parser) goesOnInNextLine() bool {
	operator := func(i int) bool {
		if i < 0 || i >= len(p.tokens) {
			return false
		}
		t := p.tokens[i]
		return t.kind != "string" && t.kind != "field" && precedence(t.text) >= 0
	}
	switch p.current().kind {
	case "newline":
		return operator(p.index - 1)
	case "indent":
		return operator(p.index + 1)
	}
	return p.startsLine(p.index) && operator(p.index)
}

func (p *parser) callArguments(x *expression) {
	var names []string
	var positions []position
	if !p.at(")") {
		for {
			name := ""
			var namePos position
			if p.current().kind == "name" && p.tokens[p.index+1].kind == ":" {
				n := p.fieldName()
				name, namePos = n.text, n.pos
				p.require(":")
				if names == nil {
					nPos := len(x.args)
					names = make([]string, nPos, nPos+1)
					positions = make([]position, nPos, nPos+1)
				}
			}
			if names != nil {
				names = append(names, name)
				positions = append(positions, namePos)
			}
			arg := p.argument()
			if arg.kind != "hole" && p.at("|>") {
				arg = p.inlinePipeFlow(arg, false)
			}
			x.args = append(x.args, arg)
			if !p.accept(",") {
				break
			}
			// A trailing comma before the closer is allowed. #311
			if p.at(")") {
				break
			}
		}
	}
	if names != nil {
		x.argNames = names
		x.argNamePos = positions
	}
	x.end = p.require(")").end
}

// recordWith parses the named-field update `.with(field: value, ...)` after
// its receiver: a new record of the receiver's type with those fields
// changed. Every field is named, at least one, each once.
func (p *parser) recordWith(receiver *expression) *expression {
	p.require("(")
	x := &expression{kind: "record-with", pos: receiver.pos, left: receiver}
	if p.at(")") {
		panic(withHint(errorAt(p.current().pos, CodeArgumentCount, "with requires at least one field"),
			`write each changed field as name: value, as in at.with(phase: "push")`))
	}
	seen := map[string]bool{}
	for {
		if p.current().kind != "name" || p.tokens[p.index+1].kind != ":" {
			panic(withHint(errorAt(p.current().pos, CodeArgumentType, "with requires named fields"),
				`write each changed field as name: value, as in at.with(phase: "push")`))
		}
		n := p.fieldName()
		if seen[n.text] {
			panic(withHint(errorAt(n.pos, CodeDuplicateName, "field %q is supplied more than once", n.text),
				"keep one value for "+n.text+" and remove the other"))
		}
		seen[n.text] = true
		p.require(":")
		arg := p.argument()
		if arg.kind == "hole" {
			panic(p.partialWith(arg.pos))
		}
		x.argNames = append(x.argNames, n.text)
		x.argNamePos = append(x.argNamePos, n.pos)
		x.args = append(x.args, arg)
		if !p.accept(",") {
			break
		}
		// A trailing comma before the closer is allowed. #311
		if p.at(")") {
			break
		}
	}
	x.end = p.require(")").end
	return p.checkDepth(x)
}

// partialWith is the partial-update refusal: `_.with(...)` and
// `at.with(field: _)` stand never, whole or in a field value.
func (p *parser) partialWith(pos position) error {
	return withHint(errorAt(pos, CodeArgumentType, "with cannot be partial"),
		`bind the record to a name first, then write name.with(field: value), as in at.with(phase: "push")`)
}
