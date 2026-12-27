---
title: Console input and output
description: Print values, write raw text, read lines, access program arguments, and choose an exit outcome.
section: Standard library
order: 100
---

`print(Int | Bool | String) -> Unit` writes one value followed by a newline; booleans print as `true` or `false`. This signature notation lists the supported overloads; `|` is not Zhex syntax.

`print` stays strict: it takes `Int`, `Bool`, `String`, `Bytes`, a `Set`, or an inline named record of printable fields, and refuses everything else with `print-type`. To look at a list, a record, a choice, or any other value while writing a program, show it first:

## Show any value

`value.show(any) -> String` takes a value of any type and shows it as text the way it would be written in a program — the same form a failed `check.equal` uses to show both sides, from one shared implementation:

```zhex
type Ticket = record
    number: Int
    title: String

let tickets = [Ticket(12, "Fix it")]
print(value.show(tickets))
console.err($"now: {value.show(tickets)}")
```

`[Ticket(number: 12, title: "Fix it")]` is what the first line prints. Texts are quoted with their escapes (`"a\nb"`), records carry their field names, choices carry their type (`Shape.Square(5)`), maps show in insertion order, a `Set` shows its members, an array shows as `array[2 3][7, 7, 7, 7, 7, 7]`, and temporal values show as their `to-string` words write them. Nothing is cut off by length; nesting deeper than the limit `check.equal` reaches (eight levels) ends in `…` instead. A `Result` is not a value to show: handle it with `try` or `catch` first, as everywhere else.

What has no written form is named, with no path, handle, or address in it: a file is `<File>`, a lock `<Lock>`, a function `<word>`, a buffer `<Buffer, 12 bytes>`, an `Error` `<Error>`, and a `Unit` value `<Unit>`.

The form is for people: it may change between versions, so programs must not read it back — `json.encode(value) try` is the machine-readable form. `value.show` works on every target, in flows and pipes, and as a partial with a function-type annotation (`let show: (List<Int>) -> String = value.show _`). The name `value` stays free: it is not a reserved module name, and `let value = ...` beside `value.show(value)` is fine, as with `list`.

`read-line(String) -> Result<String, Error>` writes and flushes its prompt, then reads one line from standard input. Use `try` to propagate failure or `catch` to choose a fallback:

```zhex
let name = read-line("Name: ") try
print("Hello, " + name + "!")
```

The line keeps its spaces, and an empty line is valid. One final `LF`, and an immediately preceding `CR`, are removed. A final line without a newline is accepted. End of input before a line, invalid UTF-8, and input errors fail; they do not silently become an empty string. The end-of-input and read failures carry a `reason` detail — `end-of-file` for Ctrl-D or piped EOF, `read-failed` for a transport failure — readable with `error.detail`, so a `while` input loop can tell them apart.

## Read every line

`for line in console.lines()` runs its body once for each line of standard input and ends at the end of input:

```zhex
for line in console.lines()
    print(text.upper(line))
```

```sh
printf 'ada\ngrace\n' | zhex run upper.zhex
```

Each pass gets one line without its `LF` or `CRLF`. A blank line is a pass, a last line without a line ending counts, and empty input runs no passes. The loop reads a line when the pass starts, so it works on a live pipe and on input of any size. It writes no prompt; in a terminal, type lines and end with Ctrl-D.

The loop and `read-line` read the same input in order. `break`, an early `return`, or `read-line` inside the body leave the remaining lines to whatever reads next, and a line that `read-line` took is gone.

Use `console.lines` to process every line, and `read-line` to ask for one value or to decide what a failure means. `console.lines()` is only the source of a `for` loop, like `file.stream`: it takes no arguments, is not a value, and is not a `collect` or comprehension source.

A failed read (`console-input`), a line that is not UTF-8 (`console-utf8`), and a cancellation (`cancelled`), each with operation `console.lines`, stop the program. A `for` loop has no `catch`, so these cannot be handled; active `defer` calls still run, except in compiled WebAssembly, where the failure is a trap. A program that must recover from them reads with `read-line`. Pressing Ctrl-C on a pipeline such as `producer | zhex run app.zhex` stops both sides, and the loop then reports the cancellation, so cut-off input is not taken for complete input.

