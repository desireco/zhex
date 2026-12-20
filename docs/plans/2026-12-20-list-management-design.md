# List management: design for Phases A, B, and C

Date: 2026-12-20
Status: accepted design; Phase A implementation plan lives in
[2026-12-20-list-management-phase-a.md](2026-12-20-list-management-phase-a.md).

## 1. Goal and staging

Zhex lists today can grow, slice, sort, and transform through a fixed callback
vocabulary, but they cannot flatten, concatenate, remove, deduplicate, reverse,
carry an index or a second list, rank with a comparator, or stop on the first
failing transform. Construction of a list from mixed control flow requires
building it with `list.append` statements, and there is no comprehension
syntax. The owner approved a staged arc:

- **A — vocabulary, no syntax.** Nine new `list.*` words with the existing
  plain/checked mechanism, existing callback contract, and existing diagnostic
  codes. Retire `list.select` as part of #318 cleanup (bundled or separate; see
  §4).
- **B — `collect` construction block.** An expression block that builds a
  fresh `List<T>` from expression entries, `...expr` splices, `if` entries, and
  `for` entries. No new words.
- **C — comprehension syntax.** `[expr for x in xs if p]` as sugar over the
  same construction semantics. Design outline here; detailed implementation
  plan is deferred until B ships.

Each phase ships independently and keeps the language contract, interpreter,
native target, WebAssembly target, browser engine, editors, site, `llms.txt`,
`AGENTS.md`, `ROADMAP.md`, and tests in sync. No new diagnostic codes are
introduced anywhere in the arc.

## 2. Global constraints and decisions

1. **No lambdas, no iterators, no generic words.** Callbacks stay ordinary
   function values: explicit partials (`_`), word-name partials, or let-bound
   callables. No new callback form is added.
2. **No new diagnostic codes.** Reuse `argument-count`, `argument-type`,
   `unhandled-result`, `collection-limit`, `collection-iterating`, `list-range`,
   `condition-type`, `range-type`, `branch-type`, `empty-block`,
   `not-available-in-build`, and `expected-expression`.
3. **Mutation returns the receiver.** `list.append-all` and `list.remove-at`
   return the list they changed so flows thread them, matching `list.append`,
   `list.insert`, `array.resize`, `map.put`, `map.remove`, `map.into`,
   `buffer.add-line`, and `buffer.set-line`.
4. **Plain/checked collection mechanism is unchanged.** A checked operation is
   a plain call with an optional direct `try`/`catch` selecting
   `Result<..., Error>`: add the new names to
   `isCheckedCollectionOperation` (`internal/lang/collections.go`), to the
   checked-family list in `internal/lang/effects.go`, and to the inference
   switch. Plain failure is a runtime diagnostic; checked failure is a
   `Result` with the same code, operation name, and details.
5. **Grow-only principle is amended, not hidden.** `docs/standard-library-plan.md`
   rule 3 currently says "no list word removes an element" after `list.pop`
   moved to `stack.pop`. `list.remove-at` is the owner-approved exception:
   update rule 3, the shipped-notes history, and `AGENTS.md` to say lists are
   grow-only except `list.remove-at`, which removes one element by index.
6. **One-level freshness.** Fresh outer list, shared elements, unchanged
   sources for every non-mutating word; mutating words change only the receiver
   and never allocate a replacement receiver identity.
7. **Backends.** Interpreter and browser engine share `internal/lang` (engine
   imports the interpreter), so both get every word including checked forms.
   Native (`internal/lang/native.go` + `internal/zhexrt`) supports every word
   and every checked form. WebAssembly (`internal/lang/wat.go` +
   `watprelude*.go`) supports every plain/total form and `list.try-map`;
   checked `try`/`catch` forms of checked collection operations stay fenced
   with `not-available-in-build` under the existing `checked list.*` rule.
   This is the one deliberate backend fence (details in §3.10 and §5).
8. **YAGNI cuts for A.** No `list.remove-first`/`list.remove-value`, no
   `list.filter-map` that discards errors, no `list.try-fold`, no
   `list.zip` without combiner, no `List<Result<...>>`, no Result-valued user
   parameters, no generic comparator sort overload for `list.sort` (keep
   `list.sort-with` separate), no `list.reverse` in-place variant.

