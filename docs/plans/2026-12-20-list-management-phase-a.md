# List Management Phase A Implementation Plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.
>
> I'm using the writing-plans skill to create this implementation plan. Work
> task-by-task in order on `main`; every commit is focused and conventional
> (`feat:`, `fix:`, `docs:`, `chore:`). Do not push. Phase A adds vocabulary
> only: no parser or syntax changes, no new diagnostic codes. The accepted
> design is [2026-12-20-list-management-design.md](2026-12-20-list-management-design.md).

**Goal:** Ship the nine approved `list.*` words (`concat`, `append-all`,
`reverse`, `remove-at`, `unique`, `try-map`, `map-indexed`, `zip-with`,
`sort-with`) across the checker, interpreter, native runtime/emitter, and
WebAssembly prelude/emitter, retire `list.select` (#318), and synchronize
every editor and truth surface.

**Architecture:** Follow the existing plain/checked collection mechanism
(`isCheckedCollectionOperation` + `failedCollection` + `effects.go`),
callback contract (partials/word values, traversal guard), and per-backend
pattern: `host.go` for the interpreter (which also backs the browser engine),
`internal/zhexrt/coll.go` + `native.go` for native, and `watprelude*.go` +
`wat.go` for WebAssembly. Checked `try`/`catch` forms stay fenced in
WebAssembly under the existing `checked list.*` rule; every plain/total form
and `list.try-map` compile there.

**Tech Stack:** Go 1.26.0, `internal/lang`, `internal/zhexrt`, WAT/WebAssembly
(`wasm-tools`), Astro site build, Vim/VS Code syntax files.

---

## Preconditions

- Repo root: `/home/zhex/Work/Zhex`, branch `main`, clean tree.
- Run commands from the repo root. Build once for CLI tests:
  `go build -o bin/zhex ./cmd/zhex`.
- `just test` needs `npm` on PATH; if missing use
  `PATH=/home/zhex/.local/share/mise/installs/node/24.20.0/bin:$PATH just test`.
- Every task ends with a commit. Do not batch commits across tasks.
- `maxCollectionElements` is `1_000_000` in `internal/lang` and `MaxElements`
  in `internal/zhexrt`; reuse them, never hard-code a new limit.

---

### Task 1: Retire `list.select` (#318)

**Files:**
- Modify: `internal/lang/check.go` (hostWords line 72, flow-callback check ~1607, typing switch ~2209/2233/2237)
- Modify: `internal/lang/host.go:219`, `internal/lang/infer_returns.go:916,1172,1181`
- Modify: `internal/lang/wat.go:2320`, `internal/lang/watnames_m2.go:122`, `internal/lang/watprelude_m2.go` (`watListSelect` helper block)
- Modify: `internal/lang/native.go:2281`
- Modify: `internal/lang/cost.go:39`, `internal/lang/profile.go:268`
- Modify: `internal/lang/select_test.go` → split; Create: `internal/lang/array_select_test.go`
- Modify: `internal/lang/wat_test.go:1190`, `internal/lang/watprelude_m2_test.go`, `internal/wasm/testdata/callbacks.zhex`
- Modify: `examples/collections.zhex`, `internal/lang/examples_test.go:47`, `tools/site-data/main_test.go:208`
- Modify: `editors/vim/syntax/zhex.vim`, `editors/vscode/syntaxes/zhex.tmLanguage.json`
- Modify truth surfaces: `AGENTS.md`, `docs/initial-language.md`, `docs/standard-library-plan.md`, `docs/syntax-examples.md`, `docs/tests.md`, `site/src/content/docs/collections.md`, `site/src/content/docs/standard-library.md`, `site/src/content/docs/performance.md`, `site/llms.txt`, `ROADMAP.md`

**Step 1: Split the test file and pin retirement**

Move the `TestArraySelect*` tests from `internal/lang/select_test.go` into
`internal/lang/array_select_test.go` unchanged (package `lang`, imports
`bytes`, `strings`, `testing`). Delete `internal/lang/select_test.go`. Add
`internal/lang/list_select_retired_test.go`:

```go
package lang

import (
	"strings"
	"testing"
)

func TestListSelectIsRetiredForFilter(t *testing.T) {
	_, err := Compile("test.zhex", "let xs = [1, 2]\nlet kept = list.select(xs, even(_))\n")
	if err == nil {
		t.Fatal("list.select compiled; expected unknown-word retirement")
	}
	msg := err.Error()
	if !strings.Contains(msg, `unknown word "list.select"`) {
		t.Fatalf("missing unknown-word first line: %v", err)
	}
	if !strings.Contains(msg, `did you mean "list.filter"?`) {
		t.Fatalf("missing did-you-mean naming list.filter: %v", err)
	}
}
```

**Step 2: Run the test to verify it fails**

Run: `go test ./internal/lang -run TestListSelectIsRetiredForFilter -v`
Expected: FAIL — `list.select` still compiles.

**Step 3: Remove the interpreter implementation**

- `check.go`: delete `"list.select"` from `hostWords`; delete it from the
  callback expected-type check (`(x.text == "list.filter" || ...)`) and from
  `case "list.map", "list.filter", "list.select", ...` and the inner
  `case "list.filter", "list.select":` (leaving `list.filter` alone).
- `host.go`: `case "list.filter", "list.select":` → `case "list.filter":`.
- `infer_returns.go`: remove `"list.select": {2, 2}` from
  `inferenceArities`; remove `"list.select"` from the filter/find/any/all
  case and inner switch.
- `cost.go`: delete the `"list.select": true` row. `profile.go`: delete the
  `"list.select": true` row.
- `wat.go`: delete `case "list.select":` block. `watnames_m2.go`: delete
  `watListSelect`. `watprelude_m2.go`: delete the `$zhex_list_select_*` helper
  bodies and update the comment listing `filter`/`select`. `native.go`:
  `case "list.filter", "list.select":` → `case "list.filter":`.
- `wat_test.go`: replace `list.select(numbers, big(_))` with
  `list.filter(numbers, big(_))` and `watListSelect` assertion with
  `watListFilter`. `watprelude_m2_test.go`: remove `watListSelect` from the
  pinned-names loop and delete/rename the JS test
  `t('list.select matches list.filter', ...)` (delete it; filter is covered).
  `internal/wasm/testdata/callbacks.zhex`: replace `list.select` with
  `list.filter`.

**Step 4: Update the example and its pins**

In `examples/collections.zhex`, change
`let short-names = list.select(names, short(_))` to
`let short-names = list.filter(names, short(_))`; update the top comment from
"select keeps..." to "filter keeps...". Output is unchanged. Confirm with:

Run: `go test ./internal/lang -run TestExamples -v`
Expected: PASS (the `collections` row output matches unchanged).

**Step 5: Update editors and truth surfaces**

- Vim: remove `list.select` from `syntax keyword zhexBuiltin`.
- VS Code: remove `select|` from the `list\.(?:...)` group.
- Docs/site: remove `list.select` references or rewrite them to `list.filter`
  in `AGENTS.md`, `docs/initial-language.md`, `docs/standard-library-plan.md`
  (inventory row, shipped note, re-derive the `hostWords` count sentence:
  it is now 151 before Phase A additions — recount the slice, do not adjust
  arithmetic), `docs/syntax-examples.md`, `docs/tests.md` (fold the
  `list.select` coverage row into `list.filter`/`array.select` rows),
  `site/src/content/docs/collections.md`,
  `site/src/content/docs/standard-library.md`,
  `site/src/content/docs/performance.md`, `site/llms.txt`, and add a
  shipped-note sentence in `ROADMAP.md` recording the #318 retirement
  (did-you-mean names `list.filter`).

**Step 6: Run the focused tests and stale-name grep**

Run: `go test ./internal/lang -run 'TestListSelectIsRetiredForFilter|TestArraySelect|TestVimBuiltinsMatchHostWords|TestVSCodeBuiltinsMatchHostWords' -v`
Expected: PASS.
Run: `grep -rn "list\.select" --exclude-dir=.git --exclude-dir=_site --exclude-dir=node_modules .`
Expected: hits only in `internal/lang/list_select_retired_test.go` and
deliberate history notes (shipped notes in `docs/standard-library-plan.md`,
`ROADMAP.md`); zero hits in code, editors, site, llms, examples, or `.zhex`
testdata.

**Step 7: Commit**

```bash
git add -A
git commit -m "feat(lang): retire list.select in favor of list.filter (#318)"
```

---

### Task 2: `list.concat`

**Files:**
- Create: `internal/lang/list_concat_test.go`
- Modify: `internal/lang/check.go` (hostWords line 72; typing switch after `list.slice`/`list.sort-by` cases ~2296)
- Modify: `internal/lang/host.go` (after `list.insert` case ~188)
- Modify: `internal/lang/infer_returns.go` (`inferenceArities` ~916; `inferenceBuiltins` switch after `list.new`)
- Modify: `internal/lang/effects.go:79`, `internal/lang/collections.go:9`

**Step 1: Write the failing test**

`internal/lang/list_concat_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListConcatFlattensOneLevelInOrder(t *testing.T) {
	source := `let a = [1, 2]
let b: List<Int> = list.new()
let c = [3]
let merged = list.concat([a, b, c])
print(list.length(merged))
print(merged[0])
print(merged[1])
print(merged[2])
print(list.length(a))
print(list.length(c))
list.append(a, 9)
print(merged[0])
print(a[0])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n1\n2\n3\n2\n1\n1\n1\n" {
		t.Fatal(out.String())
	}
}

func TestListConcatEmptyNeedsExpectedType(t *testing.T) {
	var out bytes.Buffer
	if err := Run("test.zhex", "let xs = list.concat([])\n", strings.NewReader(""), &out); err == nil ||
		!strings.Contains(err.Error(), "expected List type") {
		t.Fatalf("wanted expected-type diagnostic, got %v", err)
	}
	source := "let xs: List<Int> = list.concat([])\nprint(list.length(xs))\n"
	out.Reset()
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n" {
		t.Fatal(out.String())
	}
}