## Read all input

`console.read-all() -> Result<String, Error>` reads everything that is left of standard input as one `String`, including its line endings. Empty input is `""`. It validates UTF-8 as `file.read` does, failing `console-utf8` on invalid bytes, and has the same limit as `file.read` (no smaller cap); a read failure is `console-input` with `reason` `read-failed`. It reads the same input as `read-line` and `console.lines()`: after it, both find the end at once.

```zhex
let raw = console.read-all() try
print(text.word-count(raw))
```

```sh
printf 'one two\nthree\n' | zhex run count.zhex
```

`console.read-all` works in the interpreter, native target, compiled WebAssembly (WASI and browser), and browser engine. A pending cancellation fails it with `cancelled`, operation `console.read-all`, like `read-line`.

## Write raw text without a newline

`console.write(text) -> Unit` writes the exact text to standard output with no trailing newline and flushes a buffered output stream before returning, so a prompt is visible before `read-line` reads:

```zhex
console.write("name> ")
let name = read-line("") try
print("Hello, " + name + "!")
```

`console.err-write(text) -> Unit` does the same on standard error — the diagnostics stream `console.err` and `console.fail` use — and ignores write failures like `console.err`:

```zhex
console.err-write("loading")
console.err-write(".")
print("done")
```

A failed or short write through `console.write` raises the hard `console-output` diagnostic with operation `console.write` (the same code `print` raises). Empty text is a valid write that still flushes. Both words return `Unit`. `console.write` compiles to every target, including compiled WebAssembly and the browser engine; `console.err-write` works in the interpreter, native target, and browser engine but is fenced with `not-available-in-build` in compiled WebAssembly, whose host contract has no stderr import. For raw-mode key input, window size, and TTY detection, see the [terminal reference](terminal.html).

## Interrupt a blocked read

