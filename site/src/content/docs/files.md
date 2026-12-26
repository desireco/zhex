---
title: Files
description: Read and write UTF-8 text, lossy text, or raw bytes, stream lines or byte chunks with automatic loop cleanup, inspect paths and when they changed, set permission bits, and coordinate processes with advisory locks.
section: Standard library
order: 90
---

File operations read UTF-8 text by default, with raw byte and lossy-text reads beside it. Choose a whole-file operation when the full content is needed, or stream lines or byte chunks when processing data one piece at a time.

## Whole-file reads

| Signature | Result and behavior |
| --- | --- |
| `file.read(String) -> Result<String, Error>` | On success, the file contents as strict UTF-8 text. |
| `file.read-bytes(String, Int = 67_108_864) -> Result<Bytes, Error>` | On success, the file contents as raw `Bytes` with no UTF-8 validation. |
| `file.read-lossy(String) -> Result<String, Error>` | On success, the file contents as text with invalid UTF-8 replaced. |

The operation returns a result. Use postfix `try` to propagate a failure or `catch` to recover from one:

```zhex
let content = file.read("examples/text-stats-sample.txt") try
print(text.word-count(content))
```

Run that program from the repository root so the sample path resolves.

### Reading bytes

`file.read-bytes(path, max-bytes)` reads the whole file as one immutable `Bytes` value. NUL, `0xFF`, and arbitrary binary bytes come back unchanged — no UTF-8 validation ever runs, so `file-utf8` cannot come from it. An empty file yields empty `Bytes` (the `bytes.empty()` value), and multi-megabyte files succeed because `Bytes` sits under the 64 MiB cap, not the 1,000,000-element `List` cap.

The read is bounded before it starts: `max-bytes` is a built-in trailing constant default of `67_108_864` (64 MiB, the `Bytes` cap), and the engine reads through a limited reader of `max-bytes + 1` bytes — never a `stat` size hint, so pipes and FIFOs that report a zero size stay bounded. A file larger than the bound fails `file-read` with `reason` `too-large` and returns nothing partial; a `max-bytes` outside `0..67_108_864` fails `file-read` with `reason` `invalid-argument` before the path is opened. Partials keep the default deferred, exactly like `file.write`'s `append`: `let slurp = file.read-bytes _` reads with the 64 MiB bound, and `let head = file.read-bytes _, 4096` fixes a smaller one.

```zhex
let raw = file.read-bytes("archive.bin") catch problem
    print("Read failed: " + error.code(problem))

let b = raw catch bytes.empty()
print(bytes.length(b))
```

A missing path fails `file-open` with `reason` `not-found`; a directory opens and fails the read with `file-read` `reason` `read-failed`. The interpreter and native target carry the word; compiled WebAssembly (browser and WASI) and the browser engine fence it with `not-available-in-build`. See [Bytes](bytes.html).

### Lossy UTF-8 text

`file.read-lossy(path)` reads the whole file as text and never fails on encoding: each invalid UTF-8 sequence is replaced with U+FFFD under the pinned maximal-subpart rule shared with `bytes.to-utf8-lossy` — `FF FE` yields two replacements, `a` followed by a truncated two-byte sequence yields `a` plus one, overlong, surrogate, and above-U+10FFFF sequences yield one per byte, and a lone continuation byte yields one. Valid UTF-8 is byte-for-byte identical to `file.read`, so the two words differ only on files that are not text. I/O failures mirror `file.read` (`file-open` naming the path and reason); `file-utf8` never comes from it, while the same file through `file.read` still fails `file-utf8`.

There is no bound parameter — the whole file is held in memory — so for very large files prefer `file.read-bytes` or the chunked reader below. The interpreter and native target carry the word; compiled WebAssembly and the browser engine fence it.

```zhex
let merged = file.read-lossy("build.log") try
print(text.line-count(merged))
```

## Streaming reads

| Signature | Behavior |
| --- | --- |
| `file.open(String) -> Result<File, Error>` | On success, open the file in line mode. |
| `file.read-line(file: File) -> Result<Option<String>, Error>` | On success, the next line as `Option.Some`, or `Option.None` at end of file. |
| `file.open-bytes(String) -> Result<File, Error>` | On success, open the file in byte mode. |
| `file.read-chunk(file: File, max-bytes: Int = 65_536) -> Result<Option<Bytes>, Error>` | On success, the next available chunk as `Option.Some`, or `Option.None` at end of file. |
| `file.close(File) -> Unit` | Close the file, in either mode. Calling it more than once is safe. |

