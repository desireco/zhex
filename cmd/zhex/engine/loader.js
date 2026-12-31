// Zhex browser engine loader (#91) — the one entry every consumer shares
// (the #88 playground and its engine worker, the read-line spike harness).
// Ships beside the artifact trio it loads, all produced by the justfile's
// engine recipe:
//   zhex-engine.wasm      the interpreter compiled to WebAssembly
//   zhex-engine-exec.js   Go's wasm_exec runtime
//   zhex-engine.js        this loader
//
//   import { loadEngine } from "/zhex-engine.js";
//   const zhex = await loadEngine();
//   const run = zhex.runSource('print("hello")', "");
//   run.output; // "hello\n"
//
// A classic Web Worker has no `document` for the script tag, so there the
// same loader runs the runtime with importScripts:
//   const { loadEngine } = await import(base + "zhex-engine.js");
//   const zhex = await loadEngine(base);
//
// The full API is documented in cmd/zhex/engine/doc.go: runSource (one-shot,
// optional third argument turns on the JSONL trace), runInteractive (the
// async stdin seam — deliver/close lines while the program parks on
// read-line), newSession (the REPL seam), the continuation probes, and
// setResolve for `use` module sources.
// Load the engine lazily behind a click — the module is megabytes.
const loads = new Map();

async function instantiateModule(url, importObject) {
  const response = await fetch(url);
  if (response.ok === false) {
    throw new Error("cannot load " + url + ": HTTP " + response.status);
  }
  if (
    typeof WebAssembly.instantiateStreaming === "function" &&
    typeof Response === "function" &&
    response instanceof Response
  ) {
    const contentType = response.headers?.get("content-type") || "";
    const mime = contentType.split(";", 1)[0].trim().toLowerCase();
    if (mime === "application/wasm") {
      try {
        return await WebAssembly.instantiateStreaming(response, importObject);
      } catch (err) {
        // Avoid cloning the 20 MB response on the happy path; only fall back
        // if streaming rejected before consuming the body.
        if (response.bodyUsed) throw err;
      }
    }
  }
  const bytes = await response.arrayBuffer();
  return WebAssembly.instantiate(bytes, importObject);
}

export function loadEngine(base = "/") {
  const existing = loads.get(base);
  if (existing && (!existing.done || (globalThis.Go && globalThis.zhex))) {
    return existing.promise;
  }
  const entry = { done: false, promise: null };
  const promise = (async () => {
    if (!globalThis.Go) {
      if (typeof importScripts === "function") {
        // A failed importScripts throws, so the loader rejects like the
        // script tag's onerror does.
        importScripts(base + "zhex-engine-exec.js");
      } else {
        await new Promise((resolve, reject) => {
          const script = document.createElement("script");
          script.src = base + "zhex-engine-exec.js";
          script.onload = resolve;
          script.onerror = () => reject(new Error("cannot load " + script.src));
          document.head.appendChild(script);
        });
      }
    }
    const go = new globalThis.Go();
    const { instance } = await instantiateModule(base + "zhex-engine.wasm", go.importObject);
    // Clear any prior global so readiness reflects this instance, resolve
    // immediately when engine.go invokes __zhexReady, and still handle a mock
    // or failed go.run() without polling timers.
    delete globalThis.zhex;
    const ready = new Promise((resolve, reject) => {
      let settled = false;
      const finish = (fn, value) => {
        if (settled) return;
        settled = true;
        delete globalThis.__zhexReady;
        fn(value);
      };
      globalThis.__zhexReady = () => {
        if (globalThis.zhex) {
          finish(resolve, globalThis.zhex);
        }
      };
      let runPromise;
      try {
        runPromise = Promise.resolve(go.run(instance));
      } catch (err) {
        finish(reject, err instanceof Error ? err : new Error(String(err)));
        return;
      }
      runPromise.then(
        () => {
          if (globalThis.zhex) {
            finish(resolve, globalThis.zhex);
          } else {
            finish(reject, new Error("zhex engine exited before becoming ready"));
          }
        },
        (err) => {
          finish(reject, err instanceof Error ? err : new Error(String(err)));
        },
      );
    });
    const zhex = await ready;
    entry.done = true;
    return zhex;
  })().catch((err) => {
    if (loads.get(base) === entry) loads.delete(base);
    throw err;
  });
  entry.promise = promise;
  loads.set(base, entry);
  return promise;
}