Under `zhex run` and while a REPL entry executes, a first `SIGINT` (Ctrl-C in a cooked terminal) or `SIGTERM` marks cooperative cancellation pending and wakes an interruptible blocking host word — `read-line`, `console.read-all`, and `duration.sleep`. A `console.lines()` loop is interrupted the same way, but cannot catch it: see [Read every line](#read-every-line). A pending signal before `read-line` is consumed without writing its prompt or reading; a signal while `read-line` is blocked makes it fail with the cataloged `cancelled` code, operation `read-line`, and message `read-line was cancelled`:

```zhex
let line = read-line("wait> ") catch problem
    if error.code(problem) == "cancelled"
        print("cancelled: " + error.operation(problem))
    else
        print("failed: " + error.code(problem))
    ""
print(line)
```

`cancelled` is an ordinary catchable `Result` error in the common `Error` family. Consuming it resets the pending flag, so after a `catch` handler cleans up and the program continues, a later blocking call can be cancelled again. An unhandled cancellation prints its diagnostic (with `learn: .../errors.html#cancelled`) and exits `1`; `try` propagates it unchanged.

`duration.sleep` follows the same contract. The first `SIGINT` or `SIGTERM` wakes a sleep in progress and it fails with `error.code(problem) == "cancelled"`, `error.operation(problem) == "duration.sleep"`, and the message `duration.sleep was cancelled`; `catch` cleans up and the program continues, and the next sleep can be cancelled again:

```zhex
duration.sleep(duration.from-milliseconds(5000)) catch problem
    print("cancelled: " + error.operation(problem))
print("awake")
```

A signal that arrived while the program was between blocking calls is consumed by the next `duration.sleep` before it returns, even for a zero or negative duration; a signal that lands after a sleep finished stays pending for the next interruptible call. `console.exit` inside a `catch` handler keeps its exit status, runs active defers first, and stops signal handling before exiting. Under `zhex test`, doctests, `zhex bench`, and the language server a sleep simply blocks; compiled WebAssembly and the browser engine do not provide `duration.sleep` at all (`not-available-in-build`). See [sleeping and cancellation](temporal.html#sleeping-and-cancellation).

A second `SIGINT` or `SIGTERM` while a cancellation is still pending — for example inside a pure-Zhex `while` loop that never reaches a blocking word, or a hung cleanup — force-exits immediately with default signal behavior: on Unix the default disposition is restored and the signal is re-delivered (a shell sees `130` for `SIGINT`, `143` for `SIGTERM`); on Windows only Ctrl-C (`os.Interrupt`) is delivered, `SIGTERM` is not, and a second Ctrl-C exits with status `130`. Force-exit does not unwind and runs no cleanup or `defer`.

Signals are installed by `zhex run` and around each REPL entry only; `zhex test`, doctests, `zhex bench`, and the language server do not install this handler. In cooked terminal mode Ctrl-C delivers `SIGINT` to a blocked `read-line`; in raw terminal mode Ctrl-C arrives as the key byte `"\x03"` instead (program `read-line` in the interactive REPL editor keeps its existing key handling). Piped REPL sessions use the interruptible line pump for prompts and program reads; in an interactive terminal the editor owns the reader synchronously, so an external signal during a blocked program `read-line` marks cancellation pending without waking that read (the typed line still returns, and a second signal force-exits), while a `duration.sleep` still wakes — Ctrl-C reaches it as `SIGINT` because the terminal is back in cooked mode while the entry runs — and a signal arriving as a REPL entry finishes is cleared at the entry boundary. Compiled browser and WASI builds have no OS signal API: they install no handler and `read-line`, `console.read-all`, and `console.lines` stay blocking there (the browser playground's Stop ends the Worker; under WASI the host terminates the process on Ctrl-C). Local `file.*` reads and writes are not interruptible in v1.

## Program arguments

Arguments are the words after the source filename in the `run` command:

```sh
zhex run examples/text-stats.zhex examples/text-stats-sample.txt
```

In this invocation, `console.args-count() -> Int` returns `1`, and `console.arg(index) -> Result<String, Error>` returns a result containing the sample file path. Use `try` with `console.arg`; a negative or out-of-range index fails with `argument-missing`.

### Options

Describe a program's options as a record, and `console.options` reads and checks them:

```zhex
type Greet = record
    ## Who to greet.
    name: String = "world"
    ## How many times.
    times: Int = 1
    ## In capitals.
    loud: Bool = false

let (options, rest) = console.options(["--name", "Ada", "--loud", "today"], Greet()) try
let line = $"Hello {options.name}"
print(if options.loud then text.upper(line) else line)
print(text.join(rest, " "))
```

This prints `HELLO ADA` and `today`. A program passes `console.args()`, a list of all its arguments, in place of the list written here:

```zhex
type Greet = record
    name: String = "world"

let (options, rest) = console.options(console.args(), Greet()) catch problem
    console.fail(error.message(problem))
print("Hello " + options.name)
print(list.length(rest))
```

| Field | On the command line |
| --- | --- |
| `String`, `Int` | `--name Ada` or `--name=Ada` |
| `Bool` | `--loud`, or `--loud=true` and `--loud=false` |
| `Option<String>`, `Option<Int>` | as above; keeps its default when it is not given |
| `List<String>` | may be repeated, as in `--tag a --tag b`; replaces the default |

- Options may stand anywhere among the words. The words are in `rest`, in order.
- A lone `--` ends the options, so what follows is all words.
- A value that begins with `--` needs the form with `=`.
- There are no short forms such as `-n`. For `--help`, add a field `help: Bool = false`.

A mistake fails with the code `option-invalid`, and its message can go to the user as it is, such as `unknown option --nme; did you mean --name?`. The details `option` and `reason` say which option and why.

`console.usage(name, defaults)` writes the help from the same record, with the `##` lines above its fields:

```zhex
type Greet = record
    ## Who to greet.
    name: String = "world"
    ## In capitals.
    loud: Bool = false

print(console.usage("greet", Greet()))
```

```text
usage: greet [options]

  --name <text>  Who to greet. (default: world)
  --loud         In capitals.
```

A program with commands takes the first word itself, and reads the rest with that command's record: `console.options(console.args()[1:], Run())`.

### Programs from standard input

`zhex run -` reads the program itself from standard input instead of a file. It is called `-` in messages, arguments after it pass to the program as always, and `console.lines()` in such a program finds the end at once because the input was the program (`console.read-all()` returns `""`). `zhex run /dev/stdin` still names a path and goes on to work:

```sh
printf 'print(console.arg(0) try)\n' | zhex run - hello
```

These signatures show built-in return values. User words can omit a return annotation when the body determines one concrete success type; an escaping `try` also makes the checker infer the effective Result signature. Explicit return and `Result<T, Error>` signatures remain supported; see [Results and error handling](results.html).

```zhex
let path = console.arg(0) try
print path
```

Extra positional arguments are forwarded to the program. Command options such as `--trace` and `--report=json` belong to the interpreter and are not program arguments. Unknown options are rejected, with a hint that says to put them after `--`.

Everything after a lone `--` reaches the program unchanged, and the `--` itself is not passed. Options before it still belong to the interpreter, so a misspelled `--trace` stays refused:

```sh
zhex run program.zhex -- --home x
```

That program sees two arguments, `--home` and `x`. A second `--` after the first is an ordinary program argument.

Static checker errors occur before any input is read or output is written. Runtime failures can happen after earlier output, such as a prompt, has already appeared. The `zhex` executable exits `0` after a successful run, `1` for file or language errors (including an unhandled `cancelled` diagnostic), and `2` for invalid command usage.

## End a program with a chosen status

`console.exit(status)` terminates the program immediately with an integer status from `0` through `255`. A valid deliberate exit writes no diagnostic and does not trigger the automatic error reporter. Status `0` means success; a nonzero status lets the program report failure in its own way. It may appear in a `catch` handler, where it ends the run instead of supplying the Result's fallback value:

```zhex
let line = read-line("Number: ") try
let number = text.to-int(line) catch problem
    print("Invalid number: " + error.code(problem))
    console.exit(2)
print(number)
```

If `status` is outside `0..255`, `console.exit` raises a source-located `console-exit-status` runtime diagnostic instead of clamping or wrapping it. That runtime failure is eligible for the configured error reporter. Active `file.stream` loops close on exit; files opened explicitly with `file.open` remain the program's responsibility to close with `file.close`. In the REPL, `console.exit` ends the entire process with the requested status.

## Fail with a message

`console.fail(message)` writes the message and a newline to standard error, then ends the program with status `1`. It never returns, so it can be used as a typed `catch` fallback:

```zhex
let name = read-line("Name: ") catch problem
    console.fail("Could not read a name: " + error.code(problem))
print("Hello, " + name)
```

This is a deliberate failure path: it writes no language diagnostic and does not call the automatic error reporter. Active `file.stream` loops close as the program exits; explicit `file.open` handles still need `file.close`. Calling `console.fail` from a reporter cannot replace the original program outcome.

`fail(code, message)` is the word-level sibling, not this word: it fails the enclosing word with an application `Error` its caller handles with `try` or `catch` — the short form of `return err(error.new(code, message))`, placed at the `fail` call (see [results and error handling](results.html)). Only at the top level does `fail` end the program, and then as the reported unhandled error with status 1. `console.fail` skips the word boundary entirely: no code, no diagnostic, exit 1 from anywhere.

## Write progress to standard error

`console.err(text) -> Unit` writes the text and a newline to standard error, and the program continues — the non-exiting sibling of `console.fail(message)`. It returns `Unit` and never fails, so it can report progress from anywhere without touching the program's stdout:

```zhex
console.err("working...")
print("answer")
```

Here `answer` goes to stdout and `working...` to stderr. See the [performance guide](performance.html) for progress output beside `--heartbeat`.
