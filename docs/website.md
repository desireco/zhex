# Zhex website and GitHub Pages

The website introduces Zhex, runs its examples at build time, and organizes language documentation into topic pages. Astro pages, layouts, styles, assets, and Markdown content live under `site/`; the Go helper in `tools/site-data` runs the actual interpreter and prepares the data Astro renders. The [published site](https://desireco.github.io/zhex/) is deployed by the [Pages workflow](https://github.com/desireco/zhex/actions/workflows/pages.yml).

## Build and preview

Install Go, Node 22.23.4 or newer (or Node 24), and the locked site dependencies, then build and preview from the repository root:

```sh
npm ci --prefix site
just site
```

`just site` builds and then serves at [localhost:8000/zhex/](http://127.0.0.1:8000/zhex/); `just build-site` builds without serving, and `just site-fresh` recompiles every wasm artifact. `_site/` and `site/data.json` are generated, and so are two gitignored cache files, `site/.wasm-manifest.json` for the wasm artifacts and `site/.engine-hash` for the browser engine; edit sources instead, and the build removes the cached artifact of an example the current set no longer names — one deleted or newly fenced. `just test` runs Go tests and the complete website build. `go vet ./...` checks Go source.

The Astro configuration sets the `/zhex` Pages base and emits stable `.html` URLs. `site/src/content/docs/` holds topic pages with `title`, `description`, `section`, and `order` frontmatter. Keep them consistent with `docs/initial-language.md`, `docs/getting-started.md`, and `docs/editors.md`. Every docs page is also served verbatim as raw markdown beside its HTML page at `docs/<slug>.md`, straight from the content source; `llms-index.txt` is generated at build time from the same frontmatter as an index-only list of titles, one-line descriptions, and markdown links, while the full-content `llms.txt` stays the complete inventory. The legacy docs anchors and `/errors.html` catalog anchors remain available. `site/design/` ships verbatim, along with the example sources, roadmap, manifesto, and `llms.txt`.

## Build-time checks

The data helper executes every registered program in `examples/` with fixed input and arguments, including the two-file module example. It reads the source and output from the interpreter, highlights escaped source, validates the roadmap and manifesto, and reads the interpreter's diagnostic catalog. A broken program or an unexpected process status fails the build. Examples that deliberately call `console.exit(0)` are registered with an expected zero exit status; examples whose expected status is nonzero cannot be rendered through the successful-example pipeline. Example metadata is in `tools/site-data/main.go`. After Astro builds, `site/scripts/finish.mjs` copies public assets and checks local links and anchors, and `site/scripts/verify.mjs` checks rendered examples, downloads, and compatibility anchors. The site is static; it executes the compiled examples in the visitor's browser.

The root `ROADMAP.md` uses a title, an introductory paragraph, and Done, Next, and Future sections with single-line bullets. The data helper rejects missing sections and unsupported paragraph markup. Keep it aligned with the [project board](https://github.com/users/desireco/projects/8).

## Examples and demos

The examples page is split into five sections (language, collections and data, files and environment, modules and documents, and algorithms), each with a section page and one page per example. Each build run is bounded at one minute, and the process environment is restored afterwards, because `env.load` inside an example writes the build's own environment. Multi-file examples live under `examples/modules/`, including the pure-Zhex modules `math`, `md`, `html`, `zip`, `epub`, `pdf`, and `diff`; each module's `##` docs and `*.test.zhex` file state its contract. `examples/sse/` is a server and client pair: tested, not published.

`examples/demos/` holds the demos page programs. They are `demoSpecs` rows in `tools/site-data` (run at build time and compiled to browser WebAssembly), not example cards. The one group today is Game of Life: `gun.zhex` (a Gosper glider gun on a 54-by-54 board), `acorn.zhex` (the first 150 generations of the acorn on a 60-by-60 board), and `diehard.zhex` (which dies after exactly 130 generations on a 24-by-24 board). The page heads each group, so a new kind of demo arrives as a new group.

## Playground

The playground runs the browser engine (`cmd/zhex/engine`, built into `site/public/` by `just engine`, which the site build runs). It loads only after the cover is clicked, inside a Web Worker (`site/src/scripts/pg-engine-worker.mjs`) that uses the shipped `zhex-engine.js` loader, never a copy. Stop ends the worker and the next run starts a fresh one, so a stopped REPL session begins empty. Engine and example artifacts are cached by content hash.

## Content Security Policy

The build's finish step stamps every page with its own policy (`site/scripts/csp.mjs`): same origin only, WebAssembly compilation named, each inline script and style allowed by the hash of its content, and inline style attributes allowed only on the design system page. `verify.mjs` fails the build unless each page's policy is exactly what its content requires. A new inline script needs nothing; a new resource origin is a deliberate edit to `policyFor`. GitHub Pages sends no response headers, so the policy travels in a meta tag and cannot carry `frame-ancestors`.

## Design system

`site/design/` ships the design system verbatim. A change that introduces a new UI element updates the design system in the same change.

## Publishing

The Pages workflow installs locked npm dependencies, tests Go, runs the example, puzzle and app suites with one built binary (`bin/zhex test examples`, `bin/zhex test aoc`, `bin/zhex test apps`), builds the site, and uploads `_site/`. Pull requests build without publishing; pushes to `main` and manual runs on `main` deploy to the `github-pages` environment. Only the deploy job receives Pages and identity-token write permissions. Repository Settings → Pages must use GitHub Actions as its source. Check the workflow and deployment URL after pushing; roll back by pushing the intended source revision and letting the workflow publish it.
