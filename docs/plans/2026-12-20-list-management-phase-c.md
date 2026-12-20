# List Management Phase C (Comprehension Syntax) Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.
>
> I'm using the writing-plans skill to create this implementation plan. Work
> task-by-task in order on `main`; every commit is focused and conventional
> (`feat:`, `fix:`, `docs:`, `chore:`, `test:`). Do not push. Phase C adds
> comprehension syntax only — no new keywords, no new host words, no new
> diagnostic codes, no new backend fences. The accepted design is
> [2026-12-20-list-management-design.md](2026-12-20-list-management-design.md)
> (§6), and the shipped Phase B reference is
> [2026-12-20-list-management-phase-b.md](2026-12-20-list-management-phase-b.md).

**Goal:** Ship `[expr for x in xs if p]` — with optional multiple `for`/`if`
clauses and an optional `...expr` splice element — as a general list-literal
position expression lowered to the Phase B `collect` AST, across the parser,
checker/inference, interpreter, native target, WebAssembly target, browser
engine, formatter, LSP/completions, editors, examples, and truth surfaces.

**Architecture:** The lexer needs no change: `for` and `if` are already
reserved keywords and `...` is already the Phase B splice token; newlines
inside open `[` delimiters are already soft. The parser recognizes a
comprehension in the existing list-literal branch of `primary()` only when a
`for` clause follows the first element expression (or `...expr`), parses
clauses with the existing collection-loop header rules, and desugars
right-to-left into nested `collectEntry` `for`/`if` nodes on an
`expression{kind: "collect", comprehension: true}`. Every downstream pass
(checker, inference, evaluator, native emitter, WAT emitter, browser engine)
therefore reuses the Phase B `collect` implementation unchanged. The only
production changes outside parser/AST are the source-form flag and the
`inspect.go` completion walker so same-line comprehension bindings complete
inside their element/filter expressions. The token-based formatter preserves
`[...]` source form automatically.

**Tech Stack:** Go 1.26.0, `internal/lang`, `internal/zhexrt`, WAT/WebAssembly
(`wasm-tools`, Node), Astro site build, tree-sitter CLI, Vim/VS Code/Zed
syntax files.

---

## Preconditions

- Repo root: `/home/zhex/Work/Zhex`, branch `main`, clean tree at or after
  `e2ad2ad` (Phase B shipped; Zed pin `97a96e4a` contains collect).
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
- `hostWords` stays 160; no host word is added or changed.
- Comprehension lowers to `collect`, so all existing collect diagnostics keep
  their existing messages (`collect requires an expected List type`, `collect
  entry has type ...`, `collect splice requires ...`, `a Result cannot be an
  entry in collect`, `collect exceeds element limit`). Do not add
  comprehension-specific codes or rename these messages.

---

## Scope, grammar, and decisions

### Syntax (design §6)

```text
comprehension := "[" element clause+ "]"
element       := expression | "..." expression
clause        := "for" loop-bindings "in" expression ("if" expression)*
loop-bindings := NAME ("," NAME)?
```

- Placement: comprehensions live wherever a list literal lives — `primary()` in
  `internal/lang/parser.go`. Unlike `collect` (statement-boundary only), a
  comprehension is a general expression: binding/assignment RHS, word tail,
  `return` expression, call argument, operator operand (subject to normal
  typing), index expression, flow seed/step argument, `collect` entry, and
  nested inside another comprehension or list literal.
- Detection: parse a comprehension only when `for` immediately follows the
  first element expression. `[]` remains the empty list literal needing an
  expected `List<T>`; `[x]` and `[x, y]` remain list literals; `[...xs]` stays
  `expected-expression` (`expected an expression, found "..."`), not a new
  literal form. `for` and `if` are already reserved, so no valid list literal
  changes meaning.
- Clauses: one or more `for` clauses, each optionally followed by zero or more
  `if` filters. Interleaving is allowed and Python-like: `[x for x in xs if p
  for y in ys if q]` means `for x in xs: if p: for y in ys: if q: x`.
  Multiple `if`s after a `for` evaluate in source order and short-circuit at
  the first false. The innermost scope sees all enclosing loop bindings.
- Splice element: `[...expr for ...]` lowers to the innermost collect `splice`
  entry, appending `expr`'s elements in order (one level, shared elements) per
  surviving iteration, exactly like `...expr` in a collect entry.
- Filters are `if` clauses only; there is no `if`/`else` ternary in the
  element, no `else` on a filter.
- Sources: `List`, `Array`, `Map` with the existing single/dual loop bindings
  and map insertion order. `range(...)` and `file.stream(...)` are rejected at
  parse time with `range-type` and `collection loop requires a List, Array, or
  Map`, matching collect `for` entries.
- No new keywords: `for`/`if` are already in `Reserved`; `...` is already a
  lexer token and formatter token. No keyword collision sweep for new words is
  needed; add a parser test that `for`/`if`/`...` retain their existing roles.
- Nesting limit: a comprehension with more than the existing syntax nesting
  budget of clauses is rejected with `nesting-limit` (`syntax nesting limit
  exceeded`) so desugared entry depth cannot exceed the parser's 256 limit.
- Nested comprehensions are allowed as ordinary element/source expressions
  (for example `[[x * 2 for x in row] for row in grid]`), because lowering
  makes the inner comprehension an ordinary collect expression. The keyword
  `collect` remains rejected inside expressions/entries as in Phase B.
- YAGNI cuts: no generator expressions or lazy iterators, no dict/set
  comprehensions, no `while` clauses, no assignment expressions (`:=`), no
  async/await, no `if`/`else` ternary, no statement entries or `let` inside a
  comprehension, no `break`/`continue`, no arbitrary iterables beyond
  List/Array/Map, no comprehension-specific empty form, no new host words,
  diagnostic codes, callback machinery, or WebAssembly fence.

### Lowering and semantics

`[E for x in X if P for y in Y if Q]` parses to a single `expression` node with
`kind == "collect"`, `comprehension == true`, `pos` at `[`, `end` after `]`,
and this entry tree:

```text
for x in X
  if P
    for y in Y
      if Q
        E
```

Splice element `[...S for x in X if P]` lowers to the same tree with a
`kind == "splice"` leaf instead of `kind == "expression"`.

- Evaluation order: source expressions evaluate once left to right as entered;
  outer loop binding is visible to inner sources, filters, and the element;
  filters evaluate once per combination and stop the current combination at
  the first false; element evaluates once per surviving combination.
- Result: one fresh outer `List<T>` built by the hidden collect builder, with
  shared elements and unchanged sources. A limit failure fails
  `collection-limit` with `collect exceeds element limit`, discards the hidden
  builder, and keeps earlier effects. Traversal guards match collect `for`
  entries (`collection-iterating` before mutation, released on every exit,
  including `try` propagation).
- Typing/inference: expected `List<T>` flows from context into the element and
  splice; otherwise the first contributing element/splice fixes `T`; later
  mismatches report `argument-type`. Filters require `Bool` (`condition-type`);
  sources require List/Array/Map (`range-type`); a bare `Result` element or
  splice reports `unhandled-result` (`a Result cannot be an entry in collect`);
  `try`/`catch` inside element/filter/source producing a plain value is
  allowed and propagates effects. The comprehension is a plain `List<T>`, not
  a Result; `try`/`catch` directly on it fails `try-input`.
- Formatter: the existing token scanner formats canonical spacing inside the
  brackets (`[x * 2 for x in xs if x > 0]`, `[...row for row in rows]`), keeps
  comprehension source form (never rewrites to `collect`), and preserves
  multiline line breaks/indentation inside the open `[` delimiter.
- LSP/completions: keywords already include `for`/`if`; no keyword list change.
  Hover/definition work through the desugared collect entries; completions must
  include comprehension loop bindings on the same source line (and across
  multiline comprehensions), which `collectCollectEntryBindings` currently
  misses because `lineInsideBlock` requires a later line.
- Backends: parser lowering gives interpreter, browser engine, native, and
  WebAssembly every form with no new runtime helper, no new prelude helper,
  and no new fence. Differential tests pin all three compiled/runtime paths.
- Editors: tree-sitter's flat list rule gains comprehension clauses; highlight
  queries already highlight `for`/`if` keywords and `...`; Vim/VS Code need no
  keyword/word-list edits. Move the Zed grammar pin in the commit after the
  grammar commit and run `just zed-prepare`.

---

### Task 1: Parser, AST source-form flag, comprehension lowering, and parse tests

