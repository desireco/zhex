# Inline named records (labeled tuples) — design (#349)

Status: accepted. This document settles the language-level choices for inline
named records so the checker, both compilers, tooling, editors, and docs share
one contract.

## Goal

Small composable words often return paired values. Inline named records are
lightweight, structural, immutable product values whose fields always carry
explicit names, without declaring a nominal top-level `type`.

```zhex
word divmod(a: Int, b: Int) -> (quotient: Int, remainder: Int)
    (quotient: a / b, remainder: a % b)

let size: (cols: Int, rows: Int) = (cols: 80, rows: 24)
print(size.cols)
let (cols: w, rows: h) = size
print(w + h)
```

Nominal `type X = record` remains the tool for domain models with identity,
docs, field defaults, and codec schemas.

## Syntax

### Type form

`(name: Type, ...)` with at least two fields. Trailing commas are allowed and
multiline forms work inside open `()`. Field names are ordinary Zhex
identifiers (kebab-case, no dots, no keywords). Zero- and one-field forms fail
with the new `inline-record-arity` code.

Inline records nest in generics and function types:

```zhex
Result<(cols: Int, rows: Int), Error>
List<(x: Int, y: Int)>
((cols: Int, rows: Int)) -> Bool
```

`(cols: Int, rows: Int) -> Bool` is accepted as the same single-parameter
function type and normalizes to the double-parenthesized spelling. Multi-
parameter function types keep the outer parentheses:
`((cols: Int, rows: Int), Int) -> Bool`. `(Int, Int) -> Bool` stays the
existing two-parameter function type.

### Value literal

