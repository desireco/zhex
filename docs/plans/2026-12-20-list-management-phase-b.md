# List Management Phase B (`collect`) Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.
>
> I'm using the writing-plans skill to create this implementation plan. Work
> task-by-task in order on `main`; every commit is focused and conventional
> (`feat:`, `fix:`, `docs:`, `chore:`). Do not push. Phase B adds the `collect`
> construction block and the `...` splice token only — no new words and no new
> diagnostic codes. The accepted design is
> [2026-12-20-list-management-design.md](2026-12-20-list-management-design.md)
> (§5) and the shipped Phase A plan is
> [2026-12-20-list-management-phase-a.md](2026-12-20-list-management-phase-a.md).

**Goal:** Ship the `collect` RHS block (`expression`, `...expr`, `if`/`elif`/`else`, and collection `for` entries) across the lexer, parser, checker/inference, interpreter, native Go emitter/runtime, WebAssembly prelude/emitter, browser engine, formatter, LSP/completions, editors, examples, and truth surfaces, with no new diagnostic codes.

**Architecture:** `collect` is a statement-boundary expression (`expression.kind == "collect"`) whose entries live in a small `collectEntry` tree. The parser reuses the existing indentation and `for`-header grammar; the checker reuses the collection-loop typing rules and expected-type flow; the evaluator builds one hidden `[]value` builder with the existing `maxCollectionElements` limit; native and WAT lower entries to fresh-list creation plus append/splice helpers with the same limit and traversal-guard behavior. All failures reuse existing codes (`argument-type`, `unhandled-result`, `condition-type`, `range-type`, `collection-limit`, `collection-iterating`, `expected-expression`, `empty-block`).

**Tech Stack:** Go 1.26.0, `internal/lang`, `internal/zhexrt`, WAT/WebAssembly (`wasm-tools`, Node), Astro site build, tree-sitter CLI, Vim/VS Code/Zed syntax files.

---

## Preconditions

- Repo root: `/home/zhex/Work/Zhex`, branch `main`, clean tree.
- Run commands from the repo root. Build the CLI once for CLI tests:
  `go build -o bin/zhex ./cmd/zhex`.
- `just test` needs `npm` on PATH; if missing use
  `PATH=/home/zhex/.local/share/mise/installs/node/24.20.0/bin:$PATH just test`.
- WebAssembly tests use `wasm-tools` and `node`; tests skip only when a tool is
  absent (the full gate requires both installed).
- Every task ends with a commit. Do not batch commits across tasks.
- `maxCollectionElements` is `1_000_000` in `internal/lang` and `MaxElements`
  in `internal/zhexrt`; reuse them, never hard-code a new limit.
- No new diagnostic codes: do not edit `codes.go`, `catalog.md`, or generated
  agent docs. Run `go generate ./internal/lang` as a drift check at the end.
- The keyword collision sweep already performed on this tree found no `.zhex`
  identifier named `collect` (only prose/comments such as
  `aoc/2023/day03.zhex:40` and docs). Go helper names such as
  `watEmitter.collect` are Go identifiers and are unaffected; `collect` becomes
  a reserved **Zhex** keyword.

---

### Task 1: `collect` AST, lexer token `...`, parser, and keyword reservation

**Files:**
- Create: `internal/lang/collect_parse_test.go`
- Modify: `internal/lang/syntax.go` (add `collectEntry`; add `entries` field to `expression`)
- Modify: `internal/lang/lexer.go` (recognize `...` before the field-dot branch)
- Modify: `internal/lang/parser.go` (`Reserved`, `parser.collectDepth`, `parseCollect`, entry/if/for helpers, `statementExpression`, `primary` nested-collect error)
- Test: `internal/lang/collect_parse_test.go`

**Step 1: Write the failing parser tests**

Create `internal/lang/collect_parse_test.go`:

```go
package lang

import (
	"strings"
	"testing"
)

func TestCollectParsesEntriesSplicesIfAndFor(t *testing.T) {
	source := `let xs = collect
    0
    ...left
    if flag
        1
    elif other
        2
    else
        3
    for i, n in numbers
        n * 2
`
	p, err := parse("test.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.body) != 1 || p.body[0].kind != "let" {
		t.Fatalf("body = %#v", p.body)
	}
	x := p.body[0].expr
	if x.kind != "collect" || len(x.entries) != 4 {
		t.Fatalf("collect = %#v", x)
	}
	if x.entries[0].kind != "expression" || x.entries[1].kind != "splice" {
		t.Fatalf("entry kinds = %q %q", x.entries[0].kind, x.entries[1].kind)
	}
	if x.entries[1].expr.kind != "name" || x.entries[1].expr.text != "left" {
		t.Fatalf("splice expr = %#v", x.entries[1].expr)
	}
	iff := x.entries[2]
	if iff.kind != "if" || len(iff.body) != 1 || len(iff.otherwise) != 1 ||
		iff.otherwise[0].kind != "if" || iff.otherwise[0].expr.text != "other" ||
		len(iff.otherwise[0].otherwise) != 1 {
		t.Fatalf("if entry = %#v", iff)
	}
	f := x.entries[3]
	if f.kind != "for" || f.name != "i" || f.secondName != "n" || len(f.body) != 1 {
		t.Fatalf("for entry = %#v", f)
	}
}

func TestCollectEmptyBlockParsesInFiles(t *testing.T) {
	for _, source := range []string{
		"let xs: List<Int> = collect\n",
		"let xs: List<Int> = collect\nprint(1)\n",
	} {
		p, err := parse("test.zhex", source)
		if err != nil {
			t.Fatalf("%q: %v", source, err)
		}
		if p.body[0].expr.kind != "collect" || len(p.body[0].expr.entries) != 0 {
			t.Fatalf("%q: collect = %#v", source, p.body[0].expr)
		}
	}
}

func TestCollectRejectsMalformedEntries(t *testing.T) {
	cases := []struct{ name, source, wantCode, wantMsg string }{
		{"nested collect", "let xs = collect\n    collect\n        1\n", "argument-type", "collect cannot be nested inside collect"},
		{"nested collect expression", "let xs = collect\n    1 + collect\n        2\n", "argument-type", "collect cannot be nested inside collect"},
		{"let entry", "let xs = collect\n    let y = 1\n", "expected-expression", "collect entries must be expressions"},
		{"assignment entry", "let xs = collect\n    x = 1\n", "expected-expression", "collect entries cannot assign"},
		{"while entry", "let xs = collect\n    while true\n        1\n", "expected-expression", "collect entries must be expressions"},
		{"range for entry", "let xs = collect\n    for n in range(1, 3)\n        n\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"file stream for entry", "let xs = collect\n    for line in file.stream(\"a\")\n        line\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"bare splice", "let xs = collect\n    ...\n", "expected-expression", "expected an expression after ..."},
		{"missing if indent", "let xs = collect\n    if true\n", "expected-indent", "expected an indented collect block"},
		{"missing for indent", "let xs = collect\n    for n in xs\n", "expected-indent", "expected an indented collect block"},
		{"call argument", "print(collect)\n", "expected-expression", `expected an expression, found "collect"`},
		{"operator operand", "let x = 1 + collect\n    1\n", "expected-expression", `expected an expression, found "collect"`},
		{"return operand", "word f() -> List<Int>\n    return collect\n        1\n", "expected-expression", `expected an expression, found "collect"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("parsed malformed collect: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.wantCode || !strings.Contains(d.message, tc.wantMsg) {
				t.Fatalf("want %s %q, got %v", tc.wantCode, tc.wantMsg, err)
			}
		})
	}
}

func TestCollectIsAReservedKeyword(t *testing.T) {
	cases := []string{
		"let collect = 1\n",
		"word collect() -> Int\n    1\n",
		"type Box = record\n    collect: Int\n",
		"type Pick = choice\n    collect\n",
		"const collect = 1\n",
	}
	for _, source := range cases {
		if _, err := parse("test.zhex", source); err == nil ||
			!strings.Contains(err.Error(), `expected a name, found keyword "collect"`) {
			t.Fatalf("%q: wanted reserved-keyword diagnostic, got %v", source, err)
		}
	}
}
```

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/lang -run 'TestCollect|TestCollectIsAReservedKeyword' -v`

Expected: FAIL — `collect` parses as a plain name or `...` lexes as an
unexpected character; the new tests do not compile until the AST field exists.

**Step 3: Add the AST, lexer token, and parser**

In `internal/lang/syntax.go` add:

```go
// collectEntry is one entry in a collect block: a value expression, a
// splice, an if/elif/else chain, or a collection for loop.
type collectEntry struct {
	kind          string // "expression", "splice", "if", "for"
	pos           position
	expr          *expression
	body          []*collectEntry
	otherwise     []*collectEntry
	name          string
	secondName    string
	binding       *binding
	secondBinding *binding
}
```

Add `entries []*collectEntry` to `expression`.

In `internal/lang/lexer.go`, immediately before the existing `if c == '.' && i+1 < len(runes) && nameStart(runes[i+1])` field branch, add:

```go
if c == '.' && i+2 < len(runes) && runes[i+1] == '.' && runes[i+2] == '.' {
	i += 3
	end := position{file: file, line: lineIndex + 1, column: i + 1}
	tokens = append(tokens, token{kind: "...", text: "...", pos: pos, end: end})
	continue
}
```

In `internal/lang/parser.go`:

- Add `"collect"` to `Reserved`.
- Add `collectDepth int` to `parser`.
- In `statementExpression` add, before the `!allowAssignment && (if/flow)` branch:

```go
if p.at("collect") {
	return p.parseCollect()
}
```

