---
title: Zhex in the shell
description: Three small programs for everyday shell work — change a text in files, count over JSON, and run a program and look at what it says.
section: Start
order: 2
---

A small program for the shell is worth writing in Zhex: it is checked as a whole before anything runs, so a misspelled name on the last line does not leave half of the work done.

`zhex run -` reads the program from standard input. The words after `-` go to the program:

```sh
zhex run - Ada <<'E'
print("Hello, " + (console.arg(0) try))
E
```

The quotes in `<<'E'` keep the shell from changing the program. As the input was the program, `console.read-all()` is empty in it; a program that reads piped data stands in a file, as `count.zhex` below.

## Change a text in files

Replace one text in every `.txt` file of a folder. `text.replace-once` refuses a text that is not there, or is there twice, so nothing is changed by accident:

```zhex
word change(path: String, old: String, new: String) -> Unit
    let changed = text.replace-once(file.read(path) try, old, new) try
    file.write(changed, path) try

let old = """
    timeout: 10
    retries: 1
    """
let new = """
    timeout: 30
    retries: 3
    """
let folder = console.arg(0) catch "."
for name in file.list(folder) try
    if text.ends-with(name, ".txt")
        change(file.join(folder, name), old, new) catch problem
            console.err(name + ": " + error.message(problem))
```

A [text block](syntax.html) holds several lines as they are, and nothing in it is escaped. With `$` before the marks, [values](syntax.html#texts-with-values) stand in it: `$"{name}: {size}"`.

## Count over JSON

`json.decode` makes records of the text. A field that is missing has the default of the record:

```zhex
type Entry = record
    kind: String = "none"
    size: Int = 0

let entries = json.decode(console.read-all() try, [Entry()]) try
let sizes: Map<String, Int> = {}
for entry in entries
    map.put(sizes, entry.kind, map.get(sizes, entry.kind, 0) + entry.size)
for kind, size in sizes
    print($"{kind}: {size}")
```

```sh
printf '[{"kind":"doc","size":10},{"kind":"img","size":20},{"kind":"doc","size":5}]' | zhex run count.zhex
```

```text
doc: 15
img: 20
```

For one value out of a larger document, `json.at(doc, ["data", "items", "0", "title"])` goes there in one step.

## Run a program and look at what it says

`process.run` waits for a program and gives its output and its exit status. A status other than 0 is an answer, not a failure:

```zhex
use std/process

let ran = process.run(["git", "status", "--porcelain"]) try
if ran.exit-code != 0
    console.fail(text.trim(ran.stderr))
let changed = [line for line in text.split(ran.stdout, "\n") if line != ""]
print(list.length(changed) + " files changed")
```

The words of the command go to the program as they are: there is no shell between them, and a name with a space needs no quotes. For a program that goes on beside yours, `proc.spawn` starts it, `proc.read-line` reads what it says, and `proc.ended` tells whether it has ended, without waiting.

## A folder for the work

```zhex
word main() -> Unit
    let folder = file.make-temp-folder() try
    defer file.delete-tree(folder) catch problem
        console.err(error.message(problem))
    file.write("draft", file.join(folder, "notes.txt")) try
    print(list.length(file.list(folder) try))
```

Only you can read the folder, and it is gone when the word ends, also after a failure.

See [console](console.html), [files](files.html), [processes](process.html) and [JSON](json.html) for the rest.