These signatures show built-in return values. User words can omit a return annotation when the body determines one concrete success type; when a `try` can escape, the checker infers the word's effective `Result<T, E>` signature. Explicit return and Result signatures remain supported; see [results and error handling](results.html).

An open `File` is a resource: it cannot be printed or compared. Close a file after you finish reading. Reading from a closed file fails.

For a line-at-a-time loop, use `for line in file.stream(path)`. The loop streams chomped lines and always closes the file when it ends, including when its body fails:

```zhex
for line in file.stream("examples/text-stats-sample.txt")
    print(text.upper(line))
```

The `file.stream` form is available only as the source of a `for` loop.

### Chunked byte reads

`file.read-line(file)` returns each line, chomped, as `Option.Some` and answers end of file with `Option.None`; an empty line is `Option.Some("")`, and once `None` is returned every later call on that handle returns it too. Before 0.1 this is a breaking change: the old word returned `Result<String, Error>` and failed at end of file with `reason` `end-of-file`.

```zhex
# old
let line = file.read-line(handle) catch problem
    "" # end of file, or any other failure

# new
match file.read-line(handle) try
    case Option.None
        print("end")
    case Option.Some(line)
        print(line)
```

One `File` handle carries a mode: `file.open` (and `file.stream`) open line mode, `file.open-bytes` opens byte mode, and one handle never mixes the two — `file.read-line` on a byte-mode handle fails `file-read` with `reason` `wrong-mode`, as does `file.read-chunk` on a line-mode handle; a closed handle fails with `reason` `closed`, which wins when both apply. `file.close` works on either mode and stays safe to call twice.

`file.read-chunk(file, max-bytes)` returns the next available chunk as `Option.Some(Bytes)` — between 1 and `max-bytes` bytes, and it may be shorter than the bound, since one read returns whatever is available — or a sticky `Option.None` at end of file: once `None` is returned, every later call returns `None` without reading, even if the file grows. The default `max-bytes` is `65_536` (a built-in trailing constant default), and the valid range is `1..16_777_216`; outside it the call fails `file-read` with `reason` `invalid-argument`. Loop until `None` and process chunks incrementally, or accumulate them in a [`Buffer`](buffers.html) with `buffer.append-bytes` and snapshot once with `buffer.to-bytes` — bounded working memory for files of any size:

```zhex
let handle = file.open-bytes("photo.jpg") try
defer file.close(handle)

let acc = buffer.new()
let more = true
while more
    let c = file.read-chunk(handle) try
    match c
        case Option.None
            more = false
        case Option.Some(b)
            buffer.append-bytes(acc, b)
print(buffer.byte-length(acc))
```

A missing path fails `file-open`; a read failure after the open fails `file-read` with `reason` `read-failed`. The interpreter and native target carry both words; compiled WebAssembly and the browser engine fence them with `not-available-in-build`.

## Writing a file

| Signature | Result and behavior |
| --- | --- |
| `file.write(String, String, Bool = false) -> Result<Unit, Error>` | On success, `Unit`: the contents are written to the path. The optional third argument appends instead of truncating. |
| `file.write-bytes(bytes: Bytes, path: String, append: Bool = false) -> Result<Unit, Error>` | On success, `Unit`: the `Bytes` value is written to the path. The optional third argument appends instead of truncating. |

`file.write(contents, path, append)` takes the contents first, then the path. Omitting `append` (or passing `false`) creates the file or truncates an existing one; `append = true` appends and creates the file if it is missing. The trailing `append` argument is a built-in constant default: calls may omit it, and a partial such as `file.write(_, "out.txt")` keeps it deferred, like a user-word default.

No parent directory is created, and the write is not atomic — a failure can leave a partial or truncated file. The open, write, and close happen inside the operation, so no writable file resource escapes. A created file uses mode 0644 subject to the process umask, and the write follows symlinks.

