# Zhex for Visual Studio Code

Language support for the Zhex programming language: `.zhex` file recognition, TextMate syntax highlighting, bracket auto-closing, and smart indentation.

## Status

This extension is not yet published to the Visual Studio Marketplace. The local VSIX build works today; build and install it from the repository as described below.

## Features

- Recognizes `.zhex` files as the **Zhex** language.
- Highlights current keywords, types, word definitions, calls, numbers, strings, text blocks, texts with values, escapes, and `#` comments.
- Sets four-space indentation defaults for Zhex files.
- Auto-closes `(`, `[`, `{`, and quote pairs outside strings and comments.
- Indents block bodies after headers such as `word`, `type ... = record|choice`, `if`, `match`, `case`, `for`, `while`, `flow`, `with`, and postfix `catch`, dedents `else`/`elif`/`case` and closing lines, continues inside open `(`/`[`/`{` delimiters, and outdents Enter on a blank indented line.
- Treats hyphens and dots as word characters.

## Requirements

- Visual Studio Code 1.85.0 or newer.
- Optional: the `zhex` CLI on your `PATH` for formatting (`zhex fmt`) and language-server features (`zhex lsp`, including live diagnostics, hover, go-to-definition, document symbols, completion, and formatting).

## Install

### From a local VSIX

From the repository root, using a current Node.js LTS release and npm:

```sh
cd editors/vscode
npm ci
npm test
npm run package
```

The package is written to `dist/editors/zhex-<version>.vsix`, where `<version>` comes from `editors/vscode/package.json`.

Install it in VS Code with **Extensions: Install from VSIX** and select the file, or from the repository root run:

```sh
code --install-extension dist/editors/zhex-<version>.vsix
```

Open a `.zhex` file and confirm the language mode is **Zhex**.

### Formatting and language server

The extension provides syntax highlighting and editor configuration. Formatting and LSP features ship in the `zhex` CLI:

- `zhex fmt [-w|--write] [--check] [path...]` formats Zhex source canonically.
- `zhex lsp` runs a Language Server Protocol server over stdio.

Wire `zhex fmt -w <file>` as a formatter task and a generic stdio LSP client extension to `zhex lsp` for the `zhex` language ID. See the repository's `docs/editors.md` for configuration snippets and the full editor support documentation:

https://github.com/desireco/zhex

## License

MIT. See the `LICENSE` file included with this extension.
