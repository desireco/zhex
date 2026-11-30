---
title: Editor support
description: Install local Zhex syntax support for Vim, Neovim, VS Code, or Zed.
section: Tools
order: 130
---

The repository includes local syntax support for Vim/Neovim, VS Code, and Zed. These packages provide syntax highlighting, and the VS Code and Zed packages also auto-indent Zhex blocks, close bracket pairs, and treat hyphens and dots as word characters. They do not provide language-server completion, live compiler diagnostics, or formatting.

Clone the repository to get the editor package sources, then follow the matching install steps below.

## Vim and Neovim

From the repository root, link the package into Vim and Neovim's local plugin directories:

```sh
just vim-install
```

Restart the editor and open a `.zhex` file. The install script refuses to replace an existing plugin directory that points elsewhere. To use the checkout directly, add its `editors/vim` directory to your runtime path and enable filetype plugins and syntax highlighting.

## VS Code

Build the local VSIX package with Node.js and npm:

```sh
cd editors/vscode
npm ci
npm run package
```

In VS Code, run **Extensions: Install from VSIX** and select `dist/editors/zhex-0.0.1.vsix` (relative to the repository root). Open a `.zhex` file; its language mode should be **Zhex**.

The extension indents block bodies after headers and outdents `else`/`elif`/`case` and closer lines through the same line patterns as Zed. Pressing Enter on a line that holds only the block's indentation outdents the new line one level, so a single-level body line lands the cursor at column 1.

## Zed

Prepare a dev-extension directory from the repository root:

```sh
just zed-prepare
```

The command writes `dist/editors/zed` and prints its full path. In Zed, open **Extensions**, choose **Install Dev Extension**, and select that directory. Zed may download its grammar build tools when needed; its development extension build has Rust and WASI SDK requirements.

The Zed package auto-indents block bodies through the line patterns shared with VS Code, closes bracket pairs, and shows an outline of word, record, choice, and alias definitions. Its language configuration has no on-enter rules, so the blank-line outdent the VS Code extension provides cannot be expressed there: Enter on a blank line clears the line's indentation and re-indents the new line to the last non-blank line's level. The Tree-sitter grammar supports editor parsing and highlighting; the Zhex interpreter remains responsible for checking indentation, scope, names, and types.
