---
title: Syntax
description: Learn Zhex source layout, indentation, line endings, names, comments, strings, and expression syntax.
section: Language
order: 10
---

Zhex source is UTF-8 text. Newlines end statements except while an expression is open inside `()`, `[]`, or `{}`; indentation marks blocks. The parser checks the whole file before the interpreter runs it.

## Indentation and lines

Use four spaces for each block level. Tabs outside strings and comments are rejected. Expressions inside parentheses, brackets, and braces can continue across lines:

```zhex
let names = [
    "Ada",

    # Blank lines and comments are allowed before the delimiter closes.
    "Grace"
]
let scores = {
    "Ada": 10,
    "Grace": 9
}
print(list.length(
    names
))
print(map.length(scores))
```

This prints `2` and `2`. The delimiter may wrap call arguments, collection elements, comprehension clauses, and indexed expressions. A blank or comment line inside an open delimiter is still part of the expression. A trailing comma after the final item is allowed, so multiline lists and arguments diff cleanly. Angle brackets in a type such as `List<Int>` do not open a multiline expression.

Blank lines are ignored. A `#` starts a comment through the end of that line:

```zhex
# Read a line; try reports an input failure at runtime.
let line = read-line("Count: ") try
```

A `##` comment block directly above a `word` or `const` declaration is that declaration's doc (for words, shown by `words` beneath the signature). The `##` lines must start at column 1 and be contiguous; one optional space after `##` is stripped from each line. A blank line or a plain `#` comment between the block and the declaration leaves them plain comments, and `##` anywhere else — including indented inside a word body — stays a plain comment too. `###` reads as `##` plus the text `#…`. See [words and flows](words-and-flows.html) and [values and operators](values.html#module-constants).

The parser limits syntax nesting and expression-tree depth to 256 so excessively deep source becomes a language diagnostic; comprehension clause nesting counts against the same limit and fails `nesting-limit`.

## Names

Names start with an ASCII letter or underscore and can contain ASCII letters, digits, and underscores. Hyphen-separated segments are allowed, so `is-palindrome` is one name.

That means spacing can change how a line is read: `a-b` is a name, while `a - b` subtracts. Put spaces around subtraction between names.

A dot qualifies an operation or constant by its owner, as in `text.reverse`, `math.gcd`, or `math.pi`. The dot is not general punctuation for other names. A leading underscore on a module word, type, or constant makes it private to its module; see [modules](modules.html).

Keywords such as `word`, `let`, `var`, `const`, `if`, `for`, `flow`, `with`, `try`, `and`, `or`, `not`, `return`, `pass`, and `collect` cannot be used as binding or word names. `use` is also reserved and only allowed at file top level. Comprehension syntax uses those existing `for`/`if` keywords and the existing `...` splice token; it adds no keywords.

## Strings

Strings use double quotes and Go-style escapes, including `\n`, `\t`, `\\`, and `\"`. A string must decode to valid UTF-8.

```zhex
let message = "first line\nsecond line"
print(message)
```

### Text blocks

A text block writes a `String` of several lines between `"""` marks. The opening marks stand alone at the end of their line — nothing but spaces or a comment may follow — and the block begins on the next line. It ends at the first line that has nothing but spaces before `"""`; whatever follows the closing marks is program text again:

```zhex
let old = """
    word a()
        print("x\n")
    """
print(old)
```

It prints the two lines as written, `word a()` and `    print("x\n")`. The four spaces before the closing `"""` are taken from the front of every line; a line with fewer, and not empty, is refused at that line with both numbers in the hint. Nothing inside is escaped — `\n` is a backslash and an `n`, and `"` is a quote — so a line holding only spaces and `"""` cannot be in a block; join such a text with `+`. A line of only spaces is an empty line whatever its spaces are, trailing spaces on other lines stay, and `\r\n` line ends become `\n`. The line breaks after the opening marks and before the closing marks are not part of the text: `"""` directly followed by its closing line is the empty text, and a block whose text should end with a line break has an empty line at its end. A tab inside a block is part of the text; a tab in the indentation that is taken away is refused.

The value is a `String` like any other — usable in a `const`, a default, a call argument, a record field, a list, map, or comprehension — and the indentation of its lines means nothing to the program around it. What follows the closing marks belongs to the program, so `""", b)` closes a block mid-call and `""" |> f` pipes its value:

```zhex
word pair(a: String, b: String) -> String
    a + b
print(pair("""
one
""", """
two
"""))
```

`"""abc"""` on one line is refused with a hint to write `"abc"`; an unclosed block is `unterminated-text-block`. In the REPL a block is entered until its closing line, a doctest line cannot begin one, and `zhex fmt` changes nothing inside a block.

### Joined blocks

`>` directly behind the opening marks joins the lines of a paragraph with one space, so a long paragraph can be written over several lines:

```zhex
let rules = """>
    Use the program as its user would,
    and write down what you see.

    Never start a real agent.
    """
print(rules)
```

It prints two paragraphs with an empty line between them, each on one line:

```text
Use the program as its user would, and write down what you see.

Never start a real agent.
```

