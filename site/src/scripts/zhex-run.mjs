// Browser host shim for compiled Zhex modules: a faithful port of
// internal/wasm/testdata/run.mjs (the normative harness runner), parameterized
// instead of CLI-driven — stdin/env/FS seed arrive as options and results come
// back as values. No DOM, no fetch, no node:* imports: importable from Node 22
// and the Astro page bundle alike; `Buffer` uses are replaced with
// TextEncoder/TextDecoder byte ops (compareBytes keeps Buffer.compare's
// byte order). #106 step 2.
//
// Normative for the import and trap contract in internal/wasm/DESIGN.md
// (§4 imports, §6 runtime diagnostics), the milestone-2 fail-code extension
// (DESIGN-M2 §2c), and the milestone-3 host surface (DESIGN-M3 §1a imports,
// §2 virtual FS, §4 stdin): 15 env.* imports, an in-memory file tree seeded
// from the `fs` option, a stdin byte source from the `stdin` option, an env
// table from the `env` option, and the [u32 len][bytes] scratch protocol at
// memory offset 0 with host-side memory growth. Only linear memory crosses
// the boundary.
//
// env.print sends raw UTF-8 stdout bytes (no newline added — the prelude's
// print helper appends "\n" itself; DESIGN-M3 Surprises 2).
//
// Each runZhex call compiles the bytes to a fresh WebAssembly.Module and
// instantiates a fresh Instance: per-run memory, FS, and handles — no state
// between runs. On a trap, `error` carries the exact `runtime error: …` line
// run.mjs writes to stderr, without the trailing newline (run.mjs's exit
// status 1 becomes error !== null).

const failMessages = {
  1: "integer overflow",
  2: "word call depth limit of 256 exceeded",
  3: "list index is out of range",
  4: "array coordinate is out of range",
  5: "array rank must be between 1 and 32",
  6: "array extents cannot be negative",
  7: "array index has the wrong rank",
  8: "list exceeds element limit",
  9: "array exceeds element limit",
  10: "collection is being iterated",
  11: "unhandled failure",
  13: "text.replace old text is empty",
  14: "text.split exceeds element limit",
  19: "division or remainder by zero",
  22: "byte index is out of range",
  23: "bytes.to-list exceeds element limit",
  24: "bytes exceeds 64 MiB limit",
  25: "duration is outside the supported range",
  26: "buffer content is not valid UTF-8",
  29: "int.mod-floor modulus is zero",
  30: "text.replace-once old text is empty",
  31: "text.between from text is empty",
  32: "text.between to text is empty",
  33: "text.lines exceeds element limit",
};

// Dynamic-message codes stage their message as UTF-8 at memory offset 0;
// $zhex_fail_msg records the byte length for zhex_msg_len() (DESIGN-M2 §2c;
// codes 16-18 join in M3 — top-level unhandled Result, file.stream loop
// failures, plain file.exists stat failure; 27 is the Buffer cap).
const stagedFailCodes = new Set([12, 15, 16, 17, 18, 27, 28]);

// WASI preview 1 errno numbering (DESIGN-M3 §1a); the prelude owns the
// errno-to-text table, the host only returns numbers.
const ERRNO = {
  SUCCESS: 0,
  BADF: 8,
  EACCES: 2,
  EPERM: 63,
  EEXIST: 20,
  EINVAL: 28,
  EISDIR: 31,
  ENOENT: 44,
  ENOTDIR: 54,
  ENOTEMPTY: 55,
  EBUSY: 10,
};

const decoder = new TextDecoder();
const encoder = new TextEncoder();

const encodeText = (text) => encoder.encode(text);
const byteLength = (text) => encodeText(text).length;

// Buffer.compare semantics: lexicographic over UTF-8 bytes, a shorter prefix
// sorts first.
function compareBytes(a, b) {
  const shared = Math.min(a.length, b.length);
  for (let i = 0; i < shared; i++) {
    if (a[i] !== b[i]) return a[i] - b[i];
  }
  return a.length - b.length;
}

function concat(chunks) {
  const out = new Uint8Array(chunks.reduce((sum, chunk) => sum + chunk.length, 0));
  let at = 0;
  for (const chunk of chunks) {
    out.set(chunk, at);
    at += chunk.length;
  }
  return out;
}

