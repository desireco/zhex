# Contributing to Zhex

Thanks for helping! This guide is short on purpose.

## Reporting an issue

Just [open an issue](https://github.com/desireco/zhex/issues/new/choose). No need to search first or write formally. The most useful things to include:

- The smallest Zhex program that shows the problem
- The command you ran and its full output
- What you expected instead

Confusing error messages count as issues. So do docs that don't make sense.

## Suggesting a change to the language

The language is deliberately small, and every new word is a long-term commitment. Open an issue describing what you're trying to do before writing code — language ideas get discussed before any implementation.

## Sending a pull request

1. Small fixes (typos, docs, an example) can go straight to a PR.
2. For anything larger, comment on the issue first so nobody duplicates the work.
3. Make sure these pass:

   ```sh
   just test        # interpreter, examples, and website build
   go vet ./...
   ```

4. If you change how the language behaves, add or update tests in `internal/lang` — tests are the language definition.

No commit message format required. This repo uses `feat:`/`fix:`/`docs:` prefixes, but we can retitle when merging.

## Repo map

- `internal/lang/` — the language implementation (`syntax.go`, `lexer.go`, `parser.go`, `check.go`, `eval.go`, `host.go`, `session.go`) and its tests. `std.go` embeds the pure-Zhex standard modules under `std/` with `go:embed`.
- `internal/zhexrt/` — the runtime the interpreter shares with native binaries
- `internal/native/`, `internal/wasm/` — the compiled targets and their differential tests
- `internal/lsp/`, `internal/laws/` — the language server and the Laws proof checker
- `cmd/zhex/` — the CLI; `cmd/zhex/engine/` is the browser engine
- `examples/` — validated example programs; the website runs them at build time ([details](docs/website.md))
- `docs/` — language contract, guides, and plans
- `site/`, `tools/site-data/` — the website
- `editors/` — editor support ([docs/editors.md](docs/editors.md))
- `laws/`, `tools/laws/` — the Lean proof package and runner
- `skills/` — installable agent skills
- `aoc/<year>/` — Advent of Code, one folder per year ([below](#advent-of-code))
- `performance/` — the [cross-language benchmarks](performance/README.md)

## Advent of Code

Each day is one file beside a `test.zhex` sibling module: the solution words plus a `word main` that reads standard input, so tests can `use dayNN`. Sample inputs live under `samples/`. From 2026 a shared `input.zhex` reads standard input (`input.load`) and splits it into trimmed non-blank lines (`input.lines`), so a day holds only puzzle logic. Solved days are published from the `aocSpecs` rows in `tools/site-data`. `just aoc` runs every year's suite, and `docs/aoc-<year>.md` is that year's findings log.

## Toolchain, CI, and publishing

- The toolchain floor is the `go` directive in `go.mod` (Go 1.26.0). Check a change against it with `GOTOOLCHAIN=go1.26.0 go test ./...`; the website is built with it.
- The tests run on the machine that pushes, not on GitHub: `just test` before every push, and `just laws` and `just laws-targets` when the Laws change. A push to `main` runs the website build, a short check on Windows and macOS, and, when editor files change, the editor checks. The **Verification bar** (`test.yml`) runs for pull requests; it and **Zhex Laws** can be started by hand.
- `go vet` at that floor rejects a computed string passed as a printf format. The native emitter keeps plain lines (`e.line(text)`, written verbatim) apart from formatted ones (`e.linef(format, args...)`).
- Generated native programs declare the same floor (`emittedGo` in `internal/native/compile.go`). A test pins it to `go.mod`, so raise both together.
- The README badges show each workflow's newest run. The **Main health** workflow (`.github/workflows/main-health.yml`, twice a day) keeps one `ci-red` issue open, mentioning the owner, while any workflow's newest run on `main` has not passed. It comments only when the failing set changes and closes the issue itself. Fix forward or re-run; do not close that issue by hand.
- `just publish` runs `go vet` and `just test` on a clean tree and pushes `main`. Every push to `main` deploys the website.
- `just test` runs its parts side by side and takes about three minutes on 16 cores with nothing cached. It needs `just` 1.42 or newer.
- Tests in `internal/native`, `internal/wasm` and `cmd/zhex/engine` begin with `t.Parallel()`, because each spends its time in a build or a program of its own. Leave it out of a test that changes the environment, the working folder or a package variable, sends signals, or measures time: nothing runs beside such a test.
- `just bench` measures the interpreter with allocation counts ([measurements](docs/measurements.md)); `just test-race` runs the race detector.
- Code rules for the WebAssembly compiler are in [docs/wasm-plan.md](docs/wasm-plan.md#rules-for-changing-the-compiler).

## Test seams in the Go API

`Session.SetSynchronousInput` keeps a program's `read-line` synchronous, as the interactive REPL does. `zhexrt.SetNetTLSConfigForTest` adjusts TLS for tests only; production code never calls it, and there is no insecure opt-out in the language. `lang.RunDoctests` also runs the doctests of embedded standard modules.

## Setup

Install Go 1.26 or newer and [just](https://github.com/casey/just) (`just --list` shows all commands). Then:

```sh
git clone https://github.com/desireco/zhex.git
cd zhex
go run ./cmd/zhex run examples/hello.zhex
```

The website build (`just site`, and the same build inside `just test`) compiles the examples' browser WebAssembly artifacts, so it also needs the free [wasm-tools](https://github.com/bytecodealliance/wasm-tools) assembler — the only extra tool. Install it with `cargo install wasm-tools`, `pacman -S wasm-tools`, `brew install wasm-tools`, or a [release binary](https://github.com/bytecodealliance/wasm-tools/releases); without it the site build fails right away with these hints. The [compiling guide](site/src/content/docs/compiling.md) covers targets and the requirement.

## License

By contributing, you agree your contributions are licensed under the [MIT License](LICENSE).