`file.write-bytes(bytes, path, append)` is the binary counterpart: an immutable `Bytes` value first, then the path, as in `file.write`. This order is a breaking change: the old `file.write-bytes(path, data)` is now a type error that names the new order. `append` means what it does on `file.write`, including the deferred default in a partial, and the word shares `file.write`'s parent-directory, mode, and phase rules. `Bytes` already guarantees the 0..255 domain, so there is no per-call range check; construct values with `bytes.from-list(...) try` or `bytes.from-utf8(...)`, where invalid input fails before the write. Bytes no UTF-8 text write can produce (a lone `0xFF`, a NUL) land on disk unchanged, and [the byte reads above](#reading-bytes) bring them back. This is how binary formats start (a ZIP's `mimetype` entry, a fixed-width header), because `file.write` encodes its text as UTF-8 and a code point at or above U+0080 never lands as one byte. The interpreter, native target, and WebAssembly targets carry `file.write-bytes`; the browser engine fences it with the other file words. See [Bytes](bytes.html).

```zhex
let saved = file.write-bytes(bytes.from-utf8("application/epub+zip"), "/tmp/mimetype") catch problem
    print("Byte save failed: " + error.code(problem))
```

```zhex
let saved = file.write(report, "/") catch problem
    print("Save failed: " + error.code(problem))
```

### Copying in pieces

One `Bytes` value stops at 64 MiB, but a file need not: read it a chunk at a time and append each chunk. The first write creates or empties the target, `defer` closes the source however the word exits, and the target must be a different file from the source.

```zhex
word copy(source: String, target: String)
    let input = file.open-bytes(source) try
    defer file.close(input)
    file.write-bytes(bytes.empty(), target) try
    var more = true
    while more
        match file.read-chunk(input) try
            case Option.Some(chunk)
                file.write-bytes(chunk, target, append: true) try
            case Option.None
                more = false
```

Each write opens and closes the target, and a failure part way leaves a partial copy. `file.read-chunk` runs on the interpreter and the native target.

## Inspecting paths

| Signature | Result and behavior |
| --- | --- |
| `file.list(String) -> Result<List<String>, Error>` | On success, the folder's entry names. |
| `file.exists(String) -> Bool` | `true` when the path exists; `false` when it does not. |
| `file.size(String) -> Result<Int, Error>` | On success, the size in bytes. |
| `file.modified(String) -> Result<Instant, Error>` | On success, the time the path was last changed. |
| `file.free-space(String) -> Result<Int, Error>` | On success, the bytes available on the volume containing the path. |

`file.list(folder)` lists one level: bare entry names, not paths, in sorted order, dot entries included — filtering them is `list.filter` work — as a fresh list. A folder with more than one million entries fails `collection-limit` inside the result before the list is built.

`file.exists(path)` is a plain `Bool`. A missing path is the answer `false`, not a failure; any other stat failure (a parent without permission, an invalid path) is a runtime diagnostic. Applying `try` or `catch` to the call selects the checked `Result<Bool, Error>` form. The checked form exists only on the direct call: a deferred partial such as `let f = file.exists _` locks the plain form, and `f(path) try` is rejected.

`file.size(path)` returns a regular file's size in bytes; a directory reports `0`, and nothing is summed recursively. `file.modified(path)` returns the path's last-change time as an `Instant`, at the filesystem's timestamp precision. It follows symbolic links and fails `file-modified` when the path is missing or a link points nowhere, with the same `not-found`/`permission-denied`/`other` reason taxonomy as `file.size`; unlike `file.size`, a directory reports its own last-change time rather than `0`. The interpreter and native target carry it; compiled WebAssembly (browser and WASI) and the browser engine fence it with `not-available-in-build`. `file.free-space(path)` accepts any existing path, file or folder, and reports the bytes available to the process on the volume containing it; it works on Unix and Windows, and other platforms fail `file-free-space` inside the result.

Inspection asks what a path is without opening it, so a file or folder whose permissions forbid reading still answers `file.exists`, `file.size`, and `file.modified`, and symbolic links are followed. A word that reads a file or lists a folder still opens the path, and a folder one may not enter fails with the operating system's reason.

```zhex
let names = file.list("examples") try
print(names)
```