**Files:**
- Create: `internal/lang/comprehension_parse_test.go`
- Modify: `internal/lang/syntax.go` (add `comprehension bool` to `expression`)
- Modify: `internal/lang/parser.go` (add `forHeader` + `parseForHeader`, refactor
  `parseCollectFor`, change list-literal branch in `primary`, add
  `parseComprehension`)

**Step 1: Write the failing parser tests**

Create `internal/lang/comprehension_parse_test.go`:

```go
package lang

import (
	"strings"
	"testing"
)

func parseSingleExpr(t *testing.T, source string) *expression {
	t.Helper()
	p, err := parse("test.zhex", source)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.body) != 1 || p.body[0].expr == nil {
		t.Fatalf("body = %#v", p.body)
	}
	return p.body[0].expr
}

func TestComprehensionLowersToCollect(t *testing.T) {
	source := "let ys = [x * 2 for x in xs if x > 0]\n"
	x := parseSingleExpr(t, source)
	if x.kind != "collect" || !x.comprehension {
		t.Fatalf("comprehension = %#v", x)
	}
	if x.pos.line != 1 || x.pos.column != strings.Index(source, "[")+1 ||
		x.end.line != 1 || x.end.column <= x.pos.column {
		t.Fatalf("span = %v..%v", x.pos, x.end)
	}
	if len(x.entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(x.entries))
	}
	f := x.entries[0]
	if f.kind != "for" || f.name != "x" || f.secondName != "" ||
		f.pos.column != strings.Index(source, "for")+1 ||
		f.expr.kind != "name" || f.expr.text != "xs" || len(f.body) != 1 {
		t.Fatalf("for entry = %#v", f)
	}
	iff := f.body[0]
	if iff.kind != "if" || iff.pos.column != strings.Index(source, "if")+1 ||
		iff.expr.kind != "binary" || len(iff.body) != 1 {
		t.Fatalf("if entry = %#v", iff)
	}
	elem := iff.body[0]
	if elem.kind != "expression" || elem.expr.kind != "binary" || elem.expr.text != "*" {
		t.Fatalf("element entry = %#v", elem)
	}
}

func TestComprehensionMultipleClausesLowerRightToLeft(t *testing.T) {
	source := "let ys = [x + y for x in xs for y in ys if x > 0 if y > 0]\n"
	x := parseSingleExpr(t, source)
	f1 := x.entries[0]
	if f1.kind != "for" || f1.name != "x" {
		t.Fatalf("outer for = %#v", f1)
	}
	f2 := f1.body[0]
	if f2.kind != "for" || f2.name != "y" {
		t.Fatalf("inner for = %#v", f2)
	}
	i1 := f2.body[0]
	if i1.kind != "if" || i1.expr.kind != "binary" || i1.expr.left.text != "x" {
		t.Fatalf("first if = %#v", i1)
	}
	i2 := i1.body[0]
	if i2.kind != "if" || i2.expr.kind != "binary" || i2.expr.left.text != "y" {
		t.Fatalf("second if = %#v", i2)
	}
	elem := i2.body[0]
	if elem.kind != "expression" || elem.expr.kind != "binary" || elem.expr.text != "+" {
		t.Fatalf("element = %#v", elem)
	}
}

func TestComprehensionInterleavedForAndIf(t *testing.T) {
	source := "let ys = [x for x in xs if x > 0 for y in ys if y > 0]\n"
	x := parseSingleExpr(t, source)
	f1 := x.entries[0]
	if f1.kind != "for" || f1.name != "x" {
		t.Fatalf("outer for = %#v", f1)
	}
	i := f1.body[0]
	if i.kind != "if" || i.expr.left.text != "x" {
		t.Fatalf("first if = %#v", i)
	}
	f2 := i.body[0]
	if f2.kind != "for" || f2.name != "y" {
		t.Fatalf("inner for = %#v", f2)
	}
	i2 := f2.body[0]
	if i2.kind != "if" || i2.expr.left.text != "y" {
		t.Fatalf("inner if = %#v", i2)
	}
	if elem := i2.body[0]; elem.kind != "expression" || elem.expr.text != "x" {
		t.Fatalf("element = %#v", elem)
	}
}

func TestComprehensionSpliceAndNestedComprehension(t *testing.T) {
	x := parseSingleExpr(t, "let ys = [...row for row in rows]\n")
	f := x.entries[0]
	elem := f.body[0]
	if elem.kind != "splice" || elem.expr.kind != "name" || elem.expr.text != "row" {
		t.Fatalf("splice element = %#v", elem)
	}
	x = parseSingleExpr(t, "let grid = [[x * 2 for x in row] for row in rows]\n")
	outer := x.entries[0]
	innerEntry := outer.body[0]
	if innerEntry.kind != "expression" || innerEntry.expr.kind != "collect" ||
		!innerEntry.expr.comprehension {
		t.Fatalf("nested element = %#v", innerEntry)
	}
	innerFor := innerEntry.expr.entries[0]
	if innerFor.kind != "for" || innerFor.name != "x" {
		t.Fatalf("inner for = %#v", innerFor)
	}
}

func TestComprehensionMultilineAndLiteralUnchanged(t *testing.T) {
	x := parseSingleExpr(t, "let ys = [\n    x * 2\n    for x in xs\n    if x > 0\n]\n")
	if !x.comprehension || x.end.line != 5 ||
		x.entries[0].pos.line != 3 || x.entries[0].body[0].pos.line != 4 {
		t.Fatalf("multiline comprehension = %#v", x)
	}
	for _, source := range []string{
		"let xs = []\n",
		"let xs: List<Int> = []\n",
		"let xs = [x]\n",
		"let xs = [1, 2,]\n",
	} {
		lit := parseSingleExpr(t, source)
		if lit.kind != "list" || lit.comprehension {
			t.Fatalf("%q parsed as %#v", source, lit)
		}
	}
	if lit := parseSingleExpr(t, "let xs = [1, 2]\n"); len(lit.args) != 2 {
		t.Fatalf("list args = %d", len(lit.args))
	}
}

func TestComprehensionRejectsMalformedAndReservedForms(t *testing.T) {
	cases := []struct {
		name, source, code, msg string
	}{
		{"range source", "let ys = [x for x in range(1, 3)]\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"file stream source", "let ys = [x for x in file.stream(\"a\")]\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"bare splice literal", "let ys = [...xs]\n", "expected-expression", `expected an expression, found "..."`},
		{"comma before for", "let ys = [x for x in xs, y]\n", "expected-token", `expected ], found ","`},
		{"if before for", "let ys = [x if p for x in xs]\n", "expected-token", `expected ], found "if"`},
		{"for element without expression", "let ys = [for x in xs]\n", "expected-expression", `expected an expression, found "for"`},
		{"missing binding name", "let ys = [x for in xs]\n", "expected-name", `expected a name, found keyword "in"`},
		{"missing filter expression", "let ys = [x for x in xs if]\n", "expected-expression", `expected an expression, found "]"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parse("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("parsed malformed comprehension: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.code || !strings.Contains(d.message, tc.msg) {
				t.Fatalf("want %s %q, got %v", tc.code, tc.msg, err)
			}
		})
	}
}

func TestComprehensionClauseNestingLimit(t *testing.T) {
	source := "let ys = [x for x in xs" + strings.Repeat(" if true", 300) + "]\n"
	_, err := parse("test.zhex", source)
	d, ok := err.(*diagnostic)
	if !ok || d.code != CodeNestingLimit || !strings.Contains(d.message, "syntax nesting limit exceeded") {
		t.Fatalf("want nesting-limit, got %v", err)
	}
}

func TestComprehensionKeywordsStayReserved(t *testing.T) {
	for _, source := range []string{
		"let for = 1\n",
		"let if = 1\n",
		"let ys = [x for for in xs]\n",
	} {
		_, err := parse("test.zhex", source)
		if err == nil || !strings.Contains(err.Error(), "expected a name, found keyword") {
			t.Fatalf("%q: wanted reserved-keyword diagnostic, got %v", source, err)
		}
	}
}
```

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/lang -run 'TestComprehension' -v`

Expected: FAIL — `expression` has no `comprehension` field, and `[x * 2 for ...]`
fails in the list-literal parser with `expected ], found "for"`.

**Step 3: Add the AST field and parser lowering**

In `internal/lang/syntax.go`, add beside `entries []*collectEntry`:

```go
	comprehension     bool // source form was [expr for ...], lowered to collect
```

In `internal/lang/parser.go`, add the shared for-header helper and refactor
`parseCollectFor` to use it:

