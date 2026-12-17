# plandeck

**Your project's roadmap as one TOML file in the repository: a live board and dependency graph in the browser, and `plandeck next` for you and your coding agents.**

[![test](https://github.com/Lorenzo-Se/plandeck/actions/workflows/test.yml/badge.svg)](https://github.com/Lorenzo-Se/plandeck/actions/workflows/test.yml)
[![release](https://img.shields.io/github/v/release/Lorenzo-Se/plandeck)](https://github.com/Lorenzo-Se/plandeck/releases/latest)
[![go](https://img.shields.io/github/go-mod/go-version/Lorenzo-Se/plandeck)](go.mod)
[![platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Windows-blue)](#installation)
[![license](https://img.shields.io/github/license/Lorenzo-Se/plandeck)](LICENSE)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/graph-dark.png">
  <img alt="The graph of an example roadmap: open tasks in columns by dependency, the critical path in orange, a task running in another worktree" src="docs/images/graph-light.png">
</picture>

## Why

- **The state of a project belongs next to its code.** `docs/roadmap.toml` says what is done, what runs and what builds on what. People and coding agents both read and edit it, and it is reviewed and versioned like everything else.
- **plandeck computes the rest.** It works out which tasks are ready, which wait and for what, and the critical path to the end. It shows all of that live as you save.
- **Made for agents working in parallel.** Every agent in its own git worktree updates its copy of the roadmap. The board on your main checkout already shows those changes, before anything is merged.
- **Nothing to run or host.** One binary reads one file and serves the view on `127.0.0.1`. There is no database, no account and nothing installed in your project.

## Quick start

```sh
brew install lorenzo-se/plandeck/plandeck   # Windows: see Installation

cd your-project
plandeck init     # creates docs/roadmap.toml with an example
plandeck serve    # opens board and graph in the browser, live
plandeck next     # lists what can start now
```

## What you get

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img alt="The board: waiting, ready, running and done, each waiting task with what it waits for" src="docs/images/board-light.png">
</picture>

- **Graph** (start tab):
  - The tasks sit in columns by their longest path. `needs` edges are solid, `after` edges dashed, and the critical path is orange.
  - Edges that another path already implies are left out. A `needs` edge is left out only when a path of `needs` edges covers it, since an `after` rule may be skipped.
  - **Show done** adds the finished tasks, and **List** opens a sidebar with the running and ready tasks.
- **Board**: Waiting · Ready · Running · Done. Each waiting task shows what it waits for, and a task that skipped its `after` order gets a hint.
- **Groups**: the select in the header shows one group, for example one phase, instead of all. The graph then adds the prerequisites the group needs from other groups, faded and labelled with their group, so you see what the phase still waits for.
- **Worktrees**: in a git repository, the view also shows what the other worktrees changed in their copy of the roadmap, uncommitted changes included. This covers status, new and removed tasks, titles, notes, groups and dependencies.
  - Only what a branch changed since it split off counts, so an old worktree does not bring back tasks deleted since.
  - A changed task names its branch ("running in offline-mode").
  - **Branches** in the header lists every worktree with its changed files (git status, refreshed every 2 s) and chooses which worktrees' roadmaps to include.
  - Conflicts between branches, worktrees whose file is invalid, and drift between the roadmap and Claude Code sessions (a task running with no session in its worktree, a session working where no task runs) appear as notices above the view.
- **Sessions**: live Claude Code sessions (from the local logs in `~/.claude/projects`, active in the last 2 hours) appear at their worktree in **Branches** and at the running tasks of that worktree: whether the agent works or waits for you, its current tool, running sub-agents and last activity, never prompts or commands. A task with sessions gets a ring around its state dot: grey while they wait, a turning blue arc while one works (still and blue with reduced motion). The **Sessions** switch hides them, for example while you share your screen.
- **Everywhere**: click a task to highlight what it builds on and what waits for it, and to see its note and plan. Press Esc to clear. Graph, board and switches update on every save and are remembered per project.

## The file

A roadmap is a list of groups, each with its tasks in order:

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

A task is **ready** when it is open and everything in `needs` and `after` is done, otherwise it **waits**. A complete example is [`testdata/gardenshare`](testdata/gardenshare/docs/roadmap.toml).

## Commands

| Command | Effect |
|---|---|
| `plandeck next` | One line per ready task: `id  title` |
| `plandeck check` | Validate the file. Silent with exit 0 when it is fine. Otherwise one line per problem and exit 1. Problems are syntax errors with line numbers, unknown keys and ids, duplicates, `needs` that are not done, and cycles |
| `plandeck serve` | Open the board and the graph in the browser. Runs in the foreground; Ctrl-C ends it |
| `plandeck init` | Create `docs/roadmap.toml` with an example group and print the paragraph for `AGENTS.md`. Refuses if the file exists |
| `plandeck help` | Usage |

`next`, `check` and `serve` use `docs/roadmap.toml` in the current folder or the nearest parent. `next` and `check` read only that file, never the other worktrees.

`serve` listens on `127.0.0.1` only and answers only requests addressed to `127.0.0.1` or `localhost`. Its port comes from the project's path (20000–29999), so the browser keeps your settings per project. If that port is taken, it uses a free one.

## For coding agents

The skill in [`skills/plandeck`](skills/plandeck/SKILL.md) teaches agents the format and the rules:
- use `plandeck next`
- set `running` once you approved their proposal, and `done` once you approved the result
- choose `needs` or `after` by meaning
- run `plandeck check` after every change

`plandeck init` prints a paragraph for the project's `AGENTS.md` that points agents to the file, the skill and these rules.

To use the skill with Claude Code:

```sh
# installed with Homebrew
ln -s "$(brew --prefix)/share/plandeck/skills/plandeck" ~/.claude/skills/
# from a clone of this repository
ln -s "$PWD/skills/plandeck" ~/.claude/skills/
```

On Windows, copy the folder `skills\plandeck` from the release zip to `%USERPROFILE%\.claude\skills\`. Symlinks need admin rights or developer mode there.

## Installation

**macOS** (Apple Silicon):

```sh
brew install lorenzo-se/plandeck/plandeck
```

**Windows** (x64, ARM64): download `plandeck-<version>-windows-amd64.zip` or `-arm64.zip` from the [latest release](https://github.com/Lorenzo-Se/plandeck/releases/latest). Unpack it and put the folder with `plandeck.exe` on your `PATH`.

**From source** (Go 1.27, Node.js 22.12 or later):

```sh
git clone https://github.com/Lorenzo-Se/plandeck.git
cd plandeck
make build
ln -s "$PWD/plandeck" "$(brew --prefix)/bin/plandeck"
```

The binary contains the web view; Node.js is only needed to build it.

## Development

```sh
make test                          # go test ./...
make build                         # web view, then the binary
make release VERSION=v0.1.0        # archives for macOS and Windows and their SHA-256
```

```
main.go, init.go              commands
internal/roadmap/             parse, check, merge worktrees, model: states, columns, critical path
internal/server/              web server, worktree polling, live updates via server-sent events
internal/session/             live Claude Code sessions from the local logs
internal/worktree/            read-only git calls
web/                          React view (Vite, Tailwind, shadcn/ui, React Flow), embedded into the binary
skills/plandeck/              agent skill
testdata/gardenshare/         example roadmap used by the tests
```

All logic lives in Go; the web view only displays the model it receives.

## Limitations

- The board sorts tasks by their order in the file. The file has no dates, so "Done" shows the last task in the file on top, not the last one finished.
- The graph layout is simple: longest path, barycenter ordering, and edges routed around tasks where possible. Large roadmaps get wide.
- Prebuilt for macOS on Apple Silicon and Windows (x64, ARM64).

## License

[MIT](LICENSE)
