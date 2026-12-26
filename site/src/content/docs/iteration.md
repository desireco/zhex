---
title: Collection iteration
description: Traverse lists and arrays in a defined order with checked value and position bindings.
section: Language
order: 45
---

The existing `for` statement traverses lists, arrays, and maps. The collection expression is evaluated once. An empty collection runs zero iterations, and each loop binding exists only inside the loop body. Traversal does not snapshot or copy the collection; element references keep their usual shared-reference behavior. A `collect` block's `for` entry and a comprehension's `for` clauses use the same bindings, order, and guards to append entries instead of yielding `Unit`; a `range(start, end[, step])` source (a single `Int` binding) is allowed there too, including as a later clause, but `file.stream` and `console.lines` are not collect or comprehension sources. See [ranges](control-flow.html#repeat-a-range) for the step rules. See [lists and arrays](collections.html#construct-with-collect) and [comprehensions](collections.html#comprehensions).

For a list, bind each value or both its zero-based index and value:

```zhex
let names: List<String> = ["Ada", "Grace", "Lin"]

for index, name in names
    print(int.to-string(index) + ": " + name)
```

`index` is an `Int`. For an array, bind each value or both its coordinate list and value:

```zhex
let shape: List<Int> = [2, 3]
let grid: Array<Int> = array.new(shape, 0)
grid[0, 0] = 10
grid[0, 1] = 20
grid[1, 0] = 30
grid[1, 1] = 40
grid[0, 2] = 50
grid[1, 2] = 60

for coordinates, value in grid
    let row = coordinates[0]
    let column = coordinates[1]
    print(int.to-string(row) + "," + int.to-string(column) + ": " + int.to-string(value))
```

Array values are visited in row-major order: the last coordinate changes fastest. `coordinates` is a fresh `List<Int>` for the current element. A one-binding array loop omits coordinates and receives only each value.

Maps visit values in insertion order. Add a second binding to receive each key and value:

```zhex
let scores = {"Ada": 10, "Grace": 9}

for name, score in scores
    print(name + ": " + int.to-string(score))
```

Lists and arrays cannot be changed while one of their traversals is active, including through an alias. Nested traversals keep the guard active until the last one finishes. Attempts to append, append-all, insert, remove-at, resize, or write an indexed element during a loop fail with `collection-iterating` before the mutation takes effect. Plain operations raise a runtime diagnostic; apply `try` or `catch` directly to append, append-all, insert, remove-at, or resize. An indexed assignment is a statement, never an expression, so it has no guard form:

```zhex
let names: List<String> = ["Ada", "Grace"]
let alias = names
for name in names
    let added = list.append(alias, "new name") catch problem
        print(error.code(problem))
        []
    print(list.length(added))
```

An indexed assignment during an active traversal raises the runtime `collection-iterating` diagnostic and ends the run, also when its right side is an `if`, `match`, `flow`, or `catch` block. To recover, build the result during the loop and write after it — an indexed assignment is a statement, never an expression, so no guard form exists.

Callback words hold the same guard while their callbacks run: `list.map`, `list.filter`, `list.fold`, `list.find`, `list.any`, `list.all`, `list.map-indexed`, `list.sort-by`, `list.sort-with`, and `list.try-map` hold the source list's guard (including on `list.try-map`'s failing path), and `list.zip-with` holds both source lists' guards while `combine` runs. Mutating a guarded source through an alias raises `collection-iterating` before the change; the read-only words `list.reverse`, `list.unique`, and `list.slice` are safe during active traversal.

A different output collection can be built inside the loop. The traversal guard is released on every exit path, including word returns, `try` propagation (including from an entry inside a `collect` block's `for` entry or a comprehension's `for` clause), runtime faults, `console.exit`, and `console.fail`.

An actively traversed map also rejects mutation through any alias, including a no-op removal or merge. Map mutation raises a runtime `collection-iterating` diagnostic before changing storage; it is not a `Result` and cannot be caught. Mutating a different map inside the loop is allowed.

While a program runs under `zhex run` or the REPL, a first SIGINT or SIGTERM marks cooperative cancellation pending and a second signal while it is still pending force-exits with default signal behavior; a pure `while` or `for` loop never reaches a blocking host word, so it stops on the second signal, while an interruptible `read-line` or `duration.sleep` raises the catchable `cancelled` error instead. These loops yield `Unit`; use collection operations, a `collect` block's `for` entry, or a comprehension `[element for ...]` to keep results. See [lists and arrays](collections.html) for construction, comprehensions, indexing, resizing, and shared storage, [maps](maps.html) for key lookup and insertion order, and [control flow](control-flow.html) for ranges, file-line loops, and standard-input loops.