## 3. Phase A vocabulary

### 3.0 Shared conventions

- `hostWords` in `internal/lang/check.go` gains the nine names; the count in
  `docs/standard-library-plan.md` is re-derived from the slice, not adjusted by
  arithmetic (152 before; 161 with the nine additions, 160 after removing
  `list.select`).
- Every word has an explicit typing case in the call-checker switch in
  `internal/lang/check.go`, an entry in `inferenceArities` and
  `inferenceBuiltins` in `internal/lang/infer_returns.go`, and a partial
  application rule through the existing machinery. `list.try-map` is the only
  one whose callback may return a `Result`; all others keep the callback
  contract (a `Result`-returning callback is `unhandled-result`,
  `a Result cannot be returned from a callback`).
- Callback words hold the source list's traversal guard (`active++`/defer
  `active--` in the interpreter; `$active` increment/decrement in WAT prelude)
  across every callback, including the failing path of `list.try-map`.
- Callback words are total with respect to list limits except `list.try-map`,
  whose `Result` carries only the callback's error; the million-element limit
  is not checked on read-only transformations because the source is already
  bounded and output length is at most the source length (or the shorter input
  for `list.zip-with`).
- No word in Phase A introduces syntax; parser and formatter are untouched.

### 3.1 `list.concat(lists: List<List<T>>) -> List<T>` (checked)

- Fresh one-level flatten in source order; elements are shared; each source
  list is unchanged; the outer list is unchanged. `concat([[1, 2], [], [3]])`
  gives `[1, 2, 3]`; `concat([])` needs an expected type at check time (same
  rule as `list.new()` and empty list literals): `list.concat requires an
  expected List type` under `argument-type`. With expected `List<Int>`, it is
  `[]`.
- Limit: before allocating, sum the lengths of the source lists (using
  `maxCollectionElements`, 1,000,000). If the total exceeds the limit, fail
  `collection-limit` before allocating the result. The plain call diagnoses at
  runtime; the checked form returns `Result<List<T>, Error>` with operation
  `list.concat`, code `collection-limit`, and no partial list. The total is
  computed without trusting an oversized allocation; check each source length
  against the remaining budget.
- Nested list elements are not flattened further than one level; `T` may
  itself be a list.
- `try`/`catch` selects the checked form; rejected on other types with
  `list.concat requires a List of Lists` (`argument-type`).
- Backends: interpreter/native/wasm plain+checked (wasm plain; checked fenced
  as `checked list.concat`); no callbacks.

### 3.2 `list.append-all(values: List<T>, items: List<T>) -> List<T>` (checked, mutating)

- Mutating receiver: appends `items` in order onto `values`, returns the same
  list identity (`let same = list.append-all(xs, ys)`; `same` and `xs` are the
  same storage). `items` is unchanged.
- Prechecks before any change, in this order: traversal guard on `values`
  (`collection-iterating` if active), then limit (`collection-limit` if
  `len(values) + len(items) > maxCollectionElements`). Both failures leave
  `values` unchanged. Plain failure diagnoses; checked form returns
  `Result<List<T>, Error>` with operation `list.append-all`.
- Empty `items` is a no-op that still returns `values`; it still performs the
  guard and limit prechecks (guard failure is observable; an already-full list
  with empty items passes the limit because `len + 0 <= limit`).
- Self-alias (`list.append-all(xs, xs)`) snapshots the current items first
  (copy the source slice or its length and backing snapshot) so each original
  element is appended exactly once and the loop terminates. It doubles the
  list; the limit precheck applies to the doubled total.
- `items` may be the same list through an alias; snapshot handles it. Active
  iteration of `items` (not the receiver) is a read and is allowed; active
  iteration of `values` fails before change.
- Backends: interpreter/native/wasm plain+checked (wasm plain; checked fenced).

### 3.3 `list.reverse(values: List<T>) -> List<T>` (total)

- Fresh outer copy in reverse order; shared elements; source unchanged. Empty
  and single-element lists return a fresh empty/single list (new outer list,
  not the source identity). Total, never fails, `try`/`catch` rejected
  (`try requires a Result, found List<T>`).
