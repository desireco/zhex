# Review of the language, December 2026

A survey of Zhex as it is on 2026-12-26 (`e0560e27`), and 21 suggestions in the order we would take them ([#519](https://github.com/desireco/zhex/issues/519)). Nothing here is decided or built. A suggestion becomes a ticket when the owner picks it.

## Where this comes from

- **Code:** 319 files, 53,166 lines: 104 files of coding agents written in Zhex ("agents" below) and 215 files of this repository: examples, Advent of Code, the standard modules ("repository"). Counts are of lines that match a pattern, so read them as sizes, not as exact numbers.
- **Mistakes:** the checker errors in the logs of the agents that write Zhex. One error can stand in a log more than once, so these numbers show which mistakes are common, not how often each was made.
- **Trials:** every limit named here was tried with a small program on this version.

The mistakes that come up most, without failed tests and errors of running programs:

| Error | In the logs | Mostly |
| --- | --- | --- |
| `word-result` | 262 | "incompatible inferred types", without saying which (6) |
| `expected-token` | 220 | `catch` where it cannot stand (4), an `if` as a value (7) |
| `argument-type` | 216 | an `Option` or a Result where its value is wanted (1) |
| `unknown-word` | 191 | names from other languages (3) |
| `argument-count` | 134 | |
| `unhandled-result` | 104 | works as meant: the hint names the fix |
| `try-input` | 93 | `try` or `catch` on an `Option` (1) |
| `not-available-in-build` | 92 | WebAssembly (21) |
| `expected-name` | 83 | a keyword as a name |
| `print-type` | 66 | printing a list, record or `Option` (13) |

## What is good and should stay

- **The whole program is checked before anything runs.** Most mistakes above cost one look at one message.
- **`try` and `catch` at the call.** There are 7,300 `try` in the code, and each one shows where a word can stop.
- **One way to write most things**, and one formatter.
- **No conversions behind your back**, but `Int` beside `String`.
- **Hints that name the next step.** `file.delete-folder` is no word, and the message says which two to choose from.
- **Comprehensions** (992) and **`_` partials** (408): they are used everywhere, and few words had to be written for them.
- **Text blocks and texts with values.** They took the place of long `+` lines within a day.

## The suggestions

Size: **S** is a word, a hint or one check; **M** touches grammar or checker and every target; **L** needs a design first.

| | Suggestion | Size | Advice |
| --- | --- | --- | --- |
| 1 | `catch` gives an `Option` its fallback | M | do |
| 2 | `fail(code, message)` | S | do |
| 3 | Hints for names from other languages | S | do |
| 4 | `catch` wherever a value is stored | S | do |
| 5 | Named arguments for every word | M | do |
| 6 | Type errors that name both places | M | do |
| 7 | `if` as a value on one line | M | do |
| 8 | `==` for choices and records | M | do |
| 9 | A block that joins its lines | S | do |
| 10 | `list.is-empty` and `text.lines` | S | do |
| 11 | `count += 1` | M | done (#544) |
| 12 | Long conditions over several lines | S | do |
| 13 | Show any value | M | do |
| 14 | More in a `case` | M | do |
| 15 | Fewer ways to call | M | decided: the short calls stay; a name alone is the word itself (#546) |
| 16 | Say what is not used | S | do |
| 17 | Lists in constants | M | done, lists and maps (#545) |
| 18 | Take a value out of an `Option` in an `if` | M | done as `if x is Option.Some(v)` (#547) |
| 19 | `range` with a step, and in comprehensions | S | do |
| 20 | Short functions: `_ + 1`, `_.name` | L | `_.name` done (#536); `_ + 1` stays a word of its own |
| 21 | WebAssembly: defaults of words and records | L | do, in steps |

### 1. `catch` gives an `Option` its fallback

An `Option` needs four lines where a Result needs one. People and agents write `catch` anyway: `try-input` is in the logs 93 times.

```zhex
let home = match env.get("HOME")
    case Option.Some(found)
        found
    case Option.None
        "/tmp"
```

```text
let home = env.get("HOME") catch "/tmp"
```

**Seen:** 71 matches that only give a fallback. **Breaks:** nothing; it is an error today. `try` on an `Option` stays an error, as there is no message to pass on; its hint names `catch`. `map.get(counts, key, 0)` keeps its short form.

### 2. `fail(code, message)`

The most common line of all: 407 times `return err(error.new(...))`, 226 of them right below an `if`.

```zhex
word half(n: Int) -> Int
    if n % 2 != 0
        return err(error.new("odd", $"{n} is odd"))
    n / 2
print(half(4) try)
```

```text
word half(n: Int) -> Int
    if n % 2 != 0
        fail("odd", $"{n} is odd")
    n / 2
```

**Breaks:** a program with its own word `fail`. It leaves the word as `return` does, so it can end an arm. `err` and `error.new` stay for errors that are passed around. `console.fail` ends the program; its page has to say how the two differ.

### 3. Hints for names from other languages

191 times in the logs a word was not known. `file.delete-folder` has a hint; these have none: `int.max`, `map.has`, `list.is-empty`, `instant.add`, `set.from-list`, `map.copy`.

```text
unknown word "map.has"
hint: use map.contains(values, key)
```

**How:** a table of names people try and what to use, which a test keeps true. The logs give the first thirty. **Breaks:** nothing.

### 4. `catch` wherever a value is stored

`catch` stands after a `let` and an assignment, but not after a place in a list. In the logs 57 times: `expected newline, found "catch"`.

```text
lines[at] = rewritten(lines[at]) catch problem
    lines[at]
```

**Today:** a `let` in between. **Breaks:** nothing.

### 5. Named arguments for every word

Records can be made with names, words cannot be called with them. So calls end in a `true` that says nothing: 335 lines, 129 of them `file.make-folder(path, true)` and its private sister.

```text
file.make-folder(path, parents: true)
file.write(line, log, append: true)
```

**Rule:** arguments without names first, then names, each once. A name can skip a default before it. The formatter leaves names as they are. **Breaks:** nothing, but the names of parameters become part of a word: to rename one is a change for callers. That is the price, and for the built-in words the names have to be looked at once before.

### 6. Type errors that name both places

"incompatible inferred types" is the message met most (198 times), and it points at the name of the word. This was one word of 20 lines, whose last line gave a Result:

```text
texts.zhex:84:6: incompatible inferred types
    word _plain(raw: String) -> String
         ^
hint: add an explicit return annotation or correct the conflicting values
```

The word has an annotation. Zhex can do better already: a small case says `word "f" gives String at line 3 and Int at line 4`. **Wanted:** this form in every case: both types, both lines, and the caret at the second one. **Breaks:** nothing.

### 7. `if` as a value on one line

A value that depends on a condition takes four lines (146 times), and cannot stand in a call. `then` was tried in the logs 10 times.

```zhex
let count = 2
let mark = if count == 1
    "ticket"
else
    "tickets"
print(mark)
```

```text
let mark = if count == 1 then "ticket" else "tickets"
print($"{count} {if count == 1 then "ticket" else "tickets"}")
```

**Rule:** both parts are needed, one line, no nesting without parentheses. **Breaks:** a name `then`, which becomes a keyword.

### 8. `==` for choices and records

`cannot compare type S`. `check.equal` compares them in a test, but a program cannot. The agents have 115 records and 8 choices; 284 lines compare a phase or a state with a text such as `"waiting"`, where a choice would let the checker find a misspelled one. One reason is that a choice cannot be compared.

```text
if ticket.state == State.Waiting
```

**Rule:** equal when all parts are; refused for types with a part that has no equality, such as a word or an open file. **Breaks:** nothing.

### 9. A block that joins its lines

A paragraph in a text block keeps its line breaks, so it is written as one long line. 1,298 lines are longer than 120 characters; in the agents many of them are such texts.

```text
const rules = """>
    Use the program in the copy as its user would,
    and write down what you see.

    Never start a real agent.
    """
```

**Rule:** lines are joined with a space, an empty line stays an empty line and ends the paragraph, `$` works with it. **Breaks:** nothing; it is an error today.

### 10. `list.is-empty` and `text.lines`

`list.length(x) == 0` or `> 0` stands 213 times, `text.split(x, "\n")` 163 times. The second is also wrong for a file: it gives an empty last line, and keeps `\r`.

```text
for line in text.lines(raw)
```

**Rule:** `text.lines` takes `\n` and `\r\n`, and gives no empty line after the last line break. **Breaks:** nothing.

### 11. `count += 1`

`at = at + 1` and its like stand 555 times, 284 of them `+ 1`. Zhex has left this out on purpose, so that there is one way to change a name.

**For it:** the name is written once, and `total = totl + n` cannot happen. **Against it:** a second way for the same thing, which the goals warn of. If it comes, then `+=` and `-=` only, for names and for `counts[i]`, and the formatter does not rewrite. **Talk first.**

### 12. Long conditions over several lines

A condition can go on inside parentheses. 205 conditions are longer than 120 characters and do not. A line that ends or begins with `and` is `expected an expression`, without a hint.

```zhex
let ready = true
let checked = true
if (ready
    and checked)
    print("go")
```

**Wanted:** the hint ("put the condition in parentheses to go on in the next line"), this example on the page about control flow, and a line in `AGENTS.md`. No new grammar. **Breaks:** nothing.

### 13. Show any value

`print` takes texts, numbers and truth values. Who wants to see a list while writing a program has to write a loop (`print-type`, 66 times). The words are there already: `check.equal` shows both sides of any value.

```text
print(value.show(tickets))    # [Ticket(number: 12, title: "Fix it")]
```

**Rule:** the form in which the value would be written in a program, for people and not for `json.decode`. `print` stays strict. **Breaks:** nothing. The name is open.

### 14. More in a `case`

A `case` takes one text or one alternative. Not possible today: two texts in one case, a number, an alternative inside another.

```text
match word
    case "y", "yes"
        true
    case _
        false
```

**Wanted, in this order:** several patterns with a comma (when they bind no names); numbers; `Option.Some(Shape.Square(side))`. A condition behind a case (`case ... if`) is left out: the checker could no longer say that all are covered. **Breaks:** nothing.

### 15. Fewer ways to call

There are four: `print(x)`, `print x`, `flow` blocks, `|>`, and `with` blocks beside them. The agents never use `print x`, `flow` or `with`; in the repository they stand 51, 35 and 3 times, mostly in the examples that show them. `|>` stands 21 times in all.

**The proposal:** keep `f(x)` and `|>`, and stop teaching `print x` and `with`; when nobody misses them, take them out before 0.1. The goals ask for one obvious spelling. **Against it:** `flow` is what is left of Forth in Zhex, and the owner may want it to stay for that. **Breaks:** programs that use them; `zhex fmt` could rewrite all of them. **Talk first.**

### 16. Say what is not used

A `let`, a `var`, a parameter, a private word or a `use` that nothing reads passes in silence. Zhex reports a value that is not used, but not a name.

**Wanted:** a warning, not an error, in `zhex run --report=json`, the language server and `zhex test`. A name that begins with `_` is not reported. **Breaks:** nothing.

### 17. Lists in constants

`const names = ["a", "b"]` is refused (`const-expr`, 40 times), so a list is written as a text and split at every use. A list can be changed, so a constant must not hand one out.

**A way out:** a constant list cannot be changed: `list.append(names, x)` on it is an error of the checker, and handing it to a word that changes its list is one too. The checker knows today what a word does to its parameters only in part, so this has to be looked at first. **Talk first.**

### 18. Take a value out of an `Option` in an `if`

182 matches do something with the value or with its absence in one line each; 52 of them have `pass` for `None`.

```text
if let found = map.get(names, key)
    print(found)
```

**For it:** the case that does nothing goes away. **Against it:** with 1, much of the need is gone. Take 1 first, count again. **Talk first.**

### 19. `range` with a step, and in comprehensions

`[n * n for n in range(0, 10)]` is refused: "collection loop requires a List". `range(0, 10, 2)` too. And `range(3, 0)` runs zero times without a word, which is right for a loop over a length, and a surprise for one who counts down.

**Wanted:** `range` in a comprehension, and a third argument, where `-1` counts down. **Breaks:** nothing.

### 20. Short functions: `_ + 1`, `_.name`

`_` stands for an argument (`text.trim(_)`), but not in `_ + 1` or `_.name`. `list.sort-by`, `list.find` and `list.any` therefore need a word of their own for a field.

```text
list.sort-by(tickets, _.number)
list.any(tickets, _.state == "blocked")
```

**Against it:** `_ + 1` was refused on purpose in the design of partials, and what `f(_ + 1, 2)` means has to be plain: a function given to `f`, or a partial of `f`? A first step without this question is `_.name` alone. **Talk first.**

### 21. WebAssembly: defaults of words and records

92 times in the logs something is not available in a build. After the words of the host, which cannot be there, defaults come first: 33 times. A program that is right in Zhex should not have to be written differently for one target.

**In steps:** defaults of words; defaults of record fields; `list.contains`. **Breaks:** nothing.

## Looked at and left out

| Idea | Why not now |
| --- | --- |
| Words with type parameters, `first<T>` | It would be the largest change of all. The built-in words, comprehensions and `Option` cover what the code needs; we found no helper that was written twice for two types. |
| Numbers with a fraction | Nothing in the code needs one. Money is counted in whole small units. |
| `for (a, b) in pairs` | Met once. A field read does it. |
| Methods, `text.trim().upper()` | A dot names the owner of a word. `\|>` reads as well. |
| Exceptions | `try` at each call is what makes the code easy to read. |
| An empty list that learns its type later | 41 errors in the logs, each with a clear message, and `let names: List<String> = []` tells the reader something. |
| `"a" < "b"` | `list.sort` orders texts; nothing else asked for it. |
| Keywords as names of parameters | 83 errors, but each names the keyword, and fields can have them already. |
| `else if` | `elif` is there. It gets a hint, with 3. |

## How to go on

**The first five** give the most for the least: 1, 2, 3, 4 and 10. None of them breaks a program, and each can be a ticket of its own. After them 5, 7 and 8, which change how programs look, then the rest in order.

**Together**, since they touch the same place: 1 with 4 (`catch`), 3 with 12 (hints), 9 with the text blocks.

**After each step** the counts above can be taken again, to see whether it was worth it.