A listing that cannot be read fails `file-list`; a stat failure behind `file.exists` fails `file-exists`; size, modification-time, and free-space failures use `file-size`, `file-modified`, and `file-free-space`. Each names the path and the operating system's reason.

## Composing and decomposing paths

| Signature | Result and behavior |
| --- | --- |
| `file.join(String, String) -> String` | The two paths joined with the native separator and cleaned. |
| `file.base(String) -> String` | The final path element. |
| `file.extension(String) -> String` | The final element's final-dot suffix, dot included. |
| `file.directory-of(String) -> String` | The path without its final element. |

These four words are pure lexical operations: no file is read, written, or checked, and every one returns a plain `String` — never a `Result` — so no `try` or `catch` applies. Separators follow the host platform.

`file.join(base, child)` concatenates and cleans: `file.join("a/b", "../c")` is `"a/c"`, and an empty side collapses to the other. An absolute child replaces the base — `file.join("a/b", "/c")` is `"/c"` — so an untrusted absolute component never nests under the base.

`file.base(path)` returns the final element with trailing separators removed; the root is its own base (`"/"`), and the empty path yields `"."`. `file.extension(path)` returns the suffix from the final element's final dot, including the dot: `".gz"` for `report.tar.gz`, `".bashrc"` for the dotfile `.bashrc`, and empty when there is none. `file.directory-of(path)` drops the final element; a path ending in a separator has no final element to drop (`"/a/b/"` yields `"/a/b"`), the root is its own directory, and a path with nothing to drop yields `"."`.

`..` passes through or cleans lexically — `file.join` resolves it during the clean, while `file.base` and `file.directory-of` treat it as an ordinary element. None of this is a containment guarantee.

```zhex
let invoice = file.join("/tmp/zhex-out", "june/invoices.csv")
print(file.directory-of(invoice))
print(file.base(invoice))
print(file.extension(invoice))
```

See the [paths example](../examples/paths.html), which composes report paths and decomposes them again without touching the disk.

## Creating, removing, and moving

| Signature | Result and behavior |
| --- | --- |
| `file.make-folder(String, Bool = false) -> Result<Unit, Error>` | On success, `Unit`: the folder exists. The optional second argument creates missing ancestors. |
| `file.make-temp-folder(String = "zhex-") -> Result<String, Error>` | On success, the whole path of a new, empty folder only this user can read in the system's temporary folder. |
| `file.delete(String) -> Result<Unit, Error>` | On success, `Unit`: a file or an empty folder was removed. |
| `file.delete-tree(String) -> Result<Unit, Error>` | On success, `Unit`: a file, or a folder with everything in it, was removed, or there was nothing at the path. |
| `file.move(String, String, Bool = false) -> Result<Unit, Error>` | On success, `Unit`: the source was renamed to the target, file or folder. The optional third argument replaces an existing target file. |

`file.make-folder(path, parents)` creates one level and fails on an existing target; `parents = true` creates every missing ancestor and tolerates a folder that already exists. The trailing mode arguments are built-in constant defaults, like `file.write`'s `append`: calls may omit them, and partials keep them deferred.

`file.make-temp-folder(prefix = "zhex-")` creates a new, empty folder in the system's temporary folder whose name starts with `prefix` and returns its whole path. Only this user can read it (mode `0o700`). A `prefix` containing `/` is refused with `file-make-folder` `reason` `invalid-argument` before anything is created; the name after it is not guessed. The program deletes the folder itself, idiomatically with `defer file.delete-tree(folder) catch problem`. The interpreter and native target carry the word; compiled WebAssembly and the browser engine fence it with `not-available-in-build`.

```zhex
word scratch() -> Unit
    let folder = file.make-temp-folder("job-") catch problem
        console.fail(error.message(problem))
    defer file.delete-tree(folder) catch problem
        console.err(error.message(problem))
    file.write("work", file.join(folder, "data.txt")) try

scratch() try
```

`file.delete(path)` removes a file or an empty folder. It fails on a missing path and on a folder that holds entries, so use it when you expect one thing to go. `file.delete-tree(path)` removes a folder with everything in it; use it only when the whole tree should go.

