---
name: zhex-laws
description: Proof workflow for Zhex Laws — use when writing, checking, or debugging a law about a pure Zhex word with the Lean proof runner.
---

# Zhex Laws proof guide

## Workflow

1. Choose a pure word and write a companion Zhex source beside its module. Import the module with `use`. Define a `requires` word taking the target's arguments and returning `Bool`, and an `expects` word taking the same arguments followed by the returned value and returning `Bool`. A `true` precondition covers every input. For a target returning `Result`, the expectation can take the success value to require success, or an `Option` to distinguish success from error.
2. Stay within the exported subset. It includes `Int`, `Bool`, `String`, lists, arrays, nominal records, choices, options, checked arithmetic, selected pure built-ins, local bindings, conditionals, range loops, and recursive calls. See the supported-code guide below for the full list. The exporter reports the source location of unsupported code. Host I/O, `while`, `defer`, mutable collection operations, `Map`, `Set`, `Bytes`, and inline named records are outside the subset.
3. Export without a proof to read `ZhexLaw.Goal`. From the repository root, this example uses the checked count law:
   ```sh
   zhex laws -word counts.clamp-count -requires clamp-requires -expects clamp-expects laws/examples/count-law.zhex
   ```
   Read the generated definitions and goal. Write a Lean file importing `LawModel` with `theorem ZhexLawProof.proof : ZhexLaw.Goal`. The generated model supplies the statement, which the checker attaches when it replays the proof through Lean's kernel. The proof cannot restate it. See `laws/examples/CountProof.lean` for the complete example.
4. Install the pinned Lean 4.36.0 toolchain to check a proof. With Elan:
   ```sh
   elan toolchain install leanprover/lean4:v4.36.0
   elan run leanprover/lean4:v4.36.0 lean --version
   zhex laws -word counts.clamp-count -requires clamp-requires -expects clamp-expects -proof laws/examples/CountProof.lean laws/examples/count-law.zhex
   ```
   Use `-keep-artifacts` to inspect the generated Lean files. The checker permits only `propext`, `Classical.choice`, and `Quot.sound` as axioms, including indirect dependencies. Lean source can execute commands during elaboration; use proof files you trust.
5. Add a named entry to `laws.json` with `source`, `word`, `requires`, `expects`, and `proof`. Paths are relative to the manifest. `expect` defaults to `holds`; use `"expect": "rejected"` for a known false law or rejected proof. Keep a fixed law's failing case as a named replay entry. Give each held law an `example` — `{"count": -5}`, one member per parameter of the target, values as `json.decode` reads them (a choice is `{"Variant": {fields}}`, an `Error` `{"code": …, "message": …}`). The run replays it in the interpreter and fails when `requires` is not true, the target fails, or `expects` is not true, which catches a `requires` that no input satisfies; a held law without one gets a note. A rejected law takes none. A green run checks both held laws and pinned rejections. Tool and path failures never count as expected rejections.
6. Run the example and the repository checks from the checkout:
   ```sh
   zhex laws -project laws/examples/laws.json
   just laws
   ```
   Use `-report=json` for a machine-readable report. With no arguments, `zhex laws` reads `./laws.json` when present.

If the model and a real run disagree, triage the model, interpreter, and stated law. Reproduce the input with `zhex run` before counting a finding. A failed proof alone does not establish that the law is false. Proofs cover the signed 128-bit interpreter model and depend on the exporter and model matching the interpreter. Keep integration tests and use `just laws-targets` for sampled native and Browser WebAssembly comparisons.

## Reference

- [Zhex Laws guide and supported code](https://desireco.github.io/zhex/docs/laws.html)
- [Example manifest and proofs](https://github.com/desireco/zhex/tree/main/laws/examples)
- From a Go checkout without `zhex` on `PATH`, substitute `go run ./cmd/zhex` for `zhex` in the commands above.
