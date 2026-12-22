# Story #338 — terminal and console: implementation plan

Landed plan for #338 (design in `2026-12-21-terminal-console-design.md`).
Tests are the language definition; each task landed with its tests.

## Tasks

1. **`internal/zhexrt` terminal seam** — `terminal.go` (state, TTY checks,
   raw enter/leave, best-effort restore, size, read-key over a `KeySource`),
   `terminal_keys.go` (pinned decoder: `KeyEscapeTimeout` 50 ms,
   `KeyCancelSlice` 25 ms, `KeyMaxEscapeLen` 32), per-OS files
   `terminal_linux.go`, `terminal_darwin.go`, `terminal_bsd.go`,
   `terminal_windows.go`, `terminal_other.go`; `embed.go` lists every new
   source. Stdlib only — generated native `go.mod` stays dependency-free.
   Tests: `terminal_test.go`, `terminal_keys_test.go`,
   `terminal_pty_linux_test.go` (in-process pty via fd overrides),
   `terminal_windows_test.go` (build-tagged mapping), `run_terminal_test.go`
   is folded into `terminal_pty_linux_test.go`'s `Run` exit-path test.
2. **`internal/zhexrt` console writes and exit restoration** — `ConsoleWrite`,
   `ConsoleErrWrite`, `writeOp` (short-write check; print's operation stays
   `print`); `diag.go` `Run` restores cooked mode on every exit path;
   `signal_unix.go` force-exit restores before re-delivering;
   `value.go` `MapResult` bridges `Result[TerminalSizeValue]` to the generated
   inline-record Result. Tests: `console_test.go`, the pty `Run` test.
3. **Line-pump byte ownership** — `LinePump` serves line and byte requests
   over one stream buffer; `NewStdinLinePump` polls fd 0 between reads so an
   abandoned cancelled read-line returns to idle, while `NewLinePump` keeps
   the blocking path for synthetic readers. `ReadByteTimeout` is the raw-key
   seam; `pumpKeySource` routes interpreter/native key reads through it.
4. **Language surface** — `check.go` (`hostWords` +9 → 179,
   `reservedModulePrefixes` + `terminal`, typing cases,
   `builtinTrailingDefaults` `terminal.read-key` = 0),
   `infer_returns.go`, `effects.go`, `syntax.go` result types, `host.go`
   (console cases, `boundaryError` shaping plain vs Result fences),
   `internal/lang/terminal.go` adapter, `eval.go`/`session.go`/`doctests.go`/
   `testrunner.go` restore hooks, `cancel.go` stdin pump selection,
   `codes.go`/`catalog.md` (`terminal-raw`, `terminal-size`), generated
   `skills/diagnostics/SKILL.md` and `site/llms.txt` fence. Tests:
   `console_write_test.go`, `terminal_test.go`,
   `terminal_pty_linux_test.go` (interpreter re-exec under pty).
5. **Native target** — `native.go` cases for the nine words (read-key's
   omitted default emits `zhexrt.I64(0)`; size maps through
   `zhexrt.MapResult`). Tests: `internal/lang/native_terminal_test.go`
   (emission pins), `internal/native/terminal_test.go`,
   `internal/native/terminal_pty_linux_test.go`.
6. **WebAssembly and browser engine** — `wat.go` compiles `console.write` to
   `$zhex_print_str` (direct and thunked); `console.err-write` and every
   `terminal.*` fence by default. `boundary.go` fences all seven terminal
   words in the browser engine. Tests: `internal/lang/terminal_wat_test.go`,
   `internal/wasm/testdata/console-write.zhex` + `TestDifferential` and
   `TestM3Fences` rows, `cmd/zhex/engine/engine_node_test.go`.
7. **CLI** — `cmd/zhex/terminal_pty_linux_test.go`: `zhex run` size/raw/exit
   restore, pinned keys, and REPL entry raw restoration.
8. **Editors and truth surfaces** — Vim/VS Code word lists; AGENTS.md,
   `docs/initial-language.md`, `docs/standard-library-plan.md`,
   `docs/tests.md`, `ROADMAP.md`, `site/llms.txt`, `site/src/content/docs/`
   (`terminal.md` new, `console.md`, `standard-library.md`, `compiling.md`,
   `repl.md`, `modules.md`, `laws.md`).

## Verification

```sh
gofmt -l internal/zhexrt internal/lang internal/native cmd/zhex
go vet ./...
GOOS=windows go vet ./internal/zhexrt && GOOS=darwin go build ./internal/zhexrt
GOOS=js GOARCH=wasm go build ./internal/zhexrt
go generate ./internal/lang && git diff --exit-code skills/diagnostics/SKILL.md site/llms.txt
just test
just laws
```

## Laws treatment

Host/TTY surface: fence classification only — the exporter's existing
positioned `unsupported-code` fence refuses terminal calls (pinned by
`TestLawsRejectsTerminalHostWords`); no Lean model change, no law example,
`laws/examples/laws.json` unchanged.
