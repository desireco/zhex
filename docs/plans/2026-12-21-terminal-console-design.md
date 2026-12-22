# Story #338 — terminal and console writes: design

Accepted semantics for `console.write` / `console.err-write` and the reserved
`terminal` namespace (#338). The implementation plan is beside this file in
`2026-12-21-terminal-console.md`.

## Surface

```text
console.write(text: String) -> Unit
console.err-write(text: String) -> Unit

terminal.stdin-is-tty() -> Bool
terminal.stdout-is-tty() -> Bool
terminal.stderr-is-tty() -> Bool
terminal.enter-raw() -> Result<Unit, Error>
terminal.leave-raw() -> Unit
terminal.read-key(timeout-ms: Int = 0) -> Result<Option<String>, Error>
terminal.size() -> Result<(cols: Int, rows: Int), Error>
```

`terminal` is a reserved module namespace (`use terminal` fails
`use-reserved`). No new keywords, syntax, parser, formatter, or grammar
changes. `terminal.read-key` carries one built-in trailing constant default
(`timeout-ms = 0`) in `builtinTrailingDefaults`; `terminal.size` is the first
built-in returning an inline named record, canonical `(cols: Int, rows: Int)`
(#349).

## Console writes

- `console.write` writes the exact UTF-8 text to stdout with no newline and
  flushes a buffered output writer before returning; a write or flush failure
  is the hard `console-output` diagnostic with operation `console.write`.
- `console.err-write` writes raw text to the diagnostics stream (stderr),
  flushes a buffered diagnostics writer, and ignores write errors like
  `console.err`.
- Native: `zhexrt.ConsoleWrite` / `zhexrt.ConsoleErrWrite`.
- Compiled WebAssembly: `console.write` reuses the existing raw stdout helper
  `$zhex_print_str`; `console.err-write` is fenced `not-available-in-build`
  like `console.err` (the pinned M3 host contract has no stderr import).
- Browser engine: both work against the engine's output and diagnostics
  buffers.

## Terminal semantics

- TTY detection asks the OS on each call (fd 0/1/2); plain `Bool`, never
  fails. Unsupported platforms return false.
- Raw mode is process-global on stdin and mutex-protected. `enter-raw` is
  idempotent and never overwrites the saved cooked state; `leave-raw` is
  idempotent; a restore failure is the hard `terminal-raw` diagnostic
  (operation `terminal.leave-raw`, reason `ioctl-failed`) and leaves raw
  state active for exit cleanup to retry.
- Cooked mode is restored automatically on every exit path: native
  `zhexrt.Run` (normal return, diagnostic, `console.exit`/`console.fail`,
  recovered panic), the interpreter's program/session/doctest/test-runner
  exits, and the #337 force-exit hook before re-delivering a signal. When raw
  mode was never entered this is a single flag check with no syscall.
- `read-key(timeout-ms = 0)`: validates the timeout (negative →
  `terminal-raw` `invalid-argument`), then raw mode (`not-raw`), then a
  pending cancellation (consumed once, `cancelled`, operation
  `terminal.read-key`, message `terminal.read-key was cancelled`), then reads
  one grouped key: a UTF-8 rune (invalid lead byte → U+FFFD consuming that
  byte), a control byte `< 0x20` or `0x7f`, or an ANSI escape sequence.
  `timeout-ms = 0` polls; `> 0` waits up to the timeout for the first byte
  in 25 ms slices that observe cancellation. Escape grouping waits 50 ms per
  continuation byte, collects CSI until a final byte `0x40..0x7e` capped at
  32 bytes, reads one more byte for SS3, and returns Alt+key intact; a lone
  ESC returns `"\x1b"`, and no unrecognized or truncated sequence hangs.
- Key reads share the single stdin reader with `read-line`. A line pump over
  the process's stdin polls the descriptor between reads, so an abandoned
  cancelled read-line returns to idle and hands typed-ahead bytes to raw key
  reads without a second reader; a later read-line still sees its own line.
- `size()` is one atomic window-size query on the first terminal among
  stdout, stderr, and stdin; zero dimensions are returned as reported; all
  non-TTY → `terminal-size` `not-a-tty`.

## Errors

| Outcome | Code | `reason` | Message |
| --- | --- | --- | --- |
| enter-raw stdin not TTY | `terminal-raw` | `not-a-tty` | `terminal.enter-raw requires standard input to be a terminal` |
| enter-raw ioctl fails | `terminal-raw` | `ioctl-failed` | `terminal.enter-raw failed: <os error>` |
| enter-raw unsupported | `terminal-raw` | `other` | `terminal.enter-raw is not supported on this platform` |
| leave-raw restore fails (hard) | `terminal-raw` | `ioctl-failed` | `terminal.leave-raw failed: <os error>` |
| read-key not raw | `terminal-raw` | `not-raw` | `terminal.read-key requires raw mode; call terminal.enter-raw first` |
| read-key negative timeout | `terminal-raw` | `invalid-argument` | `terminal.read-key timeout must be non-negative, found <n>` |
| read-key ioctl/read fails | `terminal-raw` | `ioctl-failed` | `terminal.read-key failed: <os error>` |
| read-key unsupported | `terminal-raw` | `other` | `terminal.read-key is not supported on this platform` |
| read-key cancelled | `cancelled` | — | `terminal.read-key was cancelled` |
| size no TTY | `terminal-size` | `not-a-tty` | `terminal.size requires a terminal` |
| size ioctl fails | `terminal-size` | `ioctl-failed` | `terminal.size failed: <os error>` |
| size unsupported | `terminal-size` | `other` | `terminal.size is not supported on this platform` |
| console.write fails | `console-output` | — | `console output failed: <err>` |

## Targets and platforms

| Target | `console.write` | `console.err-write` | `terminal.*` |
| --- | --- | --- | --- |
| Interpreter (`zhex run`, REPL) | yes, flushed | yes, flushed | Unix TTY; Windows code compiles, untested in CI |
| Native | yes | yes | shared `zhexrt` stdlib syscalls |
| Browser engine | yes | yes | fenced `not-available-in-build` |
| Compiled browser/WASI wasm | yes | fenced `not-available-in-build` | fenced `not-available-in-build` |

Unix covers linux, darwin, and the BSDs with per-OS termios ioctls and
`select`; other ports compile with stubs (TTY checks false, fallible words
reason `other`). Windows uses `kernel32.dll` console calls with console key
events translated to the same pinned strings. The Linux pty suite is the
executed gate; Windows is pinned by cross-compile/vet and a build-tagged pure
mapping test.

## Laws

The vocabulary is host/TTY surface outside the Zhex Laws subset; the exporter
fences it through its existing positioned `unsupported-code` "call to ..."
diagnostic (pinned by `TestLawsRejectsTerminalHostWords`). No Lean model
change and no law example.

## Not registered

No example is added: the site build runs examples non-interactively and the
terminal words need a tty while `console.err-write` is fenced in compiled
wasm.