- In `primary`, before the `if t.kind == "name" && !Reserved(t.text)` branch, add:

```go
if t.kind == "name" && t.text == "collect" {
	if p.collectDepth > 0 {
		panic(errorAt(t.pos, CodeArgumentType, "collect cannot be nested inside collect"))
	}
	panic(errorAt(t.pos, CodeExpectedExpression, "expected an expression, found %q", "collect"))
}
```

- Add these parser helpers (exact code):

```go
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
	if p.at("let") || p.at("var") || p.at("while") || p.at("return") ||
		p.at("const") || p.at("use") || p.at("with") || p.at("flow") {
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

func (p *parser) parseCollectFor() *collectEntry {
	t := p.require("for")
	entry := &collectEntry{kind: "for", pos: t.pos}
	entry.name = p.name().text
	if p.accept(",") {
		entry.secondName = p.name().text
	}
	p.require("in")
	if entry.secondName == "" && p.at("range") && p.tokens[p.index+1].kind == "(" {
		panic(errorAt(p.current().pos, CodeRangeType, "collection loop requires a List, Array, or Map"))
	}
	if entry.secondName == "" && p.at("file.stream") && p.tokens[p.index+1].kind == "(" {
		panic(errorAt(p.current().pos, CodeRangeType, "collection loop requires a List, Array, or Map"))
	}
	entry.expr = p.expression(0)
	entry.body = p.collectIndentedBlock(t.pos)
	return entry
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
		if p.current().kind == "name" && p.tokens[p.index+1].kind == "newline" {
			name = p.name().text
		} else if p.current().kind != "newline" && p.current().kind != "dedent" && p.current().kind != "eof" {
			fallback := p.expression(0)
			return &expression{kind: "catch", pos: t.pos, end: t.end, left: x,
				handler: []*statement{{kind: "expression", pos: fallback.pos, expr: fallback}}}, false
		}
		hint := ""
		if name != "" {
			hint = "parenthesize a lone identifier fallback: catch (" + name + ")"
		}
		return &expression{kind: "catch", pos: t.pos, end: t.end, text: name, left: x,
			handler: p.blockWithHint(hint)}, true
	}
	return x, false
}
```

**Step 4: Run the tests to verify they pass**

Run: `go test ./internal/lang -run 'TestCollect|TestCollectIsAReservedKeyword' -v`

Expected: PASS. Also run the keyword collision sweep:

Run: `grep -rn '\bcollect\b' --include='*.zhex' .`

Expected: hits only in comments/doc prose (for example `aoc/2023/day03.zhex:40`),
never as a Zhex binding, word, type, or field name.

**Step 5: Commit**

```bash
git add internal/lang/syntax.go internal/lang/lexer.go internal/lang/parser.go internal/lang/collect_parse_test.go
git commit -m "feat(lang): parse collect entries and the ... splice token"
```

---

### Task 2: Formatter, REPL incompleteness, and LSP/completion keyword

**Files:**
- Modify: `internal/lang/format.go` (`scanFormatLine`, `needSpace`, `endsExpression`)
- Modify: `internal/lang/inspect.go` (`reservedKeywords`)
- Modify: `internal/lang/format_test.go`, `internal/lang/session_test.go`, `internal/lang/inspect_test.go`
- Create: `internal/lang/collect_format_test.go` (optional; formatter and REPL tests can live here)

**Step 1: Write the failing tests**

In `internal/lang/format_test.go` add a case to `TestFormatUnit`:

```go
{
	name: "collect entries and splices",
	in: strings.Join([]string{
		"let xs=collect",
		"    0",
		"    ... left",
		"    if flag",
		"        1",
		"    elif other",
		"        2",
		"    else",
		"        3",
		"    for n in nums",
		"        n*2",
		"let empty: List<Int> = collect",
		"",
	}, "\n"),
	want: strings.Join([]string{
		"let xs = collect",
		"    0",
		"    ...left",
		"    if flag",
		"        1",
		"    elif other",
		"        2",
		"    else",
		"        3",
		"    for n in nums",
		"        n * 2",
		"let empty: List<Int> = collect",
		"",
	}, "\n"),
},
```

In `internal/lang/session_test.go` add to `TestIsIncomplete`:

```go
{"collect header", "let xs = collect", true},
{"collect header trailing newline", "let xs = collect\n", true},
{"collect empty submitted", "let xs: List<Int> = collect\n\n", false},
{"collect with body", "let xs = collect\n    1", false},
{"collect empty no type", "let xs = collect\n\n", false},
```

The last case compiles to a checker error, so `IsIncomplete` is false; the
compiled-empty-with-expected-type case needs `let xs: List<Int> = collect\n\n`
and should return false with no error.

In `internal/lang/inspect_test.go` extend the completion assertion with
`"collect"` (the keyword completion is driven by `reservedKeywords`). Add
the `TestInspectCollectEntryBindings` hover/definition/completion test in
Task 3, after the checker assigns loop bindings.

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/lang -run 'TestFormatUnit|TestIsIncomplete|TestInspectSymbolsHoverDefinitionCompletions' -v`

Expected: FAIL — `...` formats as three separate dots or is an unexpected
character, `collect` is absent from keywords/completions, and the REPL header
case is not incomplete until the parser rule is exercised through `Compile`.

**Step 3: Implement the formatter and inspect updates**

In `internal/lang/format.go`:

- In `scanFormatLine`, before the field-dot branch, add:

```go
if c == '.' && i+2 < len(runes) && runes[i+1] == '.' && runes[i+2] == '.' {
	i += 3
	toks = append(toks, fmtToken{kind: "...", text: "..."})
	continue
}
```

- In `needSpace`, under the `prev.kind` switch add `case "...": return false`
  (canonical spelling is `...expr`, no space after the ellipsis). Keep the
  normal space-before rule for `curr.kind == "..."`; `...` is a line-leading
  entry token in valid source, and `endsExpression` returns false for it.

In `internal/lang/inspect.go`, add `"collect"` to `reservedKeywords` in sorted
order (between `"choice"` and `"const"`).

Note: Task 1 already implements `replCollectHeaderOpen` and the
`CodeExpectedIndent` error; this task only pins it through the formatter and
REPL tests. The `TestIsIncomplete` case `"let xs: List<Int> = collect\n\n"`
needs the checker to accept empty collect with expected type, so it will stay
red until Task 3; if splitting commits strictly, keep the parser/format tests
green now and move the two `\n\n` REPL assertions to Task 4. The plan keeps
the assertions in Task 2's test file and expects the focused run after Task 3
to turn them green; do not weaken the assertions.

**Step 4: Run the tests to verify they pass**

Run: `go test ./internal/lang -run 'TestFormatUnit|TestIsIncomplete|TestInspectSymbolsHoverDefinitionCompletions' -v`

Expected: PASS — the REPL header cases are false for `IsIncomplete` either
before or after the checker lands (the expected-indent parser error is what
matters), and the formatter/completion assertions pass now.

**Step 5: Commit**

```bash
git add internal/lang/format.go internal/lang/inspect.go internal/lang/format_test.go internal/lang/session_test.go internal/lang/inspect_test.go
git commit -m "feat(lang): format collect entries and expose the keyword to tooling"
```

---

### Task 3: Checker, return/parameter inference, and AST walkers

**Files:**
- Create: `internal/lang/collect_check_test.go`
- Modify: `internal/lang/check.go` (`expression` case `"collect"`, `checkCollect`, `checkCollectEntries`, `rewriteWithExpr`)
- Modify: `internal/lang/infer_returns.go` (`emptyCollects`, `expr` case `"collect"`, `collectEntries`, inference empty check)
- Modify: `internal/lang/effect_constraints.go`, `internal/lang/effects.go`, `internal/lang/cost.go`
- Modify: `internal/lang/inspect.go` (hover/definition/collect bindings walkers)
- Modify: `internal/lang/laws.go`, `internal/lang/laws_scc.go`, `internal/lang/laws_state.go`, `internal/lang/laws_values.go` (walk collect entries; Laws exporter rejects collect as unsupported rather than panicking)
- Test: `internal/lang/collect_check_test.go`

**Step 1: Write the failing checker and inference tests**

Create `internal/lang/collect_check_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestCollectCheckExpectedAndUnification(t *testing.T) {
	valid := []string{
		"let xs: List<Int> = collect\n",
		"let xs: List<Int> = collect\n    1\n    2\n",
		"let xs = collect\n    1\n    2\n",
		"let xs = collect\n    1\n    ...([2, 3])\n",
		"let xs: List<List<Int>> = collect\n    []\n    ...([[1]])\n",
		"let xs = collect\n    if true\n        1\n    else\n        2\n",
		"let xs = collect\n    if false\n        1\n",
		"let xs = collect\n    for n in [1, 2]\n        n * 2\n",
		"let xs = collect\n    for i, n in [1, 2]\n        n + i\n",
		"let xs = collect\n    for n in [1, 2]\n        if n > 1\n            n\n",
	}
	for _, source := range valid {
		if _, err := Compile("test.zhex", source); err != nil {
			t.Fatalf("valid collect rejected: %q: %v", source, err)
		}
	}
}