`(name: expr, ...)` with at least two fields; trailing comma and multiline
forms follow the existing comma-list rule (#311). Field expressions evaluate
once in source order. Values store fields in canonical order (below). `_`
holes are not allowed in a literal field; use grouping `(x |> step)` for an
inline flow. A literal with no expected type infers its canonical inline
record type. Under an expected inline record type the field set must match
exactly: missing or unknown fields are `argument-type` with a did-you-mean or
`inline record requires field "..."` hint, duplicates are `duplicate-name`,
and a field value mismatch is `argument-type` with provenance narration.
`(cols: 80)` is rejected with `inline-record-arity`; `(x)` remains grouping.

### Field read

Ordinary dot access, including postfix chains and dotted names:

```zhex
let size = terminal.size() try
print(size.cols)
print(outer.inner.x)
```

An unknown field is `unknown-name` with the stable first line
`type (cols: Int, rows: Int) has no field "col"` and a did-you-mean hint from
the inline record's fields. Nominal record field reads gain the same hint.

### Destructuring

Statement-level `let` only, flat, full-field, matching by field name:

```zhex
let (cols, rows) = terminal.size() try
let (cols: w, rows: h) = terminal.size() try
```

Every field of the inline record must be named exactly once. No partial
destructuring, `_` wildcard, nested patterns, `var` patterns, type annotations
on the pattern, or destructuring in `for`, `match`, parameters, or `const`.
Renames use `field: binding`. Duplicate pattern fields or bound names are
`duplicate-name`; missing/unknown fields and non-inline RHS values are
`argument-type` (`cannot destructure <type> as an inline named record`). The
RHS evaluates once; bindings are immutable `let` bindings following existing
shadowing rules.

## Type identity and canonical field order

Inline named records are **structural**: two types are the same iff they have
the same field names and field types. Field order in source is not part of
identity. The canonical form sorts fields lexicographically by name (byte
order), and the canonical `valueType` string is
`"(name: Type, name2: Type2)"` with `", "` separators.

`(rows: Int, cols: Int)` and `(cols: Int, rows: Int)` are the same type.
`(rows: 24, cols: 80)` has type `(cols: Int, rows: Int)` and prints
`(cols: 80, rows: 24)`. All signature, doc, hover, REPL, print, and const
rendering uses canonical order. Structural identity works across modules
without qualification. Transparent aliases work: `type Size = (cols: Int,
rows: Int)` normalizes to the inline type and is not a constructor.

Inline record fields may hold any non-`Result` type: scalars, collections,
maps, sets, temporal types, `Json`, nominal records/choices, function types,
and nested inline records. Any `Result` in a field (including through a
collection or alias) is rejected with `unhandled-result`:
`a Result cannot be stored in an inline record`. Generic choices and
`Result<..., Error>` may contain inline records. Type nesting depth counts
inline record nesting under the existing `nesting-limit` (256).

## Equality, ordering, printing, codecs, const, Laws

- `==`/`!=`: equality-capable when every field type is equality-capable.
  Equality-capable means `Int`, `Bool`, `String`, and inline records of those.
  Comparison is recursive field-by-field in canonical order, allocation-free.
  Other field types reject with `compare-type` and a hint naming the offending
  field type. `< <= > >=` stays `Int`-only (`ordering-type`).
- `check.equal` / `check.not-equal`: deep structural comparison includes inline
  records recursively inside collections, `Option`, `Json`, records, choices,
  temporal values, and other inline records. Diff paths use `.field`
  (`first difference at .cols: got 80, expected 81`); values render
  `(cols: 80, rows: 24)` with quoted strings. Bidirectional inference treats an
  inline record literal containing an empty collection or `Option.None` as
  needing the other side's type. Non-comparable field types reject at check
  time. `check.*` stays fenced in compiled targets.
- `print`: accepts inline records when every field is printable recursively
  (`Int`, `Bool`, `String`, nested inline records, and `Set` where the
  backend's print already supports it). Format is `(cols: 80, rows: 24)` in
  canonical order with strings quoted and bools lowercase. Non-printable field
  types reject with `print-type` naming the field type and a conversion hint.
  The same formatter serves `print`, REPL echo, trace events, and const
  hover/doc rendering.
- JSON/XML: `json.encode`, `json.decode`, and `xml.decode` reject inline named
  records at any nesting depth via the schema builder, with call-site
  `argument-type` (`json.encode does not support type ...`). Domain
  serialization uses nominal records or `Json` trees.
- `const`: an inline record is a const type iff every field type is a deeply
  immutable const type. Const inline record literals and field reads fold at
  check time in the interpreter, native, and Wasm; const hover/doc renders
  `(cols: 80, rows: 24)`. Mutable field types fail `const-type`.
- Laws: v1 fences inline named records clearly. Exporting any word whose
  parameters, result, expression type, or const type involves an inline named
  record fails with `unsupported-code` and a positioned `laws:` message naming
  the type (`laws: inline named record type (cols: Int, rows: Int) ...`), not
  a Lean error. No Lean model changes.

## Diagnostics

Existing codes are reused; one code is added:

| Situation | Code |
| --- | --- |
| 0/1-field inline record type, literal, or pattern | `inline-record-arity` |
| duplicate field in type, literal, or pattern | `duplicate-name` |
| unknown field read | `unknown-name` |
| missing/unknown field in literal/pattern; non-inline destructure; field type mismatch; JSON/XML rejection; non-printable field | `argument-type` |
| Result field in inline record type/literal/alias/const | `unhandled-result` |
| `==`/`!=` on inline record with non-comparable field | `compare-type` |
| ordering on inline record | `ordering-type` |
| `print` of non-printable field | `print-type` |
| const with mutable field | `const-type` |
| public signature/field exposing private nominal type inside inline fields | `private-use` |
| Laws export | `unsupported-code` |

No new reserved keywords, host words (`hostWords` stays 160), or build fences.

## Representation, inference, and performance

- `internal/lang/inline_records.go` centralizes canonical field parsing and
  formatting. Every type walk checks inline records before generic/nominal
  lookup.
- Inference terms encode an inline record as
  `namedType("@record:cols,rows", fieldTerms...)` with sorted field names and
  matching argument order. `termFromType`/`constraintType` convert to/from the
  canonical `valueType`; `recordField` resolves `@record:` fields and defers on
  unbound roots like nominal records. Destructuring unifies the RHS with the
  pattern's field terms and binds names.
- Interpreter reuses `recordValue` with an added `inline bool` (no change to
  `value` layout). Construction allocates one `*recordValue` plus an n-field
  slice; field reads, equality, and destructuring field extraction are
  allocation-free.
- Native emits one Go struct per canonical inline type key, deduplicated across
  words/modules and only when reachable. Field access is direct; construction
  is `&Struct{...}` after source-order evaluation; equality is generated
  field-by-field; destructuring reads fields into locals; print uses a small
  `zhexrt.Quote` helper plus existing helpers. Existing programs emit no new
  structs or helpers.
- WebAssembly emits one WasmGC struct type per canonical inline type key,
  deduplicated and only when reachable. Construction/access match nominal
  records; equality uses generated per-type comparison functions; print uses
  existing prelude helpers; destructuring uses locals plus `struct.get`. No
  prelude additions for programs without inline records.
- Zero overhead for existing programs: no new keyword/host word/fence, no
  change to nominal paths or `value` layout, lazy helper/type emission, and
  type helpers branch only on the inline-record shape.
