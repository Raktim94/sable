# Editor support

`vscode/` is a minimal VS Code extension (syntax highlighting, comment and bracket rules). To try it, copy or symlink
the folder into `~/.vscode/extensions/sable-language`. The grammar is plain TextMate JSON, so most editors that read
`.tmLanguage.json` (Sublime, Zed, GitHub linguist) can use `vscode/syntaxes/sable.tmLanguage.json` as is.

There is no language server yet. For diagnostics in an editor, run `sable check --json file.sb` on save; every
diagnostic has a stable code, exact ranges and, where possible, a help line.
