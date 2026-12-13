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
| `tools/laws/` | Owns the opt-in runner, source loading, and verification reporting. Runs proofs in isolated build directories and keeps generated files available for inspection. |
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
