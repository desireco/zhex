# List available development commands.
default:
    @just --list

# Run interpreter and website tests, their independent parts side by side.
[parallel]
test: doctests aoc go-tests build-site

# Run every Go test: the interpreter, the compiled targets, and the tools.
go-tests:
    go test -timeout 20m ./...

# Check the experimental Zhex Laws proofs and project workflow with pinned Lean.
laws:
    ZHEX_TEST_LAWS=1 go test ./tools/laws -run '^TestLean(Laws|Project|ProjectEmptyDomain)$' -count=1 -v

# Compare sampled Laws behavior with native and Browser Wasm execution.
laws-targets:
    ZHEX_TEST_LAWS_TARGETS=1 go test ./tools/laws -run '^TestLawBackendConformance$' -count=1 -v

# Verify the bar on the committed tree, then push main — a push publishes the website (GitHub Pages deploys on every push to main).
publish:
    git diff --quiet || (echo "publish: unstaged changes; commit first" && exit 1)
    git diff --cached --quiet || (echo "publish: staged changes; commit first" && exit 1)
    go vet ./...
    just test
    git push origin main

# Check every example's ## > doctests and run its .test.zhex files with one built binary.
doctests: build
    bin/zhex test examples

# Run every AoC year's suite: all aoc/<year> *.test.zhex files with one built binary.
aoc: build
    bin/zhex test aoc

# Run the cross-language benchmark suite (#190): slow, not part of just test.
perf:
    ./performance/run.sh

# Run the WASM corpus gate: every examples/ file classified, in-subset byte-identical, out-of-subset fenced.
corpus:
    go test ./internal/wasm/ -run 'TestCorpusGate' -v

# Run tests with Go's race detector.
test-race:
    go test -race ./...

# Build the browser engine (#91): the interpreter as a wasm module under site/public/, named apart from the examples pass in site/public/wasm/. Skipped when its inputs are unchanged; just engine-fresh forces a rebuild. The cache's hash marker is site/.engine-hash, outside public/ so Astro does not publish it.
engine:
    #!/bin/bash
    mkdir -p site/public
    # Every non-test file under the engine's packages (go:embed inputs included), go.mod, and go.sum key the cache.
    hash="$(go version; find cmd/zhex/engine internal/lang internal/zhexrt -type f ! -name '*_test.go' -print0 | sort -z | xargs -0 sha256sum | sha256sum; sha256sum go.mod go.sum "$([ -f "$(go env GOROOT)/lib/wasm/wasm_exec.js" ] && echo "$(go env GOROOT)/lib/wasm/wasm_exec.js" || echo "$(go env GOROOT)/misc/wasm/wasm_exec.js")")"
    if [ -s site/public/zhex-engine.wasm ] && [ -f site/public/zhex-engine-exec.js ] && [ -f site/public/zhex-engine.js ] && [ -f site/.engine-hash ] && [ "$(cat site/.engine-hash)" = "$hash" ]; then
        echo "engine: up to date"
    else
        GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o site/public/zhex-engine.wasm ./cmd/zhex/engine &&
        { cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" site/public/zhex-engine-exec.js 2>/dev/null || cp "$(go env GOROOT)/misc/wasm/wasm_exec.js" site/public/zhex-engine-exec.js; } &&
        cp cmd/zhex/engine/loader.js site/public/zhex-engine.js &&
        printf '%s' "$hash" > site/.engine-hash &&
        rm -f site/public/.engine-hash # the marker's earlier spot, which Astro copied into the published site
    fi

# Force an engine rebuild, ignoring the hash cache.
engine-fresh:
    rm -f site/.engine-hash
    just engine

# Check Go source with vet, both builds.
check:
    go vet ./...
    GOOS=js GOARCH=wasm go vet ./cmd/zhex/engine ./internal/lang

# Benchmark the interpreter with allocation counts.
bench:
    go test -bench=. -benchmem -benchtime=2s ./internal/lang/

# Build the interpreter in bin/zhex.
build:
    go build -o bin/zhex ./cmd/zhex

# Build bin/zhex and copy it to a bin folder, default ~/.local/bin: just install [dir]
install $dir='$HOME/.local/bin': build
    mkdir -p "{{dir}}"
    install -m 0755 bin/zhex "{{dir}}/.zhex.new" && mv -f "{{dir}}/.zhex.new" "{{dir}}/zhex"

# Run an example by name, such as: just run fibonacci.
run $example='hello':
    go run ./cmd/zhex run "examples/$example.zhex"

# Build the website without serving it (what just test uses).
build-site: engine
    npm --prefix site run build

# Build the website from the working examples, the roadmap, and the browser engine, then serve it at http://127.0.0.1:8000/zhex/: just site [port]
site $port='8000': build-site
    npm --prefix site run preview -- --host 127.0.0.1 --port "{{port}}"

# Build the website with every wasm artifact recompiled, ignoring the hash caches.
site-fresh:
    ZHEX_WASM_FRESH=1 just engine-fresh
    ZHEX_WASM_FRESH=1 just build-site

# Prepare the local Zed language extension.
zed-prepare:
    go run ./tools/prepare-zed

# Compile the Zed tree-sitter grammar to the wasm Zed loads, into dist/editors/zed/grammars/. Needs the wasi-sdk Zed downloads for grammar builds.
zed-grammar:
    #!/bin/bash
    set -euo pipefail
    sdk="$HOME/.local/share/zed/extensions/build/wasi-sdk"
    if [ ! -x "$sdk/bin/clang" ]; then
        echo "wasi-sdk not found at $sdk" >&2
        echo "Let Zed build any extension grammar once (Extensions > Install Dev Extension) so it downloads the toolchain, then retry." >&2
        exit 1
    fi
    sysroot="$sdk/share/wasi-sysroot"
    out=dist/editors/zed/grammars/zhex.wasm
    mkdir -p "$(dirname "$out")"
    "$sdk/bin/clang" --sysroot="$sysroot" --target=wasm32-wasip1 -O2 -fPIC -shared -nostdlib \
        -Wl,--export=tree_sitter_zhex \
        "$sysroot/lib/wasm32-wasip1/crt1-reactor.o" \
        -I editors/tree-sitter-zhex/src \
        editors/tree-sitter-zhex/src/parser.c \
        editors/tree-sitter-zhex/src/scanner.c \
        "$sysroot/lib/wasm32-wasip1/libc.a" \
        "$sdk"/lib/clang/*/lib/wasm32-unknown-wasip1/libclang_rt.builtins.a \
        -o "$out"
    "$sdk/bin/llvm-objdump" -h "$out" | grep -q dylink.0
    echo "built $out"

# Install syntax support for Vim and Neovim.
vim-install:
    sh editors/vim/install.sh

# Package the Vim/Neovim plugin and help tags into dist/editors/zhex-vim.tar.gz.
vim-package:
    sh editors/vim/package.sh

# Bump the pinned version across all editor metadata files and validate coherence (does not publish). just editors-version 0.1.0
editors-version version:
    go run ./tools/editors-version "{{version}}"