func TestListConcatLimitFailsBeforeAllocatingChecked(t *testing.T) {
	source := `let big: List<Int> = list.new()
for n in range(0, 600000)
    list.append(big, n)
let failed = list.concat([big, big]) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(failed))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "collection-limit\nlist.concat\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListConcatRejectsWrongTypes(t *testing.T) {
	cases := []string{
		"let xs = list.concat(5)\n",
		"let xs = list.concat([1, 2])\n",
		"let xs = list.concat([[1], [\"a\"]])\n",
		"let xs = list.concat([[1]], [[2]])\n",
	}
	for _, source := range cases {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid concat: %q", source)
		}
	}
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListConcat -v`
Expected: FAIL with `unknown word "list.concat"`.

**Step 3: Register the word and implement the interpreter**

`check.go` `hostWords`: insert `"list.concat"` before `"list.map"`.
`check.go` typing switch (add a case before `case "list.length"`):

```go
case "list.concat":
	if len(args) != 1 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.concat requires 1 argument, found %d", len(args))
	}
	kind, outer, ok := collectionInner(args[0])
	if !ok || kind != "List" {
		return "", errorAt(x.pos, CodeArgumentType, "list.concat requires a List of Lists")
	}
	innerKind, element, ok := collectionInner(outer)
	if !ok || innerKind != "List" {
		return "", errorAt(x.pos, CodeArgumentType, "list.concat requires a List of Lists")
	}
	_ = element
	params, result = args, valueType("Result<List<"+string(element)+">, Error>")
```

Wait: the checked-result type is derived from the list element, so construct it
as `valueType("Result<List<" + string(element) + ">, Error>")`. To reject an
ambiguous empty outer `[]` the checker needs an expected-type path: empty list
literals get their type from the expected parameter type. Add to the expected
argument block (~1560) before the argument is checked:

```go
if x.text == "list.concat" && i == 0 {
	kind, inner, ok := collectionInner(c.expected)
	if ok && kind == "List" {
		expected = valueType("List<" + string(inner) + ">")
	}
}
```

The contextual expected type flows into the empty outer literal `[]` through
the existing empty-list check (`empty list requires an expected List type`,
`argument-type`); with `let xs: List<Int> = list.concat([])` the expected
`List<List<Int>>` reaches the literal and it checks as an empty list of lists.
No custom empty-outer message is needed — the existing empty-list diagnostic
satisfies "empty outer needs expected type".

`host.go` (add after `list.insert`):

```go
case "list.concat":
	total := 0
	for _, outer := range args[0].list.items {
		if outer.list == nil {
			return value{}, errorAt(x.pos, CodeUnsupportedCode, "list.concat expected a List of Lists")
		}
		if len(outer.list.items) > maxCollectionElements-total {
			return failedCollection(x.pos, CodeCollectionLimit, "list.concat", "list exceeds element limit", nil), nil
		}
		total += len(outer.list.items)
	}
	items := make([]value, 0, total)
	for _, outer := range args[0].list.items {
		items = append(items, outer.list.items...)
	}
	return value{result: &inputResult{value: value{list: &listValue{items: items}}}}, nil
```

`infer_returns.go` `inferenceArities`: add `"list.concat": {1, 1}`.
`inferenceBuiltins` switch (add before `list.new`):

```go
case "list.concat":
	element := freshType()
	if len(args) > 0 {
		s.equal(args[0], namedType("List", namedType("List", element)), x.pos)
	}
	if checked {
		return namedType("Result", namedType("List", element), namedType("Error"))
	}
	return namedType("List", element)
```

`collections.go`: add `name == "list.concat"` to
`isCheckedCollectionOperation`. `effects.go`: add `"list.concat"` to the
checked-family case list at line 79.

**Step 4: Run the test to verify it passes**

Run: `go test ./internal/lang -run TestListConcat -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/effects.go internal/lang/collections.go internal/lang/list_concat_test.go
git commit -m "feat(lang): add list.concat with checked collection-limit form"
```

---

### Task 3: `list.append-all`

**Files:**
- Create: `internal/lang/list_append_all_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`, `internal/lang/effects.go`, `internal/lang/collections.go`

**Step 1: Write the failing test**

`internal/lang/list_append_all_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListAppendAllMutatesReceiverAndReturnsIt(t *testing.T) {
	source := `let xs = [1, 2]
let ys = [3, 4]
let same = list.append-all(xs, ys)
print(list.length(xs))
print(list.length(ys))
print(same[3])
list.append(same, 5)
print(list.length(xs))
let none: List<Int> = list.new()
let kept = list.append-all(xs, none)
list.append(kept, 6)
print(list.length(xs))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n2\n4\n5\n6\n" {
		t.Fatal(out.String())
	}
}

func TestListAppendAllSelfAliasSnapshotsCurrentItems(t *testing.T) {
	source := `let xs = [1, 2]
list.append-all(xs, xs)
print(list.length(xs))
print(xs[0])
print(xs[3])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n1\n2\n" {
		t.Fatal(out.String())
	}
}

func TestListAppendAllGuardsBeforeChangeAndCheckedLimit(t *testing.T) {
	source := `let xs = [1, 2]
for v in xs
    let failed = list.append-all(xs, [9]) catch problem
        print(error.code(problem))
        xs
    print(list.length(failed))
print(list.length(xs))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "collection-iterating\n2\n2\n" {
		t.Fatal(out.String())
	}
	// plain failure leaves the list unchanged
	plain := "let xs = [1]\nfor v in xs\n    list.append-all(xs, [2])\n"
	if err := Run("test.zhex", plain, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted collection-iterating, got %v", err)
	}
}

func TestListAppendAllRejectsMismatchedLists(t *testing.T) {
	for _, source := range []string{
		"let xs = list.append-all([1], [\"a\"])\n",
		"let xs = list.append-all(1, [2])\n",
		"let xs = list.append-all([1])\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid append-all: %q", source)
		}
	}
}
```

(For the limit case, add a Go-level test in the same file following
`TestListLimitsAndActiveGuardLeaveDataUnchanged` in
`internal/lang/rich_values_test.go` — it is faster than a million-element
program loop:

```go
func TestListAppendAllLimitLeavesDataUnchanged(t *testing.T) {
	full := &listValue{items: make([]value, maxCollectionElements-1)}
	items := &listValue{items: []value{{number: zhexrt.I64(2)}, {number: zhexrt.I64(3)}}}
	r := runtime{}
	call := &expression{text: "list.append-all", pos: position{file: "test.zhex", line: 1, column: 1}}
	result, err := r.builtin(call, []value{{list: full}, {list: items}})
	if err != nil || result.result == nil || result.result.err == nil || result.result.err.(*diagnostic).code != CodeCollectionLimit || len(full.items) != maxCollectionElements-1 {
		t.Fatalf("limit failure: %v %+v", err, result)
	}
}
```

Keep the program-level checked test too, asserting `collection-limit` with
operation `list.append-all` and an unchanged receiver length.)

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListAppendAll -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

`check.go` `hostWords`: add `"list.append-all"`. Typing case:

```go
case "list.append-all":
	if len(args) != 2 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.append-all requires 2 arguments, found %d", len(args))
	}
	kind, inner, ok := collectionInner(args[0])
	kind2, inner2, ok2 := collectionInner(args[1])
	if !ok || kind != "List" || !ok2 || kind2 != "List" || inner != inner2 {
		return "", errorAt(x.pos, CodeArgumentType, "list.append-all requires two Lists with the same element type")
	}
	if inner == errorType && x.args[1].binding != nil && x.args[1].binding.errorFamily != "" && x.args[1].binding.errorFamily != "Error" {
		return "", errorAt(x.pos, CodeArgumentType, "convert concrete errors with error.wrap before storing them")
	}
	params, result = args, valueType("Result<"+string(args[0])+", Error>")
```

Expected-argument block: when `x.text == "list.append-all"` and `i == 1` and
`len(args) > 0`, set `expected = args[0]` (helps empty second list).

`host.go`:

```go
case "list.append-all":
	receiver := args[0].list
	if receiver.active > 0 {
		return failedCollection(x.pos, CodeCollectionIterating, "list.append-all", "collection is being iterated", nil), nil
	}
	snapshot := append([]value(nil), args[1].list.items...)
	if len(snapshot) > maxCollectionElements-len(receiver.items) {
		return failedCollection(x.pos, CodeCollectionLimit, "list.append-all", "list exceeds element limit", nil), nil
	}
	receiver.items = append(receiver.items, snapshot...)
	return value{result: &inputResult{value: args[0]}}, nil
```

`infer_returns.go`: `inferenceArities` add `"list.append-all": {2, 2}`;
`inferenceBuiltins`:

```go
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
```

`collections.go`: add `name == "list.append-all"`; `effects.go`: add
`"list.append-all"`.

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListAppendAll -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/effects.go internal/lang/collections.go internal/lang/list_append_all_test.go
git commit -m "feat(lang): add list.append-all with guard and limit prechecks"
```

---

### Task 4: `list.reverse`

**Files:**
- Create: `internal/lang/list_reverse_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`

**Step 1: Write the failing test**

`internal/lang/list_reverse_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListReverseFreshCopySharedElements(t *testing.T) {
	source := `let inner = [1, 2]
