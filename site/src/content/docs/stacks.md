---
title: Stacks
description: Use a last-in, first-out Stack whose top is the end, with push, pop, peek, and the Forth dup, swap, and drop words.
section: Language
order: 38
---

A `Stack<T>` is a last-in, first-out sequence whose top is the end of its backing store. `stack.new` is annotation-driven like `list.new`; an ambiguous empty stack needs the expected type (`stack.new requires an expected Stack type`). The element type follows the list's domain, so a `Stack<List<Int>>` is valid:

```zhex
let s: Stack<Int> = stack.new
stack.push(s, 10)
stack.push(s, 20)
print(stack.length(s))
print(stack.peek(s))
print(stack.pop(s))
```

The output is `2`, `20`, and `20`: two elements, `20` on top, and `stack.pop` removes and returns it, leaving `10` as the new top.

## Push, pop, and peek

`stack.push(stack, value)` appends on top and returns the stack, the mutation-words rule. `stack.pop(stack)` is the one exception: it removes the top element and returns the element. `stack.peek(stack)` reads the top without removing it. Both are checked collection operations — the plain call yields the element, and an empty stack fails the runtime `stack-range` diagnostic; applying `try` or `catch` directly selects the checked `Result<T, Error>` for that call:

```zhex
let empty: Stack<Int> = stack.new
let a = stack.pop(empty) catch problem
    print(error.code(problem))
    0
print(a)
```

This prints `stack-range` and `0`. `stack.length(stack)` returns the number of elements as a plain `Int`.

## The Forth words

`stack.dup(stack)` copies the top element onto itself, `stack.swap(stack)` exchanges the top two elements, and `stack.drop(stack)` discards the top; all three return the stack. Underflow fails `stack-range`: `pop`, `peek`, `dup`, or `drop` on an empty stack, and `swap` on fewer than two elements. The same direct `try`/`catch` selects the checked Result for these calls. Pushing past the 1,000,000-element limit fails `collection-limit`.

## Compose stack operations in a flow

Because `push`, `dup`, `swap`, and `drop` return the stack while `pop` returns the element, a flow drains a stack step by step. Using `s` from the first example:

```zhex
let s: Stack<Int> = stack.new
let top = flow s
    stack.push 4
    stack.push 5
    stack.pop
print(top)
```

This prints `5`. A `with stack` block fixes the seed instead, and bare step names resolve through the namespace — `push` under `with stack` is `stack.push`:

```zhex
let s: Stack<Int> = stack.new
let top = flow s
with stack
    push 10
    push 20
    swap
    pop
print(top)
print(stack.length(s))
```

Every step receives the original stack, so after `push 10`, `push 20`, `swap`, and `pop` the flow prints `10` with one element left.

| Operation | Result | Behavior |
| --- | --- | --- |
| `stack.new` | `Stack<T>` | Annotation-driven empty stack; the expected type must be a `Stack`. |
| `stack.push(stack, value)` | `Stack<T>` | Append the value on top and return the same stack. |
| `stack.pop(stack)` | `T` | Remove and return the top element; an empty stack fails `stack-range` (checked form `Result<T, Error>`). |
| `stack.peek(stack)` | `T` | Read the top element without removing it; an empty stack fails `stack-range` (checked form `Result<T, Error>`). |
| `stack.length(stack)` | `Int` | Number of elements. |
| `stack.dup(stack)` | `Stack<T>` | Duplicate the top and return the same stack; empty fails `stack-range`. |
| `stack.swap(stack)` | `Stack<T>` | Exchange the top two and return the same stack; fewer than two elements fails `stack-range`. |
| `stack.drop(stack)` | `Stack<T>` | Discard the top and return the same stack; empty fails `stack-range`. |

Stacks are shared mutable values like lists: names bound to one stack observe the same storage. `==` and `!=` are rejected (`cannot compare type Stack<Int>`); `check.equal` compares stacks element by element from the bottom. A stack cannot be traversed by a `for` loop (`collection loop requires a List, Array, or Map`) or read by index (`indexing requires a List, Array, or Map`), and `Result` elements are rejected, with a caught concrete error needing `error.wrap` before it can be pushed. `print` shows the elements in index order with the top last and string members quoted — `[10, 20]`, `["Ada", "Bo"]`, `[]` — for `Int`, `String`, and `Bool` elements; a stack of any other element type is rejected by `print`. `json.encode` emits an array with the top last, while `json.decode` has no stack target (`json.decode does not support type Stack<Int>`). `stack` is a reserved module name.

Related guides: [lists and arrays](collections.html), [maps](maps.html), and [words and flows](words-and-flows.html).