func TestCollectCheckDiagnostics(t *testing.T) {
	cases := []struct{ name, source, code, msg string }{
		{"empty needs expected", "let xs = collect\n", "argument-type", "collect requires an expected List type"},
		{"entry mismatch", "let xs: List<Int> = collect\n    \"a\"\n", "argument-type", "collect entry has type String; expected Int"},
		{"later entry mismatch", "let xs = collect\n    1\n    \"a\"\n", "argument-type", "collect entry has type String; expected Int"},
		{"splice mismatch", "let xs = collect\n    1\n    ...[\"a\"]\n", "argument-type", "collect splice has element type String; expected Int"},
		{"splice non-list", "let xs = collect\n    1\n    ...2\n", "argument-type", "collect splice requires List<Int>, found Int"},
		{"if branch mismatch", "let xs = collect\n    if true\n        1\n    else\n        \"a\"\n", "argument-type", "collect entry has type String; expected Int"},
		{"if condition", "let xs = collect\n    if 1\n        1\n", "condition-type", "condition must have type Bool"},
		{"for non-collection", "let xs = collect\n    for n in 1\n        n\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"result entry", "let xs = collect\n    text.to-int(\"1\")\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"result splice", "let xs = collect\n    ...text.to-int(\"1\")\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"collect try", "let xs: List<Int> = collect\n    ...[]\nlet ys = xs try\n", "try-input", "try requires a Result, found List<Int>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("accepted invalid collect: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.code || !strings.Contains(d.message, tc.msg) {
				t.Fatalf("want %s %q, got %v", tc.code, tc.msg, err)
			}
		})
	}
}

func TestCollectTryInsideEntryIsAllowedAndInfersFallibleWord(t *testing.T) {
	source := `word parse-all(raw: List<String>)
    collect
        for s in raw
            text.to-int(s) try
let nums = parse-all(["1", "2"]) try
print(list.length(nums))
print(nums[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n2\n" {
		t.Fatal(out.String())
	}
}

func TestCollectInferenceFlowsThroughParametersAndReturns(t *testing.T) {
	source := `word doubled(xs)
    collect
        for x in xs
            x * 2
let out = doubled([1, 2, 3])
print(list.length(out))
print(out[2])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n6\n" {
		t.Fatal(out.String())
	}
}

func TestCollectEmptyWithoutExpectedFailsInInference(t *testing.T) {
	for _, source := range []string{
		"word empty()\n    collect\n",
		"let xs = collect\n",
	} {
		_, err := Compile("test.zhex", source)
		if err == nil || !strings.Contains(err.Error(), "collect requires an expected List type") {
			t.Fatalf("%q: wanted expected-list diagnostic, got %v", source, err)
		}
	}
}

func TestCollectEmptyWithExpectedCompiles(t *testing.T) {
	source := "let xs: List<Int> = collect\nprint(list.length(xs))\n"
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n" {
		t.Fatal(out.String())
	}
}
```

Also add a walker pin: a `try` inside a collect entry must be discovered by
`hasPropagation`/effects/inference (covered by
`TestCollectTryInsideEntryIsAllowedAndInfersFallibleWord`), and add a Laws
rejection test in `internal/lang/laws_test.go` or the same file:

```go
func TestLawsRejectsCollectWithUnsupportedDiagnostic(t *testing.T) {
	// Use the existing laws export helper in laws_test.go (see
	// TestExportLeanLawRejectsCheckedIndexReads) on:
	//   word f() -> List<Int>
	//       collect
	//           1
	// and assert the returned diagnostic is lawUnsupported and names "collect".
}
```

(Implement this assertion using the existing helper in `laws_test.go`; the
required behavior is a `lawUnsupported` diagnostic naming `collect`, never a
panic.)

Add to `internal/lang/inspect_test.go` the binding walker test:

```go
func TestInspectCollectEntryBindings(t *testing.T) {
	src := "let numbers = [1, 2]\nlet xs = collect\n    for i, n in numbers\n        n * 2\n"
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h, ok := info.HoverAt(4, 9); !ok || !strings.Contains(h.Contents, "n") {
		t.Fatalf("hover over collect loop binding: ok=%v %q", ok, h.Contents)
	}
	items := info.CompletionsAt(4, 9, "")
	found := false
	for _, item := range items {
		if item.Label == "n" && item.Kind == "variable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("collect loop binding missing from completions: %+v", items)
	}
}
```

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/lang -run 'TestCollect(Check|Try|Inference|Empty)|TestLawsRejectsCollect' -v`

Expected: FAIL — checker hits `unsupported expression "collect"` or accepts
nothing; inference hits `unsupported inference expression "collect"`.

**Step 3: Implement the checker and inference**

In `internal/lang/check.go` add to the `expression` switch (before `case "list"`):

```go
case "collect":
	typ, err = c.checkCollect(x, env)
	if err != nil {
		return "", err
	}
```

Add helpers:

```go
func (c *checker) checkCollect(x *expression, env *scope) (valueType, error) {
	element := valueType("")
	if kind, inner, ok := collectionInner(c.expected); ok && kind == "List" {
		element = inner
	}
	if err := c.checkCollectEntries(x.entries, env, &element); err != nil {
		return "", err
	}
	if element == "" {
		return "", errorAt(x.pos, CodeArgumentType, "collect requires an expected List type")
	}
	return valueType("List<" + string(element) + ">"), nil
}

func (c *checker) checkCollectEntries(entries []*collectEntry, env *scope, element *valueType) error {
	for _, e := range entries {
		switch e.kind {
		case "expression":
			expected := *element
			typ, err := c.expressionExpected(e.expr, env, expected)
			if err != nil {
				return err
			}
			if isResult(typ) {
				return errorAt(e.expr.pos, CodeUnhandledResult, "a Result cannot be an entry in collect")
			}
			if typ == neverType {
				continue
			}
			if typ == errorType && e.expr.binding != nil && e.expr.binding.errorFamily != "" && e.expr.binding.errorFamily != "Error" {
				return errorAt(e.expr.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
			}
			if *element == "" {
				*element = typ
			} else if typ != *element {
				return errorAt(e.expr.pos, CodeArgumentType, "collect entry has type %s; expected %s", typ, *element)
			}
		case "splice":
			expected := valueType("")
			if *element != "" {
				expected = valueType("List<" + string(*element) + ">")
			}
			typ, err := c.expressionExpected(e.expr, env, expected)
			if err != nil {
				return err
			}
			if isResult(typ) {
				return errorAt(e.expr.pos, CodeUnhandledResult, "a Result cannot be an entry in collect")
			}
			if typ == neverType {
				continue
			}
			kind, inner, ok := collectionInner(typ)
			if !ok || kind != "List" {
				if *element != "" {
					return errorAt(e.expr.pos, CodeArgumentType, "collect splice requires List<%s>, found %s", *element, typ)
				}
				return errorAt(e.expr.pos, CodeArgumentType, "collect splice requires a List, found %s", typ)
			}
			if *element == "" {
				*element = inner
			} else if inner != *element {
				return errorAt(e.expr.pos, CodeArgumentType, "collect splice has element type %s; expected %s", inner, *element)
			}
		case "if":
			cond, err := c.expressionExpected(e.expr, env, "")
			if err != nil {
				return err
			}
			if cond != boolType {
				err := withHint(errorAt(e.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", cond), narrate(e.expr))), tryHint(cond))
				return withSpan(err, e.expr)
			}
			if err := c.checkCollectEntries(e.body, newScope(env), element); err != nil {
				return err
			}
			if len(e.otherwise) > 0 {
				if err := c.checkCollectEntries(e.otherwise, newScope(env), element); err != nil {
					return err
				}
			}
		case "for":
			source, err := c.expressionExpected(e.expr, env, "")
			if err != nil {
				return err
			}
			kind, inner, ok := collectionInner(source)
			mapKey, mapValue, isMap := mapTypes(source)
			if isMap {
				kind, inner, ok = "Map", mapValue, true
			}
			if !ok {
				return errorAt(e.pos, CodeRangeType, "collection loop requires a List, Array, or Map")
			}
			innerScope := newScope(env)
			first := inner
			if e.secondName != "" {
				switch kind {
				case "List":
					first = intType
				case "Map":
					first = mapKey
				default:
					first = "List<Int>"
				}
			}
			e.binding, err = c.define(innerScope, e.pos, e.name, first, false)
			if err != nil {
				return err
			}
			if e.secondName != "" {
				e.secondBinding, err = c.define(innerScope, e.pos, e.secondName, inner, false)
				if err != nil {
					return err
				}
			}
			if err := c.checkCollectEntries(e.body, innerScope, element); err != nil {
				return err
			}
		default:
			return errorAt(e.pos, CodeUnsupportedCode, "unsupported collect entry %q", e.kind)
		}
	}
	return nil
}
```

In `internal/lang/infer_returns.go` add to `returnInference`:

```go
type emptyCollectRef struct {
	element *typeConstraint
	pos     position
}
```

and field `emptyCollects []emptyCollectRef`. Add a `case "collect"` in
`expr`:

```go
case "collect":
	element := freshType()
	if len(x.entries) == 0 {
		s.emptyCollects = append(s.emptyCollects, emptyCollectRef{element, x.pos})
	}
	s.collectEntries(x.entries, env, element)
	return namedType("List", element)
```

Add helper:

```go
func (s *returnInference) collectEntries(entries []*collectEntry, env inferScope, element *typeConstraint) {
	for _, e := range entries {
		switch e.kind {
		case "expression":
			s.equal(element, s.expr(e.expr, env, false), e.expr.pos)
		case "splice":
			s.equal(s.expr(e.expr, env, false), namedType("List", element), e.expr.pos)
		case "if":
			cond := s.expr(e.expr, env, false)
			if typ, ok := constraintType(cond); ok && typ != boolType && s.err == nil {
				err := withHint(errorAt(e.expr.pos, CodeConditionType, "%s", narrated(fmt.Sprintf("condition must have type Bool, found %s", typ), narrate(e.expr))), tryHint(typ))
				s.err = withSpan(err, e.expr)
			}
			s.equal(cond, namedType("Bool"), e.expr.pos)
			s.collectEntries(e.body, copyInferScope(env), element)
			if len(e.otherwise) > 0 {
				s.collectEntries(e.otherwise, copyInferScope(env), element)
			}
		case "for":
			source := s.expr(e.expr, env, false)
			nested := copyInferScope(env)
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
```

