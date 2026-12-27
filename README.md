# dotctl

Manage dotfile symlinks (Stow-style) and timestamped directory backups from one JSON file.

```sh
go install github.com/humbertovl/dotctl@latest   # or: go build -o dotctl .
dotctl init           # writes ~/.config/dotctl/config.json
dotctl status
```

## Commands

| Command | What it does |
|---|---|
| `dotctl init [-f]` | Write a starter config |
| `dotctl status` | Show the state of every link and the last backup of every entry |
| `dotctl link [name...] [-n] [-f]` | Create symlinks. Conflicts are skipped unless `--force`, which moves the existing file to `<target>.dotctl-bak-<time>` first |
| `dotctl unlink [name...] [-n]` | Remove symlinks that point at their configured source. Anything else is left alone |
| `dotctl adopt <path> --name N [--source rel]` | Move an existing config into `dotfiles_dir`, link it back and add the entry to the config |
| `dotctl backup [name...] [-n]` | Archive each entry to `<destination>/<name>/<name>-YYYYMMDD-HHMMSS.tar.gz` and prune down to `keep` |
| `dotctl backup list [name...]` | List existing archives |

`-n` / `--dry-run` shows what would happen without touching anything. Global `-c/--config` (or `$DOTCTL_CONFIG`) picks another config file. `link` exits 1 if any entry failed or conflicted. `backup` exits 1 if any entry failed.

## Config

Default location: `$DOTCTL_CONFIG`, then `$XDG_CONFIG_HOME/dotctl/config.json`, then `~/.config/dotctl/config.json`. You can edit it by hand at any time. Unknown fields are rejected, so typos are caught.

```json
{
  "dotfiles_dir": "~/dotfiles",
  "links": [
    { "name": "git",    "source": "git/.gitconfig",       "target": "~/.gitconfig" },
    { "name": "zed",    "source": "zed",                  "target": "~/.config/zed" },
    { "name": "claude", "source": "claude/settings.json", "target": "~/.claude/settings.json" }
  ],
  "backup": {
    "destination": "~/Backups/dotctl",
    "keep": 5,
    "entries": [
      { "name": "documents", "path": "~/Documents", "exclude": [".DS_Store", "node_modules", "cache/*"] }
    ]
  }
}
```

- `~` and `$VARS` are expanded everywhere.
- A link `source` that is relative resolves against `dotfiles_dir`. A `target` or backup `path` that is relative resolves against `$HOME`.
- A source can be a file or a whole directory.
- Each `exclude` glob is matched against the file's base name and against its path relative to the entry.
- `keep: 0` keeps every archive.
- You can keep the config itself in your dotfiles repo and symlink it. `dotctl` writes through the link.

## Layout

```
cmd/               cobra commands: load config → call internal → render
internal/config    JSON schema, load/save/validate, path resolution
internal/linker    symlink create/inspect/remove/adopt (returns results, never prints)
internal/backup    tar.gz archiving, listing, pruning (returns results, never prints)
internal/ui        plain terminal rendering; the place to plug in lipgloss
internal/paths     ~ / $VAR expansion and shortening
```

`linker` and `backup` return result structs rather than printing. A future bubbletea TUI can call them directly, and restyling only touches `internal/ui`.

## Tests

```sh
go test ./...
```

The file-operation tests run entirely inside `t.TempDir()`.

## License

[MIT](LICENSE)
