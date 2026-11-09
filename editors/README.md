# Editor support

`vscode/` is a minimal VS Code extension (syntax highlighting, comment and bracket rules). To try it, copy or symlink
the folder into `~/.vscode/extensions/sable-language`. The grammar is plain TextMate JSON, so most editors that read
`.tmLanguage.json` (Sublime, Zed, GitHub linguist) can use `vscode/syntaxes/sable.tmLanguage.json` as is.

There is no language server yet. For diagnostics in an editor, run `sable check --json file.sb` on save; every
diagnostic has a stable code, exact ranges and, where possible, a help line.

## Language server

`sable lsp` speaks the Language Server Protocol on stdin/stdout and publishes diagnostics (error codes, exact ranges,
help text) as you type. Completion, hover and go-to-definition are not implemented. Examples:

- Neovim (0.11+): `vim.lsp.config('sable', { cmd = {'sable', 'lsp'}, filetypes = {'sable'}, root_markers = {'.git'} })` then `vim.lsp.enable('sable')`
  (add `vim.filetype.add({ extension = { sb = 'sable' } })`).
- Helix `languages.toml`: `[language-server.sable]` `command = "sable"` `args = ["lsp"]`, and a `[[language]]` entry with `name = "sable"`,
  `file-types = ["sb"]`, `language-servers = ["sable"]`.
- VS Code: use a generic LSP client extension configured with command `sable lsp` for language `sable`.