- Safe during active traversal of the source (read-only, no guard mutation).
- Backends: interpreter/native/wasm plain.

### 3.4 `list.remove-at(values: List<T>, index: Int) -> List<T>` (checked, mutating)

- Mutating receiver: removes the element at `index` and returns `values`
  (same identity), shifting later elements left.
- Index law: negative indexes count from the end, valid range `-length ..
  length - 1` (same as indexed read). `-1` removes the last element; for an
  empty list the range is empty, so every index fails.
- Prechecks before any change, in this order: traversal guard on `values`
  (`collection-iterating` if active), then index range (`list-range` with
  `index` and `length` details). Any failure leaves the list unchanged (no
  shift, no length change). Plain failure diagnoses; checked form returns
  `Result<List<T>, Error>` with operation `list.remove-at`.
- `index` must fit 64 bits and the resolved position must satisfy
  `0 <= at < length`; `list.remove-at` uses the same `resolveIndex` helper as
  reads/writes.
- Removing the last element does not require reallocating the backing array in
  a way observable through aliases; aliases observe the shorter length.
- Backends: interpreter/native/wasm plain+checked (wasm plain; checked fenced).

### 3.5 `list.unique(values: List<Int>|List<String>) -> List<T>` (total)

- Constrained overload like `list.contains`/`list.sort`: accepts
  `List<Int>` or `List<String>`; other element types fail at check time with
  `list.unique requires a List<Int> or List<String>, found <type>` under
  `argument-type` (hint: use `list.any`/`list.filter` or a set for other
  element types). No `List<Bool>` overload (same cut as `list.contains`).
- First-occurrence order preserved: `[2, 1, 2, 3, 1]` gives `[2, 1, 3]`.
  Fresh outer list with shared elements; source unchanged; total (no `try`).
  String equality is exact code-point equality, matching `==` and
  `list.contains`.
- Linear scan is acceptable for Phase A (YAGNI: no host hash structure in
  wasm prelude); the same million-element source bound applies as any list.
  Performance note: O(n²) on huge duplicate-heavy lists; revisit only with a
  measured workload.
- Backends: interpreter/native/wasm plain (i64 compares; string refs compare
  with `$zhex_str_eq`).

### 3.6 `list.try-map(values: List<T>, transform: (T)->Result<U,Error>) -> Result<List<U>,Error>`

- New word, not a signature change to `list.map`. `transform` is a callback
  whose return type is explicitly a `Result<U, Error>` (concrete family must
  be `Error`, the one error family; a concrete-family Result is rejected with
  the existing family rule/`argument-type` before effects). This is the one
  documented exception to "a Result cannot be returned from a callback"; the
  checker typing case for `list.try-map` accepts it, and every other callback
  word keeps rejecting it with `unhandled-result`.
- Stops at the first failing callback, preserving the original error's
  code/operation/file/line/column/details and cause chain: the returned
  failure is the callback's own `Error` value, not a re-wrapped
  `list.try-map` diagnostic. Later callbacks are never called. No partial
  list is exposed; earlier callback effects remain (no transaction promise).
- Empty list gives `ok([])` without calling `transform`. Success returns
  `ok(List<U>)` with a fresh outer list, shared elements, source unchanged.
- The source holds its traversal guard for the whole call (including while
  `transform` runs and on the failing path).
- The result is a `Result<List<U>, Error>`; `try`/`catch` handle it like any
  fallible word. It is NOT a checked collection operation (there is no plain
  form to select), so `isCheckedCollectionOperation` does not include it and
  `try` on its result is ordinary postfix `try`. Partial application works
  like other callback words (e.g. `list.try-map _, parse(_)`), and the
  callback partial's function type is `(T) -> Result<U, Error>`.
- Return inference: `inferenceBuiltins` needs a special solver case (fresh
  `T` and `U`, function type `(T) -> Result<U, Error>`, result
  `Result<List<U>, Error>`), and `list.try-map` joins the arity table.