let xs = [inner, [3]]
let rev = list.reverse(xs)
print(list.length(rev))
print(rev[0][0])
list.append(inner, 9)
print(rev[1][0])
print(xs[0][0])
list.append(rev, [4])
print(list.length(xs))
let empty: List<Int> = list.new()
print(list.length(list.reverse(empty)))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n3\n3\n1\n2\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListReverseIsTotalAndRejectsTry(t *testing.T) {
	if _, err := Compile("test.zhex", "let xs = list.reverse([1, 2]) try\n"); err == nil ||
		!strings.Contains(err.Error(), "try requires a Result") {
		t.Fatalf("wanted try rejection, got %v", err)
	}
	if _, err := Compile("test.zhex", "let xs = list.reverse(1)\n"); err == nil {
		t.Fatal("accepted non-list")
	}
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListReverse -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

- `check.go`: hostWords add `"list.reverse"`; typing case requires one List
  arg and returns `args[0]` (`list.reverse requires a List`).
- `host.go`:

```go
case "list.reverse":
	source := args[0].list
	items := make([]value, len(source.items))
	for i, item := range source.items {
		items[len(source.items)-1-i] = item
	}
	return value{list: &listValue{items: items}}, nil
```

- `infer_returns.go`: arity `{1, 1}`; inference:
  `element := freshType(); s.equal(args[0], namedType("List", element), x.pos); return namedType("List", element)`.
- No `collections.go`/`effects.go` change (total word).

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListReverse -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/list_reverse_test.go
git commit -m "feat(lang): add list.reverse"
```

---

### Task 5: `list.remove-at`

**Files:**
- Create: `internal/lang/list_remove_at_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`, `internal/lang/effects.go`, `internal/lang/collections.go`

**Step 1: Write the failing test**

`internal/lang/list_remove_at_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListRemoveAtNegativeIndexAndIdentity(t *testing.T) {
	source := `let xs = [10, 20, 30, 40]
let same = list.remove-at(xs, -1)
print(list.length(xs))
print(same[2])
list.remove-at(xs, -4)
print(list.length(xs))
print(xs[0])
list.remove-at(xs, 1)
print(xs[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n30\n2\n20\n30\n" {
		t.Fatal(out.String())
	}
}

func TestListRemoveAtOutOfRangeLeavesListUnchanged(t *testing.T) {
	source := `let xs = [1, 2]
let failed = list.remove-at(xs, 2) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    xs
print(list.length(failed))
print(list.length(xs))
let empty: List<Int> = list.new()
let bad = list.remove-at(empty, 0) catch problem
    print(error.code(problem))
    empty
print(list.length(bad))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "list-range\nlist.remove-at\n2\n2\nlist-range\n" {
		t.Fatal(out.String())
	}
	if err := Run("test.zhex", "let xs = [1]\nlist.remove-at(xs, 1)\n", strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "list-range") {
		t.Fatalf("wanted plain list-range, got %v", err)
	}
}

func TestListRemoveAtGuardBeforeChange(t *testing.T) {
	source := `let xs = [1, 2]
for v in xs
    let failed = list.remove-at(xs, 0) catch problem
        print(error.code(problem))
        xs
    print(list.length(failed))
print(xs[0])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "collection-iterating\n2\n1\n" {
		t.Fatal(out.String())
	}
}

func TestListRemoveAtRejectsWrongTypes(t *testing.T) {
	for _, source := range []string{
		"let xs = list.remove-at([1], \"0\")\n",
		"let xs = list.remove-at(1, 0)\n",
		"let xs = list.remove-at([1])\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid remove-at: %q", source)
		}
	}
}
```

(The `t.Fatalf` call is standard Go testing; keep the test as written.)

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListRemoveAt -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

`check.go`: hostWords add `"list.remove-at"`. Typing case:

```go
case "list.remove-at":
	if len(args) != 2 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.remove-at requires 2 arguments, found %d", len(args))
	}
	kind, _, ok := collectionInner(args[0])
	if !ok || kind != "List" || args[1] != intType {
		return "", errorAt(x.pos, CodeArgumentType, "list.remove-at requires a List and an Int index")
	}
	params, result = args, valueType("Result<"+string(args[0])+", Error>")
```

`host.go`:

```go
case "list.remove-at":
	receiver := args[0].list
	if receiver.active > 0 {
		return failedCollection(x.pos, CodeCollectionIterating, "list.remove-at", "collection is being iterated", nil), nil
	}
	idx, ok := resolveIndex(args[1].number, int64(len(receiver.items)))
	if !ok {
		return failedCollection(x.pos, CodeListRange, "list.remove-at", "list index is out of range", map[string]string{"index": zhexrt.Str(args[1].number), "length": strconv.Itoa(len(receiver.items))}), nil
	}
	receiver.items = append(receiver.items[:idx], receiver.items[idx+1:]...)
	return value{result: &inputResult{value: args[0]}}, nil
```

`infer_returns.go`: arity `{2, 2}`; inference:

```go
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
```

`collections.go`: add `name == "list.remove-at"`; `effects.go`: add
`"list.remove-at"`.

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListRemoveAt -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/effects.go internal/lang/collections.go internal/lang/list_remove_at_test.go
git commit -m "feat(lang): add list.remove-at with negative index and guard"
```

---

### Task 6: `list.unique`

**Files:**
- Create: `internal/lang/list_unique_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`

**Step 1: Write the failing test**

`internal/lang/list_unique_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListUniqueFirstOccurrenceOrderIntsAndStrings(t *testing.T) {
	source := `let nums = list.unique([2, 1, 2, 3, 1])
print(list.length(nums))
print(nums[0])
print(nums[1])
print(nums[2])
let words = list.unique(["b", "a", "b", "c", "a"])
print(list.length(words))
print(words[0])
print(words[1])
print(words[2])
let source = [1, 1]
let kept = list.unique(source)
list.append(kept, 9)
print(list.length(source))
print(list.length(kept))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3\n2\n1\n3\n3\nb\na\nc\n2\n3\n" {
		t.Fatal(out.String())
	}
}

func TestListUniqueRejectsOtherTypesAndTry(t *testing.T) {
	for _, source := range []string{
		"let xs = list.unique([true, false])\n",
		"let xs = list.unique([[1], [1]])\n",
		"let xs = list.unique(1)\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil ||
			!strings.Contains(err.Error(), "list.unique requires a List<Int> or List<String>") {
			t.Fatalf("wanted constrained-overload diagnostic for %q, got %v", source, err)
		}
	}
	if _, err := Compile("test.zhex", "let xs = list.unique([1]) try\n"); err == nil ||
		!strings.Contains(err.Error(), "try requires a Result") {
		t.Fatalf("wanted try rejection, got %v", err)
	}
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListUnique -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

`check.go` typing case modeled on `list.contains`:

```go
case "list.unique":
	if len(args) != 1 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.unique requires 1 argument, found %d", len(args))
	}
	kind, inner, ok := collectionInner(args[0])
	if !ok || kind != "List" || (inner != intType && inner != stringType) {
		return "", valueError(x.pos, x.args[0], CodeArgumentType, fmt.Sprintf("list.unique requires a List<Int> or List<String>, found %s", args[0]), "test other element types with list.any and a predicate, or use a set", x.args[0])
	}
	params, result = args, args[0]
```

`host.go`:

```go
case "list.unique":
	source := args[0].list
	_, inner, _ := collectionInner(x.inputType)
	items := make([]value, 0, len(source.items))
	for _, item := range source.items {
		seen := false
		for _, kept := range items {
			if (inner == stringType && item.text == kept.text) || (inner != stringType && item.number == kept.number) {
				seen = true
				break
			}
		}
		if !seen {
			items = append(items, item)
		}
	}
	return value{list: &listValue{items: items}}, nil
```

`infer_returns.go`: arity `{1, 1}`; inference: `element := freshType();
s.equal(args[0], namedType("List", element), x.pos); return namedType("List", element)`
(the constrained overload is enforced by the checking pass, as with
`list.contains`).

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListUnique -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/list_unique_test.go
git commit -m "feat(lang): add list.unique for Int and String lists"
```

---

### Task 7: `list.map-indexed`

**Files:**
- Create: `internal/lang/list_map_indexed_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`

**Step 1: Write the failing test**

`internal/lang/list_map_indexed_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListMapIndexedPassesZeroBasedIndex(t *testing.T) {
	source := `word label(i: Int, name: String) -> String
    int.to-string(i) + ":" + name
word tag(i: Int, n: Int) -> String
    int.to-string(i) + ":" + int.to-string(n)
let out = list.map-indexed(["a", "b", "c"], label(_, _))
print(out[0])
print(out[1])
print(out[2])
let tagged = list.map-indexed([10, 20], tag(_, _))
print(tagged[0])
print(tagged[1])
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0:a\n1:b\n2:c\n0:10\n1:20\n" {
		t.Fatal(out.String())
	}
}

func TestListMapIndexedGuardAndRejectsResultCallback(t *testing.T) {
	guard := `word touch(i: Int, n: Int) -> Int
    list.append(source, n)
    n
let source = [1, 2]
let out = list.map-indexed(source, touch(_, _))
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
	bad := "word parse(s: String) -> Result<Int, Error>\n    ok(text.to-int(s) try)\nlet out = list.map-indexed([\"1\"], parse(_))\n"
	if _, err := Compile("test.zhex", bad); err == nil ||
		!strings.Contains(err.Error(), "a Result cannot be returned from a callback") {
		t.Fatalf("wanted Result callback rejection, got %v", err)
	}
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListMapIndexed -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

`check.go`: hostWords add `"list.map-indexed"`. Typing case in the callback
group (add a separate case next to `list.map`):

```go
case "list.map-indexed":
	if len(args) != 2 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.map-indexed requires 2 arguments, found %d", len(args))
	}
	kind, inner, ok := collectionInner(args[0])
	if !ok || kind != "List" {
		return "", errorAt(x.pos, CodeArgumentType, "list.map-indexed requires a List")
	}
	callbackArgs, callbackResult, callable := functionTypeParts(args[1])
	if !callable || len(callbackArgs) != 2 || callbackArgs[0] != intType || callbackArgs[1] != inner {
		return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.map-indexed requires a transform from (Int, %s), found %s", inner, args[1]), "", x.args[1])
	}
	if isResult(callbackResult) {
		return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
	}
	params, result = args, valueType("List<"+string(callbackResult)+">")
```

`host.go`:

```go
case "list.map-indexed":
	source := args[0].list
	source.active++
	defer func() { source.active-- }()
	items := make([]value, 0, len(source.items))
	for i, item := range source.items {
		mapped, err := r.callFunction(args[1].function, x.pos, value{number: zhexrt.I64(int64(i))}, item)
		if err != nil {
			return value{}, err
		}
		items = append(items, mapped)
	}
	return value{list: &listValue{items: items}}, nil
```

`infer_returns.go`: arity `{2, 2}`; inference:

```go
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
```

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListMapIndexed -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/list_map_indexed_test.go
git commit -m "feat(lang): add list.map-indexed callback word"
```

---

### Task 8: `list.zip-with`

**Files:**
- Create: `internal/lang/list_zip_with_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`

**Step 1: Write the failing test**

`internal/lang/list_zip_with_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListZipWithTruncatesToShorterAndHandlesEmpty(t *testing.T) {
	source := `word pair(a: String, b: Int) -> String
    a + ":" + int.to-string(b)
