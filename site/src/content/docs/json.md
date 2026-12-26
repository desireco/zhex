---
title: JSON
description: Decode typed JSON with explicit defaults, parse heterogeneous documents into Json trees, and encode supported Zhex values.
section: Standard library
order: 110
---

The `json` operations convert between JSON text and checked Zhex values. Decoding requires a value of the target type to supply defaults for missing record fields:

```zhex
type Settings = record
    retries: Int = 3
    verbose: Bool = false

let settings = json.decode(
    "{\"verbose\":true}",
    Settings(verbose: true)
) try
print settings.retries
print settings.verbose
print(json.encode(settings) try)
```

Output:

```text
3
true
{"retries":3,"verbose":true}
```

`json.decode(text, defaults)` returns `Result<T, Error>`, with `T` inferred from the defaults value. Every missing record field uses its corresponding default, including fields in nested records when a matching default record is present. A supplied field replaces that default; present lists and maps replace their defaults instead of merging. Each decode gets fresh copies of mutable default values, while aliases within one decoded value still refer to the same copied collection.

A record with no defaults value at its place — an item of a list or a map, or the value of an `Option` whose default is `Option.None` — uses the defaults its type declares instead. They are evaluated afresh for each record, exactly as the constructor evaluates them, so two items never share a mutable default. A defaults record at that place still wins: where it exists, its values go on filling the missing fields.

