---
title: Terminal input and size
description: Detect terminals, switch to raw mode, read single keypresses, and query the terminal window size.
section: Standard library
order: 101
---

The reserved `terminal` namespace is the tty surface: TTY detection on the three standard streams, raw mode with automatic cooked-mode restoration, single-keypress reads, and the terminal's window size. It works in the interpreter (`zhex run`) and the native target; compiled WebAssembly fences every `terminal.*` word with `not-available-in-build`, and the browser engine fences them the same way.

## Detect a terminal

`terminal.stdin-is-tty() -> Bool`, `terminal.stdout-is-tty() -> Bool`, and `terminal.stderr-is-tty() -> Bool` ask the operating system whether standard input, standard output, or standard error is a terminal. They are plain `Bool` values that never fail, and each call asks the OS again, so a redirect or dup is observed. Checking stderr is the usual way to decide whether to emit colors or a spinner when stdout is piped:

```zhex
if terminal.stderr-is-tty()
    console.err-write("working...\r")
```

On a platform without terminal support every check reports `false`.

## Raw mode

`terminal.enter-raw() -> Result<Unit, Error>` switches standard input into raw mode: no echo, no line editing, no signal characters, no input or output translation. `terminal.leave-raw() -> Unit` restores the cooked state. Both are idempotent — entering while already raw is a no-op that never overwrites the saved cooked state, and leaving when not raw is a no-op — so pairing them is safe:

```zhex
let ready = terminal.enter-raw() try
defer terminal.leave-raw()
```

Failures stay inside the `Result` with a `reason` detail readable with `error.detail`: `not-a-tty` (standard input is not a terminal), `ioctl-failed` (the terminal syscall failed; the message carries the operating system's reason), or `other` (the platform has no terminal support). A failed restore in `terminal.leave-raw` is the one hard diagnostic from a `Unit` terminal word: it fails with code `terminal-raw`, operation `terminal.leave-raw`, and reason `ioctl-failed`, leaving raw mode active so exit cleanup can retry.

Cooked mode is also restored automatically at every program or entry exit — normal return, diagnostic, `console.exit`/`console.fail`, a recovered panic, cancellation, and the force-exit path — so `defer terminal.leave-raw()` is a convenience, not the only safety net. In raw mode Ctrl-C arrives as the key `"\x03"` instead of a signal; in cooked mode Ctrl-C delivers `SIGINT` to a blocked `read-line` as before.

## Read one keypress

`terminal.read-key(timeout-ms = 0) -> Result<Option<String>, Error>` requires raw mode and returns one grouped keypress as `Option.Some(key)`, or `Option.None` when nothing arrived in time. `timeout-ms` is a built-in trailing constant default: `terminal.read-key()` polls, `terminal.read-key(250)` waits up to 250 ms, and `let poll = terminal.read-key _` keeps the default deferred.

A negative timeout fails `terminal-raw` with reason `invalid-argument` before the mode check; calling it outside raw mode fails `terminal-raw` with reason `not-raw`. A pending cancellation is consumed before reading and fails with the cataloged `cancelled` code, operation `terminal.read-key`, and message `terminal.read-key was cancelled`; while waiting for the first byte it polls in 25 ms slices, so cancellation is observed promptly. Catch it to clean up and keep the terminal under program control:

```zhex
let ready = terminal.enter-raw() try
defer terminal.leave-raw()
let key = terminal.read-key(500) catch problem
    if error.code(problem) == "cancelled"
        console.write("cancelled")
    Option.None
match key
    case Option.Some(k)
        console.write("key: " + k)
    case Option.None
        console.write("timeout")
```

One call returns one keypress as a `String`:

| Input | Returned string |
| --- | --- |
| printable ASCII or a UTF-8 rune | the rune (`"a"`, `"é"`, `"𝄞"`); an invalid lead byte is `"\uFFFD"` consuming that byte |
| control bytes below `0x20` and `0x7f` | one byte: Enter `"\r"`, Tab `"\t"`, Backspace `"\x7f"`, Ctrl-C `"\x03"`, Ctrl-D `"\x04"` |
| arrows, Home, End | `"\x1b[A"` `"\x1b[B"` `"\x1b[C"` `"\x1b[D"` `"\x1b[H"` `"\x1b[F"` |
| Delete, Page Up, Page Down, Shift+Tab | `"\x1b[3~"` `"\x1b[5~"` `"\x1b[6~"` `"\x1b[Z"` |
| any other CSI or SS3 sequence | returned intact (`"\x1b[1;5A"`, `"\x1b[99~"`, `"\x1bOA"`) |
| `ESC` plus an ordinary or UTF-8 key | Alt+key intact (`"\x1ba"`) |
| `ESC` alone | `"\x1b"` after the 50 ms escape timeout |

Escape grouping waits 50 ms for each continuation byte and caps a collected sequence at 32 bytes, so an unrecognized or truncated sequence returns what was collected and never hangs. Key reads share the single standard-input reader with `read-line`: bytes typed ahead stay in stream order, and after a cancelled `read-line` a raw key read takes over cleanly and a later `read-line` still sees its own line.

## Window size

`terminal.size() -> Result<(cols: Int, rows: Int), Error>` makes one atomic window-size query on the first terminal among standard output, standard error, and standard input, in that order, and returns the inline named record `(cols: Int, rows: Int)`:

```zhex
let (cols, rows) = terminal.size() catch problem
    (cols: 80, rows: 24)
print("layout: " + cols + "x" + rows)
```

You can also read fields (`sz.cols`, `sz.rows`) and compare or print the record in its canonical `(cols: 80, rows: 24)` form. Zero dimensions are returned as the operating system reports them. When none of the three streams is a terminal it fails `terminal-size` with reason `not-a-tty`; an ioctl failure is `ioctl-failed` and an unsupported platform `other`.

## Platform and target limits

On Unix (Linux, macOS, and the BSDs) the terminal words use standard-library termios and window-size ioctls with `select` for timeouts. Windows support uses console-mode calls and console key events translated to the same pinned key strings; it is implemented and cross-compile-checked, but the test suite runs on Linux and does not exercise a Windows console. Other ports compile with stubs: TTY checks report `false` and the fallible words fail with reason `other`.

Compiled WebAssembly fences every `terminal.*` word with `not-available-in-build`; the browser engine fences them the same way. The interpreter and the native target carry the whole vocabulary. In the interactive REPL the line editor owns terminal mode between entries — an entry that enters raw mode has cooked mode restored when the entry ends — but raw-key programs belong under `zhex run`.
