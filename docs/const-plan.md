# Module Constants (`const`) Design Plan

## Motivation

Dual-role and module files (such as `aoc/2026/day02.zhex`) often need named, immutable, module-wide values shared across multiple words. Today, top-level `let` is a runtime statement (rejected in imported modules with `module-body`, disables `word main()`, and invisible inside word bodies), forcing authors to wrap constant literals in zero-argument helper words like `word _waypoint-colors() -> String`.

Module constants (`const`) give Zhex named compile-time constants without introducing mutable global state.

## Syntax and Placement

- **Declaration form**:
  ```zhex
  ## Optional doc comment directly above the declaration.
  const name = expr
  const name: Type = expr
  ```
- **Top-level only**: `const` is a top-level declaration alongside `word`, `type`, and `use`. Placing `const` inside a word or block is a check-time error (`const-location`).
- **Dual-role & module compatibility**:
  - Allowed in imported modules (never triggers `module-body`).
  - Allowed in files with `word main()` without disabling automatic `main` entry.
  - Allowed in `*.test.zhex` files alongside `word test-*()`.
- **Naming & privacy**:
  - `const` is a reserved keyword.
  - Names cannot contain dots; a leading `_` makes a constant private to its module (`private-use` from outside).
  - Public constants are referenced from importing files as `mod.name` (and field chains such as `mod.name.field` when the constant is a record).
  - Shares the module namespace with `word` and `type` (collisions are errors).
  - Supports `##` doc comments directly above `const`.

## Immutability and Shadowing

- Assigning to a `const` (`name = ...` or `mod.name = ...`) is a check-time `immutable-name` error.
- Word parameters, `let`/`var` bindings, loop bindings, `match` arm bindings, and `catch` bindings **cannot shadow** a module `const` (check-time `duplicate-name` error).

## Allowed Types (Deeply Immutable Only)

A `const` must resolve to a deeply immutable value type:
- `Int`, `Bool`, `String`
- Nominal `record` and `choice` types whose fields/payloads are recursively deeply immutable (and whose public exposure does not leak a private module type).

Mutable collections (`List`, `Array`, `Map`, `Set`, `Stack`), resources (`Buffer`, `File`), `Unit`, `Result`, `Error`, and function values are rejected (`const-type`).

## Compile-Time Evaluation

Every `const` initializer is type-checked and folded to an immutable value at check time:
- **Allowed RHS expressions**:
  - Literals: `Int`, `Bool`, `String`
  - Operators: unary `-`, `not`; binary `+`, `-`, `*`, `/`, `%`, `<`, `<=`, `>`, `>=`, `==`, `!=`, `and`, `or` (including string-context `Int` `+`)
  - Grouping parentheses `(...)`
  - References to other `const`s (local or imported `mod.name`) and record field reads on them
  - Value-only record and choice constructors (positional or named, with constant field defaults)
- **Disallowed RHS expressions** (`const-expr`):
  - Word calls, built-in calls, partial applications
  - Mutable collection literals (`[...]`, `{...}`)
  - `if`, `match`, `flow`, `with`, `try`, `catch`
  - References to runtime bindings
- **Cycles & arithmetic errors**:
  - Cyclic references between constants fail at check time (`const-cycle`).
  - Division/remainder by zero and integer overflow fail at check time at the `const` expression.

## Backends and REPL

- **Interpreter (`eval.go`)**: Reading a `const` returns its pre-folded immutable `value` directly (and applies any field path). `zhex test` isolation is preserved automatically.
- **Native Go (`native.go`)**: Emits the folded literal or immutable struct literal directly.
- **WebAssembly (`wat.go`)**: Folds `Int` (enforcing the 64-bit signed range fence), `Bool`, `String`, and immutable records/choices directly into WAT instructions.
- **REPL (`session.go`, `session_export.go`)**: Supports top-level `const` declarations persisting across entries, exposes public `mod.const` on `use mod`, and emits `const` declarations in `Session.Export`.

## Diagnostics

New catalog codes (synced to `skills/diagnostics/SKILL.md` and `site/llms.txt` via `go generate ./internal/lang`):
- `const-location`: `const` used inside a block or word body.
- `const-cycle`: circular dependency between `const` declarations.
- `const-expr`: non-constant expression in a `const` initializer.
- `const-type`: non-immutable or unsupported type for a `const`.

Existing codes reused:
- `immutable-name`: assigning to a `const`.
- `duplicate-name`: duplicate `const` or shadowing a `const` in a local scope / parameter.
- `private-use`: accessing a module's `_`-prefixed `const` from outside.
