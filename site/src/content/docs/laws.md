---
title: Zhex Laws
description: Write properties in Zhex and use Lean to prove them for every input in a stated domain.
section: Tools
order: 135
---

**Status: experimental.** Laws checks proofs about pure Zhex programs over `Int`, `Bool`, `String`, `List`, `Array`, nested records, `Option`, user `choice` types, `Result`/`try`/`catch`, bounded recursion, local `var` bindings, and `for ... in range` loops. It takes a Zhex implementation and predicates that describe the law, then asks Lean to check a proof of the generated theorem.

## Install Lean for proof checking

Running Zhex programs, running Zhex tests, and exporting a Lean statement all work without a Lean installation. To **check a proof**, use Lean **4.36.0**, the version pinned in `laws/lean-toolchain`.

Install [Elan](https://github.com/leanprover/elan), the Lean toolchain manager, and make sure it is on your `PATH`. On Linux and macOS, the default Elan binary directory is `~/.elan/bin`. Install and check the pinned version:

```sh
elan toolchain install leanprover/lean4:v4.36.0
elan run leanprover/lean4:v4.36.0 lean --version
```

The version check should report `Lean (version 4.36.0, …)`. The runner uses the pinned version even if your usual Lean toolchain is different. [Lean installation guide](https://lean-lang.org/install/)

From the Zhex checkout, `just laws` checks the guide examples, project workflow, proof rejections, and comparisons against the interpreter.

## What a law says

A law names a word, describes the inputs it covers, and states what must hold when the word returns. A test of `math.abs(-7)` checks one input. The law for `math.abs` says the word returns the correct nonnegative magnitude for every signed 128-bit input except the minimum. That single input is excluded because its positive magnitude is outside Zhex's signed range and the interpreter raises `integer-overflow`.

Write the input condition and expected result as ordinary Zhex words. In this example, `abs-requires` takes the input. `abs-expects` takes the original input and the value returned by `math.abs`.

## Write and try a law in Zhex

Put the repository's [math.zhex](https://github.com/desireco/zhex/blob/main/examples/modules/math.zhex) next to a new file called `abs-law.zhex`.

```zhex
use math

word abs-requires(n: Int) -> Bool
    n != -170141183460469231731687303715884105728

word abs-expects(n: Int, answer: Int) -> Bool
    if n < 0
        answer >= 0 and answer == 0 - n
    else
        answer == n
```

To try a concrete input today, put this in `abs-example.zhex` in the same folder. The [module loader](modules.html) finds `abs-law.zhex` and `math.zhex` beside it.

```zhex
use abs-law
use math

let n = 0 - 7
if abs-law.abs-requires(n)
    print(abs-law.abs-expects(n, math.abs(n)))
```

```sh
zhex run abs-example.zhex
```

The program prints `true`. The precondition runs before `math.abs`, so you can change `n` to try another input. The minimum value falls outside the law and the example prints nothing for it.

## Check the absolute value proof

Run `zhex laws` directly from any directory — the `Laws` Lean model and toolchain pin are embedded in the `zhex` binary. Set `law_project` to the directory where you put `math.zhex` and `abs-law.zhex` above. The example proof lives in [AbsProof.lean](https://github.com/desireco/zhex/blob/main/laws/examples/AbsProof.lean).

```sh
law_project=/path/to/your/program
zhex laws -word math.abs \
  -requires abs-requires -expects abs-expects \
  -proof laws/examples/AbsProof.lean "$law_project/abs-law.zhex"
```

The command prints `Verified math.abs` with the Lean toolchain and interpreter profile, and reports the proof's axioms. Temporary Lean build directories are cleaned up automatically unless you pass `-keep-artifacts` to inspect `LawModel.lean`, `Proof.lean`, and `Check.lean`. Omit `-proof` to print the generated model and theorem without invoking Lean.

## How proof checking works

1. Zhex checks the program and resolves its imports as usual. The exporter follows the selected word and predicates through the calls they actually reference and translates their checked bodies into Lean definitions.
2. The **Laws** Lean package supplies the model for Zhex values and operations. For instance, Lean can calculate `0 - n` using an unbounded integer. Laws checks that the result fits signed 128-bit range and represents overflow as a runtime diagnostic.
3. The exporter generates the theorem. For every representable input where `abs-requires` is true, the modeled `math.abs` must return a value and `abs-expects` must be true for that input and result. A runtime fault within the stated input range fails this requirement.
4. A companion Lean file supplies the proof. Lean elaborates it, then a checker that ships inside the `zhex` binary confirms it. The checker loads the compiled proof without the macros, notations, and instances the proof file declared, sends every declaration the proof module authored through Lean's kernel again with the generated statement attached, and reads the axioms only after the kernel accepted it. A proof file cannot restate the theorem, turn off Lean's kernel check (`debug.skipKernelTC`), or leave a `sorry` behind and still pass. The permitted axioms are `propext`, `Classical.choice`, and `Quot.sound`, including indirect dependencies. The runner regenerates the statement and definitions from the program and its dependencies after edits. [How Lean validates proofs](https://lean-lang.org/doc/reference/latest/ValidatingProofs/)

## Use the workflow on your own program

Keep your implementation in its existing module and put the law predicates in a companion Zhex file. Choose a word whose behavior you can state in terms of its inputs and output. A program that clamps negative counts to zero could use this `counts.zhex` module.

```zhex
word clamp-count(count: Int) -> Int
    if count < 0
        0
    else
        count
```

Put the law in `count-law.zhex` beside `counts.zhex`. The precondition is `true` because the law covers every `Int`. The expected result spells out what happens on both sides of zero.

```zhex
use counts

word clamp-requires(count: Int) -> Bool
    true

word clamp-expects(count: Int, answer: Int) -> Bool
    (count < 0 and answer == 0) or (count >= 0 and answer == count)
```

1. Write the precondition over the word's typed arguments and the expectation over those arguments plus the returned value. Try representative cases with `zhex run` or [tests](check.html), including a boundary the precondition excludes if there is one.
2. Export the generated model by running the command below without `-proof`. Write a Lean file that imports `LawModel` and defines `theorem ZhexLawProof.proof : ZhexLaw.Goal`. For the count example, [CountProof.lean](https://github.com/desireco/zhex/blob/main/laws/examples/CountProof.lean) is a complete proof. It splits on whether the input is negative and checks each branch against the generated definitions.
3. Pass your Lean file with `-proof` to check the theorem. Read the report for the target and proof assumptions, then run it again after changing the implementation, its imports, or the law.

```sh
zhex laws -word counts.clamp-count \
  -requires clamp-requires -expects clamp-expects \
  -proof laws/examples/CountProof.lean "$law_project/count-law.zhex"
```

This reports `Verified counts.clamp-count`. `zhex laws` finds sibling Zhex modules relative to `count-law.zhex`, so your program can live anywhere on disk without a Zhex checkout. The examples use proof files from the repo, and `-proof` accepts a path to your own Lean file.

If an operation falls outside the supported subset, the exporter reports the offending source location. If Lean cannot establish a law, check the generated theorem, the input assumptions, and the proof. A failed proof alone does not establish that the law is false. For an arithmetic disagreement, run the same input in Zhex and compare its value or diagnostic with the modeled outcome. An axiom rejection means the proof depends on a premise outside the allowed set, even if that dependency is indirect.

## Check a project in CI

Put a `laws.json` file in your program with one entry per law. Give each law a unique name. The source and proof paths are relative to the manifest, and Zhex imports still resolve relative to the source file. This [example manifest](https://github.com/desireco/zhex/blob/main/laws/examples/laws.json) runs the count proof above.

```json
{
  "laws": [
    {
      "name": "clamp-count",
      "source": "count-law.zhex",
      "word": "counts.clamp-count",
      "requires": "clamp-requires",
      "expects": "clamp-expects",
      "proof": "CountProof.lean"
    }
  ]
}
```

Install `zhex` and the pinned Lean toolchain, then run `zhex laws` from your project directory (it reads `./laws.json` automatically when present, or pass `-project <path>`):

```sh
cd /path/to/your/program
zhex laws
# or explicitly:
zhex laws -project laws.json -report=json
```

To try the repo example, run `zhex laws -project laws/examples/laws.json` (or `go run ./tools/laws -project laws/examples/laws.json`). The output includes `Law "clamp-count": Verified counts.clamp-count` and ends with `Verified 1 project law`. The runner validates the whole manifest before starting, checks proofs in manifest order, reports each failed law, and exits nonzero if any fail. Use this command in CI on trusted proof sources: a Lean proof file is Lean source, and elaborating one can execute Lean commands. The checker rules out a proof that does not prove the law. It does not make running Lean on a file safe.

## Prove laws about records and options

The same workflow works for a record with `Int` and `Bool` fields. Put this in `record-limits.zhex`.

```zhex
type Limit = record
    active: Bool
    remaining: Int

word normalize(limit: Limit) -> Limit
    if limit.remaining < 0
        Limit(limit.active, 0)
    else
        limit
```

Put the law in `record-law.zhex` next to the module. It says normalization preserves the active flag and clamps negative remaining counts to zero.

```zhex
use record-limits

word normalize-requires(limit: record-limits.Limit) -> Bool
    true

word normalize-expects(limit: record-limits.Limit, answer: record-limits.Limit) -> Bool
    if limit.remaining < 0
        answer.active == limit.active and answer.remaining == 0
    else
        answer.active == limit.active and answer.remaining == limit.remaining
```

Run the checked example from the Zhex checkout. [RecordProof.lean](https://github.com/desireco/zhex/blob/main/laws/examples/RecordProof.lean) proves each branch separately.

```sh
zhex laws -word record-limits.normalize \
  -requires normalize-requires -expects normalize-expects \
  -proof laws/examples/RecordProof.lean laws/examples/record-law.zhex
```

For `Option<Int>` and `Option<Bool>`, use `Option.Some(value)`, `Option.None`, and an exhaustive `match` where its result is returned from the word. The example below proves that `nonnegative` preserves a nonnegative value and returns `None` for an absent or negative value.

```zhex
word nonnegative(value: Option<Int>) -> Option<Int>
    match value
        case Option.None
            Option.None
        case Option.Some(item)
            if item < 0
                Option.None
            else
                Option.Some(item)

word is-none(value: Option<Int>) -> Bool
    match value
        case Option.None
            true
        case _
            false

word option-requires(value: Option<Int>) -> Bool
    true

word option-expects(value: Option<Int>, answer: Option<Int>) -> Bool
    match value
        case Option.None
            is-none(answer)
        case Option.Some(original)
            if original < 0
                is-none(answer)
            else
                match answer
                    case Option.Some(item)
                        item == original
                    case Option.None
                        false
```

[RecordOptionProof.lean](https://github.com/desireco/zhex/blob/main/laws/examples/RecordOptionProof.lean) uses Lean's `cases` tactic to examine both Option cases. It then splits the `Some` case by the sign of the input.

```sh
zhex laws -word nonnegative -requires option-requires -expects option-expects \
  -proof laws/examples/RecordOptionProof.lean laws/examples/record-option-law.zhex
```

## Supported Zhex code

Start with pure words over `Int`, `Bool`, `String`, `List<T>`, and `Array<T>` using comparisons, boolean operators (`and`, `or`, `not`), checked arithmetic (`+`, `-`, `*`, `/`, `%`, and `int.mod-floor`, modeling overflow and division by zero), 128-bit two's-complement bitwise words (`int.and`, `int.or`, `int.xor`, `int.shift-left`, `int.shift-right`, `int.popcount`, and `int.count-trailing-zeros`), string concatenation (`+`, including `String` + `Int`), pure `text.*` words (`text.length`, `text.reverse`, `text.contains`, `text.starts-with`, `text.ends-with`, `text.join`, and `int.to-string`), pure list/array operations (literals, indexing with negative-index bounds, `list.length`, `array.length`, `list.first`, `list.last`, `list.slice`, and `list.contains`), local bindings (`let` and mutable `var` with reassignments, including `let x = if ...`, `let x = match ...`, and `let x = a |> f`), top-level `const` values, `if`/`else` (both value-returning and state-updating), `for n in range(start, end)` loops (lowered to a bounded fold threading mutated locals), `flow` / `with` / `|>` pipelines (including `try` on flow steps), `Result<T, E>` (`ok`, `err`, `try`, `catch`, `error.new`, `error.code`, `error.message`, plus inferred `Result` words), and direct or mutually recursive calls (including omitted trailing word defaults). For a target word returning `Result<T, E>`, `expects` may take `T` (proving the target succeeds with `ok` on every eligible input) or `Option<T>` (proving both `ok` as `Some` and `err` as `None` in one law). Recursive and mutually recursive strongly connected components are emitted with structural call-depth fuel (`256 - depth`), matching the interpreter's exact 256-frame limit without requiring custom termination proofs. Records and user `choice` types may nest arbitrarily over supported types, with field access, positional or named constructors, omitted trailing defaults, and `match` (including non-tail `match` and `case _`); emitted Lean structures and inductives derive `DecidableEq` and `Repr`. `Option<T>` works for any supported payload type `T`. The generated theorem restricts every input integer to Zhex's signed 128-bit range, including list elements, nested record fields, choice payloads, and `Option.Some`.

The runner accepts `-report=json` for machine-readable output (single laws and `-project` manifests), cleans up temporary Lean directories by default (pass `-keep-artifacts` to inspect them), caches the compiled `Laws.olean` per toolchain and semantics hash under the user cache directory Go reports for your platform (`~/.cache/zhex/laws` on Linux), bounds each Lean run at ten minutes, and keeps project manifest paths scoped inside the manifest directory.

Mutable collection operations, `Map`, `Set`, `Stack`, file and console I/O, and unbounded `while` loops fall outside the current subset. Keep the words selected for proof focused on pure behavior, as in the absolute value example where `print` runs only in the sample program.

## What a verified proof covers

The theorem describes a top-level call in the signed 128-bit interpreter model. It relies on the checked-tree exporter and the model matching interpreter behavior. Keep ordinary tests for integration and for code outside the law. Run the tool with local Lean proof sources you trust; the checker's guarantee is about the proof, not about what checking a file can do to the machine.

| Execution mode | What Laws checks |
| --- | --- |
| Interpreter | Lean proves the law on the generated 128-bit model. The test suite compares selected cases with the interpreter. |
| Native | Representative outputs and diagnostics are compared against the 128-bit model and interpreter. |
| Browser WebAssembly | Representative outputs and diagnostics are checked against the 64-bit target's bounds, including the places where the integer widths differ. |

For example, `math.abs(-9223372036854775808)` returns `9223372036854775808` under the interpreter and native builds. Browser WebAssembly reports overflow because the answer exceeds its signed 64-bit maximum. Compiled execution is covered by these sampled checks. A successful proof report always names the interpreter profile.

From the Zhex checkout, run `just laws-targets` for the compiled-target checks. It needs the pinned Lean toolchain, Go for native builds, `wasm-tools` to assemble WebAssembly, and Node to run the Browser WebAssembly artifact. The CI job uses Node 24. See [Compiling Zhex](compiling.html) for `wasm-tools` setup.
