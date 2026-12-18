# Lazy Jujutsu

A LazyGit-inspired (copy) TUI for Jujutsu. _cough_ _cough_ — "Imitation is the sincerest form of flattery."

Searching for a [LazyGit](https://github.com/jesseduffield/lazygit) alternative for Jujutsu made me realize I use way too many LazyGit features. I really think they figured out the optimal UI for version control.

Every tool listed in the Jujutsu [community-built tools](https://www.jj-vcs.dev/v0.47.1/community_tools/) misses something for my day-to-day use. So I built this with the help of AI tools.

[jjui](https://github.com/idursun/jjui) is my only other jj tool. Since a [lazyjj](https://github.com/Cretezy/lazyjj) already exists, this one is `lj`.

`lj` requires `jj` version 0.47.0 or later.


## Installation

- Install binary from Releases tab
- Install via homebrew `brew install --cask palaniraja/tap/lj`

I've tested `lj` on macOS (Intel and Apple Silicon) and Debian (ARM64).


### Screenshot

<p align="center"><img src="https://gist.github.com/user-attachments/assets/e3af6c7e-11a8-405c-b07e-aa6c01b70e14" alt="lj-screenshot"></p>


## Features

### Files
- Browse and preview diffs.
- Mark files or directories.
- Commit marked changes.
- Amend, absorb.
- Discard changes.
- View file history.

### Change history
- Reword, split, squash, cherry-pick, reorder, abandon.
- Start or edit a change.
- Rebase the working copy.
- Fold and expand history.

### Partial commits
- Pick hunks or lines in lj or JJ's editor.
- Commit lines across files.

### Bookmarks and remotes
- Resume or start a change from a bookmark.
- Manage bookmarks and tags.
- Track remotes.
- Fetch and push.
- Follow the nearest bookmark.

### Workspaces
- List, switch, create, delete workspaces.
- Update a stale workspace.

### General
- Search and filter panes.
- Inspect the command log.
- Customize themes and colors.
- Run custom commands.

## Keybindings

Keys apply in the pane named in the Scope column. `?` opens this list and searches it.

### Navigation

| Key | Action | Scope |
| --- | --- | --- |
| `1`–`5` | Focus Status, Files, Bookmarks, Changes, Command log | Global |
| `0` | Focus Preview | Global |
| `Tab` | Cycle panes or switch review sides | Global |
| `z` | Zoom or unzoom the focused pane | Global |
| `-` | Minimize or restore the focused pane | Global |
| `Enter` | Open files or the next view level | Files, Bookmarks, Changes |
| `Esc` | Return to the previous view | Revision files, Bookmark history |
| `@` | Jump to the working-copy change | Global |
| `,` `.` `<` `>` | Page, scroll to top, or scroll to bottom | Global |

### Files

| Key | Action | Scope |
| --- | --- | --- |
| `Space` | Mark a file or directory | Files, Revision files |
| `c` | Commit marked lines or whole files | Files |
| `h` | Pick hunks to commit | Files, working-copy Preview |
| `a` | Amend the parent with marked files | Files |
| `A` | Absorb marked edits into mutable ancestors | Files |
| `d` | Discard changes to the selected path | Files, Revision files |
| `g` | Restore selected paths from a picked revision | Revision files |
| `s` | Split marked files into a new change | Revision files |
| `m` | Move marked changes into `@` | Revision files |
| `r` | Check out marked file versions into `@` | Revision files |
| `H` | Show history of the highlighted file | Files, Revision files |
| `V` | Toggle full tree or changed files | Revision files |
| `E` | Edit the selected file with `ui.editor` | Files, Revision files |
| `M` | Resolve a conflict with `ui.merge-editor` | Files, Revision files |
| `[` `]` | Switch the Files pane tab | Files, Workspaces |

### Changes and history

| Key | Action | Scope |
| --- | --- | --- |
| `n` | Start a new working copy on the focused change | Changes, Bookmark history |
| `e` | Edit the focused change as the working copy | Changes, Bookmark history |
| `C` | Cherry-pick the focused change or marked stack | Changes, Bookmark history |
| `S` | Squash marked changes or the focused change into the parent | Changes |
| `s` | Split the working copy interactively | Changes |
| `d` | Abandon the focused change | Changes |
| `r` | Reword the focused change | Changes |
| `R` | Rebase the working-copy branch onto a revision | Changes, Bookmarks |
| `Ctrl+J` `Ctrl+K` | Move the focused change down or up | Changes |
| `Space` | Toggle a mark on the focused change | Changes, Bookmark history |
| `K` `J` `Shift+↑` `Shift+↓` | Mark a range up or down | Changes, Bookmark history |
| `g` | Reset the working copy onto the focused revision | Bookmarks, Changes, Bookmark history |
| `V` | Show the change summary in Preview | Bookmarks, Changes, Bookmark history |
| `L` | Load another history batch | Changes, Bookmark history |
| `D` | Toggle revision details | Changes |
| `Left` `Right` | Fold or expand linear ancestors | Changes |
| `T` | Create a tag on the focused revision | Changes, Bookmark history |
| `[` `]` | Switch the history tab | Changes, Command log |

### Bookmarks

Badges: `@-1` = one commit behind `@`. `origin +2/-1` = two ahead, one behind tracked remote.

| Key | Action | Scope |
| --- | --- | --- |
| `Space` | Resume a change or start a new working copy | Bookmarks |
| `n` | Create a local bookmark or tag | Bookmarks |
| `r` | Rename a local bookmark | Bookmarks |
| `d` | Delete a tag or delete/forget a bookmark | Bookmarks |
| `u` | Track or untrack a remote bookmark | Bookmarks |
| `t` | Move the nearest local bookmark to `@-` | Bookmarks |
| `m` | Filter or manage remotes (`n` add, `e` edit, `d` delete) | Bookmarks |
| `f` | Fetch a remote | Bookmarks |
| `P` | Push the focused bookmark or tag | Bookmarks |
| `U` | Update a stale workspace | Global |
| `[` `]` | Switch the bookmark tab | Bookmarks |

### Preview and selection

| Key | Action | Scope |
| --- | --- | --- |
| `d` | Toggle the diff | working-copy Preview |
| `n` `p` | Next or previous file or search match | working-copy Preview |
| `N` | Previous text match | Preview, Status, Command log |
| `v` | Toggle line or range selection | Preview, Status, lists |
| `Shift+↑` `Shift+↓` | Extend the text line selection | Preview, Status |
| `y` | Copy the current line or selection | Global |
| `Ctrl+O` | Copy the full commit ID | Global |
| `Ctrl+Meta+O` | Copy the full change ID | Global |
| `i` | Toggle internal commands | Command log |
| `Ctrl+S` | Filter by path, author, metadata, or lines | Files, Bookmarks, Changes |
| `u` `r` | Undo or restore the latest repository operation | Command log (operations) |

### Global

| Key | Action | Scope |
| --- | --- | --- |
| `/` | Search the focused pane | Global |
| `?` | Help and keybindings | Global |
| `x` | Custom commands | Global |
| `Ctrl+R` | Refresh the workspace | Global |
| `q` `Ctrl+C` | Quit | Global |

## Build and run

```sh
make build
./bin/lj -repo /path/to/workspace
```

Omit `-repo` inside a Jujutsu workspace.

- `make install` — release binary to `~/.local/bin` (set `PREFIX` or `BINDIR` to override).
- `make release` — macOS binaries for Apple Silicon and Intel in `dist/`.
- `make clean` — remove local build files.

Version format: `<tag>-<commits>-<change-id>`, plus `-dirty` when Git reports local changes.

## Configure

Config path: `~/.config/lj/config.toml`, or `$XDG_CONFIG_HOME/lj/config.toml` if set. Restart `lj` after changes.

### History limit

Changes and revision history load up to 100 commits by default.

```toml
history_limit = 150
```

### Auto tug (follow nearest bookmark)

Move the nearest local bookmark to the change you leave on commit. Enable in Bookmarks with `t`.

```toml
[bookmarks]
follow_nearest = true
follow_flash = false
```

Follow defaults to off. The highlight defaults to on.

### Themes & override colors

Override one color without defining a theme:

```toml
[colors]
badge = "yellow"
badge_dim = false
```

To keep multiple themes, define each theme by name. Select one theme in `[colors]`:

```toml
[themes."Warm Night"]
badge = "#c0a060"
badge_dim = false
active_border = "green"
cursor_background = 238

[themes.cool-blue]
badge = "aqua"
active_border = "blue"

[colors]
theme = "Warm Night"
metadata = "gray"
```

Names can contain hyphens or spaces. Quote names that contain spaces. Share a theme by copying its `[themes.name]` section.

Settings apply in this order: app defaults, the selected theme, then individual `[colors]` overrides. You can omit `theme` entirely.

| Setting | Controls | Default |
| --- | --- | --- |
| `badge` | Tracked and follows badges | `"yellow"` |
| `badge_dim` | Dim attribute for these badges | `true` |
| `active_border` | Active pane borders and titles | `"green"` |
| `inactive_border` | Inactive pane borders and titles | `"gray"` |
| `search` | Active search borders and titles | `"aqua"` |
| `metadata` | Input labels, placeholders, and form metadata | `"gray"` |
| `cursor_background` | Cursor and copy-selection backgrounds | `238` |
| `marked_background` | Marked-row backgrounds | `234` |

Color values accept: named colors (`"yellow"`, `"aqua"`), `"default"`, xterm color indexes (`0`–`255`), or quoted hex values (`"#c0a060"`).

`badge_dim` accepts only `true` or `false`. Invalid colors or unknown theme names produce a configuration warning.

Existing `[selection]` background settings still work. Selected themes and `[colors]` overrides take priority. These settings do not change JJ's native graph or diff colors.

### External commands

Press `x` to select a command.

```toml
[[commands]]
label = "Show author"
scope = "changes"
key = "V"
mode = "capture"
argv = ["jj", "log", "-r", "{change_id}", "-T", "author.name() ++ ' <' ++ author.email() ++ '>\n'"]

[[commands]]
label = "Diff in Delta"
scope = "changes"
key = "D"
mode = "terminal"
argv = ["sh", "-c", 'jj --no-pager --color=never diff --git -r "$1" | delta', "lj-delta", "{commit_id}"]

[[commands]]
label = "Open PR"
scope = "bookmarks"
key = "G"
argv = ["gh", "pr", "view", "--web", "{bookmark}"]

[[commands]]
label = "Flatten from bookmark"
argv = ["jj", "restore", "--from", "{from}", "--into", "{to}"]
inputs = [
  { name = "from", title = "From bookmark", type = "bookmark" },
  { name = "to", title = "To revision", type = "revision" },
]
```

**Supported:**
- Scopes: `global`, `bookmarks`, `changes`
- Placeholders: `{bookmark}`, `{remote}`, `{change_id}`, `{change_ids}`, `{commit_id}`, `{repo_root}`, `{diff_base}`, `{diff_head}`
- Modes: `capture`, `terminal`, `log`
- `inputs` for prompts
- `TCELL_KEYBOARD_PROTOCOL` override
