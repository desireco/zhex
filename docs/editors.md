# Zhex editor support

The repository includes syntax highlighting for `.zhex` files in Vim/Neovim, VS Code, and Zed. Themes choose the colors. The packages recognize current keywords (including `collect` and `then`), types, word definitions, calls, numbers, strings, escapes, text blocks (`"""`), texts with values (`$"{name}"`), comments, comprehension clauses, and the `...` splice operator. They provide four-space indentation settings and line-comment support; the Zed and VS Code extensions additionally auto-indent block bodies and close bracket pairs, and VS Code outdents Enter on a line holding only the block's indentation.

These are local packages; none has been published to an editor marketplace or registry yet. Publishing the VS Code extension to the Visual Studio Marketplace and Open VSX is a deliberate, manual, owner-only step — see [Publishing the VS Code extension](#publishing-the-vs-code-extension) below. The `zhex` CLI ships a canonical formatter (`zhex fmt`) and a Language Server Protocol server (`zhex lsp`) that work with any editor supporting external formatters or LSP over stdio. Clone the public repository to obtain the source, or build the local Vim archive and VS Code VSIX described below; the Zed extension is prepared as a local dev extension.

## Formatting and language server

Ensure `zhex` is on your `PATH` (for example, `go build -o bin/zhex ./cmd/zhex` or `go install ./cmd/zhex`):

- **`zhex fmt [-w|--write] [--check] [path...]`** — canonical source formatter. Formats standard input to standard output when no path (or `-`) is given, formats files or directories in place with `-w`/`--write`, and exits nonzero without modifying files when `--check` finds unformatted source. It prints `collect` entries at four-space indentation and splices as `...expr` with no space after the ellipsis. Comprehensions keep their bracket source form with canonical spacing and preserve multiline layout inside the open `[` delimiter.
- **`zhex lsp`** — Language Server Protocol server over stdio. Provides live checker diagnostics with catalog codes and learn URLs, hover signatures with what a word needs from outside and its `##` doc comments, go-to-definition across sibling modules and into embedded `std/<name>.zhex` sources (materialized into a cache or temp directory as `file://` URIs so editors can open them directly), document symbols, completions (including `math.` members and `use std/` module names), and document formatting. Positions are UTF-16 code units, as the protocol defines, and `exit` without a prior `shutdown` exits 1. Hover, go-to-definition, and completions include comprehension loop bindings on the same line and across multiline comprehensions.
- **`zhex doc <file.zhex|std/<name>>`** — renders the public words and constants of a file, or of a shipped standard module, as Markdown on standard output: qualified signatures with effective types, each followed by what it needs from outside and its `##` doc, with `## >` doctest examples shown as fenced transcripts; private declarations are omitted, and undocumented public declarations are advisory report lines on standard error. `--report=json` gives the same as one JSON object.

## Vim and Neovim

From the repository root, install the Vim and Neovim packages with:

```sh
just vim-install
```

Without `just`, run `sh editors/vim/install.sh`. The installer links this checkout into `~/.vim/pack/zhex/start/zhex` and `~/.local/share/nvim/site/pack/zhex/start/zhex`. Neovim uses `$XDG_DATA_HOME` instead of `~/.local/share` when set. Keep the checkout at its current path. Repeating the command is safe; it refuses to replace a different existing plugin.

To build an installable archive instead, run `just vim-package` (or `sh editors/vim/package.sh`). It writes `dist/editors/zhex-vim.tar.gz` with the plugin under a top-level `zhex/` directory, generated `doc/tags`, and the MIT `LICENSE`; building requires Vim or Neovim to generate the help tags. Extract it into the Vim or Neovim package directory:

```sh
mkdir -p ~/.vim/pack/zhex/start
tar -xzf dist/editors/zhex-vim.tar.gz -C ~/.vim/pack/zhex/start
```

For Neovim, extract into `${XDG_DATA_HOME:-$HOME/.local/share}/nvim/site/pack/zhex/start` instead.

With vim-plug, point the plugin at the `editors/vim` subdirectory of the repository:

```vim
Plug 'desireco/zhex', {'rtp': 'editors/vim'}
```

The plugin ships Vim help at `:help zhex` (`editors/vim/doc/zhex.txt`) and its own documentation in `editors/vim/README.md`.

Restart Vim or Neovim after installation, then open a `.zhex` file. Alternatively, add the repository's `editors/vim` directory to your runtime path. Use an absolute path to your checkout:

```vim
set runtimepath^=/absolute/path/to/zhex/editors/vim
filetype plugin on
syntax enable
```

In a Neovim Lua configuration, the equivalent is:

```lua
vim.opt.runtimepath:prepend('/absolute/path/to/zhex/editors/vim')
vim.cmd('filetype plugin on')
vim.cmd('syntax enable')
```

Reopen a `.zhex` file. `:set filetype?` should report `zhex`. The plugin sets buffer-local spacing, comment, and `formatprg=zhex fmt` options, and defines an undo command for those options when the filetype changes. In Vim or Neovim, `gq` (for example `gggqG` for the whole buffer) formats through `zhex fmt`. It uses standard Vim syntax files, so no Tree-sitter installation is required for Vim or Neovim.

In Neovim 0.11+, enable the built-in LSP client for `zhex lsp`:

```lua
vim.lsp.config('zhex', {
  cmd = { 'zhex', 'lsp' },
  filetypes = { 'zhex' },
  root_markers = { 'zhex.mod', '.git' },
})
vim.lsp.enable('zhex')
```

## VS Code

Build the local extension using a current Node.js LTS release and npm:

```sh
cd editors/vscode
npm ci
npm test
npm run package
```

The package is written to `dist/editors/zhex-<version>.vsix`, where `<version>` comes from `editors/vscode/package.json` (currently `0.0.1`). The MIT `LICENSE` is bundled in the VSIX.

In VS Code, run **Extensions: Install from VSIX** and select that file. Alternatively:

```sh
code --install-extension dist/editors/zhex-<version>.vsix
```

Open a `.zhex` file and confirm the language mode is **Zhex**. The extension adds TextMate highlighting and `#` comments; it highlights `collect` as a keyword and `...` as an operator. Its indentation rules are the Zed config's patterns verbatim (a Go test pins the two files together): Enter after a block header (`word`, `type … = record|choice`, `if`, `match`, `case`, `for`, `while`, `flow`, `with`, `collect`, a postfix `catch` ending the line, or a whole-RHS header after `=`) indents the body, whether the header sits at line start or under leading indentation; `else`/`elif`/`case` and closer lines dedent to their header's level; and lines ending in `(`, `[`, or `{` — a trailing comment included — continue inside the delimiter. An `onEnterRules` entry covers what Zed's configuration cannot express: Enter on a line that holds only the block's indentation outdents the new line one level, so a single-level body line lands the cursor at column 1, and deeper lines step out one level per press; VS Code's default `editor.trimAutoWhitespace` empties the line above when its indentation was auto-inserted. It auto-closes `(`, `[`, `{`, and quote pairs outside strings and comments, and treats hyphens and dots as word characters. Its version and publisher identifier describe the local package; nothing has been published to the Marketplace yet. `editors/vscode/README.md` documents the extension's features and local install steps.

For formatting and LSP in VS Code, run `zhex fmt -w <file>` (or wire `zhex fmt` through a custom-formatter extension reading stdin/stdout) and point a generic stdio LSP client extension at `zhex lsp` for the `zhex` language ID:

```json
{
  "zhex": {
    "command": "zhex",
    "args": ["lsp"]
  }
}
```

## Zed

The Zed extension uses the included Tree-sitter grammar. Prepare a dev-extension folder that refers to the grammar in your local Git checkout:

```sh
just zed-prepare
```

Run this from the repository root with Go 1.26 or newer and Git installed. Without `just`, run `go run ./tools/prepare-zed`. The command writes `dist/editors/zed` and prints its full path. The extension directory includes the MIT `LICENSE`. It has not yet been published to Zed's extension registry, so the local dev extension is the supported install path. In Zed, open **Extensions**, choose **Install Dev Extension**, and select that directory. Zed builds the grammar and recognizes `.zhex` files as **Zhex**. The helper changes only generated files under `dist/`; it does not modify editor settings.

Zed compiles the grammar itself during the **Install Dev Extension** step. If you load `dist/editors/zed` another way — a symlink from your Zed extensions folder, for instance — Zed never performs that step and the language fails with a missing-grammar error; precompile it first with `just zed-grammar`, which builds `dist/editors/zed/grammars/zhex.wasm` using the wasi-sdk Zed downloads under `~/.local/share/zed/extensions/build/`. Restart Zed after replacing the grammar.

Zed downloads its grammar build tools when needed. See [Zed's dev-extension instructions](https://zed.dev/docs/extensions/developing-extensions) for Rust and WASI SDK requirements. If installing from `editors/zed` directly, its pinned remote grammar fetches from the GitHub repository; the prepared local folder avoids that network fetch.

Zed also auto-indents: Enter after a block header (`word`, `type … = record|choice`, `if`, `match`, `case`, `for`, `while`, `flow`, `with`, `collect`, a postfix `catch` ending the line, or a whole-RHS header after `=`) indents the body, whether the header sits at line start or under leading indentation; `else`/`elif`/`case` and closer lines dedent to their header's level; and lines ending in `(`, `[`, or `{` — a trailing comment included — continue inside the delimiter. The extension also auto-closes `(`, `[`, `{`, and quotes, and treats hyphens and dots as word characters. Bracket matching and an outline of word, record, choice, and alias definitions are included. The editor grammar breaks lines where the interpreter does: inside `()`, `[]`, and `{}` a newline, blank line, or comment line is whitespace anywhere, and outside them it ends the statement (`<...>` alone does not continue a line). The grammar recognizes statements line by line for highlighting, including `with` blocks under both the explicit `flow` seed and the fused form that drops `flow`, one-line flows written with `|>` on their own line or as a binding's right-hand side, `collect` as a keyword expression, one-line `if condition then value else value` expressions, comprehension `for`/`if` clauses inside list brackets, `...` as a splice operator, and `use std/<name>` standard-module imports. Inside a flow or with block, a step line may use `|>` — a leading pipe or pipes between steps; every segment is an ordinary step, exactly as if it stood on its own line. For highlighting, the grammar attaches a `|>` line to the statement line above it, so `square` followed by `|> double` and `|> print` on their own lines is one flow node; the same attachment applies to any preceding statement line, even outside a block. The Go interpreter remains the validator: it rejects a `|>` line outside a block with `flow-location`. Zed's language configuration has no on-enter rules, so the blank-line outdent the VS Code extension provides cannot be expressed there: Enter on a blank line clears the line's own indentation and re-indents the new line to the last non-blank line's level, a decrease pattern matching whitespace-only lines would outdent every newly created line, and the tree-sitter indent queries need block nodes the flat grammar does not have.

To enable `zhex fmt` and `zhex lsp` in Zed, add them to your Zed `settings.json`:

```json
{
  "lsp": {
    "zhex": {
      "binary": {
        "path": "zhex",
        "arguments": ["lsp"]
      }
    }
  },
  "languages": {
    "Zhex": {
      "language_servers": ["zhex"],
      "formatter": {
        "external": {
          "command": "zhex",
          "arguments": ["fmt"]
        }
      }
    }
  }
}
```

## Publishing the VS Code extension

Publishing to the Visual Studio Marketplace and Open VSX is a manual, opt-in step that only the repository owner performs. Nothing publishes automatically — pushes and pull requests never trigger a publish — and until the owner dispatches the publish workflow, the marketplace and registry listings do not exist.

The `.github/workflows/editors-publish.yml` workflow runs only on `workflow_dispatch`, only from `main`, and with read-only repository permissions. It takes two inputs:

- **`target`** — `dry-run` (the default), `vscode`, `openvsx`, or `all`. A dry run builds and verifies the VSIX and succeeds without publishing anything.
- **`version`** — optional; the run fails if it does not match `editors/vscode/package.json`.

Every run builds and tests the extension, packages the VSIX, verifies the bundled `extension/LICENSE`, and validates the pinned editor metadata with `TestEditorMetadataCoherence`. The publish steps require the repository secrets `VSCE_PAT` (Visual Studio Marketplace, through the local `vsce publish` CLI) and `OVSX_PAT` (Open VSX, through the pinned `ovsx@1.5.0` CLI); a missing secret fails the run loudly rather than skipping the publish.

Bump the pinned version across all five editor metadata files with `just editors-version <version>` (or `go run ./tools/editors-version <version>`); the helper refuses non-semver values and validates coherence with `TestEditorMetadataCoherence`.

Owner checklist for a first publish:

1. Confirm the publisher and namespace `desireco` on the Visual Studio Marketplace and Open VSX.
2. Add the `VSCE_PAT` and `OVSX_PAT` repository secrets with publish scopes.
3. Run `just editors-version <version>` to move the pinned editor version (currently `0.0.1`).
4. Dispatch **Publish editor packages** from `main` with `target` set to `vscode`, `openvsx`, or `all`.
5. Optionally open a Zed extension registry pull request; Vim/Neovim distribution stays through this repository (or vim.org).

The Zed extension is not published to Zed's registry — the local dev extension remains the supported install path until that owner step happens.

## Verification and maintenance

The same [highlight fixture](../editors/testdata/highlighting.zhex) exercises Vim/Neovim and VS Code, and the editor CI asserts that the Zed outline query lists each definition kind in it (word, record, choice, and alias). It includes qualified and hyphenated names, keyword-like names such as `if-ready`, string-contained `#` characters, escapes, a text block whose lines are all one string, subtraction, a `with` block, one-line flows (one on its own line, one as a binding's right-hand side), and pipe step lines inside a flow block (steps piped on one line, and a leading `|>` step). Tree-sitter has parse cases and highlight assertions, and CI parses every `.zhex` file Git tracks, so a file kept invalid on purpose would need excluding there.

Run the checks from the repository root:

```sh
vim -Nu NONE -n -es -S editors/vim/test/highlight.vim
nvim --headless -u NONE -n -S editors/vim/test/highlight.vim
npm --prefix editors/vscode test
```

A Go test in `internal/lang/editors_sync_test.go` additionally pins the Zed and VS Code indentation patterns to identical line behavior; it runs with the ordinary `go test ./...`.

With Tree-sitter CLI 0.26.9 installed:

```sh
cd editors/tree-sitter-zhex
tree-sitter test --config-path test/config.json
git -C ../.. ls-files '*.zhex' | sed 's|^|../../|' > /tmp/zhex-files
tree-sitter parse --grammar-path . --config-path test/config.json --quiet --paths /tmp/zhex-files
```

The grammar has an external scanner, `src/scanner.c`, which counts the open brackets to decide what a newline is, so whatever compiles `src/parser.c` compiles it too. It uses only what `tree_sitter/parser.h` offers, because Zed builds it for WebAssembly. With a bracket left open, as while typing, a following line that begins with `word`, `type`, `const`, `use`, `let`, `var`, `while`, `return`, or `defer` and a name ends the damage: no valid program has one inside brackets. `TestEditorTreeSitterLineBreaks` in `internal/lang` breaks every tracked Zhex file between all the tokens inside brackets and requires the grammar to read each variant the parser accepts; it skips when `tree-sitter` is not on `PATH` (`ZHEX_TREE_SITTER` names another command).

After changing the Tree-sitter grammar, run `tree-sitter generate --abi 14` and check in the generated `src/` files. Keep `queries/highlights.scm` and Zed's copy identical. Zed's manifest pins a commit containing the generated parser; update that revision when the grammar changes, then rerun the local preparation command. A commit cannot contain its own hash, so the revision moves in the commit after the grammar change: `TestZedGrammarPinContainsTheGrammar` in `internal/lang` fails `just test` while the pinned commit is older than the grammar, and `just publish` runs the bar before every push. The test skips in a shallow clone, where the pinned commit may be absent.

The editor workflow (`.github/workflows/editors.yml`) runs a credential-free `dry-run` job on pushes and pull requests: it builds the VS Code VSIX and checks the bundled `LICENSE`, builds the Vim archive and checks its generated help tags, and validates the Zed manifest and editor metadata. It has no live publish steps; live publishing is the separate, manually dispatched [publish workflow](#publishing-the-vs-code-extension).

The VS Code packaging tools pin a patched `minimatch` version through an npm override. Remove that override when `@vscode/vsce` directly uses a fixed release. Development dependencies are excluded from the VSIX; the MIT `LICENSE` is included.

The implementation follows the official [Vim/Neovim runtime](https://neovim.io/doc/user/syntax/), [VS Code TextMate](https://code.visualstudio.com/api/language-extensions/syntax-highlight-guide), and [Zed language extension](https://zed.dev/docs/extensions/languages) mechanisms.

The Tree-sitter grammar parses inline named record types and literals plus `let` destructuring patterns; the highlight queries mark inline record field names and destructuring fields/bindings, the corpus and shared highlight fixture cover them, and the Zed grammar pin moves to the grammar commit.

A comma-separated list takes one trailing comma, as in the interpreter (#311, #405): list, map, and inline record literals, call, constructor, and step arguments, word parameters, choice variant fields, generic and callable type arguments, inline record types, and destructuring patterns. The corpus holds each form beside the ones that stay errors: a comma alone, a double comma, and a trailing comma in an index, a match arm's bindings, `range`, or a word's own `-> Result<T, Error>`.