let out = list.zip-with(["a", "b", "c"], [1, 2], pair(_, _))
print(list.length(out))
print(out[0])
print(out[1])
let no-names: List<String> = list.new()
let empty: List<Int> = list.new()
print(list.length(list.zip-with(no-names, empty, pair(_, _))))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\na:1\nb:2\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListZipWithHoldsBothGuards(t *testing.T) {
	source := `word touch(a: Int, b: Int) -> Int
    list.append(left, b)
    a
let left = [1, 2]
let right = [3, 4]
let out = list.zip-with(left, right, touch(_, _))
`
	if err := Run("test.zhex", source, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted guard failure, got %v", err)
	}
	bad := "word parse(s: String) -> Result<Int, Error>\n    ok(text.to-int(s) try)\nlet out = list.zip-with([\"1\"], [1], parse(_))\n"
	if _, err := Compile("test.zhex", bad); err == nil {
		t.Fatal("accepted Result-returning combiner")
	}
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListZipWith -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

`check.go` typing case:

```go
case "list.zip-with":
	if len(args) != 3 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.zip-with requires 3 arguments, found %d", len(args))
	}
	kindA, innerA, okA := collectionInner(args[0])
	kindB, innerB, okB := collectionInner(args[1])
	if !okA || kindA != "List" || !okB || kindB != "List" {
		return "", errorAt(x.pos, CodeArgumentType, "list.zip-with requires two Lists and a combiner")
	}
	callbackArgs, callbackResult, callable := functionTypeParts(args[2])
	if !callable || len(callbackArgs) != 2 || callbackArgs[0] != innerA || callbackArgs[1] != innerB {
		return "", valueError(x.pos, x.args[2], CodeArgumentType, fmt.Sprintf("argument 3 of list.zip-with requires a combiner from (%s, %s), found %s", innerA, innerB, args[2]), "", x.args[2])
	}
	if isResult(callbackResult) {
		return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
	}
	params, result = args, valueType("List<"+string(callbackResult)+">")
```

`host.go`:

```go
case "list.zip-with":
	a, b := args[0].list, args[1].list
	a.active++
	defer func() { a.active-- }()
	b.active++
	defer func() { b.active-- }()
	n := len(a.items)
	if len(b.items) < n {
		n = len(b.items)
	}
	items := make([]value, 0, n)
	for i := 0; i < n; i++ {
		combined, err := r.callFunction(args[2].function, x.pos, a.items[i], b.items[i])
		if err != nil {
			return value{}, err
		}
		items = append(items, combined)
	}
	return value{list: &listValue{items: items}}, nil
```

`infer_returns.go`: arity `{3, 3}`; inference:

```go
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
```

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListZipWith -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/list_zip_with_test.go
git commit -m "feat(lang): add list.zip-with combiner word"
```

---

### Task 9: `list.sort-with`

**Files:**
- Create: `internal/lang/list_sort_with_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`

**Step 1: Write the failing test**

`internal/lang/list_sort_with_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListSortWithStableComparatorCopy(t *testing.T) {
	source := `word by-parity(a: Int, b: Int) -> Int
    (a % 2) - (b % 2)
let nums = [4, 1, 2, 3]
let sorted = list.sort-with(nums, by-parity(_, _))
print(sorted[0])
print(sorted[1])
print(sorted[2])
print(sorted[3])
print(nums[0])
list.append(sorted, 9)
print(list.length(nums))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "4\n2\n1\n3\n4\n4\n" {
		t.Fatal(out.String())
	}
}

func TestListSortWithDoesNotCompareEmptyOrSingle(t *testing.T) {
	source := `word noisy(a: Int, b: Int) -> Int
    print("compare")
    a - b
let empty: List<Int> = list.new()
print(list.length(list.sort-with(empty, noisy(_, _))))
print(list.length(list.sort-with([7], noisy(_, _))))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "0\n1\n" {
		t.Fatal(out.String())
	}
}

func TestListSortWithRejectsWrongComparatorAndResult(t *testing.T) {
	if _, err := Compile("test.zhex", "let xs = list.sort-with([1], 2)\n"); err == nil {
		t.Fatal("accepted non-callback comparator")
	}
	bad := "word parse(a: Int, b: Int) -> Result<Int, Error>\n    ok(a)\nlet xs = list.sort-with([1], parse(_, _))\n"
	if _, err := Compile("test.zhex", bad); err == nil ||
		!strings.Contains(err.Error(), "a Result cannot be returned from a callback") {
		t.Fatalf("wanted Result comparator rejection, got %v", err)
	}
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListSortWith -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

Add `"sort"` to `internal/lang/host.go`'s import list (it is not there today).
`check.go`: hostWords add `"list.sort-with"`; expected-arg block add:

```go
if x.text == "list.sort-with" && i == 1 && len(args) > 0 {
	if _, inner, ok := collectionInner(args[0]); ok {
		expected = functionType([]valueType{inner, inner}, intType)
	}
}
```

Typing case (after `list.sort-by`):

```go
case "list.sort-with":
	if len(args) != 2 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.sort-with requires 2 arguments, found %d", len(args))
	}
	kind, inner, ok := collectionInner(args[0])
	if !ok || kind != "List" {
		return "", errorAt(x.pos, CodeArgumentType, "list.sort-with requires a List")
	}
	callbackArgs, callbackResult, callable := functionTypeParts(args[1])
	if !callable || len(callbackArgs) != 2 || callbackArgs[0] != inner || callbackArgs[1] != inner {
		return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("list.sort-with requires a comparator from (%s, %s), found %s", inner, inner, args[1]), "", x.args[1])
	}
	if isResult(callbackResult) {
		return "", errorAt(x.pos, CodeUnhandledResult, "a Result cannot be returned from a callback")
	}
	if callbackResult != intType {
		return "", errorAt(x.pos, CodeArgumentType, "list.sort-with comparator must return Int, found %s", callbackResult)
	}
	params, result = args, args[0]
```

`host.go`:

```go
case "list.sort-with":
	source := args[0].list
	source.active++
	defer func() { source.active-- }()
	order := make([]int, len(source.items))
	for i := range order {
		order[i] = i
	}
	var callErr error
	sort.SliceStable(order, func(a, b int) bool {
		if callErr != nil {
			return false
		}
		cmp, err := r.callFunction(args[1].function, x.pos, source.items[order[a]], source.items[order[b]])
		if err != nil {
			callErr = err
			return false
		}
		return cmp.number.Negative()
	})
	if callErr != nil {
		return value{}, callErr
	}
	items := make([]value, len(source.items))
	for i, at := range order {
		items[i] = source.items[at]
	}
	return value{list: &listValue{items: items}}, nil
```

(Add `"sort"` to the imports in `host.go` if it is not already there. A
callback error during comparison aborts the sort and propagates; earlier
callback effects remain.)

`infer_returns.go`: arity `{2, 2}`; inference:

```go
case "list.sort-with":
	element := freshType()
	if len(args) > 0 {
		s.equal(args[0], namedType("List", element), x.pos)
	}
	if len(args) > 1 {
		s.equal(args[1], namedType("@function", element, element, namedType("Int")), x.pos)
	}
	return namedType("List", element)
```

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListSortWith -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/list_sort_with_test.go
git commit -m "feat(lang): add stable list.sort-with comparator word"
```

---

### Task 10: `list.try-map`

**Files:**
- Create: `internal/lang/list_try_map_test.go`
- Modify: `internal/lang/check.go`, `internal/lang/host.go`, `internal/lang/infer_returns.go`

**Step 1: Write the failing test**

`internal/lang/list_try_map_test.go`:

```go
package lang

import (
	"bytes"
	"strings"
	"testing"
)

func TestListTryMapStopsAtFirstErrorPreservingOrigin(t *testing.T) {
	source := `word parse(s: String) -> Result<Int, Error>
    ok(text.to-int(s) try)
let ok-list = list.try-map(["1", "2"], parse(_)) try
print(list.length(ok-list))
print(ok-list[0])
print(ok-list[1])
let empty: List<String> = list.new()
print(list.length(list.try-map(empty, parse(_)) try))
let failed = list.try-map(["1", "x", "3"], parse(_))
let outcome = failed catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(outcome))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2\n1\n2\n0\ntext-to-int\n0\n" {
		t.Fatal(out.String())
	}
}

func TestListTryMapNeverCallsLaterCallbacksAndHoldsGuard(t *testing.T) {
	source := `word noisy(s: String) -> Result<Int, Error>
    print(s)
    if s == "bad"
        err(error.new("app-bad", "bad value"))
    else
        ok(1)
let failed = list.try-map(["a", "bad", "c"], noisy(_))
let kept = failed catch problem
    print(error.code(problem))
    let fallback: List<Int> = list.new()
    fallback
print(list.length(kept))
`
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "a\nbad\napp-bad\n0\n" {
		t.Fatal(out.String())
	}
	guard := `word touch(s: String) -> Result<Int, Error>
    list.append(source, 9)
    ok(1)
let source = ["a"]
let out = list.try-map(source, touch(_))
`
	if err := Run("test.zhex", guard, strings.NewReader(""), &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "collection-iterating") {
		t.Fatalf("wanted traversal guard, got %v", err)
	}
}

func TestListTryMapRequiresResultCallback(t *testing.T) {
	for _, source := range []string{
		"word plain(n: Int) -> Int\n    n\nlet xs = list.try-map([1], plain(_))\n",
		"let xs = list.try-map([1], 2)\n",
		"let xs = list.try-map([1])\n",
	} {
		if _, err := Compile("test.zhex", source); err == nil {
			t.Fatalf("compiled invalid try-map: %q", source)
		}
	}
	// Other callback words still reject Result callbacks.
	bad := "word parse(s: String) -> Result<Int, Error>\n    ok(text.to-int(s) try)\nlet xs = list.map([\"1\"], parse(_))\n"
	if _, err := Compile("test.zhex", bad); err == nil ||
		!strings.Contains(err.Error(), "a Result cannot be returned from a callback") {
		t.Fatalf("wanted map rejection, got %v", err)
	}
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/lang -run TestListTryMap -v`
Expected: FAIL — unknown word.

**Step 3: Implement**

`check.go`: hostWords add `"list.try-map"`. Typing case:

```go
case "list.try-map":
	if len(args) != 2 {
		return "", errorAt(x.pos, CodeArgumentCount, "list.try-map requires 2 arguments, found %d", len(args))
	}
	kind, inner, ok := collectionInner(args[0])
	if !ok || kind != "List" {
		return "", errorAt(x.pos, CodeArgumentType, "list.try-map requires a List")
	}
	callbackArgs, callbackResult, callable := functionTypeParts(args[1])
	if !callable || len(callbackArgs) != 1 || callbackArgs[0] != inner {
		return "", valueError(x.pos, x.args[1], CodeArgumentType, fmt.Sprintf("argument 2 of list.try-map requires a transform from %s, found %s", inner, args[1]), "", x.args[1])
	}
	mapped, family, isRes := resultParts(callbackResult)
	if !isRes || family != "Error" {
		return "", errorAt(x.pos, CodeArgumentType, "list.try-map requires a transform returning Result<U, Error>, found %s", callbackResult)
	}
	params, result = args, valueType("Result<List<"+string(mapped)+">, Error>")
```

Do NOT add `list.try-map` to `isCheckedCollectionOperation` or `effects.go`:
it always returns a `Result`, so postfix `try` is the ordinary Result path.

`host.go`:

```go
case "list.try-map":
	source := args[0].list
	source.active++
	defer func() { source.active-- }()
	items := make([]value, 0, len(source.items))
	for _, item := range source.items {
		mapped, err := r.callFunction(args[1].function, x.pos, item)
		if err != nil {
			return value{}, err
		}
		if mapped.result == nil {
			return value{}, errorAt(x.pos, CodeUnsupportedCode, "list.try-map transform did not return a Result")
		}
		if mapped.result.err != nil {
			return value{result: &inputResult{err: mapped.result.err}}, nil
		}
		items = append(items, mapped.result.value)
	}
	return value{result: &inputResult{value: value{list: &listValue{items: items}}}}, nil
```

The callback's own error value is returned untouched, preserving code,
operation, source position, details, and causes.

`infer_returns.go`: arity `{2, 2}`; inference:

```go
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
```

**Step 4: Run tests**

Run: `go test ./internal/lang -run TestListTryMap -v`
Expected: PASS.

**Step 5: Commit**

```bash
git add internal/lang/check.go internal/lang/host.go internal/lang/infer_returns.go internal/lang/list_try_map_test.go
git commit -m "feat(lang): add list.try-map preserving the first callback error"
```

---

### Task 11: Native runtime and emitter for all nine words

**Files:**
- Modify: `internal/zhexrt/coll.go` (add runtime functions after `ListSortByString`/`sortBy`)
- Modify: `internal/lang/native.go` (`rawBuiltinCall` list cases ~2254–2313)
- Create: `internal/native/list_words_test.go` (differential `diffCase` tests)

**Step 1: Write the failing native differential tests**

`internal/native/list_words_test.go` (use the existing `diffCase(t, name, source, stdin)`
helper in `internal/native/compile_test.go`):

```go
package native

import "testing"

func TestNativeListPhaseAWords(t *testing.T) {
	diffCase(t, "list-concat", `let merged = list.concat([[1, 2], [], [3]])
print(list.length(merged))
print(merged[2])
`, "")
	diffCase(t, "list-append-all", `let xs = [1]
let same = list.append-all(xs, [2, 3])
list.append(same, 4)
print(list.length(xs))
`, "")
	diffCase(t, "list-append-all-self", `let xs = [1, 2]
list.append-all(xs, xs)
print(list.length(xs))
print(xs[3])
`, "")
	diffCase(t, "list-reverse", `let xs = list.reverse([1, 2, 3])
print(xs[0])
print(xs[2])
`, "")
	diffCase(t, "list-remove-at", `let xs = [1, 2, 3]
list.remove-at(xs, -1)
print(list.length(xs))
print(xs[1])
let failed = list.remove-at(xs, 5) catch problem
    print(error.code(problem))
    xs
print(list.length(failed))
`, "")
	diffCase(t, "list-unique", `let xs = list.unique([2, 1, 2])
print(list.length(xs))
print(xs[1])
`, "")
	diffCase(t, "list-map-indexed", `word tag(i: Int, n: Int) -> String
    int.to-string(i) + ":" + int.to-string(n)
let xs = list.map-indexed([7, 8], tag(_, _))
print(xs[0])
print(xs[1])
`, "")
	diffCase(t, "list-zip-with", `word add(a: Int, b: Int) -> Int
    a + b
let xs = list.zip-with([1, 2, 3], [10, 20], add(_, _))
print(list.length(xs))
print(xs[1])
`, "")
	diffCase(t, "list-sort-with", `word desc(a: Int, b: Int) -> Int
    b - a
let xs = list.sort-with([1, 3, 2], desc(_, _))
print(xs[0])
print(xs[1])
print(xs[2])
`, "")
	diffCase(t, "list-try-map", `word parse(s: String) -> Result<Int, Error>
    ok(text.to-int(s) try)
let xs = list.try-map(["1", "2"], parse(_)) try
print(list.length(xs))
let failed = list.try-map(["1", "x"], parse(_))
let fallback = failed catch problem
    print(error.code(problem))
    let empty: List<Int> = list.new()
    empty
print(list.length(fallback))
`, "")
}
```

**Step 2: Run it to verify it fails**

Run: `go test ./internal/native -run TestNativeListPhaseAWords -v`
Expected: FAIL — `not-available-in-build` naming the new builtins.

**Step 3: Add the `zhexrt` runtime functions**

Append to `internal/zhexrt/coll.go`:

```go
// ListConcat flattens one level of lists in source order. The limit is
// checked from lengths before allocating.
func ListConcat[T any](pos Pos, lists *List[*List[T]]) Result[*List[T]] {
	total := 0
	for _, inner := range lists.Items {
		if len(inner.Items) > MaxElements-total {
			return collectionFailure[*List[T]](pos, "collection-limit", "list.concat", "list exceeds element limit", nil)
		}
		total += len(inner.Items)
	}
	items := make([]T, 0, total)
	for _, inner := range lists.Items {
		items = append(items, inner.Items...)
	}
	return Ok(&List[T]{Items: items})
}

// ListAppendAll appends a snapshot of items onto l after the guard and
// limit prechecks; self-alias is safe.
func ListAppendAll[T any](pos Pos, l *List[T], items *List[T]) Result[*List[T]] {
	if l.Active > 0 {
		return collectionFailure[*List[T]](pos, "collection-iterating", "list.append-all", "collection is being iterated", nil)
	}
	if len(items.Items) > MaxElements-len(l.Items) {
		return collectionFailure[*List[T]](pos, "collection-limit", "list.append-all", "list exceeds element limit", nil)
	}
	snapshot := append([]T(nil), items.Items...)
	l.Items = append(l.Items, snapshot...)
	return Ok(l)
}

// ListRemoveAt removes the element at index (negative counts from the end)
// after the guard and range prechecks; failures leave l unchanged.
func ListRemoveAt[T any](pos Pos, l *List[T], index Int) Result[*List[T]] {
	if l.Active > 0 {
		return collectionFailure[*List[T]](pos, "collection-iterating", "list.remove-at", "collection is being iterated", nil)
	}
	fail := func() Result[*List[T]] {
		return collectionFailure[*List[T]](pos, "list-range", "list.remove-at", "list index is out of range", map[string]string{"index": Str(index), "length": strconv.Itoa(len(l.Items))})
	}
	if !index.Fits64() {
		return fail()
	}
	at := index.AsInt64()
	if at < 0 {
		at += int64(len(l.Items))
	}
	if at < 0 || at >= int64(len(l.Items)) {
		return fail()
	}
	l.Items = append(l.Items[:at], l.Items[at+1:]...)
	return Ok(l)
}

// ListReverse returns a fresh reversed copy sharing elements.
func ListReverse[T any](l *List[T]) *List[T] {
	items := make([]T, len(l.Items))
	for i, item := range l.Items {
		items[len(l.Items)-1-i] = item
	}
	return &List[T]{Items: items}
}

// ListUniqueInts keeps the first occurrence of each Int in source order.
func ListUniqueInts(l *List[Int]) *List[Int] {
	items := make([]Int, 0, len(l.Items))
	for _, item := range l.Items {
		seen := false
		for _, kept := range items {
			if Cmp(item, kept) == 0 {
				seen = true
				break
			}
		}
		if !seen {
			items = append(items, item)
		}
	}
	return &List[Int]{Items: items}
}

// ListUniqueStrings keeps the first occurrence of each String in source order.
func ListUniqueStrings(l *List[string]) *List[string] {
	items := make([]string, 0, len(l.Items))
	for _, item := range l.Items {
		seen := false
		for _, kept := range items {
			if item == kept {
				seen = true
				break
			}
		}
		if !seen {
			items = append(items, item)
		}
	}
	return &List[string]{Items: items}
}

// ListMapIndexed calls f(index, item) with a zero-based Int index.
func ListMapIndexed[T, U any](l *List[T], f func(Int, T) U) *List[U] {
	l.Active++
	defer func() { l.Active-- }()
	items := make([]U, 0, len(l.Items))
	for i, item := range l.Items {
		items = append(items, f(I64(int64(i)), item))
	}
	return &List[U]{Items: items}
}

// ListZipWith pairs elements up to the shorter list, holding both guards.
func ListZipWith[A, B, C any](a *List[A], b *List[B], f func(A, B) C) *List[C] {
	a.Active++
	defer func() { a.Active-- }()
	b.Active++
	defer func() { b.Active-- }()
	n := len(a.Items)
	if len(b.Items) < n {
		n = len(b.Items)
	}
	items := make([]C, 0, n)
	for i := 0; i < n; i++ {
		items = append(items, f(a.Items[i], b.Items[i]))
	}
	return &List[C]{Items: items}
}

// ListSortWith returns a stable ascending copy ordered by the comparator sign.
func ListSortWith[T any](l *List[T], compare func(T, T) Int) *List[T] {
	l.Active++
	defer func() { l.Active-- }()
	order := make([]int, len(l.Items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return Cmp(compare(l.Items[order[a]], l.Items[order[b]]), I64(0)) < 0
	})
	items := make([]T, len(l.Items))
	for i, at := range order {
		items[i] = l.Items[at]
	}
	return &List[T]{Items: items}
}

// ListTryMap stops at the first failing callback and returns its error
// unchanged; no partial list escapes.
func ListTryMap[T, U any](l *List[T], f func(T) Result[U]) Result[*List[U]] {
	l.Active++
	defer func() {}()
	l.Active--
	items := make([]U, 0, len(l.Items))
	for _, item := range l.Items {
		mapped := f(item)
		if mapped.Err != nil {
			return Result[*List[U]]{Err: mapped.Err}
		}
		items = append(items, mapped.Value)
	}
	return Ok(&List[U]{Items: items})
}
```

Fix `ListTryMap`'s guard to the idiomatic form before committing:

```go
func ListTryMap[T, U any](l *List[T], f func(T) Result[U]) Result[*List[U]] {
	l.Active++
	defer func() { l.Active-- }()
	items := make([]U, 0, len(l.Items))
	for _, item := range l.Items {
		mapped := f(item)
		if mapped.Err != nil {
			return Result[*List[U]]{Err: mapped.Err}
		}
		items = append(items, mapped.Value)
	}
	return Ok(&List[U]{Items: items})
}
```

**Step 4: Add native emitter cases**

In `internal/lang/native.go` `rawBuiltinCall` (list words section, after
`list.sort-by`):

```go
	case "list.concat":
		need(1)
		return fmt.Sprintf("zhexrt.ListConcat(%s, %s)", pos, args[0])
	case "list.append-all":
		need(2)
		return fmt.Sprintf("zhexrt.ListAppendAll(%s, %s, %s)", pos, args[0], args[1])
	case "list.reverse":
		need(1)
		return fmt.Sprintf("zhexrt.ListReverse(%s)", args[0])
	case "list.remove-at":
		need(2)
		return fmt.Sprintf("zhexrt.ListRemoveAt(%s, %s, %s)", pos, args[0], args[1])
	case "list.unique":
		need(1)
		if x.inputType == "List<String>" {
			return fmt.Sprintf("zhexrt.ListUniqueStrings(%s)", args[0])
		}
		return fmt.Sprintf("zhexrt.ListUniqueInts(%s)", args[0])
	case "list.map-indexed":
		need(2)
		return fmt.Sprintf("zhexrt.ListMapIndexed(%s, %s)", args[0], args[1])
	case "list.zip-with":
		need(3)
		return fmt.Sprintf("zhexrt.ListZipWith(%s, %s, %s)", args[0], args[1], args[2])
	case "list.sort-with":
		need(2)
		return fmt.Sprintf("zhexrt.ListSortWith(%s, %s)", args[0], args[1])
	case "list.try-map":
		need(2)
		return fmt.Sprintf("zhexrt.ListTryMap(%s, %s)", args[0], args[1])
```

The existing `builtin`/`partialCreation` wrappers already apply
`WithOperation` for Result/checked words and `hardUnwrap` for the plain form
of checked operations (`concat`, `append-all`, `remove-at`). No new wrapper
logic is needed. Verify `internal/zhexrt/coll.go` imports `sort` and
`strconv` (both already used by `sortBy`/`ListInsert`).

**Step 5: Run the native tests**

Run: `go test ./internal/native -run TestNativeListPhaseAWords -v`
Expected: PASS. If a checked form fails with a panic instead of a diagnostic,
check that the plain wrapper uses `hardUnwrap` (it does for names in
`isCheckedCollectionOperation`).

**Step 6: Commit**

```bash
git add internal/zhexrt/coll.go internal/lang/native.go internal/native/list_words_test.go
git commit -m "feat(native): implement Phase A list words in zhexrt and the Go emitter"
```

---

### Task 12: WebAssembly prelude and emitter for the data operations

**Files:**
- Modify: `internal/lang/watnames.go`, `internal/lang/watnames_m2.go` (helper-name functions)
- Modify: `internal/lang/watprelude.go` or Create: `internal/lang/watprelude_m5.go` (append to `watPrelude` in `watprelude.go`)
- Modify: `internal/lang/wat.go` (`builtinCore` cases near `list.sort-by` ~2354; `watThunkableBuiltin` only if a new word should support builtin partials — `list.slice` is the only list word there; leave new words out unless a test requires it)
- Modify: `internal/lang/wat_test.go`, `internal/lang/watprelude_m2_test.go` (pinned names), `internal/wasm/compile_test.go` (differential rows)

**Step 1: Write failing WAT/prelude tests**

In `internal/lang/wat_test.go`, add:

```go
func TestWatListDataWords(t *testing.T) {
	wat := watOf(t, `
let merged = list.concat([[1], [2, 3]])
print(list.length(merged))
let xs = [1, 2]
list.append-all(xs, [3])
list.remove-at(xs, -1)
print(list.length(xs))
print(list.reverse(xs)[0])
print(list.unique([2, 1, 2])[1])
`)
	for _, want := range []string{
		"call $zhex_list_concat_i64",
		"call $zhex_list_append_all_i64",
		"call $zhex_list_remove_at_i64",
		"call $zhex_list_reverse_i64",
		"call $zhex_list_unique_i64",
	} {
		if !strings.Contains(wat, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestWatCheckedListWordsStayFenced(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"concat", "let xs = list.concat([[1]]) try\n", "checked list.concat is not available in this build"},
		{"append-all", "let xs = [1]\nlist.append-all(xs, [2]) try\n", "checked list.append-all is not available in this build"},
		{"remove-at", "let xs = [1]\nlist.remove-at(xs, 0) try\n", "checked list.remove-at is not available in this build"},
	} {
		_, err := CompileWat("repl", tc.source, nil, WatSkinBrowser)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: wanted %q, got %v", tc.name, tc.want, err)
		}
	}
}
```

(`CompileWat` is the seam `watOf` calls; `watOf` itself fails the test on
error, so the fence test calls `CompileWat` directly.)

In `internal/lang/watprelude_m2_test.go` `TestWatPreludeM2PinnedNames`, append
each new helper name `(func <name> ` for every specialization you emit; the
prelude test harness (`TestWatPreludeM2`) runs JS cases under Node — add a
`t('list.concat ...')` / `t('list.append-all ...')` / `t('list.remove-at ...')`
/ `t('list.reverse ...')` / `t('list.unique ...')` group covering source
order, guard, self-alias, negative index, and uniqueness.

**Step 2: Run the tests to verify they fail**

Run: `go test ./internal/lang -run 'TestWatListDataWords|TestWatCheckedListWordsStayFenced' -v`
Expected: FAIL — the emitter hits the default `watFence(x.pos, x.text)`.

**Step 3: Add prelude helpers**

Create `internal/lang/watprelude_m5.go` following `watprelude_m4.go`'s
structure, and append it to `watPrelude` in `watprelude.go`:

```go
package lang

// watPreludeM5: Phase A list vocabulary helpers (plain/total forms).
const watPreludeM5 = `
;; $zhex_list_concat_<spec>: flatten one level; sum lengths with the
;; million-element check before allocating.
(func $zhex_list_concat_i64 (param $outer (ref $zhex_list_ref)) (result (ref $zhex_list_i64))
  (local $total i32)
  (local $i i32)
  (local $n i32)
  (local $inner (ref null $zhex_list_i64))
  (local $out (ref $zhex_list_i64))
  (local $j i32)
  (local $m i32)
  (local.set $n (struct.get $zhex_list_ref $len (local.get $outer)))
  (block $counted
    (loop $count
      (br_if $counted (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $inner (ref.cast (ref $zhex_list_i64)
        (array.get $zhex_arr_ref (struct.get $zhex_list_ref $items (local.get $outer)) (local.get $i))))
      (local.set $m (struct.get $zhex_list_i64 $len (ref.as_non_null (local.get $inner))))
      (if (i32.gt_u (local.get $m) (i32.sub (i32.const 1000000) (local.get $total)))
        (then (call $zhex_fail (i32.const 8))))
      (local.set $total (i32.add (local.get $total) (local.get $m)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $count)))
  (local.set $out (call $zhex_list_new_i64))
  (local.set $i (i32.const 0))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $inner (ref.cast (ref $zhex_list_i64)
        (array.get $zhex_arr_ref (struct.get $zhex_list_ref $items (local.get $outer)) (local.get $i))))
      (local.set $m (struct.get $zhex_list_i64 $len (ref.as_non_null (local.get $inner))))
      (local.set $j (i32.const 0))
      (block $inner-done
        (loop $inner-copy
          (br_if $inner-done (i32.ge_u (local.get $j) (local.get $m)))
          (local.set $out (call $zhex_list_append_i64 (local.get $out)
            (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (ref.as_non_null (local.get $inner))) (local.get $j))))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br $inner-copy)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.get $out))

(func $zhex_list_append_all_i64 (param $dst (ref $zhex_list_i64)) (param $src (ref $zhex_list_i64)) (result (ref $zhex_list_i64))
  (local $snapshot (ref $zhex_list_i64))
  (local $i i32)
  (local $n i32)
  (if (i32.ne (struct.get $zhex_list_i64 $active (local.get $dst)) (i32.const 0))
    (then (call $zhex_fail (i32.const 10))))
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $src)))
  (if (i32.gt_u (local.get $n) (i32.sub (i32.const 1000000) (struct.get $zhex_list_i64 $len (local.get $dst))))
    (then (call $zhex_fail (i32.const 8))))
  (local.set $snapshot (call $zhex_list_new_i64))
  (block $snapped
    (loop $snap
      (br_if $snapped (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $snapshot (call $zhex_list_append_i64 (local.get $snapshot)
        (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $src)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $snap)))
  (local.set $i (i32.const 0))
  (block $appended
    (loop $append
      (br_if $appended (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $dst (call $zhex_list_append_i64 (local.get $dst)
        (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $snapshot)) (local.get $i))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $append)))
  (local.get $dst))

(func $zhex_list_remove_at_i64 (param $list (ref $zhex_list_i64)) (param $index i64) (result (ref $zhex_list_i64))
  (local $n i64)
  (local $i i32)
  (local $items (ref null $zhex_arr_i64))
  (if (i32.ne (struct.get $zhex_list_i64 $active (local.get $list)) (i32.const 0))
    (then (call $zhex_fail (i32.const 10))))
  (local.set $n (i64.extend_i32_u (struct.get $zhex_list_i64 $len (local.get $list))))
  (if (i64.lt_s (local.get $index) (i64.const 0))
    (then (local.set $index (i64.add (local.get $index) (local.get $n)))))
  (if (i64.ge_u (local.get $index) (local.get $n))
    (then (call $zhex_fail (i32.const 3))))
  (local.set $items (struct.get $zhex_list_i64 $items (local.get $list)))
  (local.set $i (i32.wrap_i64 (local.get $index)))
  (block $shifted
    (loop $shift
      (br_if $shifted (i32.ge_u (i32.add (local.get $i) (i32.const 1)) (i32.wrap_i64 (local.get $n))))
      (array.set $zhex_arr_i64 (ref.as_non_null (local.get $items)) (local.get $i)
        (array.get $zhex_arr_i64 (ref.as_non_null (local.get $items)) (i32.add (local.get $i) (i32.const 1))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $shift)))
  (struct.set $zhex_list_i64 $len (local.get $list) (i32.sub (struct.get $zhex_list_i64 $len (local.get $list)) (i32.const 1)))
  (local.get $list))

(func $zhex_list_reverse_i64 (param $src (ref $zhex_list_i64)) (result (ref $zhex_list_i64))
  (local $out (ref $zhex_list_i64))
  (local $i i32)
  (local $n i32)
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $src)))
  (local.set $out (call $zhex_list_new_i64))
  (block $done
    (loop $copy
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $out (call $zhex_list_append_i64 (local.get $out)
        (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $src))
          (i32.sub (i32.sub (local.get $n) (i32.const 1)) (local.get $i)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $copy)))
  (local.get $out))

