# 🌲 treeline

A git worktree manager TUI with Linear integration. Pick one of your Linear
issues and treeline creates a worktree on a branch named the way you want:

```
[feature|bugfix|hotfix|chore]/LMAP-142/slug-of-the-issue-title
```

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Bubbles](https://github.com/charmbracelet/bubbles) (table, viewport,
textinput, spinner, help), [Lip Gloss](https://github.com/charmbracelet/lipgloss),
and [BubbleZone](https://github.com/lrstanley/bubblezone) for mouse support.

## Install

With Homebrew:

```sh
brew install markcipolla/tap/treeline
```

Or with Go:

```sh
go install github.com/markcipolla/treeline@latest
```

or from a checkout: `go build -o treeline . && mv treeline ~/bin/` (anywhere
on your PATH). Go 1.24+ (the repo pins it via [mise](https://mise.jdx.dev) in
`mise.toml`).

## Shell integration (recommended)

The TUI can't change your shell's directory itself. Add this to `.zshrc`:

```sh
eval "$(treeline shell-init)"
```

then run `tl` instead of `treeline` — selecting a worktree with `enter`
drops you into it.

## Connect Linear

Treeline uses OAuth with PKCE. Create an OAuth application once at
[linear.app/settings/api/applications/new](https://linear.app/settings/api/applications/new)
with callback URL `http://localhost:9482/callback`, then either run:

```sh
treeline auth
```

or press `a` on the Issues tab inside the TUI. If your Linear app is a
public client the secret can be left empty (PKCE handles it).

Tokens are stored in `~/.config/treeline/config.json` (mode 0600). Linear
access tokens expire after 24 hours; treeline refreshes them automatically
using the refresh token.

## GitHub CI status

The table has a `CI` column (✓ passed, ✗ failed, ● running) for every
branch that has check runs on GitHub. It needs a token:

- If the [gh CLI](https://cli.github.com) is installed and logged in,
  treeline uses its token automatically — nothing to do.
- Otherwise press `g` in the TUI or run `treeline auth github` — OAuth
  device flow: enter a short code at github.com/login/device, no callback
  or secret involved.

## Usage

Run `treeline` (or `tl`) inside any git repository. One table shows your
Linear issues grouped by status (active work first), with each issue's
worktree, git state, and CI status inline; worktrees that don't belong to
an issue are grouped at the bottom.

| Key | On | Action |
| --- | --- | --- |
| `enter` | row with worktree | jump into worktree (quit + cd with `tl`) |
| `enter` | issue without worktree | create worktree for it and go in |
| `v` | issue row | issue details (scrollable) |
| `n` | — | manual entry: issue key or free-form branch |
| `ctrl+r` | manual entry | review a pull request (see [below](#reviewing-a-pull-request)) |
| `d` | row with worktree | remove worktree (`y` keep branch, `b` delete branch too) — confirming closes the modal, and the removal runs from the main screen (locked worktrees ask again, see [below](#locked-worktrees)) |
| `/` | — | filter the table |
| `r` | — | refresh issues, worktrees, and CI |
| `a` | — | connect / reconnect Linear |
| `g` | — | connect GitHub (CI) |
| `q` / `ctrl+c` | — | quit |

### Reviewing a pull request

On the new-worktree screen (`n`) type a pull request — `#123`, its URL, its
branch name, or anything else to search open PRs by (an issue key, say) — and
press `ctrl+r` (or click **review PR**). Treeline finds the PR with the
[gh CLI](https://cli.github.com), fetches its head commit as a local branch
(so a fork's PR works the same as one pushed to the repo), checks it out in a
worktree, and opens the agent pane with the review already asked:

```
Review pull request #123 — <title> (<url>). Read the diff with
`gh pr diff 123`, look for correctness bugs first, then report what you find.
```

### Locked worktrees

A worktree can be locked — claude locks the one it is working in, recording
a reason like `claude session encapsulated-shimmying-sparrow (pid 65825)`.
Git then refuses to remove it, and needs a second `--force` to be talked out
of it. The remove modal names the lock before you commit to anything, and if
git refuses anyway it comes back a second time with the buttons relabelled
`force remove` / `force remove + delete branch`, defaulting to cancel.
Forcing pulls the directory out from under whatever holds the lock, so a
claude session still working in there loses its files.

`treeline rm` does the same from the shell: it prints the lock reason and
asks, and `--force` answers yes to both that and the uncommitted-changes
prompt.

The mouse works too: click buttons and branch-type options; scroll the
table and detail view with the wheel.

`ctrl+q` cycles the panes: issues, claude, ide, git, shell. The claude and
shell panes run in the selected worktree and survive quitting — see
[Background sessions](#background-sessions).

### Layouts

How the panes are arranged follows the width of the terminal:

| Width   | Layout                                                                 |
| ------- | ---------------------------------------------------------------------- |
| < 110   | the issues table on its own                                            |
| 110–179 | issues as a strip on top; claude, ide, and the git pane over a shell   |
| 180–279 | four columns: issues, claude, ide, git over the shell                  |
| ≥ 280   | five columns: the shell gets one of its own                            |

The seams between panes drag with the mouse: press on the border between
two panes and pull to trade width between them. Each layout keeps its own
shape, and no pane can be pressed into a sliver.

In the stacked layout the issues strip collapses to a single line when
another pane has focus and grows back to half the screen when you `ctrl+q`
into it. As a column it stays full height, so the cards are always in view,
and it widens when you focus it — far enough to show every column of the
grid, never so far that the work panes stop being usable. A narrow issues
column drops the cells it can do without — PR, then ASSIGNEE, then REPO, then
WORKTREE and PRIORITY — to keep titles readable.

Every panel draws its own border and they sit flush, so the seam between two
of them is two lines thick. Sharing one line reads tighter, but then a rule
inside one panel — the issues grid's dividers — has to T-join the border of
the panel beside it, and a focused panel's highlight runs into its
neighbour's edge.

### The ide pane

A scaled-down port of [croft](https://github.com/vitali87/croft) sitting
between claude and git: a file explorer over the selected worktree beside
the open files, each in its own tab, syntax-highlighted, with a git gutter
marking the lines the worktree changed. `enter` unfolds a directory or opens
a file, `e` drops into an editable buffer, `ctrl+s` writes it back (and
refreshes the git pane), and `esc` climbs back out — editor → file → tree.
`o` in the git pane's file lists opens the selected file here. The wheel
scrolls whichever half the pointer is over, and a click opens what it lands
on.

The pane keeps its footing while claude edits the same worktree: the tree
re-reads, clean buffers follow the disk, and dirty ones are marked stale
rather than losing either side. A save onto a file that changed underneath
is refused — `r` reloads it, `R` overwrites — and unsaved edits pin the pane
so moving through the issues list can't discard them. Saves keep the file's
own tabs and line endings on every line the edit didn't touch.

| Key | Action |
| --- | --- |
| `↑` `↓` | move through the tree / the open file |
| `enter` | unfold a directory, open a file, edit the open file |
| `/` | tree: filter by path · file: find (`n`/`N` walk the matches) |
| `e` | edit the open file, starting at the line under the cursor |
| `ctrl+s` | save (`R` saves over a disk change, `r` reloads instead) |
| `[` `]` | previous / next tab |
| `x` | close the tab (`x` again drops unsaved edits) |
| `a` `R` `d` | tree: new file (`dir/` for a directory), rename, delete (`d` again) |
| `esc` | stop editing → back to the file → back to the tree |

### The git pane

Files mode puts the unstaged and staged lists side by side with the selected
file's diff underneath. Each of the three scrolls on its own: the wheel
moves whichever one the pointer is over, so reading down a long diff doesn't
drag the file lists with it. Without a mouse, `pgup`/`pgdn` (or
`shift+↑`/`shift+↓`) scroll the preview while `↑`/`↓` keep moving between
files.

| Key | Action |
| --- | --- |
| `↑` `↓` | move between files (the list follows the cursor) |
| `pgup` `pgdn` | scroll the diff preview, leaving the cursor put |
| `tab` `←` `→` | switch between unstaged and staged |
| `space` | stage / unstage the file |
| `enter` | hunk-by-hunk staging |
| `l` / `b` | commit log / branch diff vs the base |
| `c` | commit form (`ctrl+g` drafts a message with claude) |

`l` opens the commit log, which is laid out the same way: the commits on top
and the selected one's message and patch — diffstat first — underneath. The
wheel scrolls whichever of the two the pointer is over, `↑`/`↓` walk the
commits, `pgup`/`pgdn` (or `shift+↑`/`shift+↓`) scroll the patch, `r`
reloads and `b` switches to the whole branch diff. A merge is shown against
its first parent.

Drag with the mouse to select text anywhere in the pane — diff lines, file
names, log entries — and releasing copies it to the clipboard, the same as
in the claude and shell panes. Double-click a word to select and copy that
word on its own; paths, flags and qualified names (`internal/ui/term.go`,
`--dry-run`) come out whole, without the `+`/`-` a diff line starts with,
and dragging on from the double click extends the selection. A plain click
still selects a file, or a commit in the log.

### Where worktrees live

Inside the repo under `.worktrees/` (added to `.git/info/exclude`
automatically, so nothing shows up in `git status`):

```
myrepo/
├── .worktrees/
│   ├── LMAP-142-fix-login-redirect/   ← branch feature/LMAP-142/fix-login-redirect
│   └── LMAP-150-add-billing/
└── src/
```

New branches start from `origin`'s default branch when it's known, otherwise
`HEAD`. If the branch already exists it's checked out as-is.

## tide — the ide pane, standalone

The ide pane also ships as its own command. `scripts/install` puts it on PATH
beside treeline (or `go install ./cmd/tide`):

```
tide             # open the editor on the current directory
tide path/to/dir
```

Same keys, same look: the file tree, tabs, editing with auto-indent and
multi-cursor, ctrl+f / ctrl+g search, git gutters. ctrl+q quits — twice when
edits are unsaved.

## Background sessions

The claude and shell panes keep running after you quit. Where tmux is
installed, treeline starts them on a tmux server of its own — a dedicated
socket, its own config, no status bar and no prefix key — so quitting only
detaches: the claude in a worktree keeps its context, a dev server in the
shell pane keeps serving, and the next launch attaches straight back to
them. Switching between worktrees inside treeline works the same way, one
session per worktree per pane. Panes backed this way are marked `· tmux` in
the pane title.

Sessions outlive treeline, so there is a command to see and stop them:

```sh
treeline sessions                  # name, attached/detached, age, directory
treeline sessions kill LMAP-142    # any unambiguous fragment of the name
treeline sessions kill --all
```

To work in one full-screen instead of in the pane:

```sh
tmux -L treeline attach -t <name>          # detach again from another shell:
tmux -L treeline detach-client -s <name>   # (treeline's server has no prefix key)
```

Removing a worktree stops its sessions — nothing is left running in a
directory that no longer exists. Without tmux installed, panes behave as
they always did: the programs are killed when treeline exits. Set
`"persist_sessions": false` in the config to opt out.

## Config

`~/.config/treeline/config.json`:

```json
{
  "linear": { "client_id": "…", "client_secret": "…", "access_token": "…" },
  "branch_types": ["feature", "bugfix", "hotfix", "chore"],
  "slug_max_len": 48,
  "persist_sessions": true,
  "agent_command": "claude --dangerously-skip-permissions",
  "panes": { "ide": true, "git": true, "shell": false }
}
```

### Repos

Treeline works across multiple repositories: register each one (in-app via
`,` settings, or in the config) and every repo's worktrees appear in the
list; creating a worktree asks which repo it belongs to. Each repo can have
lifecycle hooks, run with `sh -c` inside the worktree with
`TREELINE_REPO`, `TREELINE_WORKTREE`, `TREELINE_BRANCH`, and
`TREELINE_ISSUE` in the environment:

```json
"repos": {
  "monorepo": {
    "path": "/Users/you/dev/monorepo",
    "setup": "./scripts/worktree-setup.sh",
    "setup_pane": true,
    "cleanup": "./scripts/worktree-teardown.sh"
  },
  "conductor": { "path": "/Users/you/dev/conductor" }
}
```

`setup` runs after a worktree is created (assign a port, create a
database); `cleanup` runs before one is removed (drop the database). By
default `setup` runs in the background; `setup_pane` (the "show setup in a
pane" checkbox in settings) runs it in a tab of the shell pane instead, so
a script that starts a dev server has somewhere to keep running — the tab
scrolls, takes keystrokes, and persists over tmux like the claude and
shell panes. The shell pane is tabbed either way: `ctrl+t` opens extra
shell tabs, `ctrl+←`/`ctrl+→` (or a click) switch between them, and each
tab is its own tmux session. The config lives at
`~/.config/treeline/config.json`.

`agent_command` is what the agent pane launches in each worktree, run with
`sh -c` (top field of the `,` settings screen); unset means
`claude --dangerously-skip-permissions`. `branch_types` controls the
type-picker options; `slug_max_len` caps the
slug generated from issue titles; `persist_sessions` (default on wherever
tmux is installed) keeps the claude and shell panes alive between launches —
see [Background sessions](#background-sessions). `panes` picks which of
the ide, git and shell panes show at launch (each defaults to on; toggle
them in `,` settings too); `I`, `G` and `S` on the issues list hide or show
them for the session, and the panes left take the room.