| Operation | Signature | Behavior |
| --- | --- | --- |
| `json.decode(text, defaults)` | `(String, T) -> Result<T, Error>` | Decode JSON using the defaults value to determine `T` and fill missing record fields. |
| `json.parse(text)` | `(String) -> Result<Json, Error>` | Parse any JSON document into a `Json` tree for documents whose shape is not known ahead of time. |
| `json.text(value, name)` and `int`, `bool`, `list`, `object` | `(Json, String) -> Result<T, Error>` | Read one member of an object; see [Read one field](#read-one-field). |
| `json.field(value, name)` | `(Json, String) -> Option<Json>` | The member, if any, whatever its kind. |
| `json.at(doc, path)` | `(Json, List<String>) -> Option<Json>` | The value some fields and list places down; see [Read a path](#read-a-path). |
| `json.encode(value)` | `(T) -> Result<String, Error>` | Encode a supported value or a `Json` tree as compact JSON. |

The decoder checks every supplied value. It rejects unknown fields, duplicate JSON object keys, wrong types, and missing fields with no default; it never substitutes a default for an invalid supplied value. A JSON `null` is valid only for `Option<T>` and produces `Option.None`. An omitted `Option<T>` field uses the default value, so `null` and omission have different meanings. `Option.Some(record)` can provide a default record for a non-null Option value; `Option.None` cannot provide inner defaults. A list or map item's record and the record inside an `Option.None` default use the defaults their types declare; a field whose type declares no default is still required, and a `missing required field` failure names its path.

## Supported values

JSON supports `Int`, `Bool`, `String`, records, `List<T>`, `Map<String, T>`, and `Option<T>`, including nested combinations of those types. Direct `Option<Option<T>>` is rejected because `null` would make the nested representation ambiguous. `json.encode(value)` returns `Result<String, Error>` and writes compact JSON: record fields follow declaration order and map entries follow insertion order. `Option.Some(value)` encodes as its contained value; `Option.None` encodes as `null`.

Integers must use an integer-form JSON number within the signed 128-bit range. Fractions and exponent notation are rejected, even when their mathematical value is an integer; there is no rounding or floating-point conversion.

The current codec does not support `Unit`, `Bytes`, Results, buffers, files, arrays, choices other than `Option`, inline named records (at any nesting depth), or maps with non-string keys. `Bytes` is rejected at check time (`argument-type`); encode it explicitly first (for example base64 or hex). These unsupported types are rejected by the checker before execution.

The native target (`zhex compile --target=native`) carries `json.encode` and `json.decode` with the same rules, results, and errors. JSON nesting is limited to 256 levels, and a decoded list or object is limited to 1,000,000 elements.

## Json trees

Arbitrary documents — mixed-type arrays, dynamic keys — do not fit a declared record. `json.parse(text)` parses them into `Json`, a recursive choice type the host predeclares alongside `Option`; you never write its declaration:

```zhex
type Json = choice
    Null
    Bool(value: Bool)
    Text(value: String)
    Number(literal: String)
    List(values: List<Json>)
    Object(fields: Map<String, Json>)
```

Trees are ordinary data. Construct them from the constructors, store them in record fields and lists, and take them apart with a plain `match` — including recursively, since a `match` arm can call a word:

```zhex
word count-nodes(doc: Json) -> Int
    match doc
        case Json.List(values)
            var total = 1
            for v in values
                total = total + count-nodes(v)
            total
        case Json.Object(fields)
            var total = 1
            for key, value in fields
                total = total + count-nodes(value)
            total
        case _
            1

let doc = json.parse("[1,{\"k\":\"v\"}]") try
print(count-nodes(doc))
```

This prints `3`. Numbers are preserved as literal text — Zhex has no floating-point type — so `json.encode(json.parse(text))` keeps key order and number literals byte-for-byte (`1.50` stays `1.50`) and normalizes whitespace to compact form. Use `text.to-int(literal) try` when a number is wanted as an `Int`. A `Json.Number` built by hand is validated against the JSON number grammar when encoded; an invalid literal fails with `json-type` and a JSON Pointer path. A JSON `null` inside a document becomes `Json.Null`, so looking up a present-but-null key gives `Option.Some(Json.Null)` and a missing key gives `Option.None` — `Option` stays typed absence and is unrelated to `Json.Null`. Printing a `Json` value is rejected with a hint to encode it first.

Recursion stays host-only: user types may not refer to themselves, but a user record may hold a `Json` field because the built-in declaration is never visited for user cycles. JSON depth and word-call depth are both 256, so a recursive word that visits every level of a maximally deep tree sits exactly at the call-depth edge — the deepest chain that still returns is 255 nested containers around a leaf value.

## Read one field

Five words read one member of a `Json` object by name, each `(value: Json, name: String)`: `json.text` returns `Result<String, Error>`, `json.int` `Result<Int, Error>`, `json.bool` `Result<Bool, Error>`, `json.list` `Result<List<Json>, Error>`, and `json.object` `Result<Json, Error>`. `json.field(value, name)` returns `Option<Json>`: `Option.None` when the value is not an object or has no such member, and `Option.Some(Json.Null)` for a present null. The typed words fail `json-field` with the details `field` (the name) and `reason`: `missing`, or `wrong-type` for a member of another kind (a null included) or a value that is not an object; the message names the member and the wanted and found kinds, never the value. `json.int` reads only integer-form numbers the target's `Int` holds, by the typed decoder's rule, and never rounds. `json.list` returns a new list, so appending to it or replacing its elements leaves the tree alone; the elements themselves are the tree's own values, so changing a map or list inside one changes the tree. `json.object` and `json.field` return the member itself, not a copy.

A model's reply is a good case: read the fields you need and give the optional ones a fallback.

```zhex
let reply = json.parse("{\"message\":{\"content\":\"Sorted.\"},\"usage\":{\"tokens\":12},\"stop\":null}") try

let content = flow reply
    json.object "message" try
    json.text "content" try
print(content)
print(json.int(json.object(reply, "usage") try, "tokens") try)
let name = json.text(reply, "name") catch "unnamed"
print(name)
let problem = json.text(reply, "stop") catch trouble
    error.message(trouble)
print(problem)
```

Output:

```text
Sorted.
12
unnamed
JSON field "stop" is null, not a string
```

In a flow step, the `try` after a bare literal argument is the step's own.

## Read a path

`json.at(doc, path: List<String>) -> Option<Json>` follows a path of parts through a tree. In an object, a part is a field name, even when it looks like a number (`"0"` reads the member named `"0"`). In a list, a part is a place from `0`, with negative places counting from the end; `01`, `+1`, ` 1`, and `-0` are not places. An empty path returns the document itself. `Option.None` means no such value, while a present `Json.Null` is a value: `Option.Some(Json.Null)`.

It replaces a chain of `json.object`, `json.list`, and index lookups:

```zhex
let doc = json.parse("{\"data\":{\"items\":[{\"title\":\"first\"},{\"title\":\"second\"}]}}") try
match json.at(doc, ["data", "items", "-1", "title"])
    case Option.Some(title)
        print(json.encode(title) try)
    case Option.None
        print("missing")
```

This prints `"second"`.

Compiled WebAssembly carries these words and their errors; `Int` is 64 bits there.

To decode a whole reply into a record instead, a field may be named by a keyword:

```zhex
type Message = record
    type: String
    content: String

let message = json.decode("{\"type\":\"text\",\"content\":\"hi\"}", Message("", "")) try
print(message.type)
```

## Errors

Both operations return `Result` values with the common `Error` family on failure; handle them with `try` or `catch`. Codes include `json-syntax` for invalid UTF-8, malformed input, or extra top-level values; `json-type` for a value with the wrong JSON type; `json-field` for unknown, duplicate, or missing required fields; `json-range` for integers or list and object sizes outside supported limits; and `json-depth` for nesting beyond the depth limit. Syntax errors come from Zhex's own scan, so their message, offset, and path are the same on every target and Go version.

`error.detail(error, "path")` returns an RFC 6901 JSON Pointer to the offending value, such as `/settings/retries`; `/` and `~` in a key are escaped as `~1` and `~0`. The root path is the empty string. Field errors also provide a `reason` such as `unknown`, `duplicate`, or `missing`; type errors provide `expected` and `actual`, and syntax errors provide an `offset`.

For example, an invalid supplied type reports the path rather than falling back:

```zhex
type Settings = record
    retries: Int = 3
    verbose: Bool = false

let settings = json.decode("{\"retries\":\"many\"}", Settings()) catch problem
    print(error.code(problem))
    print(error.detail(problem, "path"))
    Settings()
print settings.retries
```

This prints `json-type`, `/retries`, then `3`.

Related guides: [records and named types](records.html), [lists and arrays](collections.html), [maps](maps.html), and [results and error handling](results.html).