(func $zhex_list_unique_i64 (param $src (ref $zhex_list_i64)) (result (ref $zhex_list_i64))
  (local $out (ref $zhex_list_i64))
  (local $i i32)
  (local $j i32)
  (local $n i32)
  (local $m i32)
  (local $item i64)
  (local $seen i32)
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $src)))
  (local.set $out (call $zhex_list_new_i64))
  (block $done
    (loop $scan
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $item (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $src)) (local.get $i)))
      (local.set $seen (i32.const 0))
      (local.set $m (struct.get $zhex_list_i64 $len (local.get $out)))
      (local.set $j (i32.const 0))
      (block $found-done
        (loop $find
          (br_if $found-done (i32.ge_u (local.get $j) (local.get $m)))
          (if (i64.eq (local.get $item)
                (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $out)) (local.get $j)))
            (then (local.set $seen (i32.const 1)) (br $found-done)))
          (local.set $j (i32.add (local.get $j) (i32.const 1)))
          (br $find)))
      (if (i32.eqz (local.get $seen))
        (then (local.set $out (call $zhex_list_append_i64 (local.get $out) (local.get $item)))))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $scan)))
  (local.get $out))
`
```

Replicate each helper for the other element specs by substituting the type and
array names (`i64` ↔ `i32` ↔ `ref`) and the equality operation:

