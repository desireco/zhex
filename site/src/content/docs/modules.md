---
title: Modules
description: Split programs across sibling files with use, qualified calls, and underscore-private words.
section: Language
order: 60
---

`use name` loads `name.zhex` beside the file that contains the directive. Each imported file resolves its own imports beside itself. A module contains `word`, `type`, and `const` declarations; top-level statements belong in the entry file. One file can serve both roles: put the run logic in a zero-argument `word main`, and `zhex run` / `zhex compile` invoke it as the entry point whenever the file's own top level has no statements — module `const` declarations are allowed alongside `word main()` without disabling automatic `main` entry, and an importing file still gets only the declarations.

`main.zhex` fragment:

```zhex
use math

print(math.gcd(48, 18))
```

The imported `math.zhex` can define `gcd` like this:

```zhex
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)
```

The complete two-file program lives in the repository. Its entry file imports the sibling `math.zhex`; run it from the repository root with:

```sh
zhex run examples/modules/main.zhex
```

## Call imported words

Use the module name to call an imported word: `math.gcd(a, b)`. A qualified word can also be a flow step; the current flow value is its first argument and call syntax can supply additional ones. Inside its own file, a module's words call each other by their bare names. Imported words do not see the importing file's words.

A module's own imports stay private to that module. To use one of those words directly, import that module by name in the entry file too. Separate modules can define words with the same name without colliding.

Imported record and choice types are qualified with their module name, just like words. For example, after `use model`, annotate a value as `model.Customer` and construct it with `model.Customer("Ada", 36)`; a generic choice can be annotated as `model.Maybe<Int>`, constructed as `model.Maybe.Some(7)`, and matched with `case model.Maybe.Some(value)`. The module's words use the local type name in their own signatures. Types beginning with `_` are module-private. Public word signatures, public constants, record fields, and choice payloads cannot expose a private type, including through `List`, `Array`, `Map`, or `Result`.

## Share module constants

A module may declare top-level `const` values alongside words and types; because `const` is a declaration rather than a top-level statement, it never triggers `module-body`. Public constants are read from importing files as `mod.name`, and record constants support field chains such as `mod.name.field`. Inside its own file, a module's words read its constants by their bare names.

A `##` comment block directly above a `const` declaration documents it, just like a `word` doc comment. Constants share the module namespace with words and types, and are allowed alongside `word main()` (without disabling automatic `main` entry) and in `*.test.zhex` files alongside `word test-*()`. See [values and operators](values.html#module-constants) for allowed types and compile-time expression rules.

## Keep a word private

A word, type, or constant whose name begins with `_` is private to its module. It can be used by other declarations in that same file, but not from the importer. The checker reports an attempt to reach it from outside as a `private-use` error.

`math.zhex` fragment:

```zhex
word gcd(a: Int, b: Int) -> Int
    if b == 0
        a
    else
        gcd(b, a % b)

word _normalize(n: Int) -> Int
    if n < 0
        0 - n
    else
        n
```

The leading underscore is the visibility rule; there is no separate export declaration.

## Declare words under one name

A file — the entry file or a module — declares each word under one name; the dot belongs to the call. A word declared as `word math.triple(n: Int) -> Int` is rejected:

```text
main.zhex:3:6: word name "math.triple" cannot contain dots
    word math.triple(n: Int) -> Int
         ^
hint: a dot qualifies a word or constant of a used module; declare the word under one name, and other files call it qualified
learn: https://desireco.github.io/zhex/errors.html#expected-name
```

Otherwise the entry file would mint a name inside the module's namespace that the module never declared — including a private-looking one such as `math._helper`, callable from outside although the module's real `_helper` is private. A word spelled exactly like a public word or constant of a used module keeps the collision's diagnostic, `duplicate-word`. Constants follow the same rule: `const a.b = 1` cannot contain dots.

The REPL is the one exception. It accepts a word declared under a qualified name, because a session replaces an adopted word under the name it was adopted by: `word math.halve` entered before or after `use math` replaces the other and prints `redefined math.halve`.

## Resolution and errors

`use` is allowed only at file top level. Repeating the same import is a no-op. A missing sibling file reports the searched path. Import cycles are errors, and the module names `text`, `int`, `buffer`, `file`, `console`, `error`, `list`, `stack`, `array`, `map`, `set`, `json`, `xml`, `date`, `time`, `duration`, `instant`, `timezone`, `zoned`, `env`, and `check` are reserved for built-in operations. The built-in `Option` type and its constructors are reserved names, but `Option` is not a reserved module name. An imported file with top-level statements is rejected (`module-body`); only `use`, `word`, `type`, and `const` declarations belong in a module.

All imported modules and the entry file are checked before execution. Module errors point to the module's own source. The two-file [modules example](../examples/modules/main.html) shows a complete program, and the two-file [Markdown report example](../examples/modules/md-report/main.html) shows a larger one: the pure-Zhex `md` sibling module renders fragments the entry file composes into a report, and the [HTML page example](../examples/modules/html-page/main.html) extends the pattern: it composes the `html` module, whose text values escape by default (`&`, `<`, `>`, `'`, `"`), whose `html.raw` is the documented bypass of every escaping property, and whose `html.link` allows only relative, `http`, `https`, and `mailto` targets. The [module tests example](../examples/modules/math.test.html) checks a module's words from a `*.test.zhex` file: the one-word `test` sibling module ships `test.check(condition, label)`, and the `zhex test` runner runs every such file as its own process.

In the REPL, `use math` resolves `math.zhex` from the working directory and adopts its qualified words and public constants for the session; top-level `const` declarations entered in the REPL also persist across entries. See [REPL](repl.html).