In `infer`, after the `pending` loop and before the final word-result loop, add:

```go
for _, ec := range s.emptyCollects {
	if _, ok := constraintType(ec.element); !ok {
		return errorAt(ec.pos, CodeArgumentType, "collect requires an expected List type")
	}
}
```

No direct code change is needed in `infer_parameters.go`: it drives the same
`returnInference` solver, and the tests above pin parameter inference through
collect.

**Step 4: Update AST walkers**

Add a helper in each walker so collect entries are never skipped:

- `check.go` `rewriteWithExpr`: walk `x.entries` (expression/splice `expr`,
  if `expr`/`body`/`otherwise`, for `expr`/`body`).
- `effect_constraints.go`: add `collectHasPropagation` and
  `collectHasFunction`; call them from `expressionHasPropagation` /
  `expressionHasFunction`; traverse all entry forms.
- `effects.go`: add `effectCollectEntries`; in `effectExpr` handle
  `x.kind == "collect"` by walking each entry (`expression`/`splice` through
  `effectExpr`; `if` condition then both bodies; `for` source then body).
- `cost.go`: add `walkCollectEntries`; `walkExpr` case `collect` walks them;
  `for` entries increase `loopDepth` for the cost notes; `exprHasCall` walks
  entries.
- `inspect.go`: `hoverInExpr`, `defInExpr`, `collectExprBindings` recurse
  through `x.entries`, including for-entry loop bindings and body blocks, so
  hover/definition/completion works inside collect entries.
- `laws.go`/`laws_scc.go`/`laws_state.go`/`laws_values.go`: walk collect
  entries in the call-graph/free-variable walkers; `laws.go`'s expression
  switch falls through to `lawUnsupported(x.pos, "expression %q", x.kind)` so
  a collect in a law word reports unsupported at its position rather than
  panicking.

**Step 5: Run the tests to verify they pass**

Run: `go test ./internal/lang -run 'TestCollect(Check|Try|Inference|Empty)|TestLawsRejectsCollect|TestIsIncomplete|TestInspectCollectEntryBindings' -v`

Expected: PASS.

**Step 6: Commit**

```bash
git add internal/lang/check.go internal/lang/infer_returns.go internal/lang/effect_constraints.go internal/lang/effects.go internal/lang/cost.go internal/lang/inspect.go internal/lang/laws.go internal/lang/laws_scc.go internal/lang/laws_state.go internal/lang/laws_values.go internal/lang/collect_check_test.go internal/lang/session_test.go internal/lang/inspect_test.go
git commit -m "feat(lang): check and infer collect blocks"
```

---

### Task 4: Interpreter evaluation, limits, traversal guards, and trace behavior

**Files:**
- Create: `internal/lang/collect_eval_test.go`
- Modify: `internal/lang/eval.go` (`expression` case `"collect"`, `evalCollect`, `evalCollectEntries`, `evalCollectFor`, `collectLimitError`)

**Step 1: Write the failing evaluator tests**

Create `internal/lang/collect_eval_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestCollectBuildsFreshListFromEntriesAndSplices(t *testing.T) {
	source := `let left = [1, 2]
let right = [3]
let merged = collect
    0
    ...left
    ...right
    4
print(list.length(merged))
print(merged[0])
print(merged[2])
print(merged[4])
list.append(merged, 9)
print(list.length(left))
print(list.length(right))
let empty: List<Int> = collect
print(list.length(empty))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "5\n0\n2\n4\n2\n1\n0\n" {
		t.Fatal(out.String())
	}
}