An empty line stays an empty line and ends the paragraph. Spaces at both ends of a line are dropped, deeper indentation too. A list is joined like any other lines, so write it in a block without `>`. `$""">` takes values as well; line breaks inside a value stay.

### Texts with values

`$` directly before the marks puts values into a text. A value stands between `{` and `}`:

```zhex
let name = "Ada"
let open = ["parser", "docs"]
print($"Hello {name}, {list.length(open)} open: {text.join(open, ", ")}")
let note = $"""
    Dear {name},
      "{open[0]}" is next, and {{this}} stays.
    """
print(note)
```

It prints:

```text
Hello Ada, 2 open: parser, docs
Dear Ada,
  "parser" is next, and {this} stays.
```

- Any expression that gives a `String` or an `Int` can be a value, a call with strings of its own too. It closes on the line where it opens. Any other type is refused at the value (`text-value`).
- `{{` and `}}` are the braces themselves. An empty `{}`, a lone `}`, and a `{` without its `}` are refused.
- Everything else is as without the `$`: `"..."` takes escapes, a `"""` block takes none and loses the spaces before its closing marks.
- A value goes in as it is. A value of several lines is not indented to fit, and braces in it mean nothing.
- The values are worked out from left to right. The result is a `String` like any other, but not a `case` pattern.

In a text without `$`, braces are braces.

Zhex does not join arbitrary adjacent source lines into one expression. Only an indented block or an open `()`, `[]`, or `{}` continues across lines; keep ordinary expressions on one line.

## Inline named record syntax

An inline named record type is `(name: Type, ...)` with at least two fields; a value literal is `(name: expr, ...)` with at least two fields. Trailing commas and multiline forms work inside the open `()`:

```zhex
type Size = (cols: Int, rows: Int)
word area(size: (cols: Int, rows: Int)) -> Int
    size.cols * size.rows
let size = (
    rows: 24,
    cols: 80,
)
let (cols: w, rows: h) = size
```

Field names are ordinary identifiers. Zero- or one-field forms fail `inline-record-arity`; `(x)` stays grouping and `(cols: 80)` is not a literal. Inline record types nest in generics and Result: `Result<(cols: Int, rows: Int), Error>`, `List<(x: Int, y: Int)>`. In a type position, `(cols: Int, rows: Int) -> Bool` is the single-parameter function type normalized to `((cols: Int, rows: Int)) -> Bool`; multi-parameter function types keep the outer parentheses `((cols: Int, rows: Int), Int) -> Bool`, and `(Int, Int) -> Bool` remains the two-parameter type. Destructuring is statement-level `let` only: `let (cols, rows) = value` or `let (cols: w, rows: h) = value`, matching by field name (order does not matter) and requiring every field exactly once. Literal field expressions evaluate in source order; see [records](records.html#inline-named-records-labeled-tuples) for identity, canonical order, and operations.

## Expression shape

Expressions include literals, names, calls, unary operators, and binary operators. List comprehensions `[element for x in xs if p]` are general expressions in list-literal position — an expression or `...expr` splice element with one or more `for` clauses and optional `if` filters, allowed to nest and to appear anywhere a list literal can, including nested comprehensions, call arguments, and `collect` entries. They lower to `collect` semantics; `[]` remains the empty list literal needing an expected `List<T>`, and `[...xs]` without a `for` clause is a syntax error. See [comprehensions](collections.html#comprehensions). `if`, `match`, and `flow` are block forms; each can be used as the entire right-hand side of a `let`, `var`, or assignment — to a name or an indexed place, `xs[0] = ...` — with its final value supplying the result, and a `with` continuation under the seed line composes the same way. They are not general nested expressions or call arguments. `collect` is also a whole right-hand-side block (and a word tail or REPL entry) that builds a fresh list from indented entries, including `...expr` splices; `...` is a collect entry prefix or comprehension element prefix, not a general operator, and nested `collect` is rejected. See [lists and arrays](collections.html#construct-with-collect). A flow may also be written on one line with `|>` separators, standing in the same places as well as after `return`, as a parenthesized call or record argument, inside grouping parentheses `(x |> step)`, and on step lines inside a `flow` or `with` block; see [words and flows](words-and-flows.html). `while condition` is a statement of type `Unit` and never a value; see [control flow](control-flow.html). Word calls may use parentheses (`greet("Ada")`) or the comma-separated short form (`greet "Ada"`) at complete expression boundaries; nested calls and ambiguous arguments keep parentheses. `try` is postfix: `read-line("Name: ") try`. See [calls and defaults](calls.html) for the call rules.

Here is the operator precedence from lowest to highest:

| Level | Operators |
| --- | --- |
| 1 | `or` |
| 2 | `and` |
| 3 | `==`, `!=` |
| 4 | `<`, `<=`, `>`, `>=` |
| 5 | `+`, `-` |
| 6 | `*`, `/`, `%` |
| 7 | unary `-`, `not` |
| 8 | calls, postfix `try` |

Binary operators associate left. Parentheses can make grouping explicit. `and` and `or` short-circuit. `|>` has no row in this table: it separates a one-line flow's seed from its steps and is not an operator. Arithmetic and type rules are in [values and operators](values.html); call and flow rules are in [words and flows](words-and-flows.html).