```go
type forHeader struct {
	pos        position
	name       string
	secondName string
	expr       *expression
}

func (p *parser) parseForHeader() forHeader {
	t := p.require("for")
	h := forHeader{pos: t.pos}
	h.name = p.name().text
	if p.accept(",") {
		h.secondName = p.name().text
	}
	p.require("in")
	if h.secondName == "" && p.at("range") && p.tokens[p.index+1].kind == "(" {
		panic(errorAt(p.current().pos, CodeRangeType, "collection loop requires a List, Array, or Map"))
	}
	if h.secondName == "" && p.at("file.stream") && p.tokens[p.index+1].kind == "(" {
		panic(errorAt(p.current().pos, CodeRangeType, "collection loop requires a List, Array, or Map"))
	}
	h.expr = p.expression(0)
	return h
}
```

Replace the body of `parseCollectFor` with:

```go
func (p *parser) parseCollectFor() *collectEntry {
	h := p.parseForHeader()
	entry := &collectEntry{
		kind: "for", pos: h.pos, name: h.name,
		secondName: h.secondName, expr: h.expr,
	}
	entry.body = p.collectIndentedBlock(h.pos)
	return entry
}
```

In `primary()`, replace the existing `if p.accept("[")` block with:

```go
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
		x := &expression{kind: "list", pos: t.pos, args: []*expression{first}}
		for p.accept(",") {
			// A trailing comma before the closer is allowed. #311
			if p.at("]") {
				break
			}
			x.args = append(x.args, p.expression(0))
		}
		x.end = p.require("]").end
		return x
	}
```

Add `parseComprehension` beside `parseCollect`:

```go
func (p *parser) parseComprehension(start position, first *expression, splice bool) *expression {
	type clause struct {
		kind             string
		pos              position
		name, secondName string
		expr             *expression
	}
	var clauses []clause
	for p.at("for") {
		h := p.parseForHeader()
		clauses = append(clauses, clause{
			kind: "for", pos: h.pos, name: h.name,
			secondName: h.secondName, expr: h.expr,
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
			kind: "for", pos: c.pos, name: c.name,
			secondName: c.secondName, expr: c.expr, body: body,
		}}
	}
	x.entries = body
	return p.checkDepth(x)
}
```

`parseComprehension` is entered only when `p.at("for")` is true, so it always
records at least one `for` clause. The right-to-left loop wraps the element in
each clause: a `for` clause's filters (which appear immediately after it in
the source) become nested `if` entries inside that `for`'s body, so
`for x in X if P for y in Y if Q` becomes `for x { if P { for y { if Q {
element } } } }`.

**Step 4: Run the parser and existing collect tests**

Run: `go test ./internal/lang -run 'TestComprehension|TestCollect' -v`

Expected: PASS. Also verify no keyword-collision change is needed:

Run: `grep -rn '\bfor\b\|\bif\b' --include='*.zhex' examples internal/wasm/testdata | head`

Expected: only keyword uses or string/comment prose; no new reserved keyword is
introduced.

**Step 5: Commit**

```bash
git add internal/lang/syntax.go internal/lang/parser.go internal/lang/comprehension_parse_test.go
git commit -m "feat(lang): parse and lower comprehension syntax to collect"
```

---

### Task 2: Checker, inference, and AST-walker semantics tests

**Files:**
- Create: `internal/lang/comprehension_check_test.go`

No checker/inference production change is expected: lowering reuses
`checkCollect`, `checkCollectEntries`, `returnInference.collectEntries`, and
the existing collect entry walkers in `effects.go`, `effect_constraints.go`,
`cost.go`, `laws*.go`, `native.go`, and `wat.go`. These tests pin the semantics
and fail loudly if a walker missed an entry.

**Step 1: Write the failing/target tests**

Create `internal/lang/comprehension_check_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestComprehensionCheckValidFormsAndInference(t *testing.T) {
	valid := []string{
		"let ys = [x * 2 for x in [1, 2, 3]]\n",
		"let ys: List<Int> = [x for x in [1, 2, 3]]\n",
		"let ys = [x for x in [1, 2, 3] if x > 1 if x < 3]\n",
		"let ys = [x + y for x in [1, 2] for y in [10, 20]]\n",
		"let ys = [x + y for x in [1, 2] if x > 1 for y in [10, 20] if y > 10]\n",
		"let m: Map<Int, String> = {1: \"a\", 2: \"b\"}\nlet ys = [int.to-string(k) + v for k, v in m if k > 0]\n",
		"let grid: Array<Int> = array.new([2, 2], 0)\nlet ys = [c[0] + v for c, v in grid]\n",
		"let rows = [[1, 2], [3]]\nlet ys = [...row for row in rows]\n",
		"let grid = [[1, 2], [3]]\nlet ys = [[x * 2 for x in row] for row in grid]\n",
		"let ys = list.length([x for x in [1, 2]])\n",
		"let n = flow [x for x in [1, 2]]\n    list.length\n",
		"let xs: List<Int> = []\nlet ys = [x for x in xs]\n",
		"let ys = collect\n    ...([x for x in [1, 2]])\n",
	}
	for _, source := range valid {
		if _, err := Compile("test.zhex", source); err != nil {
			t.Fatalf("valid comprehension rejected: %q: %v", source, err)
		}
	}
}

func TestComprehensionCheckDiagnostics(t *testing.T) {
	cases := []struct {
		name, source, code, msg string
	}{
		{"element mismatch", "let ys: List<Int> = [\"a\" for x in [1]]\n", "argument-type", "collect entry has type String; expected Int"},
		{"splice non-list", "let ys: List<Int> = [...2 for x in [1]]\n", "argument-type", "collect splice requires List<Int>, found Int"},
		{"splice mismatch", "let ys: List<Int> = [...[\"a\"] for x in [1]]\n", "argument-type", "collect splice has element type String; expected Int"},
		{"filter type", "let ys = [x for x in [1, 2] if x]\n", "condition-type", "condition must have type Bool"},
		{"source type", "let ys = [x for x in 1]\n", "range-type", "collection loop requires a List, Array, or Map"},
		{"result element", "let ys = [text.to-int(\"1\") for x in [1]]\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"result splice", "let ys = [...text.to-int(\"1\") for x in [1]]\n", "unhandled-result", "a Result cannot be an entry in collect"},
		{"try on comprehension", "let ys = [x for x in [1, 2]] try\n", "try-input", "try requires a Result, found List<Int>"},
		{"empty literal still needs type", "let ys = []\n", "argument-type", "empty list requires an expected List type"},
		{"const comprehension", "const ys = [x for x in [1]]\n", "const-expr", "constant initializer must be a compile-time constant expression"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile("test.zhex", tc.source)
			if err == nil {
				t.Fatalf("accepted invalid comprehension: %q", tc.source)
			}
			d, ok := err.(*diagnostic)
			if !ok || string(d.code) != tc.code || !strings.Contains(d.message, tc.msg) {
				t.Fatalf("want %s %q, got %v", tc.code, tc.msg, err)
			}
		})
	}
}

func TestComprehensionInferenceFlowsThroughWordsAndTry(t *testing.T) {
	source := `word doubled(xs)
    [x * 2 for x in xs]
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

	parseAll := `word parse-all(raw: List<String>)
    [text.to-int(s) try for s in raw]
let nums = parse-all(["1", "2"]) try
print(list.length(nums))
print(nums[1])
`
	out.Reset()
	if err := Run("test.zhex", parseAll, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n2\n" {
		t.Fatal(out.String())
	}

	caught := `let fallback = [(text.to-int(s) catch 0) for s in ["1", "x"]]
print(list.length(fallback))
print(fallback[0])
print(fallback[1])
`
	out.Reset()
	if err := Run("test.zhex", caught, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n1\n0\n" {
		t.Fatal(out.String())
	}
}
```

Also add a Laws rejection pin in `TestLawsRejectsComprehensionAsCollect`
using the existing `ExportLeanLaw` helper pattern from
`TestLawsRejectsCollectWithUnsupportedDiagnostic`:

```go
func TestLawsRejectsComprehensionAsCollect(t *testing.T) {
	const entry = `word requires() -> Bool
    true

word expects(result: List<Int>) -> Bool
    true
`
	p, err := Compile("law.zhex", entry+"word target() -> List<Int>\n    [x for x in [1]]\n")
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.ExportLeanLaw(Law{Word: "target", Requires: "requires", Expects: "expects"})
	if out != "" || err == nil || !strings.Contains(err.Error(), "laws:") || !strings.Contains(err.Error(), "collect") {
		t.Fatalf("export = %q, error = %v", out, err)
	}
}
```

**Step 2: Run the tests**

Run: `go test ./internal/lang -run 'TestComprehension|TestLawsRejectsComprehension' -v`

Expected: PASS after Task 1 (the lowered collect tree reuses the collect
checker and inference walkers). If a failure occurs, fix the existing collect
entry walker or inference case named by the failing test rather than adding a
comprehension-specific checker branch. For example, a failure on `try` inside
an element points at `collectHasPropagation` in
`internal/lang/effect_constraints.go`; a failure on `const` comprehension
points at `evalConstExpr` needing no change (it already falls through to
`const-expr`).

**Step 3: Commit**

```bash
git add internal/lang/comprehension_check_test.go
git commit -m "test(lang): pin comprehension checking and inference semantics"
```

---

### Task 3: Tooling — inspect/LSP/completion bindings, formatter, REPL

**Files:**
- Create: `internal/lang/comprehension_inspect_test.go`
- Modify: `internal/lang/inspect.go` (`collectExprBindings`,
  `collectCollectEntryBindings`)
- Modify: `internal/lang/format_test.go`
- Modify: `internal/lang/session_test.go`
- Modify: `cmd/zhex/block_rhs_test.go`

**Step 1: Write the failing tooling tests**

Create `internal/lang/comprehension_inspect_test.go`:

```go
package lang