func TestCollectIfElifElseAndForEntriesRunInOrder(t *testing.T) {
	source := `word mark(n: Int) -> Int
    print(n)
    n
let nums = [1, 2, 3, 4]
let out = collect
    if false
        mark(10)
    elif true
        mark(20)
    else
        mark(30)
    for i, n in nums
        if n % 2 == 0
            n + i
print(list.length(out))
print(out[0])
print(out[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "20\n3\n20\n3\n" {
		t.Fatal(out.String())
	}
}

func TestCollectForArrayAndMapBindings(t *testing.T) {
	source := `let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = collect
    for c, v in grid
        if v > 0
            c[0] * 10 + c[1]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = collect
    for k, v in m
        int.to-string(k) + ":" + v
print(labels[0])
print(labels[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n10\n2:b\n1:a\n" {
		t.Fatal(out.String())
	}
}

func TestCollectGuardsActiveTraversalAndReleasesOnPropagation(t *testing.T) {
	guard := `let xs = [1, 2]
let out = collect
    for x in xs
        list.append(xs, 9)
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
	propagate := `word parse-all(raw: List<String>)
    collect
        for s in raw
            text.to-int(s) try
let xs = ["1", "x"]
let failed = parse-all(xs)
let kept = failed catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(kept))
list.append(xs, "2")
print(list.length(xs))
`
	var out bytes.Buffer
	if err := Run("test.zhex", propagate, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "text-to-int\n0\n3\n" {
		t.Fatal(out.String())
	}
}

func TestCollectLimitDiscardsBuilderAndKeepsEarlierEffects(t *testing.T) {
	source := `let big: List<Int> = list.new()
for n in range(0, 600000)
    list.append(big, n)
print("before")
let out = collect
    ...big
    ...big
print("after")
`
	var out bytes.Buffer
	err := Run("test.zhex", source, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "collect exceeds element limit") {
		t.Fatalf("wanted collect collection-limit, got %v", err)
	}
	if out.String() != "before\n" {
		t.Fatalf("earlier effects/output wrong: %q", out.String())
	}
}
```

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/lang -run TestCollectBuildsFreshListFromEntriesAndSplices\|TestCollectIfElifElseAndForEntriesRunInOrder\|TestCollectForArrayAndMapBindings\|TestCollectGuardsActiveTraversalAndReleasesOnPropagation\|TestCollectLimitDiscardsBuilderAndKeepsEarlierEffects -v`

Expected: FAIL — evaluator hits `unsupported expression "collect"`.

**Step 3: Implement evaluation**

In `internal/lang/eval.go` add to the `expression` switch:

```go
case "collect":
	return r.evalCollect(x, env)
```

Add:

```go
func collectLimitError(pos position) error {
	return errorAt(pos, CodeCollectionLimit, "collect exceeds element limit")
}

func (r *runtime) evalCollect(x *expression, env frame) (value, error) {
	items := make([]value, 0)
	if err := r.evalCollectEntries(x.entries, env, &items); err != nil {
		return value{}, err
	}
	if r.prof != nil {
		r.prof.alloc(1, int64(len(items))*16)
	}
	return value{list: &listValue{items: items}}, nil
}

func (r *runtime) evalCollectEntries(entries []*collectEntry, env frame, items *[]value) error {
	for _, e := range entries {
		switch e.kind {
		case "expression":
			v, err := r.expression(e.expr, env)
			if err != nil {
				return err
			}
			if len(*items) >= maxCollectionElements {
				return collectLimitError(e.expr.pos)
			}
			*items = append(*items, v)
		case "splice":
			src, err := r.expression(e.expr, env)
			if err != nil {
				return err
			}
			if len(src.list.items) > maxCollectionElements-len(*items) {
				return collectLimitError(e.expr.pos)
			}
			*items = append(*items, src.list.items...)
		case "if":
			cond, err := r.expression(e.expr, env)
			if err != nil {
				return err
			}
			branch := e.body
			if !cond.boolean {
				branch = e.otherwise
			}
			if err := r.evalCollectEntries(branch, env, items); err != nil {
				return err
			}
		case "for":
			if err := r.evalCollectFor(e, env, items); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *runtime) evalCollectFor(e *collectEntry, env frame, items *[]value) error {
	v, err := r.expression(e.expr, env)
	if err != nil {
		return err
	}
	if v.mapping != nil {
		m := v.mapping
		m.active++
		defer func() { m.active-- }()
		for _, entry := range m.entries {
			first := entry.value
			if e.secondBinding != nil {
				first = m.keyValue(entry.key)
				env[e.secondBinding] = entry.value
				r.traceBinding(e.pos, e.secondBinding, entry.value)
			}
			env[e.binding] = first
			r.traceBinding(e.pos, e.binding, first)
			if err := r.evalCollectEntries(e.body, env, items); err != nil {
				return err
			}
		}
		return nil
	}
	var sourceItems []value
	if v.list != nil {
		v.list.active++
		defer func() { v.list.active-- }()
		sourceItems = v.list.items
	} else if v.array != nil {
		v.array.active++
		defer func() { v.array.active-- }()
		sourceItems = v.array.items
	} else {
		return errorAt(e.pos, CodeUnsupportedCode, "collect for requires a List, Array, or Map")
	}
	for index, item := range sourceItems {
		first := item
		if e.secondBinding != nil {
			if v.list != nil {
				first = value{number: zhexrt.I64(int64(index))}
			} else {
				coords := make([]value, len(v.array.shape))
				n := int64(index)
				for i := len(v.array.shape) - 1; i >= 0; i-- {
					coords[i] = value{number: zhexrt.I64(n % v.array.shape[i])}
					n /= v.array.shape[i]
				}
				first = value{list: &listValue{items: coords}}
			}
			env[e.secondBinding] = item
			r.traceBinding(e.pos, e.secondBinding, item)
		}
		env[e.binding] = first
		r.traceBinding(e.pos, e.binding, first)
		if err := r.evalCollectEntries(e.body, env, items); err != nil {
			return err
		}
	}
	return nil
}
```

Add a trace pin in `internal/lang/trace_test.go` (or
`collect_eval_test.go`) asserting a traced collect with a `for` entry emits
the existing `binding` events for the loop binding and no new event kind:
run with `RunOptions{Trace: ...}` (follow the existing trace test helpers) and
assert every JSONL event name is one of `word-call`, `binding`, `flow-step`,
`with-step`, `word-return`.

**Step 4: Run the tests to verify they pass**

Run: `go test ./internal/lang -run 'TestCollect|TestTrace' -v`

Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/eval.go internal/lang/collect_eval_test.go internal/lang/trace_test.go
git commit -m "feat(lang): evaluate collect blocks with limit and guard rules"
```

---

### Task 5: Native Go runtime and emitter

**Files:**
- Modify: `internal/zhexrt/coll.go` (add `CollectAppend`, `CollectAppendAll`)
- Create: `internal/zhexrt/collect_test.go`
- Modify: `internal/lang/native.go` (`walkExpression`, `expr` case `"collect"`, `collectExpr`, `collectEntries`, collect loop emission reusing loop guard/binding logic)
- Create: `internal/native/collect_test.go`

**Step 1: Write the failing native and runtime tests**

Create `internal/native/collect_test.go` using the existing `diffCase` helper:

```go
package native

import "testing"

func TestNativeCollectPhaseB(t *testing.T) {
	diffCase(t, "collect-entries", `let left = [1, 2]
let merged = collect
    0
    ...left
    if true
        3
    else
        4
    for i, n in left
        n + i
print(list.length(merged))
print(merged[0])
print(merged[2])
print(merged[4])
`, "")
	diffCase(t, "collect-map", `let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = collect
    for k, v in m
        int.to-string(k) + ":" + v
print(labels[0])
print(labels[1])
`, "")
	diffCase(t, "collect-guard", `let xs = [1, 2]
let out = collect
    for x in xs
        list.append(xs, 9)
`, "")
	diffCase(t, "collect-try", `word parse-all(raw: List<String>)
    collect
        for s in raw
            text.to-int(s) try
let xs = ["1", "2"]
let nums = parse-all(xs) try
print(list.length(nums))
let failed = parse-all(["1", "x"])
let fallback = failed catch problem
    print(error.code(problem))
    let empty: List<Int> = list.new()
    empty
print(list.length(fallback))
`, "")
}

func TestNativeCollectLimitMatchesInterpreter(t *testing.T) {
	diffCase(t, "collect-limit", `let big: List<Int> = list.new()
for n in range(0, 500001)
    list.append(big, n)
print("before")
let out = collect
    ...big
    ...big
print("after")
`, "")
}
```

Create `internal/zhexrt/collect_test.go`:

```go
package zhexrt

import "testing"

func TestCollectAppendLimitPanics(t *testing.T) {
	full := &List[Int]{Items: make([]Int, MaxElements)}
	defer func() {
		r := recover()
		e, ok := r.(*Error)
		if !ok || e.Code != "collection-limit" || e.Message != "collect exceeds element limit" {
			t.Fatalf("want collect collection-limit panic, got %v", r)
		}
	}()
	CollectAppend(At("test.zhex", 1, 1), full, I64(1))
}

func TestCollectAppendAllPrechecksBeforeAppend(t *testing.T) {
	dst := &List[Int]{Items: make([]Int, MaxElements-1)}
	src := &List[Int]{Items: []Int{I64(1), I64(2)}}
	defer func() {
		r := recover()
		e, ok := r.(*Error)
		if !ok || e.Code != "collection-limit" || len(dst.Items) != MaxElements-1 {
			t.Fatalf("want prechecked limit with unchanged builder, got %v (len %d)", r, len(dst.Items))
		}
	}()
	CollectAppendAll(At("test.zhex", 1, 1), dst, src)
}
```

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/zhexrt -run TestCollect -v`

Expected: FAIL — `CollectAppend` / `CollectAppendAll` undefined.

Run: `go test ./internal/native -run 'TestNativeCollect' -v`

Expected: FAIL — native emission hits `nativeFence(x.pos, "collect expressions")`
or `not-available-in-build`.

**Step 3: Add the zhexrt helpers**

Append to `internal/zhexrt/coll.go`:

```go
// CollectAppend appends one collected element after the element-limit check;
// the builder is discarded by the caller on failure.
func CollectAppend[T any](pos Pos, l *List[T], item T) *List[T] {
	if len(l.Items) >= MaxElements {
		panic(&Error{Pos: pos, Code: "collection-limit", Message: "collect exceeds element limit"})
	}
	l.Items = append(l.Items, item)
	return l
}

// CollectAppendAll appends every element of src in order after a precheck;
// the builder is discarded by the caller on failure.
func CollectAppendAll[T any](pos Pos, l *List[T], src *List[T]) *List[T] {
	if len(src.Items) > MaxElements-len(l.Items) {
		panic(&Error{Pos: pos, Code: "collection-limit", Message: "collect exceeds element limit"})
	}
	l.Items = append(l.Items, src.Items...)
	return l
}
```

**Step 4: Implement the native emitter**

In `internal/lang/native.go`:

- `walkExpression`: after walking the existing children, if
  `x.kind == "collect"`, walk each entry (`expr`, `body`, `otherwise`; add
  loop binding types with `e.addType` for safety) so referenced words/records
  are collected and `collectRefs` marks used loop bindings.
- In `expr` switch add `case "collect": return e.collectExpr(x)`.
- Add `collectExpr` modeled on `flowExpr` (save/restore `e.b`, `e.fn.pre` so
  the emitted Go statements become preamble and the expression returns a
  temporary):

```go
func (e *nativeEmitter) collectExpr(x *expression) string {
	_, inner, _ := collectionInner(x.typ)
	elemType := e.goType(x.pos, inner)
	out := e.temp()
	savedB, savedPre := e.b, e.fn.pre
	e.b, e.fn.pre = strings.Builder{}, &strings.Builder{}
	e.linef("%s := &zhexrt.List[%s]{}", out, elemType)
	e.collectEntries(x.entries, out, inner)
	body := e.b.String() + e.fn.pre.String()
	e.b, e.fn.pre = savedB, savedPre
	e.fn.pre.WriteString(body)
	return out
}
```

`collectEntries(entries []*collectEntry, out string, inner valueType)` emits:

- `expression`: `v := e.expr(e.expr)`; `e.flushPre()`;
  `e.linef("%s = zhexrt.CollectAppend(%s, %s, %s)", out, e.posVar(e.expr.pos), out, v)`.
- `splice`: `src := e.expr(e.expr)`; `e.flushPre()`;
  `e.linef("%s = zhexrt.CollectAppendAll(%s, %s, %s)", out, e.posVar(e.expr.pos), out, src)`.
- `if`: `cond := e.expr(e.expr)`; `e.flushPre()`;
  `e.linef("if %s {", cond)`; `e.depth++`; recurse body; `e.depth--`;
  if `otherwise` nonempty emit `} else {` recurse; `}`.
- `for`: emit the collection loop with the same List/Array/Map binding,
  coordinate-list, and `Active++`/cleanup (`e.pushCleanup(...)`,
  `e.popCleanup()`) patterns as `emitForCollection`, but replace
  `e.statements(s.body, "")` with `e.collectEntries(e.body, out, inner)`.
  Use the source collection's element type for iteration/read and the
  collect's `inner` for `CollectAppend`; skip declaring unused loop bindings
  exactly as `emitForCollection` does via `e.fn.refs`. Early returns from
  `try` inside an entry already flow through `e.failReturn`, which drains
  `e.fn.cleanups`, releasing the loop guard.

**Step 5: Run the tests to verify they pass**

Run: `go test ./internal/zhexrt -run TestCollect -v`

Run: `go test ./internal/native -run 'TestNativeCollect' -v`

Expected: PASS.

**Step 6: Commit**

```bash
git add internal/zhexrt/coll.go internal/zhexrt/collect_test.go internal/lang/native.go internal/native/collect_test.go
git commit -m "feat(native): compile collect blocks with limit and guard parity"
```

---

### Task 6: WebAssembly prelude and emitter

**Files:**
- Create: `internal/lang/watprelude_m6.go` (`watPreludeM6`, splice helpers per spec)
- Modify: `internal/lang/watprelude_m2.go` (append `watPreludeM6` after `watPreludeM5`)
- Modify: `internal/lang/watnames.go` (`watListSplice(s watSpec) string`)
- Modify: `internal/lang/wat.go` (`walkExpr`, `expr` case `"collect"`, `collectExpr`, `collectEntries`, refactor `forCollection`/`forMap` to share a body-callback loop helper)
- Modify: `internal/lang/wat_test.go`, `internal/lang/watprelude_m2_test.go` (pinned splice helper names)
- Create: `internal/lang/watprelude_m6_test.go` (optional direct prelude behavior test; follow the M4 Node harness pattern)
- Create: `internal/wasm/testdata/collect.zhex`, `internal/wasm/testdata/collect-limit.zhex`
- Modify: `internal/wasm/compile_test.go` (add `"collect"`, `"collect-limit"` to `TestDifferential` list)

**Step 1: Write the failing tests**

Add to `internal/lang/wat_test.go`:

```go
func TestWatCollectEmitsListOps(t *testing.T) {
	wat := watOf(t, `
let left = [1, 2]
let out = collect
    0
    ...left
    if true
        3
    else
        4
    for i, n in left
        n + i
print(list.length(out))
`)
	for _, want := range []string{
		"call $zhex_list_new_i64",
		"call $zhex_list_append_i64",
		"call $zhex_list_splice_i64",
	} {
		if !strings.Contains(wat, want) {
			t.Errorf("missing %q", want)
		}
	}
}
```

In `internal/lang/watprelude_m2_test.go` add the splice helper names to the
pinned-names loop:

```go
pinned = append(pinned, "(func "+watListSplice(p)+" ")
```

Create `internal/wasm/testdata/collect.zhex`:

```zhex
let left = [1, 2]
let right = [3]
let merged = collect
    0
    ...left
    ...right
    if true
        4
    else
        5
print(list.length(merged))
print(merged[0])
print(merged[2])
print(merged[4])
let words = collect
    for s in ["b", "a"]
        text.upper(s)
print(words[0])
print(words[1])
let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = collect
    for c, v in grid
        if v > 0
            c[0] * 10 + c[1]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = collect
    for k, v in m
        int.to-string(k) + ":" + v
print(labels[0])
print(labels[1])
let empty: List<Int> = collect
print(list.length(empty))
```

Create `internal/wasm/testdata/collect-limit.zhex`:

```zhex
let big: List<Int> = list.new()
for n in range(0, 500001)
    list.append(big, n)
print("before")
let out = collect
    ...big
    ...big
print("after")
```

Add both names to the `TestDifferential` fixture list in
`internal/wasm/compile_test.go`.

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/lang -run TestWatCollectEmitsListOps -v`

Expected: FAIL — WAT emitter hits `watFence(x.pos, "collect")` and the splice
helper name is absent.

Run: `go test ./internal/wasm -run TestDifferential/collect -v`

Expected: FAIL — compile fence `not-available-in-build`.

**Step 3: Add the prelude splice helpers**

In `internal/lang/watnames.go` add:

```go
func watListSplice(s watSpec) string { return "$zhex_list_splice_" + string(s) }
```

Create `internal/lang/watprelude_m6.go` with a `buildWatPreludeM6()` builder
following `watprelude_m5.go`'s pattern; emit one helper per spec
(`i64`, `i32`, `ref`) with this body template (substitute list/array names,
element type, and append helper):

```wat
(func $zhex_list_splice_i64 (param $dst (ref $zhex_list_i64)) (param $src (ref $zhex_list_i64)) (result (ref $zhex_list_i64))
  (local $n i32)
  (local $i i32)
  (if (i32.gt_u (struct.get $zhex_list_i64 $len (local.get $src))
                (i32.sub (i32.const 1000000) (struct.get $zhex_list_i64 $len (local.get $dst))))
    (then (call $zhex_fail (i32.const 8))))
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $src)))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $dst (call $zhex_list_append_i64 (local.get $dst)
        (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $src)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.get $dst))
```

The precheck runs before any append; `$zhex_fail 8` is the existing
`collection-limit` code. Single expression entries use the existing
`$zhex_list_append_<spec>` helper, which already checks the million-element
limit before appending. Append `watPreludeM6` after `watPreludeM5` in
`watprelude_m2.go`'s `watPreludeM2` concatenation so every emitter and
prelude test includes it.

If adding `watprelude_m6_test.go`, mirror `watprelude_m4_test.go`: assemble
the production prelude shape, export the three splice helpers with plain
numeric signatures, and drive order/source-unchanged/limit cases under Node.
The differential fixtures remain the required behavioral gate.

**Step 4: Implement the WAT emitter**

In `internal/lang/wat.go`:

- `walkExpr`: if `x.kind == "collect"`, walk each entry (`expr`, `body`,
  `otherwise`), adding referenced words/records/types, just like native.
- `expr` switch add `case "collect": e.collectExpr(x)`.
- Add `collectExpr`:

```go
func (e *watEmitter) collectExpr(x *expression) {
	_, inner, _ := collectionInner(x.typ)
	spec := watSpecOf(inner)
	k := e.nextID()
	b := e.temp("collect"+k, nullableRef("(ref "+watListType(spec)+")"))
	e.line("call " + watListNew(spec))
	e.line("local.set " + b)
	e.collectEntries(x.entries, b, inner)
	e.line("local.get " + b)
	e.line("ref.as_non_null")
}
```

- `collectEntries(entries []*collectEntry, b string, inner valueType)`:
  - `expression`: `local.get b; ref.as_non_null`; `e.expr(entry.expr)`;
    if `isUnitValue(inner)` push `ref.null eq`; `call watListAppend(spec)`;
    `local.set b`.
  - `splice`: `local.get b; ref.as_non_null`; `e.expr(entry.expr)`;
    `call watListSplice(spec)`; `local.set b`.
  - `if`: `e.expr(entry.expr)`; `if`; indent; recurse body; `else` when
    `otherwise` nonempty; recurse; `end`.
  - `for`: call a shared collection-loop emitter. Refactor the existing
    `forCollection`/`forMap` bodies in `wat.go` into a helper that accepts
    the source expression, loop binding metadata, and a `func()` body emitter;
    statements pass `func(){ for _, st := range s.body { e.statementNeutral(st) } }`
    and collect entries pass `func(){ e.collectEntries(entry.body, b, inner) }`.
    Keep the existing snapshot/guard (`bumpActive +1`, append to
    `e.cleanups`, pop and `bumpActive -1`) and array coordinate-list logic.
    Use the source collection's element spec for reading elements, and the
    collect `inner` spec for appending to `b`.

**Step 5: Run the tests to verify they pass**

Run: `go test ./internal/lang -run 'TestWatCollectEmitsListOps|TestWatPreludeM2PinnedNames' -v`

Run: `go test ./internal/wasm -run 'TestDifferential/collect' -v`

Expected: PASS. If Node or wasm-tools is absent locally, note the skip; the
full gate in Task 11 requires them.

**Step 6: Commit**

```bash
git add internal/lang/watprelude_m6.go internal/lang/watprelude_m2.go internal/lang/watnames.go internal/lang/wat.go internal/lang/wat_test.go internal/lang/watprelude_m2_test.go internal/lang/watprelude_m6_test.go internal/wasm/testdata/collect.zhex internal/wasm/testdata/collect-limit.zhex internal/wasm/compile_test.go
git commit -m "feat(wasm): compile collect blocks with prelude splice helpers"
```

---

### Task 7: REPL drivers, browser engine probes, and playground blank-line submission

**Files:**
- Modify: `cmd/zhex/main.go` (blank-line submission appends a trailing newline
  for pending entries)
- Modify: `site/src/pages/playground.astro` (blank-line submission passes
  `before + "\n"` for pending entries)
- Modify: `cmd/zhex/block_rhs_test.go`, `cmd/zhex/block_rhs_pty_linux_test.go`
- Modify: `cmd/zhex/engine/engine_node_test.go` (add collect probe sources and
  a session/blank-submission check)
- Test: `cmd/zhex/block_rhs_test.go` (piped REPL script), PTY test

**Step 1: Write the failing tests**

In `cmd/zhex/block_rhs_test.go` add:

```go
func TestReplCollectEmptySubmission(t *testing.T) {
	source := "let xs: List<Int> = collect\n\nprint(list.length(xs))\n" +
		"let nums = collect\n    1\n    ...([2, 3])\n\nprint(list.length(nums))\n"
	var out, diagnostics bytes.Buffer
	if status := run([]string{"repl"}, strings.NewReader(source), &out, &diagnostics); status != 0 ||
		diagnostics.Len() != 0 || !strings.Contains(out.String(), "0\n") ||
		!strings.Contains(out.String(), "3\n") {
		t.Fatalf("exit %d stdout %q stderr %q", status, out.String(), diagnostics.String())
	}
}
```

In `cmd/zhex/block_rhs_pty_linux_test.go` add a PTY test that types
`let xs: List<Int> = collect\r`, expects `....> `, presses `\r` to submit the
empty block, then evaluates `list.length(xs)` and checks `0`.

In `cmd/zhex/engine/engine_node_test.go` add to `TestEngineProbes`'s
`sources`:

```go
"let xs: List<Int> = collect\n",
"let xs: List<Int> = collect\n\n",
"let xs = collect\n    1\n",
```

Expected probes mirror `lang.IsIncomplete`/`Compile` for those sources.

**Step 2: Run the tests to verify they fail**

Run: `go test ./cmd/zhex -run 'TestReplCollectEmptySubmission' -v`

Expected: FAIL — the empty collect entry is held incomplete and submitted
without a trailing blank line, so `Compile("repl", "let xs: List<Int> = collect\n")`
stays incomplete instead of compiling the empty block.

Run: `go test ./cmd/zhex/engine -run TestEngineProbes -v`

Expected: FAIL until the probe sources and parser behavior agree; check the
new probe rows after implementing the driver changes.

**Step 3: Implement the driver changes**

- In `cmd/zhex/main.go` `repl`, when a pending entry receives a blank line and
  is submitted (the `pending` + blank-line path), append `"\n"` to `buffer`
  before calling `enter()` so the submitted source ends with `"\n\n"` and the
  parser reads an empty collect block. Do not add it for non-blank lines or
  when an open delimiter is pending. Keep the existing behavior for `if`,
  `match`, and `flow` entries (the extra blank line is ignored by the lexer).
- In `site/src/pages/playground.astro` `submitLine`, in the final blank-line
  submission branch, call `fireEntry(before + "\n")` instead of
  `fireEntry(before)`. This matches the CLI: the blank line terminates an
  empty `collect` header.
- No change is needed in `cmd/zhex/engine/engine.go`; `isIncomplete` already
  calls `Compile("repl", source)` and inherits the parser rule.

**Step 4: Run the tests to verify they pass**

Run: `go test ./cmd/zhex -run 'TestReplCollectEmptySubmission|TestReplBlockValues' -v`

Run: `go test ./cmd/zhex -run TestInteractiveRepl -v` (Linux PTY tests)

Run: `go test ./cmd/zhex/engine -run TestEngineProbes -v`

Expected: PASS (engine test skips only if its build prerequisites are absent).

**Step 5: Commit**

```bash
git add cmd/zhex/main.go cmd/zhex/block_rhs_test.go cmd/zhex/block_rhs_pty_linux_test.go cmd/zhex/engine/engine_node_test.go site/src/pages/playground.astro
git commit -m "fix(repl): submit empty collect blocks on a blank line"
```

---

### Task 8: Editor surfaces — tree-sitter, Zed pin, Vim, VS Code, auto-indent

**Files:**
- Modify: `editors/tree-sitter-zhex/grammar.js`
- Regenerate: `editors/tree-sitter-zhex/src/` (commit generated files)
- Modify: `editors/tree-sitter-zhex/test/corpus/syntax.txt`
- Modify: `editors/tree-sitter-zhex/queries/highlights.scm` and
  `editors/zed/languages/zhex/highlights.scm` (byte-identical)
- Modify: `editors/vim/syntax/zhex.vim`
- Modify: `editors/vscode/syntaxes/zhex.tmLanguage.json`
- Modify: `editors/vscode/language-configuration.json` and
  `editors/zed/languages/zhex/config.toml` (byte-identical patterns)
- Modify: `internal/lang/editors_sync_test.go` (add collect indent cases)
- Modify: `editors/zed/extension.toml` (revision pin, in a follow-up commit)

**Step 1: Write/update editor expectations first**

Add to `editors/tree-sitter-zhex/test/corpus/syntax.txt` a case for:

```zhex
let xs = collect
    0
    ...left
    if flag
        1
    else
        2
    for n in nums
        n * 2
```

Add `collect` header and `let xs = collect` cases to `indentRuleCases` in
`internal/lang/editors_sync_test.go` (the existing table checks both VS Code
and Zed patterns; a collect header must match `increaseIndentPattern`).

Update the highlight queries (both copies identically): add `"collect"` to
the keyword list and `"..."` to the operator list. Add `collect` to Vim's
`zhexKeyword` line and to the VS Code keyword-control regex; add `...` to
the operator regex in Vim/VS Code. Add `collect` to the block-header
alternation in both indent patterns:

```text
(?:word|if|elif|else|match|case|while|with|for|flow|collect)
```

**Step 2: Run the drift/syntax tests to verify they fail**

Run: `go test ./internal/lang -run 'TestVimBuiltinsMatchHostWords|TestVSCodeBuiltinsMatchHostWords|TestHighlightQueriesBuiltinLiteralsAreHostWords|TestIndentationRulesMirrorZedAndVSCode' -v`

Expected: FAIL — the indent patterns do not match a `collect` header and the
tree-sitter/editor keyword surfaces lack `collect`.

**Step 3: Update the tree-sitter grammar**

In `editors/tree-sitter-zhex/grammar.js`:

- Add `collect` as a keyword expression/header: add a `collect_expression`
  rule (e.g. `collect_expression: _ => 'collect'` or `seq('collect')`) to
  `_expression` and to the binding/assignment value choices, and add a
  `splice_expression` rule:
  `splice_expression: $ => prec(9, seq('...', $._expression))` in
  `_expression` (the grammar is a flat line-oriented highlight grammar; the
  interpreter owns indentation validation, so collect entries remain ordinary
  lines/statements in the tree).
- Run from `editors/tree-sitter-zhex`:

```bash
tree-sitter generate --abi 14
tree-sitter test
```

Expected: generated `src/` updates and the corpus passes. Commit the
generated `src/` files with the grammar. Keep the two highlight query files
byte-identical.

**Step 4: Update Vim, VS Code, Zed auto-indent**

- `editors/vim/syntax/zhex.vim`: add `collect` to the `syntax keyword
  zhexKeyword` list; add `\.\.\.` to `zhexOperator`.
- `editors/vscode/syntaxes/zhex.tmLanguage.json`: add `collect` to the
  keyword-control regex; add `\.\.\.` to the operator regex.
- `editors/vscode/language-configuration.json` and
  `editors/zed/languages/zhex/config.toml`: add `collect` to the header
  alternation in both increase-indent patterns; keep the two files
  byte-identical (the Go editor-sync test pins them).

**Step 5: Run the editor sync tests**

Run: `go test ./internal/lang -run 'TestVimBuiltinsMatchHostWords|TestVSCodeBuiltinsMatchHostWords|TestHighlightQueriesBuiltinLiteralsAreHostWords|TestIndentationRulesMirrorZedAndVSCode' -v`

Expected: PASS.

**Step 6: Commit the grammar/editor changes, then move the Zed pin**

```bash
git add editors/tree-sitter-zhex editors/vim/syntax/zhex.vim editors/vscode/syntaxes/zhex.tmLanguage.json editors/vscode/language-configuration.json editors/zed/languages/zhex/config.toml editors/zed/languages/zhex/highlights.scm internal/lang/editors_sync_test.go
git commit -m "feat(editors): support collect and ... in editor surfaces"
```

Capture the commit hash:

```bash
git rev-parse HEAD
```

Update `editors/zed/extension.toml`'s `rev = "..."` to that hash, run
`just zed-prepare`, and commit:

```bash
git add editors/zed/extension.toml
git commit -m "chore(editors): pin Zed grammar to collect support"
```

Run: `go test ./internal/lang -run TestZedGrammarPinContainsTheGrammar -v`

Expected: PASS (skips only in a shallow clone without the pinned commit).

---

### Task 9: Example corpus, pins, and wasm/native corpus tables

**Files:**
- Modify: `examples/collections.zhex`
- Modify: `internal/lang/examples_test.go` (`collections` want string)
- Modify: `tools/site-data/main_test.go` (`collections` want string)
- Modify: `docs/syntax-examples.md` (collections row/paragraph)
- Verify/update: `internal/wasm/corpus_test.go`, `internal/native/corpus_test.go`,
  `cmd/zhex/engine/engine_node_test.go` if the first fence or outputs change
- Possibly modify: `internal/lang/collect_eval_test.go` (if example output
  cases overlap; do not duplicate)

**Step 1: Extend `examples/collections.zhex` deterministically**

Add a collect section after the Phase A list demonstrations and before the
array section:

```zhex
let evens = collect
    for n in [1, 2, 3, 4, 5, 6]
        if n % 2 == 0
            n * 10
print(list.length(evens))
print(evens[0])
print(evens[2])

let merged-collect = collect
    0
    ...evens
    ...([100])
print(list.length(merged-collect))
print(merged-collect[1])
print(merged-collect[4])

let chosen = collect
    if true
        "yes"
    elif false
        "maybe"
    else
        "no"
print(chosen[0])

let empty-collect: List<Int> = collect
print(list.length(empty-collect))

let labels = collect
    for k, v in {2: "b", 1: "a"}
        int.to-string(k) + ":" + v
print(labels[0])
print(labels[1])
```

Use the exact output from:

Run: `go run ./cmd/zhex run examples/collections.zhex`

Copy that output into the `collections` `want` string in
`internal/lang/examples_test.go` and `tools/site-data/main_test.go`. Update
the `docs/syntax-examples.md` collections row/paragraph to describe the
collect demonstration.

**Step 2: Run the example and corpus pins**

Run: `go test ./internal/lang -run TestExamples -v`

Run: `go test ./tools/site-data -run TestExampleSpecs -v`

Run: `go test ./internal/wasm -run TestCorpusGate -v`

Run: `go test ./internal/native -run TestCorpusGate -v`

Run: `go test ./cmd/zhex/engine -run 'TestEngineCorpus|TestEngineProbes' -v`

Expected: PASS. `collections.zhex` remains out-of-subset in wasm with the
same first fence unless the new lines change the first fence; if they do,
update its blocker list to name the actual first fence. Native stays
in-subset. The browser engine runs the updated example byte-identically.

**Step 3: Commit**

```bash
git add examples/collections.zhex internal/lang/examples_test.go tools/site-data/main_test.go docs/syntax-examples.md internal/wasm/corpus_test.go internal/native/corpus_test.go cmd/zhex/engine/engine_node_test.go
git commit -m "docs(examples): demonstrate collect in collections"
```

---

### Task 10: Truth surfaces and documentation sync

**Files:**
- Modify: `AGENTS.md` (block-values bullet; list/loops paragraph; canonical
  patterns if needed)
- Modify: `docs/initial-language.md` (lists and arrays / control-flow /
  block-values paragraphs; grammar notes for collect and `...`)
- Modify: `docs/tests.md` (coverage matrix row for collect, tests list)
- Modify: `docs/editors.md` (collect keyword and auto-indent)
- Modify: `site/src/content/docs/collections.md` (construction section with
  collect syntax/semantics/limits)
- Modify: `site/src/content/docs/control-flow.md` (if relevant for collect
  entries)
- Modify: `site/src/content/docs/iteration.md` (collect `for` entries reuse
  traversal guards)
- Modify: `site/src/content/docs/repl.md` (collect header continuation and
  blank-line empty block)
- Modify: `site/src/content/docs/compiling.md` (collect compiles in wasm and
  native; no new fence)
- Modify: `site/llms.txt` (block-values/collections paragraph)
- Modify: `ROADMAP.md` (Done bullet for Phase B #328, keeping Done/Next/Future
  shape)
- Modify: `docs/standard-library-plan.md` only if a shipped-note sentence is
  appropriate; **do not** change the `hostWords` count (still 160, no new
  words). Note Phase B introduces no host names.
- Run: `go generate ./internal/lang` (drift check; expected no changes)

**Step 1: Write accurate prose matching the tests**

Cover, in the relevant surfaces:

- `collect` is a statement-boundary expression allowed as the whole RHS of
  `let`/`var`/assignment, a word tail, and a REPL entry; not a general nested
  expression or call argument; nested `collect` is rejected in Phase B.
- Entries: expression appends one value; `...expr` splices a `List<T>` once
  in source order; `if`/`elif`/`else` conditionally runs entries; `for`
  traverses List/Array/Map in order (single or dual bindings), never
  `range`/`file.stream`. No statement entries, no `break`/`continue`, no
  Result entries (`unhandled-result`), no `collect` try/catch form.
- Fresh outer list, shared elements, unchanged sources; empty block requires
  an expected `List<T>` (`collect requires an expected List type`); first
  contributing entry fixes `T` otherwise, later entries/splices/if branches
  must match; `if`/`elif`/`else` conditions are `Bool` (`condition-type`).
- Limits: before append/splice, `collection-limit` (`collect exceeds element
  limit`) discards the hidden builder; earlier effects remain. Traversal
  guards hold during `for` entries and release on every exit; mutating an
  active source fails `collection-iterating` before change.
- Formatter canonicalizes `...expr` (no space after ellipsis); REPL treats a
  collect header as incomplete until its body or blank-line submission; empty
  block submission works in the CLI and playground.
- All three backends carry every collect form; no new WebAssembly fence.
- Editors recognize `collect` and `...` and auto-indent `collect` headers.

**Step 2: Verify docs and generated surfaces**

Run: `go test ./internal/lang -run 'TestSkillMarkdownStaysGeneratedFromTheCatalog|TestLLMSErrorCodesSectionStaysGeneratedFromTheCatalog' -v`

Run: `just build-site` (with the node PATH if needed)

Expected: PASS. `go generate ./internal/lang` leaves no diff.

**Step 3: Commit**

```bash
git add AGENTS.md docs/initial-language.md docs/tests.md docs/editors.md docs/standard-library-plan.md site/src/content/docs/collections.md site/src/content/docs/control-flow.md site/src/content/docs/iteration.md site/src/content/docs/repl.md site/src/content/docs/compiling.md site/llms.txt ROADMAP.md
git commit -m "docs: document the collect construction block across truth surfaces"
```

---

### Task 11: Final verification gates

**Step 1: Format and vet**

Run: `gofmt -w internal/lang/*.go internal/zhexrt/*.go internal/native/*.go internal/wasm/*.go cmd/zhex/*.go`

Run: `go vet ./...`

Expected: clean.

**Step 2: Run focused and full suites**

Run: `go test ./internal/lang ./internal/zhexrt ./internal/native ./internal/wasm ./cmd/zhex/... ./tools/site-data`

Expected: PASS.

Run: `just corpus`

Expected: PASS (documented blockers only; `collections.zhex` stays
out-of-subset with its existing first fence unless Task 9 updated it).

Run: `just test` (with
`PATH=/home/zhex/.local/share/mise/installs/node/24.20.0/bin:$PATH` if `npm`
is not on PATH)

Expected: PASS — doctests, AoC suites, `go test ./...`, and the site build.

Run: `just laws` if Lean 4.36.0 is installed; at minimum run
`go test ./internal/lang -run TestLawsRejectsCollect -v` (or the exact test
name chosen in Task 3) and `go test ./tools/laws -run TestParseProofAxioms -v`.

**Step 3: Drift and surface checks**

Run: `go generate ./internal/lang`

Run: `git diff --stat`

Expected: no generated diff.

Run: `grep -rn '\bcollect\b' --include='*.zhex' .`

Expected: only comments/doc prose; no Zhex identifier uses.

Run: `go test ./internal/lang -run 'TestVimBuiltinsMatchHostWords|TestVSCodeBuiltinsMatchHostWords|TestHighlightQueriesBuiltinLiteralsAreHostWords|TestIndentationRulesMirrorZedAndVSCode|TestZedGrammarPinContainsTheGrammar|TestGoSourceIsFormatted' -v`

Expected: PASS.

Run: `git status --short`

Expected: clean (or commit any gofmt drift with a `chore:` commit).

**Step 4: Final commit if formatting changed**

```bash
git add -A
git commit -m "chore: gofmt Phase B collect changes"
```

Do not push. Report the commit range, focused/full test results, the
WebAssembly/no-new-fence confirmation, and the REPL blank-line submission
behavior in the ship note.

---

## YAGNI cuts (explicitly out of Phase B)

- No statement entries (`let`/`var`/assignment/`while`/`return`) in collect.
- No `break`/`continue` (the language has none).
- No checked `collect try`/`collect catch` form; collect is plain.
- No nested `collect` inside an entry (parser rejects with `argument-type`).
- No arbitrary iterables; collect `for` accepts `List`, `Array`, `Map` only,
  not `range` or `file.stream`.
- No `yield` keyword, no destructuring beyond existing loop bindings, no
  `collect` in call arguments, operators, conditions, literals, indexes, or
  `return` expressions.
- No new diagnostic codes, host words, or callback forms.
- No new WebAssembly fence; all collect forms compile in native and wasm.

## Risks and decisions

| Risk / decision | Stance |
| --- | --- |
| `collect` becomes a reserved keyword and could collide with existing Zhex identifiers | Sweep completed: no `.zhex` binding/word/type/field named `collect` exists; prose comments are unaffected. Add `TestCollectIsAReservedKeyword` and keep the stale-name grep in the final gate. Go helper methods named `collect` are unrelated. |
| `...` token could collide with field-dot syntax | Lex `...` before the `.name` field branch; a single `.` followed by a name stays a field token, and `..`/`....` remain errors. Add lexer/formatter tests. |
| Empty `collect` vs REPL continuation | In files, a collect header with no indented body is the empty block. In `file == "repl"`, a header at EOF without a trailing blank line is incomplete (`expected-indent`); REPL drivers append a trailing newline on blank-line submission so the same header compiles as the empty block. Pin `IsIncomplete`, CLI piped/PTY REPL, and playground behavior. |
| Ambiguous empty collect | With no expected `List<T>` and no contributing entry, report `argument-type` `collect requires an expected List type` at the collect position; inference's `emptyCollects` check prevents an unannotated word from failing first with a generic inference error. Annotated `List<T>` flows into entries and empty blocks. |
| Result entries | Reject any expression/splice entry whose type is `Result<...>` with `unhandled-result` `a Result cannot be an entry in collect`, before type unification; a `try`/`catch` inside an entry producing a plain value is allowed and propagates effects through the existing inference/effect walkers. |
| Limit failure discards builder | Check `len(builder)+count > maxCollectionElements` before append/splice; fail `collection-limit` (`collect exceeds element limit`), keeping earlier effects and exposing no partial list. Native/wasm use the same message and fail-8/precheck; tests cover interpreter, native, and wasm limit paths. |
| Traversal guards in collect `for` entries | Reuse existing collection-loop guard/cleanup logic in interpreter (defers), native (`pushCleanup`/`Active--`), and WAT (`cleanups`/`bumpActive`); try propagation and early returns must drain the guard. Pin active mutation failure and guard release after a propagated failure. |
| Inference ordering and empty collect | Inference runs before checking when annotations are omitted; `emptyCollects` reports the expected-list `argument-type` diagnostic instead of a generic `cannot infer return type`. Annotated contexts flow expected `List<T>` into entry expressions and splices. Parameter inference through collect is covered by tests; `infer_parameters.go` needs no direct edit. |
| `range`/`file.stream` in collect `for` | Parser rejects both with `range-type` and the existing collection-loop message; checker rejects any non-List/Array/Map source with the same message. This keeps collect loops on the existing collection-loop emission/guard paths. |
| WASM Unit-element lists | Follow `listLiteral`'s Unit handling: push `ref.null eq` for Unit elements; keep `watSpecOf` (`ref` for Unit). Add a small test if a Unit-element collect is used; do not invent a new element representation. |
| WASM prelude helper count | One splice helper per spec (`i64`, `i32`, `ref`) appended in `watprelude_m6.go`; no new closure grid rows or fences. Pinned names and differential fixtures cover behavior. |
| Formatter canonical `...` spacing | `...expr` with no space after the ellipsis; formatter validates through `parse`, so malformed entries return diagnostics without modifying source. Existing four-space indentation is preserved by the line-based formatter. |
| Tree-sitter flat grammar | The editor grammar is line-oriented and does not model indentation; add `collect` keyword and `splice_expression` without claiming indentation semantics, update both highlight queries byte-identically, regenerate `src/`, and move the Zed pin in a follow-up commit after capturing the grammar commit hash. |
| Editor auto-indent drift | Add `collect` to both VS Code and Zed increase-indent patterns together; `TestEditorIndentRulesMatch` pins byte-identical patterns and new collect cases. |
| Laws exporter | Collect is outside the Lean subset; walkers traverse entries for call-graph/mutation discovery, and the exporter returns `lawUnsupported` naming `collect` rather than panicking. Pin with a Laws rejection test. |
| Site truth surfaces | Phase B adds no host words (`hostWords` stays 160) and no diagnostic codes; only prose/editor/example surfaces change. Run `go generate ./internal/lang` and the agentdocs drift tests. |
