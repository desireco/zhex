# Zhex Laws implementation plan

Start with a proof about the existing `math.abs` word on the 128-bit interpreter. Then run the same proof workflow on a second scalar word in a separate project directory. The first example verifies the connection to real Zhex code. The second verifies that someone can use Laws on their own code. [Implementation ticket #255](https://github.com/desireco/zhex/issues/255) · [Research and requirements](https://github.com/desireco/zhex/issues/255#issuecomment-7402121469)

## Anticipated milestones

| Milestone | Completion criteria |
|---|---|
| 1. Verify the workflow | Check the `math.abs` law and a separate project's scalar law in Lean. Publish the runnable guide with the experimental runner. This is #255. |
| 2. Support routine project use | Check multiple named laws with `-project laws.json`, test the workflow from a separate project, and use a dedicated proof workflow in CI. |
| 3. Verify immutable values | Check laws over flat records with `Int` and `Bool` fields and over `Option<Int>` and `Option<Bool>`. Verify nominal type identity, field access, record construction, Option cases, and integer range checks. |
| 4. Validate additional targets | Compare the signed 128-bit model with real interpreter, native, and Browser Wasm execution. Check integer boundaries, short-circuit behavior, and the last permitted word frame. Keep proof reports scoped to the interpreter model. |

Application-level `Result` support needs a law interface that can express expected success and failure outcomes. Track it alongside expanded data types, loops, recursion, and mutation as future exporter work.

## Inspect a generated statement

The exporter can be exercised before the proof runner is ready. From the repository root, pass the path to a law file and the three selected words. The law file's sibling modules stay where they are.

```sh
go run ./tools/laws -word math.abs -requires abs-requires -expects abs-expects \
  /path/to/project/abs-law.zhex > /tmp/AbsModel.lean
```

This command emits Lean source, including `ZhexLaw.Goal`. A generated statement is an obligation waiting for a proof. The exporter only needs Go.

## Set up the proof toolchain

Proof checking requires Lean 4.36.0, as pinned in `laws/lean-toolchain`. With [Elan](https://github.com/leanprover/elan) on your `PATH`, run:

```sh
elan toolchain install leanprover/lean4:v4.36.0
elan run leanprover/lean4:v4.36.0 lean --version
```

The runner invokes the pinned toolchain through Elan or accepts a matching `lean` executable. Run `just laws` for the example proofs, project workflow, differential checks, and rejection cases. `just test` and building the website remain usable without Lean.

## Check a project

`go run ./tools/laws -project laws/examples/laws.json` runs an example project manifest. Each law supplies a unique name, relative Zhex and Lean source paths, three selected Zhex words, and an optional `expect` — `holds` (the default) or `rejected`. The runner compares every outcome with its expectation, so a green run certifies that held proofs still hold and pinned rejections still reject: when a law fails for a real reason and the word is fixed, the failing case stays as a named `rejected` entry. A disagreement is triaged as model, interpreter, or law, and a finding counts only once `zhex run` reproduces it on the real binary. The [website guide](../site/src/content/docs/laws.md#expect-outcomes-and-keep-a-replay-suite) records the practice. The [Laws workflow](../.github/workflows/laws.yml) runs the proof suite on changes to its dependencies on `main` and on manual dispatch.

`just laws-targets` runs the target comparison in the same workflow. It uses Go for native builds and `wasm-tools` and Node for Browser Wasm. CI runs Node 24. Cases pin 64-bit and 128-bit limits, both short-circuit outcomes, and word frame exhaustion. These are sampled executions of real compiled artifacts. The theorem and proof verifier keep the signed 128-bit interpreter profile.

## Repository layout

| Location | Responsibility |
|---|---|
| `laws/` | Owns the `Laws` Lean package, its `lean-toolchain` pin, the executable model, and reusable lemmas. Use Lake and start with dependencies shipped in the pinned toolchain. |
| `internal/lang/` | Owns the exporter that reads the checked Zhex tree and emits Lean definitions and proof obligations. |
| `internal/laws/` and `tools/laws/` | `internal/laws/` owns the opt-in runner, manifest reader, verification reporting, and trusted `Check.lean`; `tools/laws/main.go` is the `go run ./tools/laws` entry point. Runs proofs in isolated build directories and keeps generated files available for inspection. |
| `site/src/content/docs/laws.md` | Explains the workflow to Zhex programmers and becomes the runnable guide when the spike is verified. |

Keeping these pieces in the Zhex repo lets a change to execution semantics update the implementation, Lean model, and differential tests together. Normal Zhex commands and the website build remain independent of Lean. [Lake reference](https://lean-lang.org/doc/reference/latest/Build-Tools-and-Distribution/Lake/)

## Implementation order

1. **Pin Lean and model the supported operations.** Use signed 128-bit inputs, an explicit successful value or runtime diagnostic, and range checks on each supported arithmetic result. Add only the scalar operations the two examples need. Include the 256-frame call limit and preserve evaluation order and short-circuiting. Record the exact toolchain version used by the proof runner.
2. **Export checked definitions.** Start with `CompileModules`. Take the law source and explicitly selected word names, resolve imports using existing Zhex module rules, and traverse the selected target and predicates through resolved calls. Emit stable names and diagnostics pointing at the first unsupported reachable construct. Cover unsupported syntax, calls, and types with the same rule. Reject cycles and defer omitted defaults and indirect calls. Unrelated words still go through the usual Zhex checker and do not need a Lean translation.
3. **Generate the statement before supplying the proof.** Quantify over representable arguments. The precondition is a Boolean word over those arguments. For `math.abs`, also establish that it classifies the intended domain exactly. Require a successful target result and a true postcondition over the arguments and that result. Evaluate the computation under the declared top-level entry context. Evaluate the law predicates independently of the target's frame budget.
4. **Verify the proof and report the outcome.** Let the proof supply evidence for a statement owned by the generated artifacts. Have a trusted check validate the resulting declaration against that statement and enforce a transitive axiom allowlist. Lean's `#print axioms` can help diagnose rejections. Evaluate whether a version-appropriate kernel recheck fits the initial workflow. A successful process exit or textual search for forbidden tokens is insufficient. Regenerate the statement and definitions on every invocation. Report the chosen law, profile, result, assumptions, and generated artifact path. [Lean proof validation guide](https://lean-lang.org/doc/reference/latest/ValidatingProofs/)
5. **Exercise the same runner from outside the checkout.** Run against a small user-style project in a temporary directory. Supply a Zhex law file, target word, precondition and expectation names, and sibling Lean proof. Resolve sibling Zhex modules from the law file's directory. Document one verified command that works with an external source tree. Keep this interface experimental and leave automatic discovery, a production subcommand, and package distribution for later.
6. **Complete the website guide from the verified examples.** Include prerequisites and pinned setup, exact commands and expected output, a complete user-project example with its Lean proof, supported syntax and targets, failure diagnosis, and how to recheck after an edit. Reuse or check the examples against the proof fixtures so the guide reflects the running workflow.

## Evidence for review

| Check | Evidence |
|---|---|
| Accepted proof | `math.abs` succeeds and returns the correct nonnegative value for every representable input except the minimum. The external project proves a second law with the same runner. |
| Model vs. interpreter | Compare the minimum, its successor, negative and positive inputs, zero, and the maximum. A short-circuited fault must stay unobserved. Check the accepted call-depth boundary and the first call beyond it. |
| Changed program or theorem | A modified imported implementation invalidates the proof. A claim requiring success at the minimum, a missing proof, and a proof with a different statement each fail. |
| Proof assumptions | Reject `sorry`, a disallowed axiom used through an import, and compiled-evaluation assumptions. Record the accepted theorem's actual dependencies. |
| Eligibility | Reject an unsupported reachable operation with its file and position. Permit unrelated checked words without translating them. |
| Documentation and integration | Run the documented examples from a fresh checkout and a separate program folder. Run the focused proof checks, `just test`, and `go vet ./...`. Check the built guide and its navigation and search entries. |

The result is a proof about the generated interpreter model. The checked-tree translation and semantic model remain part of what the result trusts. Differential checks compare them with Go execution. The first milestone makes no claims about native or WebAssembly compilers or about proofs from untrusted sources.

## One spec, many implementations (#303)

This is a plan for carrying laws the repository already states in prose and tests into the manifest. No exporter, model, manifest, or interpreter change lands under #303; every extension and slice below needs its own ticket.

### What is true today

File and line numbers are those of commit `3c9bf3a7` (2026-12-24).

- The exporter is no longer scalar-only. `leanType` handles `Int`, `Bool`, `String`, `List<T>`, `Array<T>`, `Option<T>`, `Result<T, Error>`, `Error`, records, and user `choice` types (`internal/lang/laws_values.go:48-135`); `inputRanges` guards nested integer elements and fields (`laws_values.go:195-256`). `TestExportLeanLawStringAndCollections` already exports string and list operations (`internal/lang/laws_values_test.go:389-433`), and the website guide lists those types (`site/src/content/docs/laws.md:8`, `:312-314`). The shipped proof examples are still scalar, record, and option laws (`laws/examples/laws.json:1-31`).
- A law still selects one target word. `Law` holds one `Word`, one `Requires`, and one `Expects` (`internal/lang/laws.go:11-13`); `ExportLeanLaw` resolves only those three roots (`laws.go:17-28`); `emitGoal` states one target call (`laws.go:649-673`). The manifest accepts only one `"word"` string (`internal/laws/project.go:279-298`), and the single-law CLI has one `-word` flag (`internal/laws/runner.go:18-21`). There is no shared Goal for several implementations.
- The exporter's builtins are a fixed read-only list (`internal/lang/laws.go:539-631`): arithmetic and bitwise operations, `Result`/`Error` constructors and readers, `list.length`/`array.length`, `list.first`/`last`/`slice`/`contains`, `text.length`/`reverse`/`contains`/`starts-with`/`ends-with`/`join`, and `int.to-string`. The Lean model has the matching arithmetic and bitwise functions (`laws/Laws.lean:44-122`), `Result` helpers (`:138-158`), read-only list helpers (`:172-203`), and text helpers (`:205-227`).
- Statements cover local `let`/`var`/assignment, `if`, `for ... in range`, `match`, `flow`, `pass`, and final `return` (`internal/lang/laws.go:177-266`). `while` is rejected (`laws_test.go:239-258`); the model has only `forRange` (`laws/Laws.lean:127-136`). The parser names collection loops `for-collection` (`internal/lang/parser.go:818`), but the emitter only lowers the `"for"` range kind (`laws.go:215-223`, `laws_state.go:130-169`), so a collection loop falls through to the unsupported statement error. `collect` is rejected (`laws.go:269-271`), and an early `return` inside a loop or branch is rejected (`laws_state.go:228-229`; `laws.go:189-190`).
- The model's `List` is immutable, and no `list.new`, `list.append`, `list.insert`, `list.map`, or list index write is exported (`laws.go:539-631`; `Laws.lean:172-203`). Zhex's mutating words change the receiver and return it (AGENTS.md, Collections and resources), so translating `list.append(blocks, x)` as a discarded pure call would be wrong. A checked index read is also refused (`laws.go:289-299`; `laws_test.go:92-125`).
- `text.split`, `text.replace`, `text.trim`, `text.slice`, `text.lower`, and `text.word-count` are neither exported nor modeled (`laws.go:590-603`; `Laws.lean:205-227`).
- `Bytes` is outside the exporter and model. `leanType` has no `Bytes` case (`laws_values.go:48-135`), the model has no byte representation (`Laws.lean:1-229`), and positioned tests pin the refusal (`internal/lang/laws_test.go:474-515`, `laws_values_test.go:108-150`).
- Examples are decoded with the `json.decode` mapping: `Int`, `Bool`, `String`, `Error`, `Option`, `List`, `Array`, records, and choices (`internal/lang/laws_example.go:57-201`). `Option<Option<T>>` is refused (`laws_example.go:136-139`), and `Bytes` has no mapping (the record lookup fails at `laws_example.go:169-172`). The runner exports a law before it decodes or replays its example (`internal/laws/project.go:180-204`), and replay calls the single target once (`laws_example.go:237-287`). The guide documents this mapping (`site/src/content/docs/laws.md:220`).
- The runner, manifest reader, and verifier live in `internal/laws/runner.go`, `internal/laws/project.go`, `internal/laws/verify.go`, and `internal/laws/Check.lean`; `tools/laws/main.go:23-29` is the thin `go run ./tools/laws` entry point.

### Candidate laws

| Candidate | Words | Law in one line of Zhex | What the exporter and Lean model lack | How a counterexample looks | Can an `example` replay it? |
|---|---|---|---|---|---|
| text-diff patch law (#220) | `diff.lines(a, b)`, `diff.apply(text, changes)`, `diff.Change` (`examples/modules/text-diff/diff.zhex:26-29`, `:57`, `:131`) | `diff.apply(a, diff.lines(a, b)) try == text.replace(b, "\r\n", "\n")`; equivalently `== b` when `b` already uses LF. The tests state the same law over fixed cases and a 300-case sweep (`diff.test.zhex:17-19`, `:49-66`). | `text.split`/`text.replace` (`diff.zhex:33-34`); `list.new`/`list.append`/`list.insert` (`:38-48`, `:106`, `:111`, `:113`, `:142`); collection `for` (`:46`, `:137`); `while` (`:68`, `:71`, `:78`, `:96`, `:105`); nested `List<List<Int>>` values need operations, though the type itself already translates. A law over `(a, b)` needs a wrapper word in the law source because the manifest target is one word, unless the shared-target slice lands. | A dropped or inserted line makes `apply` return the wrong text or `diff-apply` error for `a = "a\nb"`, `b = "a\nc"`; a CRLF bug returns `b` with CRLF or wrong lines instead of `a\nx\n` for the CRLF case; a misaligned patch such as `apply("x\n", [Change.Delete("y")])` must fail rather than patch silently. | Yes after export works: two string parameters fit the example mapping. Today it cannot replay because `readWitnesses` exports first (`project.go:186-191`). One example is only a witness, not the sweep. |
| md round-trip law (#284) | `md.parse(text)`, `md.render(doc)`, `md.Doc`, `md.Block` (`examples/modules/md-report/md.zhex:219-231`, `:271`, `:342`); write-side `md.paragraph`, `md.heading`, `md.table` and `_esc` (`:154-188`, `:915-924`) | Canonical text: `md.render(md.parse(text)) == text`. All text: `md.render(md.parse(md.render(md.parse(text)))) == md.render(md.parse(text))`. Data text: `md.paragraph(t)` and the other write-side words emit their escaped form (`md.zhex:111-129`; tests `md.test.zhex:89-94`, `:507-553`). | `text.split`, `text.replace`, `text.trim`, `text.slice` (`md.zhex:274`, `:291`, `:313`, `:316`, `:773`, `:890`); `list.new`/`list.append` (`:272-330`, `:343-356`, `:199-210`); collection `for` (`:196`, `:202`, `:514`, `:830`, `:870`); `while` (`:276`, `:285`, `:304`, `:345`, `:352`); early `return` in `_all` and `_all-dash-cells` (`:829-833`, `:869-873`); `list.map` callbacks/partials in `_esc` and `md.table` (`:187-188`, `:915-918`). | Before #284, `md.render(md.parse("Hello *world*"))` returned `"Hello \\*world\\*"`; a CRLF input fails the equality law because one pass returns LF; an aligned or unpadded table changes shape (so it belongs to the two-pass law); `md.paragraph("a < b & c")` returning unescaped text breaks the data-text law. | Yes after export works: one string parameter. Today it cannot replay because export rejects the module. One example witnesses only one canonical text; the fixture and 240-case sweep stay as tests. |
| zip CRC32 law (#213) | `zip.crc32(data: Bytes)`, helpers `_xor32`, `_table-row`, `_table` (`examples/modules/epub-book/zip.zhex:33`, `:46`, `:58`, `:72`) | For all `data: Bytes`, `zip.crc32(data) == crc32-bitwise(data)`, where `crc32-bitwise` is a simple one-bit reference (using `int.xor`/`int.shift-right`, already modeled) or a Lean CRC specification. The pinned check value is `zip.crc32(bytes.from-utf8("123456789")) == 3421780262` (`zip.zhex:66-71`; `zip.test.zhex:15-22`). | The whole `Bytes` type and `bytes.length`, `bytes.from-utf8`, and indexing (`zip.zhex:76-79`); `while` in all four loops (`:37`, `:49`, `:61`, `:77`); `list.new`/`list.append` in `_table` (`:59-62`). The example mapping cannot write `Bytes` today (`laws_example.go:105-201`). | A wrong reflected polynomial or table row makes `crc32("123456789")` differ from `3421780262` or `crc32(empty)` differ from `0`; an off-by-one in `_xor32` changes a multi-byte CRC while small ASCII cases may still pass. | No today, because `Bytes` has no example mapping. After the `Bytes` slice, yes with a chosen byte encoding (for example an integer array); one vector is a witness, while the theorem covers every `Bytes` value. |

The natural shared-Goal pilot is CRC32: the current table-driven arithmetic implementation and a small bitwise reference have the same `Bytes -> Int` signature, and one specification can state both. A Myers-vs-simple text diff pair is possible later, but it carries more data and `Result` machinery.

### Exporter and model extensions

All of these are proposed, not implemented.

| Extension | Needed by | Current gap and notes |
|---|---|---|
| Text primitives: `text.replace`, `text.split`, `text.trim`, `text.slice` (and `text.lower`, `text.word-count` if later laws need them), plus matching `Laws` functions | text-diff, md | Absent at `internal/lang/laws.go:590-603` and `laws/Laws.lean:205-227`. Match Zhex code-point semantics, including `text.split`'s empty-separator code-point rule (`docs/standard-library-plan.md:124`), all-occurrence replace, and trim/slice bounds. Test the model against interpreter vectors first. |
| Collection iteration: lower `for x in list` to a fold over the modeled list | text-diff, md, zip | Parser emits `for-collection` (`parser.go:818`), while the emitter only handles range `for` (`laws.go:215-223`; `laws_state.go:130-169`). Decide whether source mutation during iteration is rejected, as in the interpreter, and keep traversal behavior in the pure subset. |
| Local list construction and mutation: `list.new`, `list.append`, `list.insert`, with a sound model for the mutating-receiver contract | text-diff, md, zip | Absent from `laws.go:539-631` and `Laws.lean:172-203`; the model list is immutable. Either thread local list state through statements the way scalar assignments are threaded (`laws_state.go:173-239`), or restrict/refactor to a fresh-list subset and reject aliasing/escaping positions with positioned diagnostics. This is the main soundness question. |
| `list.map` with callbacks/partials (and the partial flow-step path if needed) | md write-side escaping | Calls to host `list.map` are not exported (`laws.go:539-631`); partial flow steps are rejected (`laws.go:447-449`). Callbacks run once per element in source order; the model needs a pure function application over the list. |
| Early return inside loop/branch | md helpers, possibly others | Rejected at `laws.go:189-190` and `laws_state.go:228-229` (`laws_test.go:839-870`). Either export a last-value/early-return lowering or refactor the two md helpers to an accumulator; pick per proof cost. |
| Loop strategy for `while` | text-diff, md, zip | No `while` in `laws.go:177-266`; explicit rejection in `laws_test.go:239-258`; model has only `forRange` (`Laws.lean:127-136`). Options are a sound bounded-pattern lowering, an explicit termination witness/measure, or behavior-preserving module refactors to `for` loops in a later ticket. General automatic termination of arbitrary `while` is not proposed. |
| `Bytes` type and minimal operations: representation, `bytes.length`, indexing, equality, `bytes.empty`/`bytes.from-list`/`bytes.from-utf8`/`bytes.concat` only as needed, input ranges, and example decoding | zip | Absent from `laws_values.go:48-135`, `Laws.lean`, and `laws_example.go:105-201`; fences at `laws_test.go:474-515` and `laws_values_test.go:108-150`. Choose Lean `ByteArray` or `List UInt8` after a small trial; define how a manifest example writes bytes and update the guide's mapping. |
| Shared Goal for several target words: manifest/manifest validation, `Law` selection, generated Goal, report, and example replay | CRC32 shared law and later implementation pairs | Single target today at `laws.go:11-13`, `laws.go:649-673`, `project.go:279-298`, and `runner.go:18-21`. A small design is one entry naming several target words with one signature/requires/expects/proof, a Goal that states every target satisfies the law, and an example replayed against each target. A conjunction Goal is enough for the manifest workflow; keeping dependent proofs unchanged when implementations swap needs a stable interface and is a separate, later question. |

### Slices

Sizes are relative to this repository: S is a focused exporter/model/test/docs change, M is a new operation family with model and proof tests, and L touches several statement or type families or needs an uncertain proof. Each slice is a separate ticket and must leave `just laws` green with its own proof or recorded finding.

| Order | Slice | Size | Depends on | What proves it done |
|---|---|---|---|---|
| 1 | **S1. Pin a list/string law in the existing subset.** Add one manifest example over `String` and `List<String>` using only exported types and operations, with a Lean proof and an `example`. No exporter change. | S | none | `just laws` verifies the new entry and replays its example; the guide, `site/llms.txt`, and `docs/tests.md` record it. Do this first: it is the cheapest proof that non-scalar inputs and examples work end to end and will expose any model mismatch before extensions. |
| 2 | **S2. Early return inside loop/branch**, or refactor md's two helpers if that is smaller. | S | none | Export tests cover early return in `if` and loop bodies and the existing early-return fence is updated; a small Lean-checked law uses it. If refactoring instead, `md._all` and `md._all-dash-cells` still pass their tests and export without early return. |
| 3 | **S3. Shared Goal for two target words.** Add manifest/selection/Goal/report support with a toy scalar pair and one proof. | M | none | One manifest entry names two targets, one Lean proof checks `Goal`, and the example replays both targets; a second target with the wrong signature fails with a positioned error; rejection tests and docs cover the schema. |
| 4 | **S4. Text primitives and Lean functions** for `text.replace`, `text.split`, `text.trim`, `text.slice`. | M | none | Export/model tests cover each word and edge cases (empty separator, CRLF, Unicode, bounds); a small Lean proof using them checks; interpreter differential cases agree. |
| 5 | **S5. Collection `for` over lists.** Lower `for-collection` to a fold, preserving read-only source checks. | M | none | A law traversing `List<Int>`/`List<String>` exports and checks in Lean; source mutation is rejected or modeled consistently with the interpreter; tests cover both. |
| 6 | **S6. Minimal `Bytes` model and example mapping** (only operations the CRC law needs). | M | none | A `Bytes` parameter exports and checks a small Lean property; a manifest example with bytes decodes and replays; the guide's example mapping is updated; no full UTF-8/lossy surface is added. |
| 7 | **S7. `list.map` callbacks/partials** for write-side md escaping. | M | none | A small list-map law exports and checks; `md.paragraph`/`md.heading` export; an escaping law proof checks against `md.test.zhex:538-539` vectors. |
| 8 | **S8. Loop-strategy spike for `while`.** Try one bounded target loop (`_xor32` or a small `while i < n` word) with candidate lowering/measure/refactor options. | S/M | none | Either a Lean proof checks with no new axioms and the model matches interpreter cases, or the finding is recorded with the chosen next step (for example, a module refactor ticket or dropping that law). Do not promise a general `while` translation. |
| 9 | **S9. Local list building and mutation** (`list.new`, `list.append`, `list.insert`) with a restricted or state-threaded model. | L | S5 | A word that builds and returns a list inside a loop exports and checks in Lean; aliasing/escape cases have positioned `unsupported-code` fences; model tests match interpreter vectors. This unblocks all three candidate modules. |
| 10 | **S10. md data-text escaping law** (paragraph, heading, then table). | M | S4, S7, S9 | `md.paragraph`/`heading` (and `table` once nested list-map/list building is ready) export; a Lean proof checks the escaping contract; manifest example replays; rejected pre-fix form stays as a pinned case if useful. |
| 11 | **S11. md round-trip law.** Use a wrapper word in the law source for `render(parse(text))`, add the canonical-text or two-pass law. | L | S4, S5, S9, S8 (for md loops) | Export succeeds for the wrapper and reachable md words; a Lean proof checks the chosen law (or the finding explains which precondition/loop gap blocks it); manifest example replays a canonical document. |
| 12 | **S12. zip CRC32 shared law.** Add a bitwise CRC reference in the law source and one shared Goal over `zip.crc32` and the reference, with a `Bytes` example. | M/L | S3, S6, S8, S9 | Both targets appear in one manifest entry and one Lean proof checks the equality/CRC specification; example replays a `Bytes` input; known vectors remain as tests. If the proof is too hard, record the blocker rather than claiming it. |
| 13 | **S13. text-diff patch law.** Use a wrapper word `patch(a, b)` calling `diff.lines` and `diff.apply`; state CRLF-normalized equality. | L | S4, S5, S8, S9 | Export succeeds for the wrapper and reachable diff words; a Lean proof checks the patch law (or records the loop/proof blocker); manifest example replays `a`/`b`; the existing sweep stays as tests. |
| 14 | **S14. Stable interface experiment for dependent proofs** (optional, after a real shared law). | L | S3, S12 | A Lean-only toy dependent proof stays unchanged when one implementation is swapped and only the interface obligation is reproved; if no clean interface appears, record that Zhex needs a spec/interface design before promising this. |

**Do first:** S1, because it is small, needs no exporter change, and tests the current non-scalar claim plus the example replay path. Then S2 or S3 (whichever the next ticket owner wants): both are small and independent, and S3 gives the shared-Goal mechanism before the larger candidate laws.

**Not worth doing now:** a general automatic `while` translator with termination proofs (use a bounded-pattern spike or module refactors instead); a full `Bytes`/UTF-8/lossy model for the CRC law (only raw bytes, length, indexing, and the needed constructors); a universal proof of `zip.archive`'s byte layout (the pinned byte tests are the right tool); `md.to-html` shape/escaping proofs before the parse/render law; a Myers complexity proof (only patch correctness is stated); and a generic Zhex interface syntax for dependent proofs before a shared Goal has been tried.

### Where the plan is unsure

- **Mutable list translation:** whether to thread local list state like scalar `var`s (`laws_state.go:173-239`) or restrict to fresh local lists and reject aliasing. Find out with a spike on `_zeros`/`_fit-row` and adversarial aliasing cases; choose the smaller sound subset.
- **`while` termination:** whether a bounded-pattern lowering is sound enough for these modules or whether their loops should be refactored to `for range`/collection loops. Find out with S8 on `_xor32` first, then one md loop; a proof that needs an unproved termination axiom is not acceptable.
- **String model fidelity:** Lean `String` operations must match Zhex's code-point `text.*` rules, especially `text.split` with an empty separator and `text.replace` on all occurrences. Find out with differential vectors for CRLF, emoji, combining marks, and empty strings before proving md.
- **`Bytes` representation and examples:** `ByteArray` versus `List UInt8`, and what JSON shape a manifest `example` should use. Find out in S6 by exporting one `Bytes` law, proving a length/index property, and replaying an example; update `site/src/content/docs/laws.md:220` if the mapping changes.
- **md's canonical precondition:** formalizing "canonical text" may be harder than proving the two-pass idempotence law. Find out by trying the two-pass wrapper first and a small structural precondition second; do not promise the equality law for all text.
- **Shared Goal and dependent proofs:** a conjunction Goal may be enough for one manifest entry, but it does not by itself keep a dependent proof unchanged when an implementation swaps. Find out in S3 whether one proof file can be shared, then try the Lean-only interface in S14 before adding any Zhex surface.
- **Proof cost of the CRC and diff loops:** reasoning about 256 table rows or Myers traces in Lean may be much larger than the Zhex code. Find out in S12/S13 with a small version first; if the proof is impractical, keep the tests and record the boundary instead of promising a proof.

### Evidence for review

| Check | Evidence |
|---|---|
| Scope of #303 | The change is documentation only: no exporter, model, manifest, or interpreter file changes; the plan names the current code by file and line. |
| Each later slice | Its ticket has failing tests first, a Lean-checked proof (or an explicit recorded finding), `just laws` green, and updated guide/`llms.txt`/`docs/tests.md` where behavior or docs change. |
| Candidate laws | Each held law has an `example` that replays through the interpreter; each counterexample above is reproduced with `zhex run` on the real binary before a model or law fix. |
| Shared Goal | One manifest entry verifies two implementations against one proof, and a wrong signature or swapped implementation is rejected or rechecked as the slice states. |
