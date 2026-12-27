---
title: REPL
description: Use the interactive Zhex session to define words, keep values, and inspect signatures.
section: Tools
order: 110
---

Start an interactive session with:

```sh
zhex repl
```

The REPL checks and runs each submitted entry. Defined words, `const` declarations, values, and adopted modules persist across entries. Use Ctrl-D or call the preloaded ordinary word `bye()` to exit with status 0. In the REPL, `bye` alone does the same. `bye()` appears in `words` and follows the usual word-redefinition rules; it is available only in the REPL.

## Enter a word

Parenthesized calls remain available: enter `print(1 + 1)` to print `2`. Simple calls may also use comma-separated arguments at a complete expression boundary, so `print 1 + 1` prints `2`; this means `print(1 + 1)`, not two whitespace-separated arguments. For nested calls, keep the inner call parenthesized: `print(add(1, 2))`.

In an interactive terminal, the continuation editor inserts four spaces after a block header. It carries the current indentation into nested blocks. Enter submits a line; a line containing only the suggested indentation is blank and submits the entry. Tab inserts four spaces at the cursor, and Backspace removes one character; press it four times to dedent one level before `else`:

```text
Zhex REPL — end multi-line entries with a blank line; bye() or Ctrl-D exits.
zhex> print(1 + 1)
2
zhex> word positive(n: Int) -> Int
....>     if n > 0
....>         n
....>     else
....>         0
....>
zhex> flow 3
....>     positive
....>     print
....>
3
```

The spaces shown after `....>` are editable spaces supplied by the terminal editor. To enter `else`, press Backspace four times to remove one indentation level before you type it. The flow sends `3` to `positive`, then sends the result to `print`. A one-line flow is a single entry with no indented block to submit: `[4] |> list.append 4 |> list.length` submits on Enter and echoes `2`. Inside a `flow` or `with` block entry, a step line may also use `|>` to separate steps; see [words and flows](words-and-flows.html).

A `with` block works the same way through the explicit `flow` form; press Backspace four times to type its `with` line at the seed's indentation, and the steps indent one level deeper:

```text
zhex> let kept = flow [1, 2]
....> with list
....>     append(3)
....>     length
....>
zhex> kept
3
```