- `append_all`, `remove_at`, `reverse`: all three specs (`i64`, `i32`, `ref`)
  — same bodies with `$zhex_list_<spec>`, `$zhex_arr_<spec>`,
  `$zhex_list_append_<spec>`, and array element types.
- `concat`: all three specs, with the outer list always `$zhex_list_ref`
  (its elements are `List<T>`, spec `ref`) and each inner element cast to
  `(ref $zhex_list_<spec>)`. For `spec=ref`, the inner cast is
  `(ref $zhex_list_ref)`.
- `unique`: `i64` (as above) and `ref` (compare strings by casting each
  element to `(ref $zhex_string)` and calling `$zhex_str_eq`); do not emit an
  `i32` helper because `List<Bool>` is rejected at check time (add only if the
  prelude name test expects all three; if so emit an `i32` body comparing
  `i32.eq` and never emit it from the checker).

Add name helpers to `watnames.go`:

```go
func watListConcat(s watSpec) string     { return "$zhex_list_concat_" + string(s) }
func watListAppendAll(s watSpec) string  { return "$zhex_list_append_all_" + string(s) }
func watListRemoveAt(s watSpec) string   { return "$zhex_list_remove_at_" + string(s) }
func watListReverse(s watSpec) string    { return "$zhex_list_reverse_" + string(s) }
func watListUnique(s watSpec) string     { return "$zhex_list_unique_" + string(s) }
```

**Step 4: Add emitter cases in `internal/lang/wat.go`**

In `builtinCore` (after `list.sort-by`):