`file.delete-tree` also accepts a plain file, and a missing path is nothing to remove: it succeeds. It never follows a symbolic link. Given a link to a folder, however it is spelled, it removes the link and leaves the folder and its contents alone, and a link found inside the tree is treated the same way. Removal is best-effort, so part of the tree may already be gone when the first failure is reported, and earlier effects stand. The top of the filesystem is never a deletion target: both words refuse it with `permission-denied` before anything is removed.

A path whose last part is `.` or `..` names the folder before it, so `file.delete-tree` refuses it before anything is removed, trailing slashes included (`a/../` too) — a program that means that folder names it itself. A plain file named with a trailing slash (`ok.txt/`) is not a directory and is refused, as `file.delete` refuses it, while a folder named that way (`a/`) is deleted as before.

`file.move(source, target, overwrite)` is rename-based, so it moves folders as well as files. With `overwrite` omitted or `false` it fails when the target exists; with `overwrite = true` it replaces an existing file only — an existing folder target fails under both values, and a cross-device move fails with the platform's error rather than copying. The check of the target and the rename have an unavoidable check-then-act window: a target that appears in between is left to the rename itself.

```zhex
file.make-folder("out/reports", parents: true) try
file.move("draft.txt", "out/reports/report.txt") try
```

Failures use `file-make-folder`, `file-mode`, `file-delete` (both delete words), `file-move`, and `file-sync`, naming the path or paths and the operating system's reason. Failures leave earlier effects in place — no transaction promise.

See the [file-work example](../examples/file-work.html), which builds a work folder, inspects it, and removes the whole tree.

## Syncing

| Signature | Result and behavior |
| --- | --- |
| `file.sync(String) -> Result<Unit, Error>` | On success, `Unit`: the path's bytes (or directory entries) reached durable storage. |

`file.sync(path)` flushes a written file's bytes — or a folder's directory entries — to durable storage, so committed state survives both process crashes and power loss. A write plus an atomic rename survives a process crash, but without a sync the kernel can hold dirty pages for tens of seconds and lose the commit on power loss. On Unix the file or directory is opened and synced; on Windows a regular file syncs and a directory sync is a documented no-op returning `Ok(Unit)`, so the same commit sequence works identically on every platform:

```zhex
file.write(text, path + ".tmp") try
file.sync(path + ".tmp") try
file.move(path + ".tmp", path, overwrite: true) try
file.sync(file.directory-of(path)) try
```

A missing path fails `file-sync` with `reason` `not-found`; other failures carry `permission-denied` or `other`. Compiled WebAssembly fences the word with `not-available-in-build`.

## Permissions and private files

| Signature | Result and behavior |
| --- | --- |
| `file.set-mode(String, Int) -> Result<Unit, Error>` | On success, `Unit`: the path carries exactly the given permission bits. |
| `file.write-private(String, String) -> Result<Unit, Error>` | On success, `Unit`: the file holds the contents at mode `0o600`. |
| `file.make-folder-private(String, Bool = false) -> Result<Unit, Error>` | On success, `Unit`: the folder exists at mode `0o700`. |

`file.set-mode(path, mode)` applies exact permission bits with `chmod` — umask-independent, on files and folders alike. The mode is a plain `Int`, so the `0o600`/`0o700` octal literals read naturally:

```zhex
file.set-mode("secrets/token", 0o600) try
file.set-mode("secrets", 0o700) try
```

The mode is validated `0..0o777` before the operating system is asked: an out-of-range value (including setuid/setgid/sticky bits) fails `file-mode` with `reason` `invalid-argument` and touches nothing; other failures carry `not-found`, `permission-denied`, or `other`. On Windows the bits map only onto the read-only attribute — real privacy there needs profile/ACL tooling.

`file.write-private(contents, path)` writes create-or-truncate contents-first like `file.write`, but the file is opened at `0o600` and chmodded `0o600` immediately, so it never exists with group or other bits — there is no `0o644` window, whatever the process umask is. It shares `file.write`'s phase taxonomy (`file-write` with the `open`/`write`/`close` phase) and follows symlinks like `file.write`. It is never atomic: compose a temporary file with `file.move(temp, target, overwrite: true)` for atomic replacement, and `file.sync` the temp before the move for durability.

