---
title: Sets
description: Store unique Int, String, or Bool values in insertion order, test membership, and extract a fresh list.
section: Language
order: 37
---

A `Set<T>` stores each value once and keeps members in insertion order. Elements are limited to `Int`, `String`, or `Bool` — anything else fails at check time (`Set elements must be Int, String, or Bool, found Set<List<Int>>`). There is no set literal: build one from an annotation-driven `set.new()` and `set.add`. An ambiguous empty set needs the expected type (`set.new requires an expected Set type`):

```zhex
let seen: Set<Int> = set.new()
set.add(seen, 3)
set.add(seen, 1)
set.add(seen, 3)
print(set.length(seen))
print(set.contains(seen, 1))
```

The output is `2` and `true`: the second `3` changes nothing, because a member is either present or absent.

## Build and query

`set.add(set, value)` inserts a member and returns the same set; adding an existing member is a no-op that keeps its position. `set.remove(set, value)` removes a member and returns the same set; removing an absent member is a no-op. Removing a member and adding it again puts it at the end. `set.contains(set, value)` answers membership as `Bool`, and `set.length(set)` returns the number of members.

Both mutation words return the set they changed, so a set threads through a flow the way lists and maps do:

```zhex
let seen: Set<Int> = set.new()
let answer = flow seen
    set.add(7)
    set.contains(7)
print(answer)
```

The flow prints `true`: `seen` is passed as the first argument to `set.add`, and the same set goes on to `set.contains`.

## Extract the members

`set.values(set)` returns a fresh `List<T>` of the members in insertion order — the order removals and re-additions produced — so a set's data flows into the `list` composition words. The list is a copy: members added to the set afterwards do not appear in an extracted list. Removing a member leaves its position available until an ordered read compacts the remaining members. Adding members has no fixed limit; an extraction past the 1,000,000-member limit fails `collection-limit` before the list is materialized.

| Operation | Result | Behavior |
| --- | --- | --- |
| `set.new()` | `Set<T>` | Annotation-driven empty set; the expected type must be a `Set`. |
| `set.add(set, value)` | `Set<T>` | Insert the member and return the same set; an existing member is a no-op. |
| `set.remove(set, value)` | `Set<T>` | Remove the member and return the same set; an absent member is a no-op. |
| `set.contains(set, value)` | `Bool` | Whether the member is present. |
| `set.length(set)` | `Int` | Number of members. |
| `set.values(set)` | `List<T>` | Fresh list of the members in insertion order. |

Sets are shared mutable values. Assigning or passing one to another name refers to the same storage, so changes made through any alias are visible through the others.

`set` is a reserved module name, like `check`: a sibling `set.zhex` cannot be imported, because it would shadow every set word at each call site.

`==` and `!=` compare sets by membership regardless of order — `set.add(set.add(set.new, 1), 2) == set.add(set.add(set.new, 2), 1)` is `true` — and `check.equal` makes the same comparison. Set words hold no `Result`, so `try` and `catch` on them are rejected (`try requires a Result, found Set<Int>`). A set cannot be traversed by a `for` loop (`collection loop requires a List, Array, or Map`) or read by index (`indexing requires a List, Array, or Map`); extract `set.values` first. `print` shows the members in insertion order inside set braces, with string members quoted: `{3, 1}`, `{"Ada", "Bo"}`, `{}` for the empty set. `json.encode` emits an array in insertion order, while `json.decode` has no set target (`json.decode does not support type Set<Int>`). Set-to-set operations such as union and intersection do not exist; compose them from `set.add`, `set.remove`, and `set.contains`.

Related guides: [lists and arrays](collections.html), [maps](maps.html), and [words and flows](words-and-flows.html).
