---
title: Zhex Laws
description: Write properties in Zhex and use Lean to prove them for every input in a stated domain.
section: Tools
order: 135
---

**Status: experimental.** Laws checks proofs about pure Zhex programs over `Int`, `Bool`, `String`, `List`, `Array`, nested records, `Option`, user `choice` types, `Result`/`try`/`catch`, bounded recursion, local `var` bindings, and `for ... in range` loops. It takes a Zhex implementation and predicates that describe the law, then asks Lean to check a proof of the generated theorem. The [Laws implementation plan](https://github.com/desireco/zhex/blob/main/docs/laws-plan.md) lists the next exporter work and candidate laws; proposed extensions there are not implemented.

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

## Prove a law about integer literals

A law can pin a language rule. Integer literals take `0x`, `0o`, and `0b` prefixes and `_` separators between digits, and every spelling denotes the same `Int` as its decimal spelling. This word selects one of four spellings by index, and the expectation names each answer in plain decimal, so the law holds only when every spelling folds to that value. Put both in `literal-law.zhex`.

```zhex
word literal(n: Int) -> Int
    if n == 0
        0xFF
    elif n == 1
        0o600
    elif n == 2
        0b1010_0101
    else
        10_000_000

word literal-requires(n: Int) -> Bool
    n >= 0 and n <= 3

word literal-expects(n: Int, answer: Int) -> Bool
    (n == 0 and answer == 255) or (n == 1 and answer == 384) or (n == 2 and answer == 165) or (n == 3 and answer == 10000000)
```

The precondition keeps `n` within the four indexes. The generated definitions carry the folded values — `(255 : Int)`, `(384 : Int)`, `(165 : Int)`, and `(10000000 : Int)` — so [LiteralProof.lean](https://github.com/desireco/zhex/blob/main/laws/examples/LiteralProof.lean) splits the index into its four values and checks each branch against them. Change a spelling to one that folds elsewhere, `0o601` for `0o600`, and the proof no longer checks.

```sh
zhex laws -word literal -requires literal-requires -expects literal-expects \
  -proof laws/examples/LiteralProof.lean laws/examples/literal-law.zhex
```

## Check a project in CI

Put a `laws.json` file in your program with one entry per law. Give each law a unique name. The source and proof paths are relative to the manifest, and Zhex imports still resolve relative to the source file. This [example manifest](https://github.com/desireco/zhex/blob/main/laws/examples/laws.json) runs the count proof and the literal law above and one replay entry — the next section explains it.

```json
{
  "laws": [
    {
      "name": "clamp-count",
      "source": "count-law.zhex",
      "word": "counts.clamp-count",
      "requires": "clamp-requires",
      "expects": "clamp-expects",
      "proof": "CountProof.lean",
      "example": { "count": -5 }
    },
    {
      "name": "literal-spellings-fold",
      "source": "literal-law.zhex",
      "word": "literal",
      "requires": "literal-requires",
      "expects": "literal-expects",
      "proof": "LiteralProof.lean",
      "example": { "n": 1 }
    },
    {
      "name": "shift-right-floors",
      "source": "shift-law.zhex",
      "word": "half-shift",
      "requires": "half-requires",
      "expects": "half-expects",
      "proof": "ShiftProof.lean",
      "expect": "rejected"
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

To try the repo example, run `zhex laws -project laws/examples/laws.json` (or `go run ./tools/laws -project laws/examples/laws.json`). The output includes `Law "clamp-count": Verified counts.clamp-count` and `Law "literal-spellings-fold": Verified literal`, reports the replay entry as `rejected as expected`, and ends with `3 of 3 project laws as expected`. The runner validates the whole manifest before starting, checks proofs in manifest order, compares every outcome with its expectation, reports each law that is not as expected, and exits nonzero if any are. Use this command in CI on trusted proof sources: a Lean proof file is Lean source, and elaborating one can execute Lean commands. The checker rules out a proof that does not prove the law. It does not make running Lean on a file safe.

## Expect outcomes and keep a replay suite

Every manifest entry states the outcome its check must produce. `expect` is `holds` by default: the proof must check. An entry marked `"expect": "rejected"` must fail, and a run is green only when both are true — so an entry cannot silently stop replaying. A rejection comes from the proof pipeline itself: a proof that does not compile, or one the checker refuses — a false statement, a `sorry`, or an axiom outside the allowed set. A tool failure (Lean missing, a broken path) is never a rejection, and no expectation covers it.

The replay entry in the example manifest states a law that looks right and is not: that `int.shift-right` halves by truncating division.

```zhex
word half-shift(n: Int) -> Int
    int.shift-right(n, 1)

word half-requires(n: Int) -> Bool
    true

word half-expects(n: Int, answer: Int) -> Bool
    answer == n / 2
```

[ShiftProof.lean](https://github.com/desireco/zhex/blob/main/laws/examples/ShiftProof.lean) is the attempt, and it cannot close: `int.shift-right(-1, 1)` is `-1` because the word floors, while `-1 / 2` is `0` because division truncates. The proof's stuck goal names the difference — `n.fdiv 2 = n / 2`. The entry carries `"expect": "rejected"`, the run reports `Law "shift-right-floors": rejected as expected`, and the suite records why `int.shift-right` is floored division and not the truncating word.

A proof can also hold because it covers nothing: when `requires` is never true, the theorem is true whatever the word does. Give each held law an `example`, one input it applies to, as an object with one member per parameter of the target word. Every project run replays it through the interpreter before the proof: `requires` must return true, the word must return, and `expects` must return true, or the law fails and the report names the input and the step. Values follow [`json.decode`](json.html)'s mapping — `Int` is an integer number anywhere in the signed 128-bit range, a record is an object with every field, a list or array is an array, and `Option` is `null` for `None` and the value itself for `Some`. A choice is an object naming one variant with its fields, `{"Bump": {"delta": 3}}` or `{"Zero": {}}`, and an `Error` is `{"code": "…", "message": "…"}`. `Option<Option<T>>` cannot be written. A missing, extra, wrongly typed, or out-of-range value is a manifest error that stops the run before any law. A target that returns a `Result` follows its theorem: with a success-typed `expects` the example must return `ok`, and with an `Option<T>` one an `err` reaches `expects` as `None`. A held law without an `example` passes with a note, unless its `requires` body is just `true`. A rejected law takes no `example`.

Keep a replay entry whenever a law fails for a real reason. When you fix a word, keep the failing law beside the fixed one and mark it `"expect": "rejected"`: a green run then certifies two things at once — the laws you hold still hold, and the rejections you fixed still reject. When a word's behavior is deliberately outside a law, write the limiting law and mark it rejected, so the suite records the boundary of what is guaranteed. Name each entry for what it pins, the way a test name names its scenario.

Treat a disagreement between the model and a real run as three possible verdicts: the model is wrong, the interpreter is wrong, or the stated law is wrong. Decide which before changing anything, and let a run decide it — a finding counts only once `zhex run` reproduces it on the real binary. A model or law fix updates the affected files; an interpreter fix lands test-first.

The same workflow settles a semantic question before the code ships: write each candidate's law, prove the property you intend, and keep the candidates that fail as rejected entries. The proofs become the record of why the shipped semantics is the shipped semantics.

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

Start with pure words over `Int`, `Bool`, `String`, `List<T>`, and `Array<T>` using comparisons, boolean operators (`and`, `or`, `not`), checked arithmetic (`+`, `-`, `*`, `/`, `%`, and `int.mod-floor`, modeling overflow and division by zero), 128-bit two's-complement bitwise words (`int.and`, `int.or`, `int.xor`, `int.shift-left`, `int.shift-right`, `int.popcount`, and `int.count-trailing-zeros`), string concatenation (`+`, including `String` + `Int`), pure `text.*` words (`text.length`, `text.reverse`, `text.contains`, `text.starts-with`, `text.ends-with`, `text.join`, and `int.to-string`), pure list/array operations (literals, indexing with negative-index bounds, `list.length`, `array.length`, `list.first`, `list.last`, `list.slice`, and `list.contains`), local bindings (`let` and mutable `var` with reassignments, including `let x = if ...`, `let x = match ...`, and `let x = a |> f`), top-level `const` values, `if`/`else` (both value-returning and state-updating), `for n in range(start, end)` loops (lowered to a bounded fold threading mutated locals), `flow` / `with` / `|>` pipelines (including `try` on flow steps), `Result<T, E>` (`ok`, `err`, `try`, `catch`, `error.new` without details, `error.code`, `error.message`, plus inferred `Result` words), and direct or mutually recursive calls (including omitted trailing word defaults). For a target word returning `Result<T, E>`, `expects` may take `T` (proving the target succeeds with `ok` on every eligible input) or `Option<T>` (proving both `ok` as `Some` and `err` as `None` in one law). Recursive and mutually recursive strongly connected components are emitted with structural call-depth fuel (`256 - depth`), matching the interpreter's exact 256-frame limit without requiring custom termination proofs. Records and user `choice` types may nest arbitrarily over supported types, with field access, positional or named constructors, omitted trailing defaults, and `match` (including non-tail `match` and `case _`); emitted Lean structures and inductives derive `DecidableEq` and `Repr`. `Option<T>` works for any supported payload type `T`. The generated theorem restricts every input integer to Zhex's signed 128-bit range, including list elements, nested record fields, choice payloads, and `Option.Some`.

The runner accepts `-report=json` for machine-readable output (single laws and `-project` manifests), cleans up temporary Lean directories by default (pass `-keep-artifacts` to inspect them), caches the compiled `Laws.olean` per toolchain and semantics hash under the user cache directory Go reports for your platform (`~/.cache/zhex/laws` on Linux), bounds each Lean run at ten minutes, and keeps project manifest paths scoped inside the manifest directory. In the JSON report each law carries its `expect`, its `example` result (`passed` or `failed`) or the advisory `note`, and, on a mismatch, `mismatch: true`, and the summary counts `verified`, `rejected`, `failed`, and `mismatched` laws.

The cache key includes the toolchain and the hash of `Laws.lean` so stale compiled semantics cannot be reused after the model changes. This matters for soundness: a stale cache can make a false statement appear to verify. The runner recompiles the generated model, proof, and checker for each run.

Mutable collection operations, `Map`, `Set`, inline named records (exporting any word or const whose type involves one fails `unsupported-code` with a positioned `laws: inline named record type ...` fence), `break` and `continue` (a range loop containing either fails with `laws: statement "break" here` at the keyword), a stepped `range` (a range loop with a step fails with `laws: range step` at the step), `Bytes` (the parameter, return, or expression that carries one fails with `laws: parameter type Bytes ...`, `laws: return type Bytes ...`, or `laws: expression type Bytes`) and the host words over it or over the OS — `bytes.*`, `encoding.*`, `hash.*`, and `random.*` (a call fails with `laws: call to ...`) — file and console I/O (including `read-line` and the interruptible `duration.sleep`), the `terminal` host surface, temporal types and words (`Date` through `ZonedDateTime`, `duration.from-milliseconds` included), unbounded `while` loops, and `defer` statements fall outside the current subset. Keep the words selected for proof focused on pure behavior, as in the absolute value example where `print` runs only in the sample program.

## What a verified proof covers

The theorem describes a top-level call in the signed 128-bit interpreter model. It relies on the checked-tree exporter and the model matching interpreter behavior. Keep ordinary tests for integration and for code outside the law. Run the tool with local Lean proof sources you trust; the checker's guarantee is about the proof, not about what checking a file can do to the machine.

A green proof does not rule out resource exhaustion or timing problems, and it says nothing about words outside the exported subset. Zhex reports runtime diagnostics for conditions the checker cannot decide, including the 256-frame call-depth limit. A `while` loop can run forever by design. The sampled `just laws-targets` checks compare native and Browser WebAssembly execution with the model and interpreter.

| Execution mode | What Laws checks |
| --- | --- |
| Interpreter | Lean proves the law on the generated 128-bit model. The test suite compares selected cases with the interpreter. |
| Native | Representative outputs and diagnostics are compared against the 128-bit model and interpreter. |
| Browser WebAssembly | Representative outputs and diagnostics are checked against the 64-bit target's bounds, including the places where the integer widths differ. |

For example, `math.abs(-9223372036854775808)` returns `9223372036854775808` under the interpreter and native builds. Browser WebAssembly reports overflow because the answer exceeds its signed 64-bit maximum. Compiled execution is covered by these sampled checks. A successful proof report always names the interpreter profile.

From the Zhex checkout, run `just laws-targets` for the compiled-target checks. It needs the pinned Lean toolchain, Go for native builds, `wasm-tools` to assemble WebAssembly, and Node to run the Browser WebAssembly artifact. The CI job uses Node 24. See [Compiling Zhex](compiling.html) for `wasm-tools` setup.
