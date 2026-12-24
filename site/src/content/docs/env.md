---
title: Environment configuration
description: Read settings from the process environment and load KEY=VALUE files with first-assignment-wins.
section: Standard library
order: 105
---

The `env` words read configuration from the process environment. `env.get` answers one name; `env.load` reads a `.env`-style file into the environment so one `env.get` shape covers every setting:

```zhex
match env.get("ZHEX_REPORT_TITLE")
    case Option.Some(title)
        print("title: " + title)
    case Option.None
        print("title: unset")
```

| Signature | Result and behavior |
| --- | --- |
| `env.get(name: String) -> Option<String>` | Total, never fails. An unset name is `Option.None`; a name set to the empty string is `Option.Some("")`. |
| `env.load(path: String = ".env") -> Result<Unit, Error>` | Reads KEY=VALUE lines into the process environment. |
| `env.all() -> Map<String, String>` | Total. A fresh snapshot of the whole environment, sorted by key. |

Both words are partially appliable like other value-returning built-ins; a partial of `env.load` keeps its `.env` default deferred, the `file.write` `append` rule.

## Reading one name

`env.get` never fails and returns no `Result`: missing and empty stay distinct through the built-in `Option`. An environment variable set to the empty string answers `Option.Some("")`, and a name that is not set at all answers `Option.None` — the two states never collapse, so a match is the natural reader. To test for one known value, compare: `env.get("OS") == Option.Some("Windows_NT")`.

## Loading a file

`env.load(path)` reads the file line by line and sets each `KEY=VALUE` into the process environment, returning `Result<Unit, Error>` in the common `Error` family. Omitting the path loads `.env` in the working directory. The parse rules:

- Blank lines and whole-line `#` comments are skipped after leading trim.
- Whitespace around the key and the value is trimmed.
- One matching pair of surrounding single or double quotes on the value is stripped: `"spaced value"` and `'single quoted'` load without their quotes.
- `KEY=` sets the empty string.
- Any other line — a missing `=`, an empty key, or a key containing spaces — fails `env-parse` naming the line number and the offending text.

The first assignment wins: a key already in the environment, or set by an earlier line of the same file, keeps its value and is never overridden. Lines before a malformed one are already applied and stay applied, like the file words — `env.load` makes a single pass. There is no `export` prefix, no inline comments, and no escape processing.

Failures use the stable codes `env-read` (the file cannot be read, naming the path and the operating system's reason) and `env-parse` (a malformed line). Handle either with `try` or `catch`.

## Snapshotting the whole environment

`env.all()` never fails and returns no `Result`: it is a fresh `Map<String, String>` of the current process environment, inserted in ascending key order so `map.keys` and iteration are deterministic. A name set to the empty string is present with `""`, an unset name is absent, and duplicate parent keys resolve last-value-wins at the first sorted position. Each call allocates a new map — mutating the returned map never changes the process environment or a later snapshot, and a key loaded by `env.load` after one snapshot appears in the next.

The snapshot is how a program filters the environment a child sees — build a fresh map in pure Zhex and pass it with `inherit-env: false`:

```zhex
let filtered: Map<String, String> = {}
for key, value in env.all()
    if key == "PATH" or key == "HOME"
        map.put(filtered, key, value)
```

See [processes](process.html) for the child run itself.

See the [env-config example](../examples/env-config.html), which writes a `report.env` fixture, loads it, reads its settings back through Option matches, and cleans up.