// FS seed shape (replaces run.mjs's --root readdir walk): a plain object
// keyed by name — string or Uint8Array values are files, nested plain objects
// are directories. Seeded file data is copied so no run can mutate the
// caller's seed.
function seedNode(value) {
  if (typeof value === "string") return { kind: "file", data: encodeText(value) };
  if (value instanceof Uint8Array) return { kind: "file", data: Uint8Array.from(value) };
  if (value !== null && typeof value === "object" && !Array.isArray(value)) {
    const entries = new Map();
    for (const [name, child] of Object.entries(value)) entries.set(name, seedNode(child));
    return { kind: "dir", entries };
  }
  throw new TypeError("fs seed values must be strings, Uint8Arrays, or plain objects (directories)");
}

// Runs one compiled program to completion. wasmBytes: Uint8Array (or
// ArrayBuffer) of a `zhex compile` browser-skin module. Options:
//   stdin: string | Uint8Array — bytes the module's read-line pulls (default empty)
//   env:   Record<string, string> | Map<string, string> — env.get/environ table
//   fs:    plain object — virtual FS seed (default empty; see seedNode)
// Returns { stdout: Uint8Array, error: string | null }.
export function runZhex(wasmBytes, { stdin = "", env = {}, fs = {} } = {}) {
  const stdinBytes = typeof stdin === "string" ? encodeText(stdin) : stdin;
  let stdinOffset = 0;
  const envTable = env instanceof Map ? env : new Map(Object.entries(env));

  // The virtual FS: { kind: "dir", entries: Map<string, node> } or
  // { kind: "file", data: Uint8Array }. Paths resolve against the root with
  // "/" separators, "." and ".." as on a real file system (DESIGN-M3 §2); no
  // permissions are modeled.
  const fsRoot = { kind: "dir", entries: new Map() };
  for (const [name, child] of Object.entries(fs)) fsRoot.entries.set(name, seedNode(child));

  const chunks = [];
  const handles = [];
  let handleSeq = 0;
  let memory = null;

  const mem = () => new Uint8Array(memory.buffer);
  const view = () => new DataView(memory.buffer);

  const readBytes = (ptr, len) => mem().subarray(ptr, ptr + len);
  const readText = (ptr, len) => decoder.decode(readBytes(ptr, len));

  // scratch writes host-to-module data at memory offset 0 as [u32 byte
  // length][bytes], growing memory first (DESIGN-M3 §1a scratch protocol); the
  // module consumes it synchronously, so the slot is reusable per call.
  function scratch(data) {
    const need = 4 + data.length;
    const pages = Math.ceil(need / 65536);
    if (memory.buffer.byteLength < need) memory.grow(pages);
    view().setUint32(0, data.length, true);
    mem().set(data, 4);
  }

  const scratchBytes = (data) => scratch(typeof data === "string" ? encodeText(data) : data);

  // Path parsing: split on "/" and find the last segment that is not empty,
  // which may be ".", "..", or a plain name. A trailing slash requires the
  // path to name a folder.
  function parsePath(path) {
    const parts = path.split("/");
    let lastAt = -1;
    for (let i = parts.length - 1; i >= 0; i--) {
      if (parts[i] !== "") {
        lastAt = i;
        break;
      }
    }
    return {
      parts,
      lastAt,
      lastPart: lastAt < 0 ? "" : parts[lastAt],
      trailingSlash: path.endsWith("/"),
    };
  }

  // Path resolution: split on "/", drop empty segments, check "." against the
  // current node (it must be a folder), and pop one level per "..", stopping
  // at the root of the tree the way a real file system's top does. A walk
  // through a missing segment misses (ENOENT), a walk through a plain file is
  // not a directory (ENOTDIR), and a trailing slash names a folder only.
  // Returns the resolved node with its parent spot and folder chain, null
  // (ENOENT), or notDir (ENOTDIR).
  const notDir = Symbol("not a directory");
  function resolvePath(path) {
    const { parts, trailingSlash } = parsePath(path);
    const trail = []; // { dir, name, node } per descended segment, innermost last
    let node = fsRoot;
    for (const part of parts) {
      if (part === "") continue;
      if (part === ".") {
        if (node.kind !== "dir") return notDir;
        continue;
      }
      if (part === "..") {
        if (node.kind !== "dir") return notDir;
        const up = trail.pop();
        node = up === undefined ? fsRoot : up.dir;
        continue;
      }
      if (node.kind !== "dir") return notDir;
      const child = node.entries.get(part) ?? null;
      if (child === null) return null;
      trail.push({ dir: node, name: part, node: child });
      node = child;
    }
    if (trailingSlash && node.kind !== "dir") return notDir;
    const last = trail[trail.length - 1];
    return {
      node,
      dir: last === undefined ? null : last.dir,
      name: last === undefined ? "" : last.name,
      stack: [fsRoot, ...trail.map((entry) => entry.node)],
    };
  }

  // resolveParent resolves every segment before the path's last part (which
  // must be a plain name) and reports the folder and name to act on, so a
  // caller can create the final segment. Returns null (ENOENT), notDir
  // (ENOTDIR), or { dir, name, stack } with the folder chain ending at dir.
  function resolveParent(path) {
    const { parts, lastAt } = parsePath(path);
    if (lastAt < 0) return null;
    const trail = [];
    let node = fsRoot;
    for (let i = 0; i < lastAt; i++) {
      const part = parts[i];
      if (part === "") continue;
      if (part === ".") {
        if (node.kind !== "dir") return notDir;
        continue;
      }
      if (part === "..") {
        if (node.kind !== "dir") return notDir;
        const up = trail.pop();
        node = up === undefined ? fsRoot : up.dir;
        continue;
      }
      if (node.kind !== "dir") return notDir;
      const child = node.entries.get(part) ?? null;
      if (child === null) return null;
      trail.push({ dir: node, name: part, node: child });
      node = child;
    }
    if (node.kind !== "dir") return notDir;
    return { dir: node, name: parts[lastAt], stack: [fsRoot, ...trail.map((entry) => entry.node)] };
  }
  // A path that names the top of the filesystem has no parent to delete from,
  // and the interpreter refuses it before asking the operating system: an
  // empty path names nothing, "." is not a removable name, and a path spelled
  // as the root directory is never removed. (Trailing "." and ".." spellings
  // are refused by the delete words before this is reached.)
  function rootErrno(path) {
    if (path === "") return ERRNO.ENOENT;
    return path === "." ? ERRNO.EINVAL : ERRNO.EPERM;
  }

  // Open handles read live node contents with a byte offset (DESIGN-M3 §2).
  const host = {
    print(ptr, len) {
      chunks.push(Uint8Array.from(readBytes(ptr, len)));
    },
    stdin_read(ptr, cap) {
      if (stdinOffset >= stdinBytes.length) return 0;
      const n = Math.min(cap, stdinBytes.length - stdinOffset);
      mem().set(stdinBytes.subarray(stdinOffset, stdinOffset + n), ptr);
      stdinOffset += n;
      return n;
    },
    fs_read_file(pptr, plen) {
      const spot = resolvePath(readText(pptr, plen));
      if (spot === null) return ERRNO.ENOENT;
      if (spot === notDir) return ERRNO.ENOTDIR;
      if (spot.node.kind === "dir") return ERRNO.EISDIR; // the read stage fails, not open
      scratch(spot.node.data);
      return ERRNO.SUCCESS;
    },
    fs_write_file(pptr, plen, dptr, dlen, append) {
      const path = readText(pptr, plen);
      if (path === "") return ERRNO.ENOENT;
      const info = parsePath(path);
      let spot;
      if (info.trailingSlash) {
        // open for writing with a trailing slash names a folder: the parent
        // path must resolve, then the answer is EISDIR even when the leaf is
        // missing, as the interpreter's open reports
        const trimmed = path.replace(/\/+$/, "");
        if (trimmed === "") return ERRNO.EISDIR; // the root is a folder
        const trimmedInfo = parsePath(trimmed);
        if (trimmedInfo.lastPart === "." || trimmedInfo.lastPart === "..") {
          const resolved = resolvePath(trimmed);
          if (resolved === null) return ERRNO.ENOENT;
          if (resolved === notDir) return ERRNO.ENOTDIR;
          return ERRNO.EISDIR;
        }
        spot = resolveParent(trimmed);
        if (spot === null) return ERRNO.ENOENT;
        if (spot === notDir) return ERRNO.ENOTDIR;
        return ERRNO.EISDIR;
      }
      if (info.lastPart === "." || info.lastPart === "..") {
        const resolved = resolvePath(path);
        if (resolved === null) return ERRNO.ENOENT;
        if (resolved === notDir) return ERRNO.ENOTDIR;
        return ERRNO.EISDIR;
      }
      spot = resolveParent(path);
      if (spot === null) return ERRNO.ENOENT;
      if (spot === notDir) return ERRNO.ENOTDIR;
      const existing = spot.dir.entries.get(spot.name);
      if (existing !== undefined && existing.kind === "dir") return ERRNO.EISDIR;
      const data = Uint8Array.from(readBytes(dptr, dlen));
      if (existing !== undefined && append) {
        const merged = new Uint8Array(existing.data.length + data.length);
        merged.set(existing.data);
        merged.set(data, existing.data.length);
        existing.data = merged;
      } else {
        spot.dir.entries.set(spot.name, { kind: "file", data });
      }
      return ERRNO.SUCCESS;
    },
    fs_open_read(pptr, plen) {
      const spot = resolvePath(readText(pptr, plen));
      if (spot === null) return -ERRNO.ENOENT;
      if (spot === notDir) return -ERRNO.ENOTDIR;
      handles[handleSeq] = { node: spot.node, offset: 0 };
      return handleSeq++;
    },
    fs_read_line(handle) {
      const open = handles[handle];
      if (open === undefined) return -ERRNO.BADF;
      if (open.node.kind === "dir") return -ERRNO.EISDIR;
      const data = open.node.data;
      if (open.offset >= data.length) return 0; // clean EOF
      const nl = data.indexOf(0x0a, open.offset);
      const end = nl >= 0 ? nl + 1 : data.length; // raw bytes incl. "\n"; partial final line kept
      scratch(data.subarray(open.offset, end));
      open.offset = end;
      return 1;
    },
    fs_close(handle) {
      delete handles[handle]; // idempotent: closing a closed handle is a no-op
      return ERRNO.SUCCESS;
    },
    fs_stat(pptr, plen) {
      const spot = resolvePath(readText(pptr, plen));
      if (spot === null) return ERRNO.ENOENT;
      if (spot === notDir) return ERRNO.ENOTDIR;
      const payload = new Uint8Array(12);
      new DataView(payload.buffer).setUint32(0, spot.node.kind === "dir" ? 1 : 0, true);
      new DataView(payload.buffer).setBigInt64(4, BigInt(spot.node.kind === "file" ? spot.node.data.length : 0), true);
      scratch(payload);
      return ERRNO.SUCCESS;
    },
    fs_list(pptr, plen) {
      const spot = resolvePath(readText(pptr, plen));
      if (spot === null) return ERRNO.ENOENT;
      if (spot === notDir || spot.node.kind !== "dir") return ERRNO.ENOTDIR;
      const named = [...spot.node.entries.keys()].map((name) => ({ name, bytes: encodeText(name) }));
      named.sort((a, b) => compareBytes(a.bytes, b.bytes)); // Buffer.compare byte order
      let payload = 4;
      const size = named.reduce((sum, entry) => sum + 4 + entry.bytes.length, 4);
      const out = new Uint8Array(size);
      const dv = new DataView(out.buffer);
      dv.setUint32(0, named.length, true);
      for (const entry of named) {
        dv.setUint32(payload, entry.bytes.length, true);
        out.set(entry.bytes, payload + 4);
        payload += 4 + entry.bytes.length;
      }
      scratch(out);
      return ERRNO.SUCCESS;
    },
    fs_make_folder(pptr, plen, parents) {
      const path = readText(pptr, plen);
      if (path === "") return ERRNO.ENOENT;
      if (parents) {
        let node = fsRoot; // mkdir -p: create ancestors, tolerate existing
        const trail = []; // folders to pop back through on ".."
        // The path one component at a time; through is the text up to it.
        let through = "";
        for (const part of path.split("/")) {
          through += part;
          if (part !== "" && part !== ".") {
            if (part === "..") {
              // os.MkdirAll of ".." finds the level above already there;
              // the walk below the ".." made it or failed naming it.
              const up = trail.pop();
              node = up === undefined ? fsRoot : up;
            } else {
              let child = node.entries.get(part);
              if (child === undefined) {
                child = { kind: "dir", entries: new Map() };
                node.entries.set(part, child);
              } else if (child.kind !== "dir") {
                // Name a failing ancestor by its length in code points, above
                // the errno, as os.MkdirAll names it.
                const ancestor = through.length < path.length && path.slice(through.length) !== "/";
                return ancestor ? ERRNO.ENOTDIR | ([...through].length << 8) : ERRNO.ENOTDIR;
              }
              trail.push(node);
              node = child;
            }
          }
          through += "/";
        }
        return ERRNO.SUCCESS;
      }
      const info = parsePath(path);
      if (info.lastPart === "." || info.lastPart === "..") {
        const resolved = resolvePath(path);
        if (resolved === null) return ERRNO.ENOENT;
        if (resolved === notDir) return ERRNO.ENOTDIR;
        return ERRNO.EEXIST; // the folder already exists, or a spelling of it
      }
      if (info.lastAt < 0) return ERRNO.EEXIST; // a spelling of the top
      const spot = resolveParent(path);
      if (spot === null) return ERRNO.ENOENT;
      if (spot === notDir) return ERRNO.ENOTDIR;
      if (spot.dir.entries.has(spot.name)) return ERRNO.EEXIST;
      spot.dir.entries.set(spot.name, { kind: "dir", entries: new Map() });
      return ERRNO.SUCCESS;
    },
    fs_delete(pptr, plen) {
      const path = readText(pptr, plen);
      const info = parsePath(path);
      const spot = resolvePath(path);
      if (spot === null) return ERRNO.ENOENT;
      if (spot === notDir) return ERRNO.ENOTDIR;
      if (info.lastPart === ".") return ERRNO.EINVAL; // not a removable name
      if (info.lastPart === "..") return ERRNO.ENOTEMPTY; // neither is ".."
      if (spot.name === "") return rootErrno(path); // the top is never a deletion target
      if (spot.node.kind === "dir" && spot.node.entries.size > 0) return ERRNO.ENOTEMPTY;
      spot.dir.entries.delete(spot.name);
      return ERRNO.SUCCESS;
    },
    fs_delete_tree(pptr, plen) {
      const path = readText(pptr, plen);
      if (path === "") return ERRNO.SUCCESS; // RemoveAll of an empty path is a no-op
      const info = parsePath(path);
      const spot = resolvePath(path);
      if (spot === notDir) return ERRNO.ENOTDIR; // below a plain file, or a plain file with a trailing slash or "/."
      if (info.lastPart === ".") return ERRNO.EINVAL; // not a removable name
      if (spot === null) {
        // The interpreter's os.RemoveAll counts a missing path — one gone on
        // the way up included — as nothing to remove.
        return ERRNO.SUCCESS;
      }
      if (info.lastPart === "..") return ERRNO.ENOTEMPTY; // not a removable name either
      if (spot.name === "") return rootErrno(path); // the root itself is never removed
      spot.dir.entries.delete(spot.name);
      return ERRNO.SUCCESS;
    },
    fs_move(sptr, slen, dptr, dlen, overwrite) {
      const source = readText(sptr, slen);
      const target = readText(dptr, dlen);
      const srcInfo = parsePath(source);
      const src = resolvePath(source);
      if (src === null) return ERRNO.ENOENT;
      if (src === notDir) return ERRNO.ENOTDIR;
      if (srcInfo.lastPart === "." || srcInfo.lastPart === "..") return ERRNO.EBUSY; // renaming "." or ".." is busy
      if (src.name === "") return ERRNO.ENOENT; // the top of the tree has no name to rename
      if (target === "") return ERRNO.ENOENT;
      const targetInfo = parsePath(target);
      let spot;
      let trailingTarget = false;
      if (targetInfo.trailingSlash) {
        const trimmed = target.replace(/\/+$/, "");
        if (trimmed === "") return ERRNO.EISDIR; // the root is a folder
        const trimmedInfo = parsePath(trimmed);
        if (trimmedInfo.lastPart === "." || trimmedInfo.lastPart === "..") {
          const resolved = resolvePath(trimmed);
          if (resolved === null) return ERRNO.ENOENT;
          if (resolved === notDir) return ERRNO.ENOTDIR;
          return ERRNO.EISDIR; // the target names an existing folder
        }
        spot = resolveParent(trimmed);
        if (spot === null) return ERRNO.ENOENT;
        if (spot === notDir) return ERRNO.ENOTDIR;
        trailingTarget = true;
      } else if (targetInfo.lastPart === "." || targetInfo.lastPart === "..") {
        const resolved = resolvePath(target);
        if (resolved === null) return ERRNO.ENOENT;
        if (resolved === notDir) return ERRNO.ENOTDIR;
        return ERRNO.EISDIR; // the target names an existing folder
      } else {
        spot = resolveParent(target);
        if (spot === null) return ERRNO.ENOENT;
        if (spot === notDir) return ERRNO.ENOTDIR;
      }
      // A folder cannot move into itself, by any spelling of the target.
      if (src.node.kind === "dir" && spot.stack.includes(src.node)) return ERRNO.EINVAL;
      const existing = spot.dir.entries.get(spot.name);
      if (trailingTarget) {
        if (existing !== undefined && existing.kind === "dir") return ERRNO.EISDIR;
        return ERRNO.ENOTDIR; // a target ending in "/" names a folder only
      }
      if (existing !== undefined && existing.kind === "dir") return ERRNO.EISDIR;
      if (existing !== undefined && !overwrite) return ERRNO.EEXIST; // module pre-checks reach this first
      if (src.dir === spot.dir && src.name === spot.name) return ERRNO.SUCCESS; // moving a file onto itself changes nothing
      spot.dir.entries.set(spot.name, src.node);
      src.dir.entries.delete(src.name);
      return ERRNO.SUCCESS;
    },
    env_get(kptr, klen) {
      const key = readText(kptr, klen);
      if (!envTable.has(key)) return 0;
      scratchBytes(envTable.get(key));
      return 1;
    },
    env_environ() {
      const pairs = [...envTable.entries()];
      const size = pairs.reduce((sum, [k, v]) => sum + 4 + byteLength(k) + 4 + byteLength(v), 4);
      const out = new Uint8Array(size);
      const dv = new DataView(out.buffer);
      let at = 4;
      dv.setUint32(0, pairs.length, true);
      const put = (text) => {
        const bytes = encodeText(text);
        dv.setUint32(at, bytes.length, true);
        out.set(bytes, at + 4);
        at += 4 + bytes.length;
      };
      for (const [k, v] of pairs) {
        put(k);
        put(v);
      }
      scratch(out);
      return ERRNO.SUCCESS;
    },
  };

  // Fresh Module + Instance per call: per-run memory, FS, and handles.
  const instance = new WebAssembly.Instance(new WebAssembly.Module(wasmBytes), { env: host });
  memory = instance.exports.memory;

  try {
    instance.exports.zhex_main();
  } catch (e) {
    const code = instance.exports.zhex_last_error();
    if (code !== 0) {
      let message = failMessages[code] ?? "unknown fail code " + code;
      if (stagedFailCodes.has(code)) {
        const len = instance.exports.zhex_msg_len();
        message = decoder.decode(new Uint8Array(memory.buffer, 0, len));
      }
      return { stdout: concat(chunks), error: `runtime error: ${message}` };
    } else if (/divide by zero|remainder by zero/.test(e.message)) {
      return { stdout: concat(chunks), error: "runtime error: division or remainder by zero" };
    } else {
      // shortcut: any other native trap (failed cast, bounds, ...) prints verbatim; add matching above only if its text must be pinned
      return { stdout: concat(chunks), error: `runtime error: ${e.message}` };
    }
  }
  return { stdout: concat(chunks), error: null };
}