Every step receives the original seed, so the block's value is the last step's — see [words and flows](words-and-flows.html#fix-a-seed-with-a-with-block). A bare expression line cannot fuse with `with` in the REPL, because expression entries submit immediately.

An `if`, `match`, `flow`, or `collect` block can be the whole value expression on the right side of a binding or assignment, to a name or an indexed place. The REPL keeps an entry open after a `match` header:

```text
zhex> let clean = flow "  ADA  "
....>     text.trim
....>     text.lower
....>
zhex> clean
ada
zhex> let value = match Option.Some(3)
....>     case Option.Some(n)
....>         n
....>     case Option.None
....>         0
....>
zhex> value
3
```

The final value of each `if`, `match`, or `flow` block supplies the binding; a `collect` block builds a fresh list from its entries (see [lists and arrays](collections.html#construct-with-collect)). The block must be the entire right-hand side; it cannot be nested in a call or another expression.

A `collect` header is incomplete until its body arrives, and a blank line submits it as the empty block when the binding has an expected list type:

```text
zhex> let xs: List<Int> = collect
....>
zhex> list.length(xs)
0
```

Without an expected `List<Int>` type, an empty `collect` fails with `collect requires an expected List type`. Piped entries need the blank line after the header too (`let xs: List<Int> = collect` followed by a blank line); the playground REPL follows the same blank-line submission rule.

A comprehension is an ordinary expression rather than a block, so it runs and echoes as soon as its closing `]` arrives, and an open `[` keeps the entry incomplete across lines until it closes:

```text
zhex> [x * 2 for x in [1, 2]]
list(2 elements)
```

The echoed value is the fresh list the comprehension built; see [comprehensions](collections.html#comprehensions).

While editing, Ctrl-C cancels the current entry and returns to the top-level prompt. Ctrl-D on an empty top-level prompt exits with status 0; in a pending entry, Ctrl-D on an empty or spaces-only continuation line discards it and exits. Bracketed paste keeps the pasted source indentation, including literal tabs; tabs and non-ASCII whitespace outside strings or comments remain source errors. These editing conveniences apply only when both input and output are interactive terminals. Piped entries keep the existing line-based behavior and must include their own four-space indentation.

While an entry is executing in a piped session, the first SIGINT or SIGTERM cancels an interruptible blocking call such as `read-line` or `duration.sleep`: the entry may `catch` the `cancelled` error, or it prints as a diagnostic, and the session survives either way. Consuming the error resets the pending flag so a later entry can be cancelled again. A second signal while cancellation is still pending — for example inside a pure-Zhex `while` loop or a hung cleanup — force-exits the process with default signal behavior. Signals are installed only around entry execution, so idle-prompt Ctrl-C/Ctrl-D and editing behavior are unchanged. A signal arriving just as an entry finishes is cleared at the entry boundary, so the next entry starts with no pending cancellation.

In an interactive terminal the editor owns the terminal reader synchronously: program `read-line` is not routed through the cancellation pump, so an external SIGINT/SIGTERM during a blocked raw-mode program read-line marks cancellation pending without waking that read — the typed line still returns to the program, and a second signal force-exits; Ctrl-C during raw-mode program `read-line` is the key byte `"\x03"`, not SIGINT, and keeps the editor's existing program-input handling. A `duration.sleep` is different: the terminal is back in cooked mode while an entry runs, so Ctrl-C or an external SIGINT/SIGTERM wakes the sleep with the `cancelled` error, and a signal left pending by a read is consumed by the next interruptible call — `read-line` or `duration.sleep` — or cleared at the entry boundary. Piped REPL sessions share the interruptible line pump across prompts and program reads, so input typed after a cancelled read is delivered to the next read instead of being lost.

When a program uses `read-line` or `console.lines`, the terminal reader also supplies its input. It reads the typed line as data, without source auto-indentation or Tab expansion. Ctrl-D on an empty line is the end of input for that read or loop, and the session continues; in a piped session the program reads the lines that follow the entry, so a `console.lines()` loop takes the rest of the pipe and the session ends.

The `terminal.*` words are available in the interpreter and REPL environment, but the line editor owns terminal mode between entries: an entry that calls `terminal.enter-raw()` has cooked mode restored when the entry ends, before the next prompt, and raw-mode Ctrl-C during editing stays the editor's key. Raw-key and TUI programs belong under `zhex run`, where the program owns the terminal for its whole run.

An open `()`, `[]`, or `{}` keeps an entry open across lines, including blank and comment-only lines; an open `[` in a comprehension continues until its `]`. Closing the delimiter submits a completed top-level expression immediately. If the expression is inside a pending indented block, the block still needs a blank line to submit. The same delimiter rules apply to piped source; an unclosed delimiter at piped EOF is an error. Angle brackets in types do not continue an entry. An open `"""` text block keeps an entry open across its lines, blank lines included, until its closing line; an unclosed block at piped EOF is an error.

A comment-only line never completes an entry: it joins the next line's entry, so a `##` doc block shares its entry with the word it documents. `words` typed right after a comment line still runs the command.

## Results and errors

A bare ordinary expression echoes its value; `Unit` has no visible value. A bare `Result` is rejected and must be handled with `try` or `catch` in the same entry. `let` and `print` entries do not echo a result.

Checker and runtime errors print an annotated diagnostic, and the session remains open. A checker error adopts none of the entry's definitions or values. If a runtime error occurs, effects that already happened in that entry remain.

## Inferred word signatures

The REPL lists inferred parameter, return, and error types under `words`. A parameter can be inferred from its body or from a call in the same entry; later entries cannot add constraints to an already checked definition:

```text
zhex> word parse(s: String)
....>     text.to-int(s) try
....>
zhex> words
bye() -> Unit
    needs console
parse(s: String) -> Result<Int, Error>
zhex> parse("9") try
9
zhex> word identity(value)
....>     value
....> print(identity(7))
....>
7
zhex> words
bye() -> Unit
    needs console
identity(value: Int) -> Int
parse(s: String) -> Result<Int, Error>
```

A line such as `needs console` says [what a word needs from outside](words-and-flows.html#what-a-word-needs-from-outside) the program.

Defaults appear as `= ...` in a word's effective signature. Calls can omit defaulted parameters and use named arguments as in source files:

```text
zhex> word greet(name = "Ada")
....>     "Hello " + name
....>
zhex> words
bye() -> Unit
    needs console
greet(name: String = ...) -> String
zhex> greet()
Hello Ada
```

A word's `##` doc block (see [syntax](syntax.html)) belongs to its entry: type the comment lines, then the word header, then the body, and a blank line submits the whole entry. `words` prints the doc indented four spaces beneath the signature:

```text
zhex> ## Doubles a number.
....> word twice(n: Int) -> Int
....>     n * 2
....>
zhex> words
bye() -> Unit
    needs console
twice(n: Int) -> Int
    Doubles a number.
```

`let` can shadow an earlier value silently. Redefining a word with the same effective signature replaces it and prints `redefined name`; the redefinition also replaces the word's doc, and a doc-less redefinition clears it. A redefinition that changes a word's effective Result signature is rejected transactionally, so the previous word and its callers remain available. The `words` command lists signatures in name order; `words` is a command even if a user has a binding with that name.

After a compatible redefinition, callers already checked against the earlier word keep using that definition and its defaults. New entries use the replacement.

Ctrl-D exits with status 0; `bye()` does the same. A final input line without a newline still runs. `use name` resolves `name.zhex` in the working directory and adopts that module's qualified words and public constants (`name.const`) for the rest of the session; `use std/<name>` resolves the embedded standard library the same way and binds `<name>`, and a later sibling `use <name>` for the same bound name fails `duplicate-name`.

## Trace a session

`zhex repl --trace` streams JSONL step events to standard error while the REPL runs entries. The event file field is `repl`. See [diagnostics and tracing](diagnostics.html) for the event vocabulary.
