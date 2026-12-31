"use strict";
// Differential driver for the browser engine build (#91). One JSON answer on
// stdout per invocation:
//   node engine.cjs <wasm_exec.js> <module.wasm> run <source.zhex> <stdin.txt>
//   node engine.cjs <wasm_exec.js> <module.wasm> probes <sources.json>
//   node engine.cjs <wasm_exec.js> <module.wasm> session <job.json>
//   node engine.cjs <wasm_exec.js> <module.wasm> interactive <job.json>
//   node engine.cjs <wasm_exec.js> <module.wasm> loader <dir>
// `use` modules resolve through the engine's host resolve hook: run mode
// reads siblings of the entry file (like zhex run), session jobs name module
// files explicitly — the host supplies module sources exactly as the
// playground will (#88 fetches the shipped siblings).
// loader is not differential: it runs the shipped ../loader.js the way the
// playground's engine worker does (#224), with <dir> holding the runtime and
// the module under their shipped names.
const fs = require("fs");
const path = require("path");
const vm = require("vm");
const [wasmExec, modulePath, mode, ...args] = process.argv.slice(2);
require(path.resolve(wasmExec));

// A classic Web Worker has no `document`, so loader.js runs the runtime with
// importScripts there. This stands in for a worker's two globals —
// importScripts evaluates the file in this context (require would answer
// from its cache, and the runtime was already required above), fetch reads
// the file — then loads loader.js as a module, the way a worker's dynamic
// import() does, and answers what the loader asked for.
async function loaderMode(dir) {
  let imported = [];
  let fetched = [];
  delete globalThis.Go;
  globalThis.importScripts = (file) => {
    imported.push(file);
    vm.runInThisContext(fs.readFileSync(file, "utf8"), { filename: file });
  };
  globalThis.fetch = async (url) => {
    fetched.push(url);
    return { arrayBuffer: async () => fs.readFileSync(url) };
  };
  const source = fs.readFileSync(path.join(__dirname, "..", "loader.js"), "utf8");
  const { loadEngine } = await import("data:text/javascript," + encodeURIComponent(source));
  // Concurrent calls for the same base deduplicate to one script load + fetch.
  const [zhex, zhex2] = await Promise.all([loadEngine(dir + "/"), loadEngine(dir + "/")]);
  const deduped = zhex === zhex2 && fetched.length === 1;
  const loaded = { imported, fetched, deduped, output: zhex.runSource('print("loader")', "").output };
  // A runtime that cannot load rejects the loader, as a failed script tag
  // does on a page. The asking above is recorded; this asks afresh.
  delete globalThis.Go;
  imported = [];
  fetched = [];
  let missing = "";
  try {
    await loadEngine(path.join(dir, "missing") + "/");
  } catch (error) {
    missing = String(error);
  }
  // HTTP error responses (ok: false) reject cleanly with status info.
  let httpErr = "";
  globalThis.Go = class { constructor() { this.importObject = {}; } run() {} };
  globalThis.fetch = async () => ({ ok: false, status: 404, arrayBuffer: async () => new Uint8Array(0) });
  try {
    await loadEngine(path.join(dir, "http404") + "/");
  } catch (error) {
    httpErr = String(error);
  }
  // A Go runtime that rejects before setting globalThis.zhex rejects cleanly
  // instead of spinning forever.
  let runReject = "";
  globalThis.Go = class {
    constructor() { this.importObject = {}; }
    run() { return Promise.reject(new Error("boom")); }
  };
  // Minimal valid 8-byte Wasm header so WebAssembly.instantiateStreaming
  // succeeds and exercises go.run() rejecting before globalThis.zhex appears.
  const emptyWasm = new Uint8Array([0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00]);
  let cloneCalls = 0;
  const makeResponse = (contentType) => {
    const res = new Response(emptyWasm, {
      status: 200,
      headers: contentType ? { "content-type": contentType } : {},
    });
    const origClone = res.clone.bind(res);
    res.clone = () => { cloneCalls++; return origClone(); };
    return res;
  };
  globalThis.fetch = async () => makeResponse("application/wasm");
  try {
    await loadEngine(path.join(dir, "runfail") + "/");
  } catch (error) {
    runReject = String(error);
  }
  const readyHookCleared = globalThis.__zhexReady === undefined;
  // Streaming response with non-wasm content-type falls back to arrayBuffer
  // without cloning, and __zhexReady resolves without waiting for timers.
  let nonWasmReady = false;
  globalThis.Go = class {
    constructor() { this.importObject = {}; }
    run() {
      globalThis.zhex = { ok: true };
      globalThis.__zhexReady?.();
      return new Promise(() => {});
    }
  };
  globalThis.fetch = async () => makeResponse("application/octet-stream");
  const zhexFallback = await loadEngine(path.join(dir, "fallback") + "/");
  nonWasmReady = zhexFallback?.ok === true && globalThis.__zhexReady === undefined;
  // Synchronous throw from go.run() rejects cleanly and cleans up __zhexReady.
  let runThrow = "";
  globalThis.Go = class {
    constructor() { this.importObject = {}; }
    run() { throw new Error("sync boom"); }
  };
  globalThis.fetch = async () => makeResponse("application/wasm");
  try {
    await loadEngine(path.join(dir, "runthrow") + "/");
  } catch (error) {
    runThrow = String(error);
  }
  const readyHookClearedAfterThrow = globalThis.__zhexReady === undefined;
  console.log(JSON.stringify({
    ...loaded,
    missing,
    httpErr,
    runReject,
    cloneCalls,
    readyHookCleared,
    nonWasmReady,
    runThrow,
    readyHookClearedAfterThrow,
  }));
}

