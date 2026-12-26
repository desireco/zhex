---
title: Text operations
description: Reference Zhex string operations, integer formatting, Unicode behavior, indexing, and replacement.
section: Standard library
order: 70
---

Zhex validates strings as UTF-8. Text length, reversal, indexing, and slicing use Unicode code points rather than bytes. In the signatures below, `Result<T, Error>` describes a built-in return value. User words may omit a return annotation when the body determines one concrete success type; an escaping `try` makes the checker infer the effective Result signature. Explicit return and `Result<T, Error>` word signatures remain supported; user-defined error types are not.

## Text blocks

A `String` of several lines is written as a text block between `"""` marks. The opening marks stand alone at the end of their line — only spaces or a comment may follow — and the block begins on the next line; it ends at the first line holding nothing but spaces before `"""`. The spaces before the closing marks are stripped from every line, and the line breaks after the opening marks and before the closing marks are not part of the text.

`""">` joins the lines of each paragraph into one: see [joined blocks](syntax.html#joined-blocks).

```zhex
let report = """
    name  count
    Ada   3
    """
print(report)
```

Nothing inside is escaped: `\n` is a backslash and an `n`, and `"` is a quote. A line of only spaces is an empty line, trailing spaces on other lines stay, `\r\n` becomes `\n`, and a tab inside the block is text. A line holding only spaces and `"""` cannot be in a block; join such a text with `+`. The value is an ordinary `String` — it works in a `const`, a default, an argument, a record field, a list, map, or comprehension — and `zhex fmt` leaves the block's lines unchanged. `"""abc"""` on one line is refused with a hint to write `"abc"`; an unclosed block is `unterminated-text-block`.

## Texts with values

`$"..."` and `$"""` blocks take values between braces: a `String` or an `Int`, from any expression.

```zhex
let count = 3
print($"{count} of {count + 1} are {text.upper("done")}")
```

`{{` and `}}` are the braces themselves. The rules are on the [syntax page](syntax.html#texts-with-values).

## Formatting and parsing

| Signature | Behavior |
| --- | --- |
| `int.to-string(Int) -> String` | Convert an integer to signed decimal text. |
| `text.to-int(text: String) -> Result<Int, Error>` | On success, parse trimmed signed 128-bit decimal text; use `try` to propagate failure or `catch` to recover. |

There is no implicit conversion between `Int` and `String`. One exception exists — the string-context Int exception: `+` concatenates when exactly one operand is `Int` and the other is `String` (the Int renders as `int.to-string` does, chains associate left to right, and two `Int` operands still add numerically), and `print` accepts an `Int` directly. `Bool` and every other type stay strict in these positions, and no other position converts.

## Inspect and transform text

| Signature | Behavior |
| --- | --- |
| `text.reverse(text: String) -> String` | Reverse Unicode code points. Combining marks are not grouped with their base character, and no normalization occurs. |
| `text.length(text: String) -> Int` | Count Unicode code points. |
| `text.line-count(text: String) -> Int` | Count lines. Empty text has 0 lines; a trailing newline does not add an extra line. |
| `text.word-count(text: String) -> Int` | Count fields separated by Unicode whitespace. |
| `text.upper(text: String) -> String` | Map text to uppercase using Unicode case mapping. |
| `text.lower(text: String) -> String` | Map text to lowercase using Unicode case mapping. |
| `text.trim(text: String) -> String` | Remove surrounding Unicode whitespace. |
| `text.contains(text: String, part: String) -> Bool` | Return whether the second string occurs in the first. |
| `text.index-of(text: String, part: String) -> Int` | Return the code-point position of the first occurrence, or `-1` if absent. |
| `text.code-at(text: String, index: Int) -> Int` | Return the Unicode code point at the zero-based index, or `-1` when the index is outside the text. An allocation-free read; see the [performance guide](performance.html). |
| `text.slice(text: String, start: Int[, end: Int]) -> String` | Return code points from `start` up to but not including `end`; with `end` omitted, to the end of the text. Negative `start` clamps to 0; `end` past the length clamps to the length; `start >= end` returns empty text. |
| `text.replace(text: String, old: String, new: String) -> String` | Replace every literal occurrence of the second string with the third. An empty search string is a runtime `replace-empty` error. |
| `text.replace-once(text: String, old: String, new: String) -> Result<String, Error>` | Replace the one literal occurrence of the second string with the third. Fails `text-once` when the search text occurs zero times or more than once, with the message saying how often and a `count` detail; an empty search string is a runtime `replace-empty` error. |
| `text.between(text: String, from: String, to: String) -> Option<String>` | Return what stands between the first second-string occurrence and the first third-string occurrence after it, without either; `Option.None` when either is absent. An empty search string is a runtime `replace-empty` error. |
| `text.split(text: String, separator: String) -> List<String>` | Split on every literal occurrence of the second string, preserving leading, repeated, and trailing empty fields with no trimming. An empty separator splits into single code points; empty text with an empty separator yields an empty list, and empty text with a nonempty separator yields one empty field. A result beyond 1,000,000 elements fails `collection-limit` before the list is materialized. |
| `text.lines(text: String) -> List<String>` | Return lines without `\n` or `\r\n` terminators. A lone `\r` stays in the line. A final terminator adds no trailing line; interior empty lines remain. Empty text returns no lines, while `"\n"` returns one empty line. Its list length equals `text.line-count`. |
| `text.join(list: List<String>, separator: String) -> String` | Join the elements with the separator between each pair. An empty list joins to empty text, and an empty list literal is accepted as `List<String>`. |
| `text.to-code-points(text: String) -> List<Int>` | Return the code points as a fresh `List<Int>` in order. A result beyond 1,000,000 elements fails `collection-limit` before the list is materialized. |
| `text.from-code-points(list: List<Int>) -> String` | Rebuild text from a list of code points. A code point that is not valid Unicode — negative, above U+10FFFF, or a surrogate half — is a runtime `text-code-point` error. |
| `text.starts-with(text: String, prefix: String) -> Bool` | Return whether the first string starts with the second, compared literally; an empty prefix matches. |
| `text.ends-with(text: String, suffix: String) -> Bool` | Return whether the first string ends with the second, compared literally; an empty suffix matches. |
| `text.repeat(text: String, count: Int) -> String` | Return `n` concatenated copies of the text. A count of `0` returns empty text; a negative count — or one whose result is longer than the runtime can allocate — is a runtime `text-repeat-count` error. |
| `text.pad-left(text: String, width: Int, fill: String = " ") -> String` | Pad to `width` code points by prefixing `fill`. Omitting `fill` pads with spaces. The fill must be exactly one code point (a runtime `text-pad-fill` error otherwise) and the width nonnegative (`text-pad-width`; the same error when the padded result is longer than the runtime can allocate); a width at or below the text's length returns the text unchanged — padding never truncates. |
| `text.pad-right(text: String, width: Int, fill: String = " ") -> String` | Pad to `width` code points by suffixing `fill`, with the same fill, width, and never-truncates rules as `text.pad-left`. |
| `text.wrap(text: String, width: Int) -> List<String>` | Greedily wrap on spaces: a line breaks before the first word that no longer fits, an over-long word overflows alone rather than breaking mid-word, and empty or spaces-only input wraps to one empty line. Width counts code points — a monospace approximation, not a typographic measure. A result beyond 1,000,000 lines fails `collection-limit` before the list is materialized. |
| `text.insert(text: String, index: Int, inserted: String) -> String` | Place `inserted` at the code-point index. Insertion points run `0` through the length inclusive — index == length appends — and an index outside that range fails with `text-range`, as `list.insert` does; negatives do not count from the end. |
| `text.remove(text: String, start: Int, end: Int) -> String` | Remove the code points from `start` up to but not including `end`, with `text.slice`'s clamping: negative `start` clamps to 0, `end` past the length clamps to the length, and an empty or inverted range returns the text unchanged. |
| `text.sentences(text: String) -> List<String>` | Split text into sentences under a written-down rule: a run of the terminators `.`, `!`, and `?` ends a sentence when closing quotes and brackets (`"`, `'`, `”`, `’`, `)`, `]`) may follow it and whitespace or the end of the text comes next. Consecutive terminators stay together, each sentence keeps its punctuation and closers, the whitespace between sentences is dropped, and empty or whitespace-only text is an empty list. Abbreviations such as `Dr.` split — the rule has no abbreviation list. A result beyond 1,000,000 sentences fails `collection-limit` before the list is materialized. |

Examples:

```zhex
print(text.length("héllo"))
print(text.index-of("héllo", "l"))
print(text.slice("héllo", 1, 3))
print(text.pad-left("7", 3, "0"))
print(text.insert("ac", 1, "b"))
print(text.join(text.wrap("aa bb cc", 5), "|"))
print(text.join(text.sentences("One. Two! Three?"), "|"))
```

The output is `5`, `2`, `él`, `007`, `abc`, `aa bb|cc`, and `One.|Two!|Three?`. `text.replace` treats its search text literally, not as a pattern. The language does not currently provide normalization, grapheme-cluster operations, or case-insensitive comparison.

`text.between` replaces an `index-of` plus `text.slice` pair when the text sits between two literal markers, and `text.replace-once` replaces a hand-built one-occurrence replacement or a `text.replace` that must not touch a second match:

```zhex
match text.between("a <b> c", "<", ">")
    case Option.Some(inner)
        print(inner)
    case Option.None
        print("missing")
print(text.replace-once("a-b-c", "b", "B") try)
let problem = text.replace-once("banana", "a", "o") catch trouble
    error.code(trouble) + ":" + error.detail(trouble, "count")
print(problem)
```

This prints `b`, `a-B-c`, and `text-once:3`.

`text.sentences` keeps every sentence verbatim, so `text.join(sentences, " ")` restores a text exactly when single spaces separated its sentences; joining with another separator changes only the whitespace around and between sentences. The rule is punctuation and whitespace only: `Dr.`, `e.g.`, and a terminator inside a closing quote (`"Stop!" and left`) all end a sentence, and only the three ASCII terminators count.

The [text-stats example](../examples/text-stats.html) combines line, word, and character counts with file reading.