```go
	case "list.concat":
		_, inner, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.line("call " + watListConcat(watSpecOf(inner)))
	case "list.append-all":
		_, inner, _ := collectionInner(x.inputType)
		spec := watSpecOf(inner)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListAppendAll(spec))
	case "list.reverse":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListReverse(watSpecOf(inner)))
	case "list.remove-at":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListRemoveAt(watSpecOf(inner)))
	case "list.unique":
		_, inner, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.line("call " + watListUnique(watSpecOf(inner)))
```

Checked forms never reach these cases: `wat.go`'s `call` and
`flowStatement` already call `watFence(x.pos, "checked "+x.text)` when
`x.checkedCollection` is true.

**Step 5: Add wasm differential rows**

In `internal/wasm/compile_test.go`, add differential fixtures (or a Go test
using the existing `TestDifferential` fixture helper) for the plain forms of
the five words; keep checked forms pinned by the fence test above. Run:

Run: `go test ./internal/lang -run 'TestWatListDataWords|TestWatCheckedListWordsStayFenced|TestWatPreludeM2' -v`
Run: `go test ./internal/wasm -run 'TestDifferential|TestCompiledDiagnostics' -v`
Expected: PASS (Node available in this environment; if Node is absent the
prelude JS test skips per its existing guard).

**Step 6: Commit**

```bash
git add internal/lang/watnames.go internal/lang/watnames_m2.go internal/lang/watprelude.go internal/lang/watprelude_m5.go internal/lang/wat.go internal/lang/wat_test.go internal/lang/watprelude_m2_test.go internal/wasm/compile_test.go
git commit -m "feat(wasm): compile Phase A list data words in the prelude"
```

---

### Task 13: WebAssembly prelude and emitter for the callback words

**Files:**
- Modify: `internal/lang/watnames_m2.go` (callback helper names)
- Modify: `internal/lang/watprelude_m2.go` or `watprelude_m5.go` (callback helpers; follow the M2 callback grid layout)
- Modify: `internal/lang/wat.go` (`builtinCore` cases for `list.map-indexed`, `list.zip-with`, `list.sort-with`, `list.try-map`)
- Modify: `internal/lang/wat_test.go`, `internal/lang/watprelude_m2_test.go`, `internal/wasm/compile_test.go`

**Step 1: Write failing tests**

Add to `internal/lang/wat_test.go`:

```go
func TestWatListCallbackWords(t *testing.T) {
	wat := watOf(t, `
word tag(i: Int, n: Int) -> String
    int.to-string(i) + ":" + int.to-string(n)
word add(a: Int, b: Int) -> Int
    a + b
word cmp(a: Int, b: Int) -> Int
    a - b
word parse(s: String) -> Result<Int, Error>
    ok(text.to-int(s) try)
let indexed = list.map-indexed([7, 8], tag(_, _))
print(indexed[0])
let zipped = list.zip-with([1, 2, 3], [10, 20], add(_, _))
print(list.length(zipped))
let sorted = list.sort-with([3, 1, 2], cmp(_, _))
print(sorted[0])
let parsed = list.try-map(["1", "2"], parse(_)) try
print(list.length(parsed))
`)
	for _, want := range []string{
		"call $zhex_list_map_indexed_i64_ref",
		"call $zhex_list_zip_with_i64_i64_i64",
		"call $zhex_list_sort_with_i64",
		"call $zhex_list_try_map_ref_i64",
	} {
		if !strings.Contains(wat, want) {
			t.Errorf("missing %q", want)
		}
	}
}
```

Plus prelude JS cases in `watprelude_m2_test.go` for: zero-based index order,
truncation to shorter and no calls when either side is empty, stable equal
elements and no comparator calls on 0/1 elements, `try-map` first-error stop
with later callbacks not invoked, and traversal guard on all four.

**Step 2: Run tests to verify they fail**

Run: `go test ./internal/lang -run TestWatListCallbackWords -v`
Expected: FAIL — default `watFence`.

**Step 3: Add callback helper names and prelude bodies**

`watnames_m2.go`:

```go
func watListMapIndexed(in, out watSpec) string {
	return "$zhex_list_map_indexed_" + string(in) + "_" + string(out)
}
func watListZipWith(a, b, out watSpec) string {
	return "$zhex_list_zip_with_" + string(a) + "_" + string(b) + "_" + string(out)
}
func watListSortWith(t watSpec) string {
	return "$zhex_list_sort_with_" + string(t)
}
func watListTryMap(in, out watSpec) string {
	return "$zhex_list_try_map_" + string(in) + "_" + string(out)
}
```

Add complete representative WAT for the i64 family in `watprelude_m5.go`
(replicate per specialization as noted):

```wat
;; map-indexed: closure signature $zhex_clo_i64_i64_r_i64 (index, item) -> out
(func $zhex_list_map_indexed_i64_i64 (param $src (ref $zhex_list_i64)) (param $clo (ref $zhex_closure)) (result (ref $zhex_list_i64))
  (local $out (ref $zhex_list_i64))
  (local $i i32)
  (local $n i32)
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $src)))
  (local.set $out (call $zhex_list_new_i64))
  (struct.set $zhex_list_i64 $active (local.get $src)
    (i32.add (struct.get $zhex_list_i64 $active (local.get $src)) (i32.const 1)))
  (block $done
    (loop $map
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $out (call $zhex_list_append_i64 (local.get $out)
        (local.get $clo)
        (i64.extend_i32_u (local.get $i))
        (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $src)) (local.get $i))
        (local.get $clo)
        (struct.get $zhex_closure $fn)
        (ref.cast (ref $zhex_clo_i64_i64_r_i64))
        (call_ref $zhex_clo_i64_i64_r_i64)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $map)))
  (struct.set $zhex_list_i64 $active (local.get $src)
    (i32.sub (struct.get $zhex_list_i64 $active (local.get $src)) (i32.const 1)))
  (local.get $out))

;; zip-with: hold both guards; loop min(len(a), len(b))
(func $zhex_list_zip_with_i64_i64_i64 (param $a (ref $zhex_list_i64)) (param $b (ref $zhex_list_i64)) (param $clo (ref $zhex_closure)) (result (ref $zhex_list_i64))
  (local $out (ref $zhex_list_i64))
  (local $i i32)
  (local $n i32)
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $a)))
  (if (i32.lt_u (struct.get $zhex_list_i64 $len (local.get $b)) (local.get $n))
    (then (local.set $n (struct.get $zhex_list_i64 $len (local.get $b)))))
  (local.set $out (call $zhex_list_new_i64))
  (struct.set $zhex_list_i64 $active (local.get $a)
    (i32.add (struct.get $zhex_list_i64 $active (local.get $a)) (i32.const 1)))
  (struct.set $zhex_list_i64 $active (local.get $b)
    (i32.add (struct.get $zhex_list_i64 $active (local.get $b)) (i32.const 1)))
  (block $done
    (loop $zip
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $out (call $zhex_list_append_i64 (local.get $out)
        (local.get $clo)
        (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $a)) (local.get $i))
        (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $b)) (local.get $i))
        (local.get $clo)
        (struct.get $zhex_closure $fn)
        (ref.cast (ref $zhex_clo_i64_i64_r_i64))
        (call_ref $zhex_clo_i64_i64_r_i64)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $zip)))
  (struct.set $zhex_list_i64 $active (local.get $a)
    (i32.sub (struct.get $zhex_list_i64 $active (local.get $a)) (i32.const 1)))
  (struct.set $zhex_list_i64 $active (local.get $b)
    (i32.sub (struct.get $zhex_list_i64 $active (local.get $b)) (i32.const 1)))
  (local.get $out))
```

For `sort-with`, reuse the stable merge-sort template already in
`watprelude_m2.go` for `list.sort-by` (`$zhex_list_sort_by_*`), but instead of
precomputed keys call the comparator closure `$zhex_clo_<t>_<t>_r_i64` during
the merge: take the left element unless
`compare(right, left) < 0` (i64 `< 0`), which preserves source order on equal
comparisons. Return a fresh list; for length 0 or 1 copy into a fresh list
without invoking the closure. Hold `$active` across the sort.

For `try-map`, emit per `(in, out)` pair (9 combos) with the callback type
`$zhex_clo_<in>_r_ref` (a Result is an eq ref) and inspect the returned
`$zhex_result`:

```wat
(func $zhex_list_try_map_i64_i64 (param $src (ref $zhex_list_i64)) (param $clo (ref $zhex_closure)) (result (ref $zhex_result))
  (local $out (ref $zhex_list_i64))
  (local $i i32)
  (local $n i32)
  (local $res (ref $zhex_result))
  (local $payload (ref null eq))
  (local $value i64)
  (local.set $n (struct.get $zhex_list_i64 $len (local.get $src)))
  (local.set $out (call $zhex_list_new_i64))
  (struct.set $zhex_list_i64 $active (local.get $src)
    (i32.add (struct.get $zhex_list_i64 $active (local.get $src)) (i32.const 1)))
  (block $done
    (loop $map
      (br_if $done (i32.ge_u (local.get $i) (local.get $n)))
      (local.set $res
        (ref.cast (ref $zhex_result)
          (local.get $clo)
          (array.get $zhex_arr_i64 (struct.get $zhex_list_i64 $items (local.get $src)) (local.get $i))
          (local.get $clo)
          (struct.get $zhex_closure $fn)
          (ref.cast (ref $zhex_clo_i64_r_ref))
          (call_ref $zhex_clo_i64_r_ref)))
      (if (struct.get $zhex_result $tag (local.get $res))
        (then
          (struct.set $zhex_list_i64 $active (local.get $src)
            (i32.sub (struct.get $zhex_list_i64 $active (local.get $src)) (i32.const 1)))
          (return (local.get $res))))
      (local.set $payload (struct.get $zhex_result $payload (local.get $res)))
      (local.set $value (struct.get $zhex_some_i64
        (ref.cast (ref $zhex_some_i64) (local.get $payload)) $value))
      (local.set $out (call $zhex_list_append_i64 (local.get $out) (local.get $value)))
      (local.set $i (i32.add (local.get $i) (i32.const 1)))
      (br $map)))
  (struct.set $zhex_list_i64 $active (local.get $src)
    (i32.sub (struct.get $zhex_list_i64 $active (local.get $src)) (i32.const 1)))
  (struct.new $zhex_result (i32.const 0) (local.get $out)))
```

For `out=i32` use `$zhex_unbox_i32` on the payload; for `out=ref` use the
payload eq reference directly (cast at the use site). If the helper budget
forces it, fence only `list.try-map` with `watFence(x.pos, x.text)` (which
produces `not-available-in-build`) and add a fence test + documentation note;
do not silently omit it.

**Step 4: Add emitter cases**

In `internal/lang/wat.go` `builtinCore` (after `list.map`/`list.sort-by`):