`file.make-folder-private(path, parents)` creates a folder race-free at `0o700`: every level the call creates is made at `0o700` and immediately chmodded `0o700`, so no `0o755` window ever exists. With `parents = true` missing ancestors are created at `0o700` while pre-existing ancestors are left untouched, and the leaf always ends `0o700` — an existing leaf folder is tightened, an existing leaf file (or an existing leaf with `parents = false`) fails `file-mode` with `reason` `other`. `file.make-folder` is unchanged and keeps its own `file-make-folder` code.

All three words are interpreter- and native-only; compiled WebAssembly and the browser engine fence them with `not-available-in-build`.

## Advisory locking

| Signature | Result and behavior |
| --- | --- |
| `file.lock(path: String, shared: Bool = false, wait: Bool = false) -> Result<Lock, Error>` | On success, a held advisory lock. `shared` selects a shared lock (default exclusive); `wait` waits for release instead of failing on contention. |
| `file.unlock(Lock) -> Unit` | Release the lock. Calling it more than once is safe. |

`file.lock(path)` takes an advisory lock over a lock file created if missing at `0o600` (pre-existing lock files keep their mode). Locks are advisory and per open file description: locking the same path twice from one process contends exactly like two processes. Non-blocking contention fails `file-lock` with `reason` `busy`:

```zhex
let l = file.lock("session.lock") catch e
    print("another session is active: " + error.detail(e, "reason"))
    ""
if l != ""
    file.unlock(l)
```

`wait = true` retries a non-blocking attempt every 25 ms and is interruptible like the other blocking words: a pending cancellation fails it with `cancelled`, operation `file.lock`, message `file.lock was cancelled`. Symlinks are refused: the path is never followed through a symlink (`reason` `other`).

The held `Lock` is a resource like `File` and `Buffer`: it cannot be printed or compared. `file.unlock(lock)` releases it idempotently and returns plain `Unit`, so it composes with `defer`:

```zhex
word rotate(path: String) -> Result<Unit, Error>
    let l = file.lock(path, false, wait: true) try
    defer file.unlock(l)
    ok()
```

Lock files remain on disk after unlock — advisory locks do not unlink files — and the operating system releases the lock when the process exits. Unix locks through `flock`, Windows through `LockFileEx` (the symlink pre-check is best-effort there). The interpreter and native target carry both words; compiled WebAssembly and the browser engine fence them with `not-available-in-build`.

See the [cleanup example](../examples/cleanup.html), which reads a job list under a lock and lets `defer` release both.

## Lines and failures

Line reading removes one trailing line feed (`LF`) and removes an immediately preceding carriage return (`CR`) with it. A bare final `CR` without `LF` is retained. A final nonempty line without a newline is still read. An empty file produces no lines in a loop.

Opening or reading can fail, and invalid UTF-8 is rejected by the strict text reads. Whole-file open failures use `file-open`; read failures use `file-read`, whose `reason` detail (read it with `error.detail`) names the case (end of file is not one of them: `file.read-line` and `file.read-chunk` report it as `Option.None`): `closed`, `wrong-mode` (the wrong read word for the handle's mode, with `closed` winning when both apply), `invalid-argument` (a `max-bytes` outside its range, checked before the path or handle is touched), `too-large` (`file.read-bytes` over its bound), and `read-failed` (the operating system's read failed after the open, as for a directory). Invalid text uses `file-utf8`, raised only by the strict reads (`file.read`, `file.read-line`, `file.stream`) — `file.read-lossy` replaces instead and `file.read-bytes` skips validation. A write that cannot open, write, or close the path fails `file-write`, naming the path, the failing phase, and the operating system's reason; a failed write may leave a partial or truncated file, and a missing parent directory is never created. `file.write-bytes` fails `file-write` the same way, and a malformed byte value fails earlier in `bytes.from-list` (`bytes-range`) or `bytes.from-utf8` (`bytes-limit`) before the file is touched. Add `try` to propagate a failure or `catch` to handle it locally. See [results and error handling](results.html).

The four byte and lossy reads (`file.read-bytes`, `file.read-lossy`, `file.open-bytes`, `file.read-chunk`) run on the interpreter and native target and are fenced with `not-available-in-build` on compiled WebAssembly and the browser engine; local file reads are not interruptible in v1, so no `cancelled` failure comes from them.

See the [text-stats example](../examples/text-stats.html), which counts a whole file or streams its lines depending on the supplied arguments.