import (
	"strings"
	"testing"
)

func TestInspectComprehensionBindings(t *testing.T) {
	line := "let doubled = [n * 2 for n in numbers if n > 0]"
	src := "let numbers = [1, 2]\n" + line + "\n"
	info, err := Inspect("/proj/main.zhex", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	useCol := strings.Index(line, "n * 2") + 1
	if h, ok := info.HoverAt(2, useCol); !ok || !strings.Contains(h.Contents, "n: Int") {
		t.Fatalf("hover over element binding: ok=%v %q", ok, h.Contents)
	}
	found := false
	for _, item := range info.CompletionsAt(2, useCol, "") {
		if item.Label == "n" && item.Kind == "variable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("comprehension loop binding missing from same-line completions")
	}
	loc, ok := info.DefinitionAt(2, useCol)
	if !ok || loc.File != "/proj/main.zhex" || loc.Line != 2 {
		t.Fatalf("definition of comprehension binding: ok=%v loc=%+v", ok, loc)
	}
	filterCol := strings.Index(line, "n > 0") + 1
	if h, ok := info.HoverAt(2, filterCol); !ok || !strings.Contains(h.Contents, "n: Int") {
		t.Fatalf("hover over filter binding: ok=%v %q", ok, h.Contents)
	}

	multi := "let pairs = [a + b for a in xs for b in ys]"
	src2 := "let xs = [1]\nlet ys = [2]\n" + multi + "\n"
	info2, err := Inspect("/proj/main.zhex", src2, nil)
	if err != nil {
		t.Fatal(err)
	}
	col := strings.Index(multi, "a + b") + 1
	labels := map[string]bool{}
	for _, item := range info2.CompletionsAt(3, col, "") {
		if item.Kind == "variable" {
			labels[item.Label] = true
		}
	}
	if !labels["a"] || !labels["b"] {
		t.Fatalf("multi-clause comprehension bindings missing: %v", labels)
	}
}
```

In `internal/lang/format_test.go`, add this case to `TestFormatUnit`:

```go
		{
			name: "comprehensions and splices",
			in: strings.Join([]string{
				"let doubled=[ x*2 for x in xs if x>0 ]",
				"let flat=[ ...row for row in rows ]",
				"let pairs=[ x+y for x in xs for y in ys if x>0 if y>0 ]",
				"let grid=[",
				"    [ n for n in row ]",
				"    for row in rows",
				"]",
				"",
			}, "\n"),
			want: strings.Join([]string{
				"let doubled = [x * 2 for x in xs if x > 0]",
				"let flat = [...row for row in rows]",
				"let pairs = [x + y for x in xs for y in ys if x > 0 if y > 0]",
				"let grid = [",
				"    [n for n in row]",
				"    for row in rows",
				"]",
				"",
			}, "\n"),
		},
```

In `internal/lang/session_test.go`, add to `TestIsIncomplete`:

```go
		{"comprehension unclosed", "let ys = [x for x in xs", true},
		{"comprehension complete", "let ys = [x for x in [1, 2]]", false},
```

and add to `TestSessionEnterEchoes`:

```go
		{"comprehension", "[x * 2 for x in [1, 2]]", "list(2 elements)", ""},
```

In `cmd/zhex/block_rhs_test.go`, add:

```go
func TestReplComprehensionEntry(t *testing.T) {
	source := "let ys = [x * 2 for x in [1, 2, 3]]\nprint(list.length(ys))\n"
	var out, diagnostics bytes.Buffer
	if status := run([]string{"repl"}, strings.NewReader(source), &out, &diagnostics); status != 0 ||
		diagnostics.Len() != 0 || !strings.Contains(out.String(), "3\n") {
		t.Fatalf("exit %d stdout %q stderr %q", status, out.String(), diagnostics.String())
	}
}
```

**Step 2: Run the tests to verify the inspect failure**

Run: `go test ./internal/lang -run 'TestInspectComprehensionBindings|TestFormatUnit|TestIsIncomplete|TestSessionEnterEchoes' -v`

Expected: FAIL — `TestInspectComprehensionBindings` reports the same-line
comprehension loop binding missing from completions. The formatter and REPL
tests pass because the token scanner and delimiter continuation already cover
the syntax; keep them as pins.

**Step 3: Implement same-line comprehension bindings in `inspect.go`**

Two places skip same-line expressions: `collectStmtBindings` stops at a
statement whose `lineInsideBlock` is false (the declaration/RHS line itself),
and `collectCollectEntryBindings` requires `lineInsideBlock`. Fix both.

In `internal/lang/inspect.go`, in `collectStmtBindings`, replace:

```go
		if !inside {
			continue
		}
```

with:

```go
		if !inside {
			if s.pos.line == line {
				f.collectExprBindings(s.expr, s.pos, line, out)
				f.collectExprBindings(s.end, s.pos, line, out)
				for _, step := range s.steps {
					f.collectExprBindings(step, s.pos, line, out)
				}
			}
			continue
		}
```

Then change the call in `collectExprBindings` from:

```go
	f.collectCollectEntryBindings(x.entries, line, out)
```

to:

```go
	f.collectCollectEntryBindings(x.entries, line, out, x.comprehension)
```

and replace `collectCollectEntryBindings` with:

```go
func (f *FileInfo) collectCollectEntryBindings(entries []*collectEntry, line int, out *[]*binding, comprehension bool) {
	for _, e := range entries {
		f.collectExprBindings(e.expr, e.pos, line, out)
		if e.kind != "if" && e.kind != "for" {
			continue
		}
		if !comprehension && !f.lineInsideBlock(line, e.pos) {
			continue
		}
		if e.binding != nil {
			*out = append(*out, e.binding)
		}
		if e.secondBinding != nil {
			*out = append(*out, e.secondBinding)
		}
		f.collectCollectEntryBindings(e.body, line, out, comprehension)
		f.collectCollectEntryBindings(e.otherwise, line, out, comprehension)
	}
}
```

Comprehension bindings are in scope on the same line as the element and filter
expressions (and across lines when the comprehension is multiline), while
indented collect blocks keep the existing `lineInsideBlock` rule. The
same-line expression walk in `collectStmtBindings` only runs for the statement
line itself; later lines still require `lineInsideBlock`, so ordinary
`collect` block completion behavior is unchanged.

**Step 4: Run the tooling tests**

Run: `go test ./internal/lang -run 'TestInspectComprehensionBindings|TestInspectCollectEntryBindings|TestFormatUnit|TestIsIncomplete|TestSessionEnterEchoes' -v`

Run: `go test ./cmd/zhex -run TestReplComprehensionEntry -v`

Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/inspect.go internal/lang/comprehension_inspect_test.go internal/lang/format_test.go internal/lang/session_test.go cmd/zhex/block_rhs_test.go
git commit -m "feat(lang): expose comprehension bindings to editor tooling"
```

---

### Task 4: Interpreter evaluation, limits, guards, and trace tests

**Files:**
- Create: `internal/lang/comprehension_eval_test.go`

No evaluator production change is expected; the lowered collect entries use
`evalCollectEntries` / `evalCollectFor`. These tests pin order, freshness,
splices, array/map traversal, guards, propagation, limits, and trace events.

**Step 1: Write the failing/target evaluator tests**

Create `internal/lang/comprehension_eval_test.go`:

```go
package lang

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestComprehensionOrderFiltersAndMultipleClauses(t *testing.T) {
	source := `word mark(n: Int) -> Bool
    print(n)
    n > 1
let ys = [x * 10 + y for x in [1, 2, 3] if mark(x) for y in [4, 5] if y > 4]
print(list.length(ys))
print(ys[0])
print(ys[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "1\n2\n3\n2\n25\n35\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionFreshListSharedElementsAndSplices(t *testing.T) {
	source := `let rows = [[1, 2], [3]]
let flat = [...row for row in rows]
print(list.length(flat))
print(flat[0])
print(flat[2])
list.append(flat, 9)
print(list.length(rows[0]))
print(list.length(flat))
let source = [1, 2]
let doubled = [x * 2 for x in source]
list.append(doubled, 6)
print(list.length(source))
print(list.length(doubled))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n1\n3\n2\n4\n2\n3\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionArrayMapAndDualBindings(t *testing.T) {
	source := `let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = [c[0] * 10 + c[1] for c, v in grid if v > 0]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = [int.to-string(k) + ":" + v for k, v in m if k > 0]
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

func TestComprehensionGuardsPropagationAndLimit(t *testing.T) {
	guard := `let xs = [1, 2]
let out = [list.length(list.append(xs, 9)) for x in xs]
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
	propagate := `word parse-all(raw: List<String>)
    [text.to-int(s) try for s in raw]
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
	limit := `let big: List<Int> = list.new()
for n in range(0, 600000)
    list.append(big, n)
print("before")
let out = [...big for x in [1, 2]]
print("after")
`
	out.Reset()
	err := Run("test.zhex", limit, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "collect exceeds element limit") {
		t.Fatalf("wanted collect collection-limit, got %v", err)
	}
	if out.String() != "before\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionNestedAndExpressionPositions(t *testing.T) {
	source := `let grid = [[1, 2], [3]]
let doubled = [[x * 2 for x in row] for row in grid]
print(list.length(doubled))
print(doubled[0][1])
print(doubled[1][0])
word squares(xs: List<Int>) -> List<Int>
    [x * x for x in xs]
let a = list.length([x for x in [1, 2, 3]])
let b = [x for x in [1, 2]] |> list.length
let c = collect
    ...[x for x in [1, 2]]
print(a)
print(b)
print(list.length(c))
print(squares([2, 3])[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n4\n6\n3\n2\n2\n9\n" {
		t.Fatal(out.String())
	}
}

func TestComprehensionTraceUsesExistingEventKinds(t *testing.T) {
	source := `let ys = [n * 2 for n in [1, 2] if n > 0]
print(list.length(ys))
`
	var out, trace bytes.Buffer
	if err := RunWithTrace("test.zhex", source, strings.NewReader(""), &out, &trace); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n" {
		t.Fatal(out.String())
	}
	allowed := map[string]bool{
		"word-call": true, "binding": true, "flow-step": true,
		"with-step": true, "word-return": true,
	}
	sawBinding := false
	for _, line := range strings.Split(strings.TrimSpace(trace.String()), "\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("trace line %q: %v", line, err)
		}
		name, _ := event["event"].(string)
		if !allowed[name] {
			t.Fatalf("unexpected trace event kind %q: %s", name, line)
		}
		if name == "binding" && event["name"] == "n" {
			sawBinding = true
		}
	}
	if !sawBinding {
		t.Fatalf("comprehension loop binding missing from trace:\n%s", trace.String())
	}
}
```

**Step 2: Run the tests**

Run: `go test ./internal/lang -run 'TestComprehension' -v`

Expected: PASS after Task 1. If a test fails, fix the shared collect evaluator
(`evalCollectEntries`/`evalCollectFor`) rather than adding a comprehension
path.

**Step 3: Commit**

```bash
git add internal/lang/comprehension_eval_test.go
git commit -m "test(lang): pin comprehension evaluation limits and guards"
```

---

### Task 5: Native target differential tests

**Files:**
- Create: `internal/native/comprehension_test.go`

No native runtime/emitter production change is expected: the desugared
`collect` node already compiles through `collectExpr`/`collectEntries` and
`zhexrt.CollectAppend`/`CollectAppendAll`; nested collect expressions and loop
cleanups are shared with Phase B.

**Step 1: Write the failing/target native tests**

Create `internal/native/comprehension_test.go`:

```go
package native

import "testing"

func TestNativeComprehension(t *testing.T) {
	diffCase(t, "comprehension-clauses", `word mark(n: Int) -> Bool
    print(n)
    n > 1
let ys = [x * 10 + y for x in [1, 2, 3] if mark(x) for y in [4, 5] if y > 4]
print(list.length(ys))
print(ys[0])
print(ys[1])
`, "")
	diffCase(t, "comprehension-splice", `let rows = [[1, 2], [3]]
let flat = [...row for row in rows]
print(list.length(flat))
print(flat[0])
print(flat[2])
list.append(flat, 9)
print(list.length(rows[0]))
print(list.length(flat))
`, "")
	diffCase(t, "comprehension-map-array", `let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = [c[0] * 10 + c[1] for c, v in grid if v > 0]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = [int.to-string(k) + ":" + v for k, v in m if k > 0]
print(labels[0])
print(labels[1])
`, "")
	diffCase(t, "comprehension-guard", `let xs = [1, 2]
let out = [list.length(list.append(xs, 9)) for x in xs]
`, "")
	diffCase(t, "comprehension-try", `word parse-all(raw: List<String>)
    [text.to-int(s) try for s in raw]
let xs = ["1", "x"]
let failed = parse-all(xs)
let kept = failed catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(kept))
list.append(xs, "2")
print(list.length(xs))
`, "")
	diffCase(t, "comprehension-nested", `let grid = [[1, 2], [3]]
let doubled = [[x * 2 for x in row] for row in grid]
print(list.length(doubled))
print(doubled[0][1])
print(doubled[1][0])
`, "")
}

func TestNativeComprehensionLimitMatchesInterpreter(t *testing.T) {
	diffCase(t, "comprehension-limit", `let big: List<Int> = list.new()
for n in range(0, 500001)
    list.append(big, n)
print("before")
let out = [...big for x in [1, 2]]
print("after")
`, "")
}
```

**Step 2: Run the tests**

Run: `go test ./internal/native -run 'TestNativeComprehension' -v`

Expected: PASS after Task 1 (byte-for-byte stdout/stderr/exit parity with the
interpreter, including the guard and limit failures). If a failure appears,
fix the shared native collect emitter (`collectExpr`, `collectEntries`,
`emitCollectionLoop`) rather than adding a comprehension branch.

**Step 3: Commit**

```bash
git add internal/native/comprehension_test.go
git commit -m "test(native): add comprehension differential coverage"
```

---

### Task 6: WebAssembly and browser-engine differential tests

**Files:**
- Create: `internal/wasm/testdata/comprehension.zhex`
- Create: `internal/wasm/testdata/comprehension-limit.zhex`
- Modify: `internal/wasm/compile_test.go` (add both fixtures to `TestDifferential`)
- Modify: `internal/lang/wat_test.go` (add `TestWatComprehensionLowersToCollectOps`)
- Modify: `cmd/zhex/engine/engine_node_test.go` (add probe sources and
  `TestEngineComprehensions`)

No WAT prelude/emitter or engine production change is expected: the lowered
collect expression uses the existing `$zhex_list_new_*`,
`$zhex_list_append_*`, `$zhex_list_splice_*` helpers and existing collection
loop guards; the browser engine imports the interpreter. No new fence.

**Step 1: Write the failing/target tests and fixtures**

Create `internal/wasm/testdata/comprehension.zhex`:

```zhex
let ys = [x * 10 + y for x in [1, 2, 3] if x > 1 for y in [4, 5] if y > 4]
print(list.length(ys))
print(ys[0])
print(ys[1])
let rows = [[1, 2], [3]]
let flat = [...row for row in rows]
print(list.length(flat))
print(flat[0])
print(flat[2])
let grid: Array<Int> = array.new([2, 2], 0)
grid[0, 1] = 5
grid[1, 0] = 7
let coords = [c[0] * 10 + c[1] for c, v in grid if v > 0]
print(coords[0])
print(coords[1])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = [int.to-string(k) + ":" + v for k, v in m if k > 0]
print(labels[0])
print(labels[1])
let doubled = [[x * 2 for x in row] for row in [[1, 2], [3]]]
print(doubled[0][1])
print(doubled[1][0])
word probe(rows: List<List<Int>>) -> Int
    let ignored = list.append(rows, [9]) catch problem
        print(error.code(problem))
        rows
    list.length(ignored)
let guarded = [probe(rows) for x in rows]
print(list.length(guarded))
word parse-all(raw: List<String>)
    [text.to-int(s) try for s in raw]
let nums = parse-all(["1", "2"]) try
print(nums[1])
let failed = parse-all(["1", "x"])
let fallback = failed catch problem
    print(error.code(problem))
    let empty: List<Int> = list.new()
    empty
print(list.length(fallback))
```

The `probe` block pins the traversal guard inside a comprehension element:
`rows` is actively traversed by the comprehension, and the checked
`list.append(rows, [9]) catch` selects the Result form, catches
`collection-iterating` before any change, and falls back to `rows` so the
fixture continues deterministically. Its output is `collection-iterating`
once per row (two times) followed by `2`. The full fixture output is:

```text
2
25
35
3
1
3
1
10
2:b
1:a
4
6
collection-iterating
collection-iterating
2
2
text-to-int
0
```

Create `internal/wasm/testdata/comprehension-limit.zhex`:

```zhex
let big: List<Int> = list.new()
for n in range(0, 500001)
    list.append(big, n)
print("before")
let out = [...big for x in [1, 2]]
print("after")
```

Add `"comprehension", "comprehension-limit"` after `"collect-limit"` in the
fixture list in `TestDifferential` in `internal/wasm/compile_test.go`.

In `internal/lang/wat_test.go`, add:

```go
func TestWatComprehensionLowersToCollectOps(t *testing.T) {
	wat := watOf(t, `
let rows = [[1, 2], [3]]
let out = [...row for row in rows if list.length(row) > 0]
print(list.length(out))
`)
	for _, want := range []string{
		"call $zhex_list_new_i64",
		"call $zhex_list_splice_i64",
	} {
		if !strings.Contains(wat, want) {
			t.Errorf("missing %q", want)
		}
	}
}
```

In `cmd/zhex/engine/engine_node_test.go`, add to `TestEngineProbes` sources:

```go
		"let ys = [x for x in xs\n",
		"let ys = [x for x in [1, 2]]\n",
```

and add a differential test:

```go
func TestEngineComprehensions(t *testing.T) {
	engineModule(t)
	source := `let ys = [x * 10 + y for x in [1, 2, 3] if x > 1 for y in [4, 5] if y > 4]
print(list.length(ys))
print(ys[0])
print(ys[1])
let flat = [...row for row in [[1, 2], [3]]]
print(list.length(flat))
print(flat[2])
let m: Map<Int, String> = {2: "b", 1: "a"}
let labels = [int.to-string(k) + ":" + v for k, v in m if k > 0]
print(labels[0])
print(labels[1])
let doubled = [[x * 2 for x in row] for row in [[1, 2], [3]]]
print(doubled[0][1])
`
	var interpreted bytes.Buffer
	if err := lang.Run("probe.zhex", source, strings.NewReader(""), &interpreted); err != nil {
		t.Fatalf("interpreter run: %v", err)
	}
	result := runProbe(t, source, "")
	if result.Output != interpreted.String() {
		t.Fatalf("engine output %q, want %q", result.Output, interpreted.String())
	}
	if result.Exit != 0 {
		t.Fatalf("engine exit %d; diagnostics %q", result.Exit, result.Diagnostics)
	}
}
```

**Step 2: Run the tests**

Run: `go test ./internal/lang -run TestWatComprehensionLowersToCollectOps -v`

Run: `go test ./internal/wasm -run 'TestDifferential/comprehension' -v`

Run: `go test ./cmd/zhex/engine -run 'TestEngineComprehensions|TestEngineProbes' -v`

Expected: PASS after Task 1 (fixtures compile and match the interpreter
byte-for-byte; guard/limit failures match stdout and exit status). If Node or
wasm-tools is absent locally, note the skip; the final gate requires them.
No fence test change is needed; `TestM3Fences` stays unchanged.

**Step 3: Commit**

```bash
git add internal/wasm/testdata/comprehension.zhex internal/wasm/testdata/comprehension-limit.zhex internal/wasm/compile_test.go internal/lang/wat_test.go cmd/zhex/engine/engine_node_test.go
git commit -m "test(wasm): add comprehension differential fixtures"
```

---

### Task 7: Example corpus, pins, and syntax-examples transcript

**Files:**
- Modify: `examples/collections.zhex`
- Modify: `internal/lang/examples_test.go` (`collections` want string)
- Modify: `tools/site-data/main_test.go` (`collections` want string)
- Modify: `docs/syntax-examples.md` (collections row, paragraph, transcript)

**Step 1: Extend `examples/collections.zhex` deterministically**

Insert after the collect `labels` demonstration and before the array `grid`
section:

```zhex
let comp-evens = [n * 10 for n in [1, 2, 3, 4, 5, 6] if n % 2 == 0]
print(list.length(comp-evens))
print(comp-evens[0])
print(comp-evens[2])

let comp-pairs = [int.to-string(n) + ":" + s for n in [1, 2] for s in ["a", "b"]]
print(comp-pairs[3])

let comp-flat = [...row for row in [[1, 2], [3]]]
print(list.length(comp-flat))
print(comp-flat[2])
```

Run the example and copy the actual output:

Run: `go run ./cmd/zhex run examples/collections.zhex`

Expected appended output lines in place between the existing collect labels
(`2:b`, `1:a`) and the array select output (`1`, `5`, ...):

```text
3
20
60
2:b
3
3
```

**Step 2: Update the output pins and syntax-examples docs**

Update the `collections` `want` string in `internal/lang/examples_test.go` and
`tools/site-data/main_test.go` with those six lines inserted after the
`2:b\n1:a\n` output and before the array `1\n5\n` output. Update the
`collections` row and prose in `docs/syntax-examples.md` to mention
comprehensions (filtered element expression, multiple `for` clauses, and
`...` splice element) and paste the updated full transcript under the existing
collections section.

**Step 3: Run the example and corpus pins**

Run: `go test ./internal/lang -run TestExamples -v`

Run: `go test ./tools/site-data -run TestExampleSpecs -v`

Run: `go test ./internal/wasm -run TestCorpusGate -v`

Run: `go test ./internal/native -run TestCorpusGate -v`

Run: `go test ./cmd/zhex/engine -run TestEngineDifferentialExamples -v`

Expected: PASS. `collections.zhex` remains out-of-subset in wasm with its
existing first-fence blockers unless the inserted lines change the first fence
(they do not; the first fence precedes the collect section); native stays
in-subset; the browser engine runs the updated example byte-identically.

**Step 4: Commit**

```bash
git add examples/collections.zhex internal/lang/examples_test.go tools/site-data/main_test.go docs/syntax-examples.md
git commit -m "docs(examples): demonstrate comprehensions in collections"
```

---

### Task 8: Editor surfaces — tree-sitter grammar, corpus, generated parser, Zed pin

**Files:**
- Modify: `editors/tree-sitter-zhex/grammar.js`
- Regenerate: `editors/tree-sitter-zhex/src/` (commit generated files)
- Modify: `editors/tree-sitter-zhex/test/corpus/syntax.txt`
- Modify: `editors/zed/extension.toml` (revision pin, follow-up commit)
- No Vim/VS Code keyword or operator edits: `for`, `if`, and `...` are already
  highlighted from Phase B.

**Step 1: Write/update editor expectations first**

Add to `editors/tree-sitter-zhex/test/corpus/syntax.txt`:

```zhex
Comprehensions lower to list literals with clauses
==================
let doubled = [n * 2 for n in numbers if n > 0]
let flat = [...row for row in rows]
let pairs = [x + y for x in xs for y in ys if x > 0 if y > 0]

---

(source_file
  (binding (identifier) (list_literal (binary_expression (identifier) (integer)) (comprehension_for (identifier) (identifier)) (comprehension_if (binary_expression (identifier) (integer)))))
  (binding (identifier) (list_literal (splice_expression (identifier)) (comprehension_for (identifier) (identifier))))
  (binding (identifier) (list_literal (binary_expression (identifier) (identifier)) (comprehension_for (identifier) (identifier)) (comprehension_for (identifier) (identifier)) (comprehension_if (binary_expression (identifier) (integer))) (comprehension_if (binary_expression (identifier) (integer))))))
```

**Step 2: Run the syntax tests to verify they fail**

Run from `editors/tree-sitter-zhex`:

```bash
tree-sitter test --config-path test/config.json
```

Expected: FAIL — `list_literal` cannot parse `for`/`if` clauses.

**Step 3: Update the tree-sitter grammar**

In `editors/tree-sitter-zhex/grammar.js`, replace the `list_literal` rule with:

```js
    list_literal: $ => seq(
      '[', soft($),
      optional(choice(
        seq($._expression, repeat1(seq(soft($), $.comprehension_for, repeat(seq(soft($), $.comprehension_if)))), soft($)),
        seq($._expression, repeat(seq(soft($), ',', soft($), $._expression)), optional(seq(soft($), ',')), soft($)),
      )),
      soft($), ']',
    ),
    comprehension_for: $ => seq('for', field('name', $.identifier), optional(seq(',', field('value', $.identifier))), 'in', $._expression),
    comprehension_if: $ => seq('if', $._expression),
```

`splice_expression` is already in `_expression`, so `[...row for ...]` parses
as a list literal whose first expression is a splice followed by
`comprehension_for`. The grammar stays flat/line-oriented for highlighting;
the interpreter owns indentation, scope, names, and types. Keep
`editors/tree-sitter-zhex/queries/highlights.scm` and
`editors/zed/languages/zhex/highlights.scm` byte-identical; no query change is
needed because `for`/`if` and `...` are already highlighted.

Run from `editors/tree-sitter-zhex`:

```bash
tree-sitter generate --abi 14
tree-sitter test --config-path test/config.json
tree-sitter parse --grammar-path . --config-path test/config.json --quiet ../../examples/*.zhex ../testdata/highlighting.zhex
```

Expected: generated `src/` updates and all corpus/highlighting parses pass.
Commit the generated `src/` files with the grammar.

**Step 4: Commit the grammar and editor changes**

```bash
git add editors/tree-sitter-zhex
git commit -m "feat(editors): support comprehension syntax in the tree-sitter grammar"
```

Capture the grammar commit hash:

```bash
git rev-parse HEAD
```

**Step 5: Move the Zed pin and verify**

Update `editors/zed/extension.toml`'s `rev = "..."` to that hash, run
`just zed-prepare`, and commit:

```bash
git add editors/zed/extension.toml
git commit -m "chore(editors): pin Zed grammar to comprehension support"
```

Run: `go test ./internal/lang -run TestZedGrammarPinContainsTheGrammar -v`

Expected: PASS (skips only in a shallow clone without the pinned commit).

---

### Task 9: Truth surfaces and documentation sync

**Files:**
- Modify: `AGENTS.md`
- Modify: `README.md`
- Modify: `ROADMAP.md`
- Modify: `docs/initial-language.md`
- Modify: `docs/tests.md`
- Modify: `docs/editors.md`
- Modify: `site/src/content/docs/collections.md`
- Modify: `site/src/content/docs/syntax.md`
- Modify: `site/src/content/docs/values.md`
- Modify: `site/src/content/docs/words-and-flows.md`
- Modify: `site/src/content/docs/control-flow.md`
- Modify: `site/src/content/docs/iteration.md`
- Modify: `site/src/content/docs/repl.md`
- Modify: `site/src/content/docs/compiling.md`
- Modify: `site/src/content/docs/standard-library.md`
- Modify: `site/src/content/docs/editors.md`
- Modify: `site/llms.txt`
- Do not edit `internal/lang/catalog.md`, `internal/lang/codes.go`,
  `skills/diagnostics/SKILL.md`, or `docs/standard-library-plan.md`'s host-word
  inventory; `hostWords` remains 160 and no codes change.

**Step 1: Write accurate prose matching the tests**

Cover these facts in the relevant surfaces:

- Syntax: `[expr for x in xs if p]` with optional multiple `if` filters and
  optional multiple `for` clauses (nested left-to-right like Python), inside
  `[...]`; `...expr` element splices a `List<T>` per surviving iteration.
  `[]` stays the empty list literal requiring an expected `List<T>`; `[x]` is
  a list literal; `[...xs]` is still a syntax error; no `if`/`else` ternary,
  generator expressions, dict/set comprehensions, `while` clauses, assignment
  expressions, or async.
- Placement: comprehension is a general expression wherever a list literal is
  (binding/assignment RHS, word tail, `return`, call argument, flow seed/step
  argument, index, `collect` entry, nested comprehension), unlike the
  statement-boundary `collect` keyword; `collect` itself remains rejected in
  expression positions and nested in collect entries.
- Semantics: exact sugar over `collect`: fresh outer list, shared elements,
  unchanged sources, sources evaluated once, filters must be `Bool`
  (`condition-type`), sources are `List`/`Array`/`Map` with existing single/dual
  bindings and insertion order (`range`/`file.stream` rejected with
  `range-type`), Result elements/splices rejected with `unhandled-result`, a
  `try`/`catch` inside an element/filter/source producing a plain value is
  allowed, the comprehension itself is a plain `List<T>` (no `try`/`catch`
  form), and `collection-limit` (`collect exceeds element limit`) discards the
  hidden builder while keeping earlier effects. Traversal guards match collect
  `for` entries (`collection-iterating`, released on every exit).
- Limits/inference: expected `List<T>` flows into element/splices; otherwise
  the first contributing entry fixes `T`; mismatches are `argument-type`; no
  comprehension-specific empty form; clause nesting over 256 is
  `nesting-limit`.
- Tooling: formatter preserves `[...]` source form and prints canonical spacing
  (`...expr` with no space after `...`), keeps multiline bracket layout; REPL
  treats an open `[` as incomplete and runs complete comprehensions; LSP
  hover/definition/completions include comprehension loop bindings; editors
  highlight `for`/`if`/`...` as before and the tree-sitter list rule accepts
  comprehension clauses.
- Backends: all forms compile to interpreter, browser engine, native, and
  WebAssembly with no new fence; checked `list.*` fences are unchanged.

**Step 2: Update each surface**

- `AGENTS.md`: extend the List construction bullet with comprehension syntax,
  placement, clause semantics, splice element, diagnostics, limits, guards, and
  tooling; update the editors bullet to mention comprehension grammar; update
  the canonical patterns sentence for `collections` to mention comprehensions.
- `README.md`: update the Lists and arrays example row and "What works today"
  sentence to mention comprehensions beside `collect`.
- `ROADMAP.md`: add a Done bullet at the top of `## Done` for list-management
  Phase C (#329): comprehension syntax lowered to `collect`, multiple `for`/`if`
  clauses, `...expr` element splice, no new keywords/words/codes/fences,
  formatter/LSP/editors/tree-sitter/Zed pin, `collections` example and truth
  surfaces updated, `hostWords` stays 160.
- `docs/initial-language.md`: add a comprehension paragraph after the collect
  paragraph (line 43) and mention comprehensions in the Lists and arrays
  section (line 35); include syntax, desugaring, freshness, limits, guards,
  errors, no new codes, and backend parity.
- `docs/tests.md`: add a language-behavior row for comprehensions
  (`comprehension_*_test.go` covering parser, checker/inference, evaluator,
  formatter, inspect, native differential, wasm differential, engine probes)
  and mention comprehensions in the `TestExamples` row.
- `docs/editors.md`: update the formatter paragraph (preserves comprehension
  form and canonical spacing), VS Code/Zed paragraphs (tree-sitter grammar
  recognizes comprehensions; `for`/`if`/`...` already highlighted), and REPL
  continuation note if present.
- `site/src/content/docs/collections.md`: add a "## Comprehensions" section
  after "Construct with `collect`" with syntax, multiple clauses, splice
  element, semantics/limits/guards, and a short example/output; state that
  comprehensions are general expressions and `[]` remains the empty literal.
- `site/src/content/docs/syntax.md`: update the expression/block-forms section
  to name comprehensions as list-literal-position expressions and `...` as
  also allowed as the comprehension element splice.
- `site/src/content/docs/values.md`: update the block/expression summary to
  mention comprehension expressions beside `collect` blocks.
- `site/src/content/docs/words-and-flows.md`: update the whole-RHS/block prose
  to distinguish general-expression comprehensions from statement-boundary
  `collect` blocks.
- `site/src/content/docs/control-flow.md`: mention comprehension filters and
  sources in the collect/loop paragraphs.
- `site/src/content/docs/iteration.md`: mention comprehension `for` clauses
  use the same bindings/order/guards and nest left-to-right.
- `site/src/content/docs/repl.md`: mention comprehensions are ordinary
  expressions and an open `[` continues an entry (no special blank-line rule).
- `site/src/content/docs/compiling.md`: mention Phase C comprehensions compile
  to WebAssembly and native with no new fence, browser engine inherits the
  interpreter.
- `site/src/content/docs/standard-library.md`: mention comprehension syntax as
  a separate facility beside `collect` blocks; no new host names.
- `site/src/content/docs/editors.md`: mention formatter preserves
  comprehensions and tree-sitter grammar recognizes them.
- `site/llms.txt`: update the "What Zhex does not have" line (eager
  comprehensions, no lazy iterators), the Block values/List construction
  paragraph (comprehension syntax and semantics), the Rich-value rules list
  construction sentence, and optionally the examples paragraph if needed; do
  not touch the fenced generated error-codes section by hand.

**Step 3: Verify docs and generated surfaces**

Run: `go generate ./internal/lang` (drift check; expected no diff)

Run: `go test ./internal/lang -run 'TestSkillMarkdownStaysGeneratedFromTheCatalog|TestLLMSErrorCodesSectionStaysGeneratedFromTheCatalog' -v`

Run: `just build-site` (with the node PATH if needed)

Expected: PASS. `go generate` leaves no diff; site build executes the updated
`collections` example and its wasm artifact matches the interpreter.

**Step 4: Commit**

```bash
git add AGENTS.md README.md ROADMAP.md docs/initial-language.md docs/tests.md docs/editors.md site/src/content/docs/collections.md site/src/content/docs/syntax.md site/src/content/docs/values.md site/src/content/docs/words-and-flows.md site/src/content/docs/control-flow.md site/src/content/docs/iteration.md site/src/content/docs/repl.md site/src/content/docs/compiling.md site/src/content/docs/standard-library.md site/src/content/docs/editors.md site/llms.txt
git commit -m "docs: document comprehension syntax across truth surfaces"
```

---

### Task 10: Final verification gates

**Step 1: Format and vet**

Run: `gofmt -w internal/lang/*.go internal/native/*.go internal/wasm/*.go cmd/zhex/*.go`

Run: `go vet ./...`

Expected: clean.

**Step 2: Run focused and full suites**

Run: `go test ./internal/lang ./internal/zhexrt ./internal/native ./internal/wasm ./cmd/zhex/... ./tools/site-data`

Expected: PASS.

Run: `just corpus`

Expected: PASS (documented blockers only; `collections.zhex` stays
out-of-subset with its existing first fence unless Task 7 updated it).

Run: `just test` (with
`PATH=/home/zhex/.local/share/mise/installs/node/24.20.0/bin:$PATH` if `npm`
is not on PATH)

Expected: PASS — doctests, AoC suites, `go test ./...`, and the site build.

Run: `go test ./internal/lang -run TestLawsRejectsComprehension -v`

Expected: PASS (or run `just laws` if Lean 4.36.0 is installed).

**Step 3: Drift and surface checks**

Run: `go generate ./internal/lang`

Run: `git diff --stat`

Expected: no generated diff.

Run: `git diff --stat internal/lang/codes.go internal/lang/catalog.md skills/diagnostics/SKILL.md`

Expected: empty (no new diagnostic codes).

Run: `go test ./internal/lang -run 'TestVimBuiltinsMatchHostWords|TestVSCodeBuiltinsMatchHostWords|TestHighlightQueriesBuiltinLiteralsAreHostWords|TestIndentationRulesMirrorZedAndVSCode|TestZedGrammarPinContainsTheGrammar|TestGoSourceIsFormatted' -v`

Expected: PASS.

Run: `git status --short`

Expected: clean (or commit any gofmt drift with a `chore:` commit).

**Step 4: Final commit if formatting changed**

```bash
git add -A
git commit -m "chore: gofmt Phase C comprehension changes"
```

Do not push. Report the commit range, focused/full test results, the
WebAssembly/no-new-fence confirmation, and the formatter/LSP/editor/Zed pin
behavior in the ship note.

---

## YAGNI cuts (explicitly out of Phase C)

- No generator expressions or lazy iterators; comprehensions are eager list
  construction lowered to `collect`.
- No dict/set comprehensions, no `while` clauses, no assignment expressions,
  no async/await, no `if`/`else` ternary in the element.
- No statement entries (`let`/`var`/assignment/`while`/`return`/`const`/`use`/
  `with`/`flow`) inside comprehensions; no `break`/`continue` (the language
  has none).
- No comprehension-specific empty form: `[]` remains the empty list literal
  requiring an expected `List<T>`; `[x]` remains a one-element literal;
  `[...xs]` remains a syntax error.
- No arbitrary iterables or new loop sources: `List`, `Array`, `Map` only;
  `range` and `file.stream` remain collect/loop-only and are rejected in
  comprehensions.
- No new keywords, host words, callback forms, diagnostic codes, runtime
  helpers, WAT prelude helpers, or WebAssembly fences.
- No comprehension AST node or separate checker/evaluator/emitter path: one
  lowered `collect` AST with a `comprehension` source-form flag only.

## Risks and decisions

| Risk / decision | Stance |
| --- | --- |
| List literal vs comprehension ambiguity | Detect a comprehension only when `for` follows the first element expression. `for`/`if` are already reserved, so no valid list literal changes meaning; `[]`, `[x]`, `[x, y]`, and `[x,]` stay literals; `[...xs]` stays `expected-expression`. |
| Diagnostics say `collect` | The lowering intentionally reuses `collect` messages (`collect entry has type ...`, `a Result cannot be an entry in collect`, `collect exceeds element limit`). Spans point at the original comprehension element/filter/source tokens; no new codes or message renames. |
| Multiple generators and filters | Grammar accepts `for ... if*` repeated, interleaved left-to-right; right-to-left desugaring makes each `for`'s filters wrap everything after it, so inner scopes see outer bindings and filters short-circuit in source order. Pin with parse, eval, native, wasm, and engine tests. |
| Nested comprehensions | Allowed as ordinary element/source expressions because lowering produces an ordinary nested `collect` expression; nested keyword `collect` stays rejected. Backend tests include nested comprehension; if one fails, fix the shared collect emitter, not a comprehension special case. |
| Clause nesting limit | Clause count plus parser depth over 256 reports `nesting-limit` (`syntax nesting limit exceeded`) before building an over-deep entry tree; no new code. |
| Same-line LSP completions | `lineInsideBlock` excludes the declaration line, so comprehension bindings would be missing from completions inside `[...]`. Pass the comprehension flag through `collectExprBindings` to include comprehension bindings; keep indented collect blocks on the existing rule. |
| Formatter source form | The formatter is token/line-based and never AST-prints, so it naturally preserves `[...]` syntax and canonicalizes spacing (`...expr`, spaces around `for`/`in`/`if`); multiline brackets keep source line breaks. Pin single-line, splice, multiple-clause, multiline, and idempotence cases. |
| Empty/ambiguous inference | Comprehensions always have at least one element expression, so there is no empty-comprehension inference error; expected `List<T>` flows into elements/splices, otherwise the first contributing entry fixes `T`. `[]` still requires an expected type. |
| Guards and limit parity | All clauses reuse collect `for` guards and hidden builder checks; a limit failure discards the builder and keeps earlier effects, and `try` propagation releases guards on every exit. Differential fixtures include guard failure and limit failure. |
| Backend fences | None added. All comprehension forms compile in interpreter, browser engine, native, and WebAssembly via existing collect lowering; checked `list.*` fences stay unchanged. If a backend fails a comprehension fixture, repair the shared collect path rather than adding a comprehension fence. |
| Keyword/editor collisions | No new keywords; `for`, `if`, and `...` are already reserved/highlighted. Tree-sitter grammar adds comprehension clauses; Vim/VS Code lists stay untouched; Zed pin moves in the commit after the grammar commit and `just zed-prepare` runs. |
| Laws exporter | Comprehension lowers to collect, so the existing collect walkers traverse it and `ExportLeanLaw` rejects it with `lawUnsupported` naming `collect`; pin with `TestLawsRejectsComprehensionAsCollect`. |
| No new codes/host words | `codes.go`, `catalog.md`, generated agent docs, and `docs/standard-library-plan.md`'s 160-word inventory stay unchanged; run `go generate ./internal/lang` as a drift check. |
