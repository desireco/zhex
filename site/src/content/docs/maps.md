---
title: Maps
description: Store values by typed keys, look them up with Option, and traverse entries in insertion order.
section: Language
order: 36
---

A `Map<K, V>` stores one value for each key and grows as entries are added; there is no fixed entry-count limit. A nonempty map literal infers its key and value types; entries must use one exact key type and one exact value type:

```zhex
let scores = {"Ada": 10, "Grace": 9}
scores["Ada"] = 11
print(map.length(scores))
```

Keys in map literals are constant `String`, `Int`, or `Bool` values; key variables are not allowed in the literal. Negative integer keys are valid. Duplicate keys with the same type and value are rejected, including semantically equal spellings such as `0` and `-0`. Map literal values evaluate once, from left to right. An empty map needs an expected type:

```zhex
let empty: Map<String, Int> = {}
```

## Look up and update

Using `scores` from the first example, lookup returns the built-in `Option<V>`: a present key gives `Option.Some(value)` and a missing key gives `Option.None`. Match both outcomes, or compare with `==` when the question is only whether the key holds a known value (`scores["Ada"] == Option.Some(11)`; see [comparing options](choices.html)). `Option.Some(value)` infers its type from the payload; a standalone `Option.None` needs an expected `Option<T>` type. `Option` is reserved for built-in lookup values.

```zhex
match scores["Ada"]
    case Option.Some(score)
        print(score)
    case Option.None
        print("No score")
```

For a fallback alone, `scores["Ada"] catch 0` is enough: see [recover with catch](results.html#recover-with-catch).

Bracket assignment sets a value and returns `Unit`; it does not produce a `Result`. It takes the same right side as an assignment to a name — `catch`, `if`, `match`, a `flow` block, a one-line `|>` flow, and `collect` — with the map and the key worked out before the value, and nothing stored when the right side fails or leaves the word. `map.remove(map, key)` removes a key and returns the same map; removing an absent key does nothing. Compiled WebAssembly keeps the remaining entries in order while shifting its arrays in place and repairing hash-chain indexes. `map.contains(map, key)` returns `Bool`, `map.length(map)` returns the number of entries, and `map.get(map, key, fallback)` returns the value under `key` or `fallback` when the key is absent without changing the map. The fallback is always evaluated, has the map's value type, and an empty list literal takes its element type from the map.

`map.put(map, key, value)` inserts or replaces an entry and returns the same map. `map.merge(target, source)` merges the entries of `source` into `target`, changing `target` and returning it. Both preserve insertion order: replacing an existing key keeps its position, and new keys append in source order. Removing a key and inserting it again puts it at the end. `map.merge` applies its changes atomically; using the same map as source and target is a no-op unless that map is being traversed.

`map.keys(map)` and `map.values(map)` extract a fresh list of the keys or the values in insertion order — the same order iteration visits — so a map's data flows into the `list` composition words. Removal preserves the order of surviving entries; the implementation defers closing removed slots until an ordered read. Past the 1,000,000-element limit they fail `collection-limit` before the list is materialized.

| Operation | Result | Behavior |
| --- | --- | --- |
| `map.length(map)` | `Int` | Number of entries. |
| `map.contains(map, key)` | `Bool` | Whether the key is present. |
| `map.get(map, key, fallback)` | `V` | The value under `key`, or `fallback` when absent; the map is unchanged and `fallback` is always evaluated. |
| `map[key]` | `Option<V>` | Value wrapped in `Option.Some`, or `Option.None` when absent. |
| `map[key] = value` | `Unit` | Insert or replace a value. |
| `map.remove(map, key)` | `Map<K, V>` | Remove the key and return the same map; absent keys are a no-op. |
| `map.put(map, key, value)` | `Map<K, V>` | Insert or replace and return the same map. |
| `map.merge(target, source)` | `Map<K, V>` | Merge the source's entries into the target atomically and return the target. |
| `map.keys(map)` | `List<K>` | Fresh list of the keys in insertion order. |
| `map.values(map)` | `List<V>` | Fresh list of the values in insertion order. |

`map.get` replaces a `match` on `map[key]` when the question is only the value or a default:

```zhex
print(map.get(scores, "Ada", 0))
print(map.get(scores, "Zoe", 0))
```

This prints `11` and `0`. It is a read, not a mutation, and the fallback expression runs even when the key is present.

Maps cannot be printed directly. `==` and `!=` compare two maps by the same keys and values whatever their order, and compare values structurally — the same comparison `check.equal` makes. A value that cannot be compared — a word, an open file, a process, a lock, a net handle, a `Buffer`, or an `Error` — fails `compare-type` before the program runs, with a hint naming the part and its type. Their values cannot contain `Result`; a caught error is an ordinary `Error` value and stores as an `Error` value directly. See [results and error handling](results.html) for the error rule.

```zhex
let a = {"Ada": 11, "Bob": 9}
let b = {"Bob": 9, "Ada": 11}
let c = {"Ada": 11, "Bob": 8}
print(a == b)
print(a == c)
```

This prints `true` and `false`.

## Compose map operations in a flow

Using `scores` from the first example, a flow step can be a call with extra arguments. The preceding value supplies the call's first argument, and the listed arguments follow it once in left-to-right order:

```zhex
flow scores
    map.put("Nancy", 23)
    map.length
    print
```

Here `scores` is passed as the first argument to `map.put`; the step inserts `"Nancy"` and `23`, then passes the same map to `map.length`.

The next example merges a literal map into `scores` with `map.merge`:

```zhex
flow scores
    map.merge({"Lin": 12})
    map.length
    print
```

The flowing map is the target, the first argument, and the step's argument is the source. A key the target already has keeps its place and takes the source's value; new keys are added at the end in the source's order; the source is unchanged. The flow receives the target map back from `map.merge` and prints its new length.

## Iterate in insertion order

Using `scores` from the first example, `for value in map` visits values and `for key, value in map` visits both parts of each entry, with keys and values bound immutably for that iteration:

```zhex
for name, score in scores
    print(name + ": " + int.to-string(score))
```

Maps are shared mutable values. Assigning or passing one to another name refers to the same storage. Traversal uses insertion order, so the first inserted key is visited first and replacements keep their position. Mutating the same map through any alias while it is being traversed raises the `collection-iterating` runtime programmer diagnostic before the write, including an otherwise no-op removal. This is not a `Result` and cannot be handled with `catch`. Mutating a separate map is allowed. Map iteration does not impose a fixed element limit.

Related guides: [choices and matching](choices.html) for handling `Option`, [lists and arrays](collections.html), and [words and flows](words-and-flows.html).