async function main() {
  const go = new globalThis.Go();
  const { instance } = await WebAssembly.instantiate(fs.readFileSync(modulePath), go.importObject);
  // Not awaited: the engine's main blocks forever serving the API, so go.run
  // never resolves. Readiness is globalThis.zhex appearing.
  go.run(instance);
  while (!globalThis.zhex) await new Promise((resolve) => setTimeout(resolve, 0));
  const zhex = globalThis.zhex;
  if (mode === "run") {
    const trace = args.includes("--trace");
    const [sourcePath, stdinPath] = args.filter((a) => a !== "--trace").map((p) => path.resolve(p));
    const dir = path.dirname(sourcePath);
    zhex.setResolve((name) => {
      try {
        const p = path.join(dir, name + ".zhex");
        return { path: p, source: fs.readFileSync(p, "utf8") };
      } catch {
        return null;
      }
    });
    console.log(JSON.stringify(zhex.runSource(fs.readFileSync(sourcePath, "utf8"), fs.readFileSync(stdinPath, "utf8"), trace)));
  } else if (mode === "probes") {
    const results = JSON.parse(fs.readFileSync(path.resolve(args[0]), "utf8")).map((source) => ({
      incomplete: zhex.isIncomplete(source),
      delimiterIndent: zhex.delimiterIndent(source),
      lastStatementIndent: zhex.lastStatementIndent(source),
    }));
    console.log(JSON.stringify(results));
  } else if (mode === "session") {
    const job = JSON.parse(fs.readFileSync(path.resolve(args[0]), "utf8"));
    const sources = new Map(Object.entries(job.modules || {}).map(([name, p]) => [name, fs.readFileSync(path.resolve(p), "utf8")]));
    zhex.setResolve((name) => (sources.has(name) ? { path: name + ".zhex", source: sources.get(name) } : null));
    const session = zhex.newSession(job.stdin || "");
    const results = [];
    for (const entry of job.entries) {
      const r = session.enter(entry.source);
      if (entry.words) r.words = session.words();
      r.output = session.takeOutput();
      r.diagnostics = session.takeDiagnostics();
      results.push(r);
    }
    session.close();
    console.log(JSON.stringify(results));
  } else if (mode === "guards") {
    // Verify missing arguments on setResolve / runInteractive do not panic
    // the Go Wasm runtime, and session.close() releases cleanly.
    zhex.setResolve();
    const handle = zhex.runInteractive('print("ok")\n');
    await new Promise((resolve) => setTimeout(resolve, 50));
    const s = zhex.newSession("");
    const r = s.enter("1 + 2\n");
    s.close();
    const after = zhex.runSource('print("alive")\n', "");
    console.log(JSON.stringify({ echo: r.echo, alive: after.output, hasHandle: typeof handle.close === "function" }));
  } else if (mode === "interactive") {
    // The async stdin seam (#122): runInteractive starts the program on its own
    // goroutine; lines are delivered (after a settle window by default, or
    // eagerly before the program parks) and close ends the stream. The answer
    // reports every output chunk, the chunks visible while the program was
    // parked waiting for input, and the JS event-loop lag across the settle
    // window — a parked program leaves the loop free.
    const job = JSON.parse(fs.readFileSync(path.resolve(args[0]), "utf8"));
    const chunks = [];
    let chunksAtSettle = null;
    let result = null;
    const handle = zhex.runInteractive(job.source, (text) => chunks.push(text), (r) => { result = r; });
    const deliverAll = () => {
      for (const line of job.lines || []) handle.deliver(line);
      if (job.close !== false) handle.close();
    };
    if (job.eager) {
      deliverAll();
      chunksAtSettle = chunks.slice();
    }
    const t0 = Date.now();
    await new Promise((resolve) => setTimeout(resolve, job.settleMs ?? 50));
    const loopLagMs = Date.now() - t0;
    if (!job.eager) {
      chunksAtSettle = chunks.slice();
      deliverAll();
    }
    const deadline = Date.now() + 10000;
    while (!result && Date.now() < deadline) await new Promise((resolve) => setTimeout(resolve, 5));
    if (!result) throw new Error("interactive run never finished");
    let lateDeliverMs = null;
    let lateDeliverError = null;
    if (job.lateDeliver) {
      const late = Date.now();
      try {
        for (let i = 0; i < job.lateDeliver; i++) handle.deliver("late");
      } catch (e) {
        lateDeliverError = String(e);
      }
      lateDeliverMs = Date.now() - late;
    }
    console.log(JSON.stringify({ chunks, chunksAtSettle, loopLagMs, lateDeliverMs, lateDeliverError, result }));
  } else {
    throw new Error("unknown mode " + mode);
  }
}

(mode === "loader" ? loaderMode(args[0]) : main()).catch((error) => {
  console.error(error);
  process.exit(1);
});