- Backends: interpreter/native fully; wasm via a prelude helper that invokes
  the existing ref-returning closure row, casts the returned value to
  `$zhex_result`, returns the same Result on failure, and appends the payload
  on success. No new closure grid row is needed because a Result is an eq
  subtype and `watSpecOf(Result)` is `ref`; if the helper proves too costly in
  implementation, fence only `list.try-map` in wasm with
  `not-available-in-build` naming the word and record it in the plan's fence
  table — do not fence it silently.

### 3.7 `list.map-indexed(values: List<T>, transform: (Int,T)->U) -> List<U>`

- Calls `transform(index, item)` once per element left to right with zero-based
  `Int` index, holding the source traversal guard; fresh outer list, shared
  elements, source unchanged. Existing callback contract (Result-returning
  transform rejected `unhandled-result`; wrong arity/type `argument-type`).
- Existing closure grid already has `(i64, spec) -> spec` rows; wasm helper
  family is 3×3 specializations.
- Backends: interpreter/native/wasm plain.

### 3.8 `list.zip-with(a: List<A>, b: List<B>, combine: (A,B)->C) -> List<C>`

- Pairs elements by position up to the shorter length; result length is
  `min(len(a), len(b))`; empty if either list is empty (and `combine` is not
  called). Holds both sources' traversal guards while `combine` runs (both are
  read during iteration; mutation of either through an alias fails
  `collection-iterating` before change). Fresh outer list, shared elements,
  sources unchanged. Existing callback contract; `combine` receives `(a[i],
  b[i])` in that order.
- Wasm helper family 3×3×3 specializations (27), mechanical from the fold
  pattern.
- Backends: interpreter/native/wasm plain.

### 3.9 `list.sort-with(values: List<T>, compare: (T,T)->Int) -> List<T>`

- Returns a stable ascending copy: comparator sign decides order (`< 0` means
  first argument sorts before second; `> 0` after; `0` equal). Equal elements
  keep source order. Fresh outer list, shared elements, source unchanged.
  Holds the source traversal guard while comparisons run. Existing callback
  contract (Result-returning comparator rejected).
- Empty or single-element list returns a fresh copy without calling
  `compare` (observable through callback effects).
- Inconsistent comparator (non-transitive / contradictory signs) is
  deterministic for a given implementation but unspecified in the contract;
  document that no error is raised and no ordering promise is made beyond
  termination and a permutation of the input. Use a stable sort
  (`sort.SliceStable` in interpreter/native; prelude's stable merge-sort
  pattern from `list.sort` in wasm) so equal-comparing elements stay in source
  order.
- Comparator returns `Int`; wasm helper family 3×3 (T spec × T spec, result
  i64).
- Backends: interpreter/native/wasm plain.

### 3.10 Backend fences

| Surface | Interpreter | Browser engine | Native | WebAssembly |
| --- | --- | --- | --- | --- |
| Plain/total forms of all nine words | yes | yes (same code) | yes (`zhexrt`) | yes (prelude helpers) |
| Checked `try`/`catch` of `list.concat`, `list.append-all`, `list.remove-at` | yes | yes | yes | **fenced** `not-available-in-build`, existing `checked list.*` rule in `wat.go` (`x.checkedCollection`) |
| `list.try-map` | yes | yes | yes | yes, prelude helper inspecting `$zhex_result`; fallback fence documented above |

The checked-form fence is the same fence that already applies to
`list.append try`, `list.insert try`, `array.new try`, `array.resize try`, and
`file.exists try`; it is a compiler-subset boundary, not a semantic gap. The
wasm corpus gate (`internal/wasm/corpus_test.go`) keeps `collections.zhex`
out-of-subset with its existing blockers; no new blocker entry is required
unless the example's first fence changes, in which case update the row.

### 3.11 `list.select` retirement (#318)

`list.select` duplicates `list.filter` exactly (same signature, same
semantics, same callback contract). Recommendation: **bundle the removal into
Phase A as the first task**, because Phase A already edits the same interpreter
switches, WAT prelude helper block, native switch, editor word lists, site
reference table, and `llms.txt`. If the owner prefers a separate ticket, keep
the same task body and commit separately; the surface list is identical.

Removal surfaces:

- `internal/lang/check.go` (`hostWords`, callback flow-name check, typing
  switch), `host.go`, `infer_returns.go` (arity and inference switches),
  `wat.go`, `native.go`, `internal/lang/watprelude_m2.go` +
  `watnames_m2.go`, `internal/lang/cost.go`, `internal/lang/profile.go`.
- Tests: split `internal/lang/select_test.go` into `array_select_test.go`
  (keep `array.select` pins unchanged) and remove `list.select` pins; add a
  retirement pin that `list.select` fails as `unknown-word` with a
  did-you-mean hint naming `list.filter` (the #68 precedent, like
  `list.pop` → `stack.pop` in `list_ends_test.go`). Update
  `internal/lang/wat_test.go`, `internal/lang/watprelude_m2_test.go`,
  `internal/wasm/testdata/callbacks.zhex`, and `internal/lang/examples_test.go`
  / `examples/collections.zhex` (which currently calls `list.select`).
- Truth surfaces: `AGENTS.md`, `docs/initial-language.md`,
  `docs/standard-library-plan.md` (inventory row, shipped note, count),
  `docs/syntax-examples.md`, `docs/tests.md`, `README.md` if it mentions it,
  `site/src/content/docs/collections.md`, `site/llms.txt`,
  `site/src/content/docs/performance.md` (partial-per-element list),
  `ROADMAP.md` (record the removal in the story's shipped notes), editors
  (`editors/vim/syntax/zhex.vim`, `editors/vscode/syntaxes/zhex.tmLanguage.json`).
- Stale-name grep: `grep -rn "list\.select"` from repo root returns zero hits
  outside pinning tests and deliberate history notes (`.zcode` scratch is
  untracked and out of scope).

## 4. Impact summary for Phase A

- **Checker** (`check.go`, `infer_returns.go`, `effects.go`,
  `collections.go`): registrations, typing cases, arity/inference, checked
  family, constrained overloads for `unique`, Result-callback exception for
  `try-map`. No parser or syntax changes.
- **Interpreter** (`host.go`, `collections.go` helpers, `syntax.go` result
  constants unchanged): nine cases plus checked result construction via
  `failedCollection`.
- **Native** (`internal/lang/native.go`, `internal/zhexrt/coll.go`): runtime
  functions `ListConcat`, `ListAppendAll`, `ListRemoveAt`, `ListReverse`,
  `ListUniqueInts`, `ListUniqueStrings`, `ListTryMap`, `ListMapIndexed`,
  `ListZipWith`, `ListSortWith` (generic where possible; callback functions
  are Go function values; `ListTryMap` returns `Result[*List[U]]` carrying the
  callback's `*Error` unchanged). Emitter cases in `rawBuiltinCall`; checked
  forms use the existing `hardUnwrap` and `WithOperation` path.
- **WebAssembly** (`wat.go`, `watnames*.go`, `watprelude.go`,
  `watprelude_m2.go`): helper names per specialization; non-callback helpers
  appended to the base list prelude (or a new `watprelude_m5.go` appended to
  `watPrelude`, following the M2–M4 pattern); callback helpers follow the
  existing `map`/`fold`/`sort-by` templates; `watFence` for checked forms is
  already in `wat.go` (`if x.checkedCollection`).
- **Editors**: Vim keyword line, VS Code builtin alternation. No tree-sitter
  grammar change (no new keywords in Phase A) and no Zed pin move.
- **Truth surfaces**: `AGENTS.md` standard-operations line, reserved-list
  unchanged, canonical-patterns sentence only if an example is added;
  `docs/initial-language.md` list paragraph; `docs/standard-library-plan.md`
  inventory rows and count; `docs/syntax-examples.md` collections row/paragraph;
  `docs/tests.md` coverage matrix rows; `site/src/content/docs/collections.md`;
  `site/src/content/docs/standard-library.md`; `site/llms.txt` list vocabulary
  paragraph; `ROADMAP.md` Next/Done entry; `examples/collections.zhex` +
  `examples_test.go` + `tools/site-data/main_test.go` expected output if the
  example changes.
- **No new diagnostic codes**, so `codes.go`, `catalog.md`,
  `skills/diagnostics/SKILL.md`, and the `site/llms.txt` error-codes fence do
  not change (`go generate ./internal/lang` should be run as a drift check).

## 5. Phase B — `collect` construction block

### 5.1 Syntax

`collect` is a keyword expression that introduces an indented entry block. It
is allowed where a block RHS is allowed: the whole right-hand side of `let`,
`var`, or assignment, the final expression of a word (tail position), and a
REPL entry. It is not a general nested expression in operators, conditions,
literals, indexes, or call arguments in Phase B.

```zhex
let evens = collect
    for n in numbers
        if n % 2 == 0
            n

let merged = collect
    0
    ...left
    ...right
    if include-tail
        99

let empty: List<Int> = collect
```

Grammar (entries):

```
collect-entry :=
    expression
  | "..." expression
  | "if" expression NEWLINE INDENT collect-entry+ DEDENT
      ("elif" expression NEWLINE INDENT collect-entry+ DEDENT)*
      ("else" NEWLINE INDENT collect-entry+ DEDENT)?
  | "for" loop-bindings "in" expression NEWLINE INDENT collect-entry+ DEDENT
```

- A `collect` header with no indented body is the **empty block**: a fresh
  empty list. It needs an expected `List<T>`; without one it fails
  `argument-type` with `collect requires an expected List type` (mirroring
  `list.new`).
- `if`/`elif`/`else` conditions must be `Bool` (`condition-type`). `if` without
  `else` contributes nothing when false.
- `for` reuses the existing loop header and binding grammar (`for x in xs`,
  `for i, x in xs`, list/array/map traversal, map insertion order). The loop
  source must be `List`, `Array`, or `Map` (`range-type` with the existing
  "collection loop requires a List, Array, or Map" message); `file.stream` is
  not a collection and is rejected. Traversal guard semantics are the loop's
  existing guard; mutating an actively traversed collection fails
  `collection-iterating` before change.
- `elif`/`else` align with `if` at the entry indentation. Nested `collect`
  inside an entry is rejected in B (no useful case yet; error
  `expected-expression`/`argument-type` naming the restriction) — a cut, not a
  syntax hole.
- Entries are expressions, not statements: no `let`/`var`/assignments, no
  `while`, no `return`, no `break`/`continue` (the language has no
  break/continue anyway).
- Formatter prints entries at four-space indentation; REPL treats a `collect`
  header as incomplete until its body or blank-line submission, matching
  `if`/`match` block RHS.

### 5.2 Semantics

- Evaluation builds one fresh `List<T>` in a hidden builder. Expression
  entries evaluate once and append their value. `...expr` evaluates `expr`
  once, requires `List<T>`, and appends its elements in source order (one-level
  splice; `T` may itself be a list). `if` evaluates its condition once and
  runs the taken branch's entries. `for` traverses the source in order and
  runs its entries per iteration.
- Elements are shared, not copied; sources are unchanged; the result is a
  fresh outer list. The builder is never observable; on any failure it is
  discarded (no partial list escapes).
- Limit: before appending an entry value or splice, check
  `len(builder) + count > maxCollectionElements` (1,000,000); fail
  `collection-limit` before allocating/appending, discarding the builder.
  Effects before the failure remain.
- No Result entries: an entry expression whose type is `Result<...>` is
  rejected at check time with `unhandled-result` (`a Result cannot be an entry
  in collect`). A `try`/`catch` inside the entry that produces a plain value is
  fine. `collect` itself is plain (no `try`/`catch` form); its only failure
  modes are the runtime `collection-limit` and propagated runtime diagnostics
  from calls/iteration guards.
- Entry type inference: with an expected `List<T>`, entries check against `T`;
  without one, the first contributing expression/splice/for entry fixes `T`
  and later entries must match (`argument-type`, message naming the entry).
  An `if` with no contributing entry or an empty `collect` without expected
  type is the ambiguous-empty error above. A splice must be `List<T>`
  (`argument-type`). Nested `if`/`for` branches union their contribution
  types through the same rule.
- Backends: interpreter first; native emitter emits a fresh list and calls
  `zhexrt.ListAppend`-style growth (or a builder slice) with the same
  prechecks; WAT emitter lowers entries to `$zhex_list_new_*` plus
  `$zhex_list_append_*` calls in the base prelude, with the fail-8 limit check
  before append (reuse `$zhex_list_append_*`'s existing limit check and guard;
  splice copies through a prelude copy helper). Checked forms do not exist, so
  no new fence. `for` entries use the existing collection-loop emission;
  `if` entries use existing branch emission. The browser engine inherits the
  interpreter.

### 5.3 Diagnostics (all reused)

`argument-type` (entry/splice mismatch, ambiguous empty, nested collect),
`unhandled-result` (Result entry), `condition-type` (`if`/`elif`),
`range-type` (`for` source), `collection-limit`, `collection-iterating`,
`expected-expression`/`empty-block` for malformed entries/blocks. No new
codes.

### 5.4 Parser, checker, formatter, LSP, editors, docs

- `syntax.go`: new expression/statement kind `collect` with entries, plus
  splice expression kind (or entry flag). `parser.go`: parse `collect` in
  block-RHS position; parse entries with existing indentation/if/for helpers;
  `IsIncomplete` treats an indented or empty-body `collect` as incomplete in
  the REPL where appropriate. `format.go`: print canonical entries, splices,
  nested indentation. `check.go`: new check path for entries, expected-type
  flow into entries, Result-entry rejection, splice typing, for/if reuse.
  `infer_returns.go`/`infer_parameters.go`: propagate expected `List<T>` into
  collect in word returns/parameters and empty cases. `eval.go`: evaluate
  entries with a builder and limit; `host.go` unchanged. `native.go` and
  `wat.go`/`watprelude`: emit as §5.2. `trace.go`: collect entries do not add
  new trace event kinds; nested calls/loops keep existing events.
- Editors: tree-sitter grammar gains `collect` keyword, `...` splice token,
  and entry rule; run `tree-sitter generate --abi 14`, commit generated
  `src/`, update `test/corpus/syntax.txt`, keep Zed highlights identical,
  move Zed revision pin and re-run `just zed-prepare`; Vim/VS Code keyword
  lists gain `collect` (not a builtin word; keyword highlight); Zed outline
  unchanged. Docs: `initial-language.md` grammar/loops/flows paragraphs,
  `site/src/content/docs/collections.md` construction section,
  `site/src/content/docs/control-flow.md` if relevant, `site/llms.txt`,
  `AGENTS.md` block-values bullet, `ROADMAP.md`, tests matrix.

### 5.5 YAGNI cuts for B

No statement entries, no `break`/`continue`, no `collect` checked form, no
nested `collect` in B, no arbitrary iterables (List/Array/Map loop sources
only), no `yield` keyword, no destructuring patterns beyond existing loop
bindings, no collect in call arguments/operators.

## 6. Phase C — comprehension syntax (outline)

Design outline only; detailed plan after B ships.

- Syntax: `[expr for x in xs if p]` with optional multiple `if` clauses and
  optional multiple `for` clauses (nested left-to-right, like Python), inside
  `[...]`; an expression entry may be `...expr` to splice a `List<T>` in the
  same positions as B. No `if`/`else` ternary inside C; filters only.
- Semantics: exact sugar over `collect`: `[expr for x in xs if p]` builds a
  fresh list by iterating `xs`, evaluating `p` (Bool, `condition-type`) per
  element and appending `expr` when true; multiple `for` clauses nest; the
  innermost scope sees all loop bindings; traversal guards and the
  `collection-limit` discard rule match B. No Result entries
  (`unhandled-result`); no `break`/`continue`; empty `[]` remains the list
  literal and still needs an expected type (no comprehension-specific empty
  form; `[...]` with no clauses is a literal).
- Typing: same inference as B; expected `List<T>` flows into `expr` and
  splices; filters must be Bool; the comprehension is a plain `List<T>`, not a
  Result. No new codes.
- Parser/emitter: parsed in list-literal position only when a `for` clause
  follows the first expression; disambiguate `[a for ...]` from a list literal
  containing a name `for` (reserved keyword `for` already exists, so no
  ambiguity). Lowering: parser can desugar to the B AST node before checking
  so checker/eval/emitters need no separate comprehension code (preferred);
  formatter prints comprehension syntax when source used it, or canonical B
  form — decide in C's design; recommended: keep a source-form flag so
  formatter preserves `[...]` comprehension and REPL echoes/prints it.
- Editors: tree-sitter list rule accepts comprehension form; Vim/VS Code no
  new word list entries (keywords only).
- YAGNI: no generator expressions, no dict/set comprehensions, no `while`
  clauses, no assignment expressions, no async.

## 7. Risks and decisions

| Risk / decision | Stance |
| --- | --- |
| `list.remove-at` contradicts the grow-only principle | Owner-approved exception; amend rule 3 and all docs explicitly rather than leaving stale prose. |
| `list.select` removal could be a separate ticket | Recommended bundled in Phase A (same files/editors/docs); separate commit/ticket is acceptable with the identical task body. |
| `list.try-map` exception to "no Result callbacks" | Narrowly scoped to this word's typing case; every other callback word keeps the rejection and tests pin it. Preserve the callback's own Error unchanged. |
| Wasm checked-form fence | Keep the existing `checked list.*` fence; do not invent a partial checked implementation. Document it in the word reference and fence table. If `list.try-map`'s prelude helper exceeds the task budget, fence it explicitly with `not-available-in-build` and note it; do not silently drop it. |
| Wasm prelude specialization explosion (`zip-with` 27 combos) | Mechanical template from fold/map; generate/emit the helper text per spec combination with a small Go builder or repeated WAT blocks. YAGNI: no generic runtime. |
| `list.unique` O(n²) | Accepted for Phase A; `Set<T>` exists for large dedupe workloads; no new host hash in wasm. |
| `list.sort-with` inconsistent comparator | Deterministic per implementation, unspecified order; documented; no error. Stable sort preserves equal-comparator source order. |
| `list.append-all` self-alias | Snapshot current items before append; limit precheck on doubled length. |
| `collect` empty block ambiguity | Header with no indented body is the empty block requiring expected `List<T>`; parser/REPL incomplete rules pinned by tests. |
| `collect` grammar growth | Reuse existing `if`/`for`/indentation machinery; reject statement entries and nested collect in B. |
| Comprehension syntax vs list literal ambiguity | `for` is already a keyword; parse in list-literal position and lower to collect AST to keep backend parity. |
| No new diagnostic codes | All errors map to existing codes with specific messages; `codes_test.go` stays green. |

## 8. Ticket split

**Phase A (one arc, 5 tickets; each ships independently with tests/docs):**

1. **A1 — List data operations** (`list.concat`, `list.append-all`,
   `list.reverse`, `list.remove-at`, `list.unique`) across checker,
   interpreter, native `zhexrt`, wasm prelude, editors, docs/truth surfaces,
   tests. Includes plain/checked rules and limits.
2. **A2 — List callback and sort additions** (`list.map-indexed`,
   `list.zip-with`, `list.sort-with`) across all backends, editors, docs.
3. **A3 — Fallible transform** (`list.try-map`) with the scoped Result-callback
   exception, error preservation, and wasm helper (or documented fence).
4. **A4 — Retire `list.select` (#318)** with did-you-mean pin, tests split,
   stale-name grep, editors/docs/example updates. Bundle first in Phase A or
   ship as its own ticket; same acceptance list.
5. **A5 — Corpus and truth-surface sync** (if not folded into A1–A4):
   `examples/collections.zhex`, `examples_test.go`, `tools/site-data` pin,
   `AGENTS.md`, `initial-language.md`, `standard-library-plan.md` count,
   `tests.md`, site docs, `llms.txt`, `ROADMAP.md`; final `just test`/`go vet`.

**Phase B (2 tickets):**

1. **B1 — `collect` parser/checker/evaluator** with entries, splices,
   `if`/`elif`/`else`, `for`, expected-type and empty-block rules, limits,
   Result-entry rejection, formatter, REPL incompleteness, and tests.
2. **B2 — `collect` native/wasm emitters, editors (tree-sitter/Zed/Vim/VS
   Code), docs/truth surfaces, corpus/example** and differential gates.

**Phase C (1–2 tickets after B):**

1. **C1 — Comprehension syntax** parsed and lowered to the `collect` AST with
   formatter preservation and tests across backends.
2. **C2 — Docs/editors/corpus sync** for comprehensions.