```go
	case "list.map-indexed":
		if _, cbResult, _ := functionTypeParts(x.args[1].typ); isUnitValue(cbResult) {
			watFence(x.pos, "callbacks with Unit results")
		}
		_, in, _ := collectionInner(x.inputType)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListMapIndexed(watSpecOf(in), watSpecOf(out)))
	case "list.zip-with":
		if _, cbResult, _ := functionTypeParts(x.args[2].typ); isUnitValue(cbResult) {
			watFence(x.pos, "callbacks with Unit results")
		}
		_, inA, _ := collectionInner(x.args[0].typ)
		_, inB, _ := collectionInner(x.args[1].typ)
		_, out, _ := collectionInner(x.typ)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.expr(x.args[2])
		e.line("call " + watListZipWith(watSpecOf(inA), watSpecOf(inB), watSpecOf(out)))
	case "list.sort-with":
		_, in, _ := collectionInner(x.inputType)
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListSortWith(watSpecOf(in)))
	case "list.try-map":
		_, in, _ := collectionInner(x.inputType)
		innerResult, _ := resultInner(x.typ)
		_, out, _ := collectionInner(innerResult) // success List<U>
		e.expr(x.args[0])
		e.expr(x.args[1])
		e.line("call " + watListTryMap(watSpecOf(in), watSpecOf(out)))
```

Use the existing `resultInner(x.typ)` helper to extract `List<U>` from
`Result<List<U>, Error>`, then `collectionInner` for `U`. The `try-map` call
returns `(ref $zhex_result)` directly; no wrapping is added by the emitter
because the word's type is already a `Result`.

**Step 5: Run the wasm tests and prelude JS tests**

Run: `go test ./internal/lang -run 'TestWatListCallbackWords|TestWatPreludeM2' -v`
Run: `go test ./internal/wasm -run 'TestDifferential|TestCompiledDiagnostics' -v`
Run: `go test ./cmd/zhex/engine -run TestEngineCorpus -v`
Expected: PASS. (If Node is unavailable the prelude JS harness skips, as it
already does on tool-less CI; the WAT pin tests still run.)

**Step 6: Commit**

```bash
git add internal/lang/watnames_m2.go internal/lang/watprelude_m5.go internal/lang/wat.go internal/lang/wat_test.go internal/lang/watprelude_m2_test.go internal/wasm/compile_test.go
git commit -m "feat(wasm): compile Phase A list callback words and try-map"
```

---

### Task 14: Editor surfaces

**Files:**
- Modify: `editors/vim/syntax/zhex.vim` (`syntax keyword zhexBuiltin` line)
- Modify: `editors/vscode/syntaxes/zhex.tmLanguage.json` (the `list\.(?:...)` group in `support.function.builtin.zhex`)

**Step 1: Update both lists**

Add the nine names to Vim's `zhexBuiltin` list (alphabetical/consistent with
neighbors): `list.concat`, `list.append-all`, `list.reverse`,
`list.remove-at`, `list.unique`, `list.try-map`, `list.map-indexed`,
`list.zip-with`, `list.sort-with`. Add the same nine to the VS Code
`list\.(?:...)` alternation (note `-` and `.` escaping style already used:
hyphenated names are literal `-`, dots are `\.` only for the namespace
prefix).

No tree-sitter grammar change: Phase A adds no keywords (`collect` arrives in
Phase B) and builtins are highlighted by the `identifier`/builtin queries, not
an explicit word list. No Zed pin move.

**Step 2: Run the drift tests**

Run: `go test ./internal/lang -run 'TestVimBuiltinsMatchHostWords|TestVSCodeBuiltinsMatchHostWords' -v`
Expected: PASS.

**Step 3: Commit**

```bash
git add editors/vim/syntax/zhex.vim editors/vscode/syntaxes/zhex.tmLanguage.json
git commit -m "feat(editors): highlight the Phase A list words"
```

---

### Task 15: Update the collections example and its pins

**Files:**
- Modify: `examples/collections.zhex`
- Modify: `internal/lang/examples_test.go:47` (`collections` want string)
- Modify: `tools/site-data/main_test.go:208` (`collections` want string)
- Modify: `docs/syntax-examples.md` (collections row and paragraph)

**Step 1: Extend the example deterministically**

Keep existing behavior and add short demonstrations of the new vocabulary
after the existing list section, for example:

```zhex
let merged = list.concat([names, ["Maya"]])
print(list.length(merged))
let extended = list.append-all([1, 2], [3, 4])
print(list.length(extended))
let reordered = list.reverse([1, 2, 3])
print(reordered[0])
let trimmed = [10, 20, 30]
list.remove-at(trimmed, -1)
print(list.length(trimmed))
let deduped = list.unique([2, 1, 2])
print(list.length(deduped))
let ranked = list.sort-with([3, 1, 2], compare(_, _))
```

Add the comparator word at the top:

```zhex
word compare(a: Int, b: Int) -> Int
    a - b
```

Use `list.map-indexed` with a named word, `list.zip-with` with a named
combiner, and a `list.try-map` call whose failure is caught with `catch` (so
the example prints a deterministic error code), e.g.:

```zhex
word parse-field(s: String) -> Result<Int, Error>
    ok(text.to-int(s) try)
let parsed = list.try-map(["1", "2"], parse-field(_)) try
print(list.length(parsed))
let refused = list.try-map(["1", "x"], parse-field(_))
let fallback = refused catch problem
    print(error.code(problem))
    let empty: List<Int> = list.new()
    empty
print(list.length(fallback))
```

**Step 2: Update the expected output in both pins**

Run the example to capture exact output:
`go run ./cmd/zhex run examples/collections.zhex`
Copy the exact stdout into the `collections` `want` in
`internal/lang/examples_test.go:47` and `tools/site-data/main_test.go:208`.
Update the `docs/syntax-examples.md` collections row/paragraph to describe the
new demonstrations (keep it accurate; the site build executes the example).

**Step 3: Run the pins**

Run: `go test ./internal/lang -run TestExamples -v`
Run: `go test ./tools/site-data -run TestExampleSpecs -v`
Expected: PASS. (The `collections` row stays out-of-subset for wasm/native
corpus gates if its first fence remains `checked list.append`; no blocker
change needed.)

**Step 4: Commit**

```bash
git add examples/collections.zhex internal/lang/examples_test.go tools/site-data/main_test.go docs/syntax-examples.md
git commit -m "docs(examples): demonstrate the Phase A list words in collections"
```

---

### Task 16: Truth surfaces (contract, inventory, site, llms, AGENTS, ROADMAP, tests)

**Files:**
- Modify: `AGENTS.md` (standard-operations bullet line 31: mutation words
  include `list.append-all`, `list.remove-at`; add the Phase A list words to
  the vocabulary summary; keep the reserved-module list unchanged; note
  `list.try-map` is the one Result-returning callback)
- Modify: `docs/initial-language.md` (list paragraph line 41: add all nine
  words with plain/checked, guard, limit, index, stability, Result-callback
  exception; update the grow-only wording if present)
- Modify: `docs/standard-library-plan.md` (rule 3 grow-only sentence amended
  to "grow-only except `list.remove-at`"; add inventory rows and shipped
  notes for the nine words and the `list.select` retirement; re-derive and
  update the `hostWords` count sentence at line 13 — expected 160 after the
  nine additions and select removal; recount from `hostWords` and write the
  actual number)
- Modify: `docs/tests.md` (coverage matrix: add/update rows for list data
  words, list callback/sort additions, `list.try-map`, and fold the select
  retirement into the array.select/filter row)
- Modify: `site/src/content/docs/collections.md` (signature table rows and
  prose for all nine words, plain/checked notes, wasm checked fence note)
- Modify: `site/src/content/docs/standard-library.md` (shipped note sentence)
- Modify: `site/src/content/docs/performance.md` (add new callback words to
  the `partial-per-element` note if the list is enumerated there)
- Modify: `site/llms.txt` (list vocabulary paragraph line 33: add the nine
  words with signatures/behaviors and the wasm checked-form fence note)
- Modify: `ROADMAP.md` (add a Done bullet for the Phase A list vocabulary;
  keep the Done/Next/Future shape)
- Run drift check: `go generate ./internal/lang` (no catalog change expected;
  `git diff --stat` must show no generated changes; if it does, inspect why)

**Step 1: Update the prose and tables**

Write accurate user-facing descriptions matching the tests: `list.concat`
(fresh one-level flatten, source order, shared elements, expected type on
empty outer, `collection-limit` before allocating, checked form);
`list.append-all` (mutates and returns receiver, guard then limit prechecks,
no-op on empty, self-alias snapshot, checked form); `list.reverse` (total
fresh copy); `list.remove-at` (mutates receiver, negative index `-length ..
length - 1`, `list-range`, guard before change, failure unchanged, checked);
`list.unique` (`List<Int>`/`List<String>` only, first-occurrence order, fresh
total); `list.try-map` (`(T)->Result<U,Error>`, stops at first error keeping
the original Error, never calls later callbacks, no partial list, empty
`ok([])`, guard held, one Result-callback exception); `list.map-indexed`
(zero-based index); `list.zip-with` (shorter length, empty if either empty);
`list.sort-with` (stable ascending by comparator sign, fresh copy, no
comparator on empty/single, inconsistent comparator deterministic but
unspecified).

**Step 2: Verify the site and docs**

Run: `go test ./internal/lang -run 'TestSkillMarkdownStaysGeneratedFromTheCatalog|TestLLMSErrorCodesSectionStaysGeneratedFromTheCatalog' -v`
Expected: PASS (no catalog changes).
Run: `just build-site` (with the node PATH if needed)
Expected: PASS; the site executes `examples/collections.zhex` at build time.

**Step 3: Commit**

```bash
git add AGENTS.md docs/initial-language.md docs/standard-library-plan.md docs/tests.md site/src/content/docs/collections.md site/src/content/docs/standard-library.md site/src/content/docs/performance.md site/llms.txt ROADMAP.md
git commit -m "docs: record the Phase A list vocabulary across truth surfaces"
```

---

### Task 17: Final verification gates

**Step 1: Format and vet**

Run: `gofmt -w internal/lang/*.go internal/zhexrt/*.go internal/native/*.go internal/wasm/*.go`
Run: `go vet ./...`
Expected: clean.

**Step 2: Run the focused and full suites**

Run: `go test ./internal/lang ./internal/zhexrt ./internal/native ./internal/wasm ./cmd/zhex/... ./tools/site-data`
Expected: PASS.
Run: `just corpus`
Expected: PASS (or only the documented blockers; `collections.zhex` remains
out-of-subset with its existing first fence).
Run: `just test` (with
`PATH=/home/zhex/.local/share/mise/installs/node/24.20.0/bin:$PATH` if `npm`
is not on PATH)
Expected: PASS — doctests, AoC suites, `go test ./...`, and the site build.

**Step 3: Stale-name and surface checks**

Run: `grep -rn "list\.select" --exclude-dir=.git --exclude-dir=_site --exclude-dir=node_modules .`
Expected: only the retirement test and deliberate history notes.
Run: `git status --short`
Expected: clean (or commit any gofmt drift with a `chore:` commit).

**Step 4: Final commit if formatting changed**

```bash
git add -A
git commit -m "chore: gofmt Phase A list changes"
```

Do not push. Report the commit range, test results, and the checked-form
WebAssembly fence in the ship note.
