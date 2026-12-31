# Zhex for Vim and Neovim

Syntax highlighting, filetype detection, buffer-local editing defaults, and `:help zhex` documentation for `.zhex` files.

This is a local package. It is not yet published to a Vim plugin registry; install it from a checkout or from the packaged archive.

## Features

- Detects `.zhex` files and enables `zhex` syntax highlighting for current keywords, types, word definitions, calls, numbers, strings, text blocks, texts with values, escapes, and comments.
- Sets four-space indentation (`expandtab`, `shiftwidth=4`, `softtabstop=4`, `tabstop=4`), `#` comment formatting, and hyphen/dot word characters.
- Formats through `zhex fmt` with `formatprg`, so `gq` (for example `gggqG`) formats the buffer when the `zhex` CLI is on `PATH`.
- Includes Vim help at `:help zhex`.

## Requirements

- Vim 8 or newer, or Neovim.
- Optional: the `zhex` CLI on `PATH` for `zhex fmt` and `zhex lsp`.

## Install from a checkout

From the repository root, link `editors/vim` into both editors' package directories:

```sh
just vim-install
```

Without `just`, run `sh editors/vim/install.sh`. The installer links the checkout into `~/.vim/pack/zhex/start/zhex` and `~/.local/share/nvim/site/pack/zhex/start/zhex` (Neovim uses `$XDG_DATA_HOME` when set). Keep the checkout at its current path. Repeating the command is safe; it refuses to replace a different existing plugin.

Alternatively, add the directory to your runtime path manually:

```vim
set runtimepath^=/absolute/path/to/zhex/editors/vim
filetype plugin on
syntax enable
```

Then generate help tags once:

```vim
:helptags /absolute/path/to/zhex/editors/vim/doc
```

## Plugin manager

With [vim-plug](https://github.com/junegunn/vim-plug), point the plugin at the `editors/vim` subdirectory of the monorepo:

```vim
Plug 'desireco/zhex', {'rtp': 'editors/vim'}
```

Run `:PlugInstall`, then `:helptags` is run for you by vim-plug. Restart Vim or Neovim and open a `.zhex` file; `:set filetype?` should report `zhex`.

## Install the packaged archive

Build the archive from the repository root:

```sh
just vim-package
```

Without `just`, run `sh editors/vim/package.sh`. The command writes `dist/editors/zhex-vim.tar.gz` with a top-level `zhex/` directory, generated `doc/tags`, and the MIT `LICENSE`.

Extract it into the Vim package directory:

```sh
mkdir -p ~/.vim/pack/zhex/start
tar -xzf dist/editors/zhex-vim.tar.gz -C ~/.vim/pack/zhex/start
```

For Neovim, use the Neovim data directory instead:

```sh
mkdir -p "${XDG_DATA_HOME:-$HOME/.local/share}/nvim/site/pack/zhex/start"
tar -xzf dist/editors/zhex-vim.tar.gz -C "${XDG_DATA_HOME:-$HOME/.local/share}/nvim/site/pack/zhex/start"
```

Restart the editor and open a `.zhex` file. `:help zhex` should open the plugin help.

## Language server

The `zhex` CLI also provides `zhex lsp` over stdio. In Neovim 0.11 or newer:

```lua
vim.lsp.config('zhex', {
  cmd = { 'zhex', 'lsp' },
  filetypes = { 'zhex' },
  root_markers = { 'zhex.mod', '.git' },
})
vim.lsp.enable('zhex')
```
