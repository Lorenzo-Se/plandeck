# plandeck

See where a software project stands from one file in its repository: what is done, what runs, what can start now, and what builds on what. A board and a dependency graph in the browser, live from the file, plus `plandeck next` for the terminal and for coding agents.

```
docs/roadmap.toml ──► plandeck next     T.4  Offline mode for the tablet …
                  ├─► plandeck check    silent, or one line per problem
                  └─► plandeck serve    Board · Graph in the browser, updates on every save
```

**The idea:** the state of a project belongs next to its code, in a file that people and coding agents both read and write. No issue tracker, no database, nothing installed in the project. plandeck only reads the file and computes the rest: which tasks are ready, which wait and for what, the critical path.

## Requirements

macOS on Apple Silicon, or Windows (x64, ARM64).

## Installation

```sh
brew install lorenzo-se/plandeck/plandeck
```

On Windows:

```powershell
winget install LorenzoSe.plandeck
```

Or from source (Go 1.27, Node.js 22.12 or later):

```sh
git clone https://github.com/Lorenzo-Se/plandeck.git
cd plandeck
make build
ln -s "$PWD/plandeck" "$(brew --prefix)/bin/plandeck"
```

The binary contains the web view; Node.js is only needed to build it.

## The file

`plandeck init` creates `docs/roadmap.toml` in the current folder. A roadmap is a list of groups, each with its tasks in order:

```toml
[[group]]
name = "Plan 3: Harvest sharing"
plan = "docs/plans/3-harvest.md"     # optional

[[group.task]]
id = "H.6b"
title = "Garden admin: edit members, plots and seasons"
status = "running"
note = "Tasks 51–60, branch plan-3-admin-edit"

[[group.task]]
id = "H.7"
title = "Offers across the gardens of a town"
status = "open"
needs = ["T.4", "T.7"]
after = ["H.6b"]
```

| Key | Meaning |
|---|---|
| `id` | Unique, no spaces, always a quoted string |
| `title` | One line |
| `status` | `open`, `running` or `done` |
| `needs` | Technical dependencies: the work would fail without them. A `running` or `done` task whose `needs` are not done is an error |
| `after` | Order by decision: finish a branch first, review first. Starting earlier is allowed; plandeck shows the skipped order |
| `note` | Anything else: branch, task range, remarks |

A task is **ready** when it is open and everything in `needs` and `after` is done, otherwise it **waits**.

## Commands

| Command | Effect |
|---|---|
| `plandeck next` | One line per ready task: `id  title` |
| `plandeck check` | Validate the file. Silent with exit 0 when it is fine, otherwise one line per problem (syntax with line number, unknown keys and ids, duplicates, `needs` not done, cycles) and exit 1 |
| `plandeck serve` | Open the board and the graph in the browser. Runs in the foreground; Ctrl-C ends it |
| `plandeck init` | Create `docs/roadmap.toml` with an example group and print the paragraph for `AGENTS.md`. Refuses if the file exists |
| `plandeck help` | Usage |

`next`, `check` and `serve` use `docs/roadmap.toml` in the current folder or the nearest parent.

## Web view

`plandeck serve` listens on `127.0.0.1` only, on a port derived from the project's path (20000–29999), so the browser keeps your settings per project. If that port is taken, it uses a free one.

- **Graph** (start tab): tasks in columns by longest path, `needs` solid, `after` dashed, the critical path in orange. Edges that another path already implies are left out; a `needs` edge only when a path of `needs` edges covers it, since an `after` rule may be skipped. Pan and zoom; **Show done** adds the done tasks, **List** shows a sidebar with running and ready tasks. Both switches are remembered.
- **Board**: Waiting · Ready · Running · Done, with what each waiting task waits for and a hint when a task skipped its `after` order.
- **Group**: the select in the header shows one group instead of all. The graph then adds the direct prerequisites from other groups, faded and with their group, so you see what the phase still waits for; board and list show only the group's tasks.
- **Branches**: in a git repository the view also shows what the other worktrees changed in their copy of the roadmap, including changes that are not committed yet. That covers status, new and removed tasks, titles, notes, groups and dependencies. Only what a branch changed since it split off counts, so an old worktree does not bring back tasks deleted since. A task a branch changed names it ("running in plan-a"). The **Branches** button in the header chooses which worktrees to include. Conflicts between branches, and worktrees whose file is invalid, appear as notices above the view. `next` and `check` still read only the file of the current folder.
- **Both**: click a task to highlight what it builds on and what waits for it, and to see its note and plan. Click again or press Esc to clear.

The page updates on every save. If the file is invalid, it shows the problems from `check` above the last valid state.

## For coding agents

The skill in [`skills/plandeck`](skills/plandeck/SKILL.md) teaches agents the format and the rules: use `plandeck next`, set `running` after you approved their proposal and `done` after you approved the result, choose `needs` or `after` by meaning, and run `plandeck check` after every change. To use it with Claude Code:

```sh
# installed with Homebrew
ln -s "$(brew --prefix)/share/plandeck/skills/plandeck" ~/.claude/skills/
# from a clone of this repository
ln -s "$PWD/skills/plandeck" ~/.claude/skills/
```

On Windows, copy the skill from the winget package, since symlinks need admin rights or developer mode there. Copy it again after `winget upgrade`:

```powershell
$skill = Get-Item "$env:LOCALAPPDATA\Microsoft\WinGet\Packages\LorenzoSe.plandeck*\plandeck-*\skills\plandeck" | Select-Object -Last 1
New-Item -ItemType Directory -Force "$env:USERPROFILE\.claude\skills" | Out-Null
Copy-Item -Recurse -Force $skill.FullName "$env:USERPROFILE\.claude\skills\"
```

`plandeck init` prints a paragraph for the project's `AGENTS.md` that points agents to the file, the skill and these rules.

## Layout

```
main.go, init.go              commands
internal/roadmap/             parse, check, model: states, ancestors, columns, critical path
internal/server/              web server, live updates via server-sent events
web/                          React view (Vite, Tailwind, shadcn/ui, React Flow), embedded into the binary
skills/plandeck/              agent skill
testdata/gardenshare/         an example roadmap used by the tests
```

## Development

```sh
make test                          # go test ./...
make build                         # web view, then the binary
make release VERSION=v0.1.0        # dist/plandeck-v0.1.0-darwin-arm64.tar.gz, -windows-amd64.zip, -windows-arm64.zip and their SHA-256
```

All logic lives in Go; the web view only displays the model it receives.

## Limitations

- The board sorts tasks by their order in the file; the file has no dates, so "Done" shows the last task in the file on top, not the last one finished.
- The graph layout is simple (longest path, barycenter ordering, edges routed around tasks where possible). Large roadmaps get wide.
- Prebuilt for macOS on Apple Silicon and Windows (x64, ARM64).

## License

[MIT](LICENSE)
