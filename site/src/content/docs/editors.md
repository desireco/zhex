---
title: Editor support
description: Install local Zhex syntax support for Vim, Neovim, VS Code, or Zed.
section: Tools
order: 130
---

The repository includes local syntax support for Vim/Neovim, VS Code, and Zed. These packages provide syntax highlighting — including the `collect` keyword, comprehension clauses, and the `...` splice operator — and the VS Code and Zed packages also auto-indent Zhex blocks (including `collect` headers), close bracket pairs, and treat hyphens and dots as word characters. The `zhex` CLI also ships a canonical formatter (`zhex fmt`) and a Language Server Protocol server (`zhex lsp`) that work with any editor supporting external formatters or LSP over stdio.

Clone the repository to get the editor package sources; none of the packages is published to an editor marketplace or registry yet. Follow the matching install or local-package steps below. Publishing the VS Code extension is a deliberate, manual, owner-only step — see [Publishing the VS Code extension](#publishing-the-vs-code-extension) below.

## Formatting and language server

With `zhex` on your `PATH`:

- **`zhex fmt [-w|--write] [--check] [path...]`** — canonical source formatter. Reads standard input to standard output when no path (or `-`) is given, formats files or directories in place with `-w`/`--write`, and exits nonzero without modifying files when `--check` finds unformatted source. It prints `collect` entries at four-space indentation and splices as `...expr` with no space after the ellipsis. Comprehensions keep their bracket source form with canonical spacing and preserve multiline layout inside the open `[` delimiter.
- **`zhex lsp`** — Language Server Protocol server over stdio. Provides live checker diagnostics with catalog codes and learn URLs, hover signatures with what a word needs from outside and its `##` doc comments, go-to-definition across sibling modules and into embedded `std/<name>.zhex` locations, document symbols, completions (including `math.` members and `use std/` module names), and document formatting. Hover, go-to-definition, and completions include comprehension loop bindings on the same line and across multiline comprehensions. Definition targets inside embedded standard modules are virtual `std/<name>.zhex` paths, so editors cannot open them as files in v1; hover shows the signature and `##` doc.
- **`zhex doc <file.zhex|std/<name>>`** — renders the public words and constants of a file, or of a shipped standard module, as Markdown on standard output: qualified signatures with effective types, each followed by [what it needs from outside](words-and-flows.html#what-a-word-needs-from-outside) and its `##` doc, with `## >` doctest examples shown as fenced transcripts; private declarations are omitted, and undocumented public declarations are advisory report lines on standard error. `--report=json` gives the same as one JSON object.

## Vim and Neovim

From the repository root, link the package into Vim and Neovim's local plugin directories:

```sh
just vim-install
```

Without `just`, run `sh editors/vim/install.sh`. The installer links the checkout into `~/.vim/pack/zhex/start/zhex` and `${XDG_DATA_HOME:-$HOME/.local/share}/nvim/site/pack/zhex/start/zhex`, keeps the checkout at its current path, and refuses to replace a different existing plugin.

To package the plugin as an archive instead, run `just vim-package` (or `sh editors/vim/package.sh`) to write `dist/editors/zhex-vim.tar.gz`, then extract it into `~/.vim/pack/zhex/start` or `~/.local/share/nvim/site/pack/zhex/start`:

```sh
mkdir -p ~/.vim/pack/zhex/start
tar -xzf dist/editors/zhex-vim.tar.gz -C ~/.vim/pack/zhex/start
```

For Neovim, use `${XDG_DATA_HOME:-$HOME/.local/share}/nvim/site/pack/zhex/start` as the extraction directory. The archive includes generated help tags, the MIT `LICENSE`, and `:help zhex` documentation (`editors/vim/doc/zhex.txt`); `editors/vim/README.md` covers the same steps. With vim-plug, use `Plug 'desireco/zhex', {'rtp': 'editors/vim'}`.

Restart the editor and open a `.zhex` file. To use the checkout directly, add its `editors/vim` directory to your runtime path and enable filetype plugins and syntax highlighting. The filetype plugin sets `formatprg=zhex fmt`, so `gq` (for example `gggqG` for the whole buffer) formats through `zhex fmt`.

In Neovim 0.11+, enable the built-in LSP client for `zhex lsp`:

```lua
vim.lsp.config('zhex', {
  cmd = { 'zhex', 'lsp' },
  filetypes = { 'zhex' },
  root_markers = { '.git' },
})
vim.lsp.enable('zhex')
```

## VS Code

Build the local VSIX package with Node.js and npm:

```sh
cd editors/vscode
npm ci
npm test
npm run package
```

The package is written to `dist/editors/zhex-<version>.vsix`, where `<version>` comes from `editors/vscode/package.json` (currently `0.0.1`). The MIT `LICENSE` is bundled in the VSIX. The extension is not yet published to the Visual Studio Marketplace; the publish path is a manual, opt-in workflow described below.

In VS Code, run **Extensions: Install from VSIX** and select `dist/editors/zhex-<version>.vsix` (relative to the repository root). Open a `.zhex` file; its language mode should be **Zhex**.

The extension indents block bodies after headers and outdents `else`/`elif`/`case` and closer lines through the same line patterns as Zed. Pressing Enter on a line that holds only the block's indentation outdents the new line one level, so a single-level body line lands the cursor at column 1.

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

Prepare a dev-extension directory from the repository root:

```sh
just zed-prepare
```

The command writes `dist/editors/zed` and prints its full path. The extension directory includes the MIT `LICENSE`; it has not yet been published to Zed's extension registry, so the local dev extension is the supported install path. In Zed, open **Extensions**, choose **Install Dev Extension**, and select that directory. Zed may download its grammar build tools when needed; its development extension build has Rust and WASI SDK requirements.

The Zed package auto-indents block bodies through the line patterns shared with VS Code (including `collect` headers), closes bracket pairs, and shows an outline of word, record, choice, and alias definitions. Its language configuration has no on-enter rules, so the blank-line outdent the VS Code extension provides cannot be expressed there: Enter on a blank line clears the line's indentation and re-indents the new line to the last non-blank line's level. The Tree-sitter grammar supports editor parsing and highlighting, including `collect` as a keyword, comprehension `for`/`if` clauses, `...` as a splice operator, inline named record types and literals (fields highlighted as properties), `let` destructuring patterns, and `use std/<name>` standard-module imports; the Zhex interpreter remains responsible for checking indentation, scope, names, and types.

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

Nothing publishes automatically: pushes and pull requests never trigger a publish, and no marketplace or registry listing exists yet. Publishing the VS Code extension to the Visual Studio Marketplace and Open VSX is a manual, opt-in step the repository owner performs by dispatching the `editors-publish.yml` GitHub workflow from `main`. Its default `dry-run` target builds and verifies the VSIX without publishing; the `vscode`, `openvsx`, and `all` targets need the repository secrets `VSCE_PAT` and `OVSX_PAT`, and a missing secret fails the run loudly instead of skipping the publish. The optional `version` input fails the run when it does not match `editors/vscode/package.json`.

Bump the pinned version across all editor metadata files with `just editors-version <version>` before a release run. Until the owner first dispatches the workflow, install from a local VSIX or dev extension as described above; the Zed registry listing and Vim/vim.org distribution are separate owner steps. The publishing mechanics are documented in detail in [the repository's editors guide](https://github.com/desireco/zhex/blob/main/docs/editors.md).
