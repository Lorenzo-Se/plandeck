# plandeck

**Your project's roadmap, as one TOML file in the repository or as its GitHub or GitLab issues: a live board and dependency graph in the browser, `plandeck next`, and checked commands that change it, for you and your coding agents.**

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

- **The state of a project belongs next to its code.** The roadmap says what is done, what runs and what builds on what. It lives where the project already is: in `docs/roadmap.toml`, reviewed and versioned like everything else, or in the issues of its GitHub or GitLab repository.
- **plandeck computes the rest.** It works out which tasks are ready, which wait and for what, and the critical path to the end. It shows all of that live as the roadmap changes.
- **Changes that cannot break it.** `add`, `edit`, `start`, `done` and the other write commands check the whole roadmap before they change anything and refuse a change that would leave a problem, so agents never leave a typo in a dependency, a cycle or a task started too early.
- **Made for agents working in parallel.** Every agent works in its own git worktree, and the board on your main checkout shows what each one changes and whether its Claude Code session is active, before anything is merged.
- **Nothing to run or host.** One binary reads the roadmap and serves the view on `127.0.0.1`. There is no database and no account; for issues it uses the `gh` or `glab` you are logged in with and stores no credentials.

## Quick start

```sh
brew install lorenzo-se/plandeck/plandeck   # Windows: see Installation

cd your-project
plandeck init     # sets up the roadmap: in the issues or in docs/roadmap.toml
plandeck serve    # opens board and graph in the browser, live
plandeck next     # lists what can start now
plandeck start 42 # sets a task running and prints its branch name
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
- **Worktrees**: in a git repository, **Branches** in the header lists every worktree with its changed files (git status, refreshed every 2 s). Drift between the roadmap and Claude Code sessions (a task running with no session in its worktree, a session working where no task runs) appears as a notice above the view. How a worktree belongs to a task depends on the roadmap source:
  - With `docs/roadmap.toml`, every worktree has its own copy of the file, and the view shows what the other worktrees changed in it, uncommitted changes included: status, new and removed tasks, titles, notes, groups, parents and dependencies. Only what a branch changed since it split off counts, so an old worktree does not bring back tasks deleted since. A changed task names its branch ("running in offline-mode"), **Branches** chooses which worktrees' roadmaps to include, and conflicts between branches and worktrees whose file is invalid appear as notices.
  - With issues, there is one roadmap for all worktrees. A worktree whose branch starts with an issue number (`42-login`, the name `plandeck start 42` prints) works on that task: its changed files appear at the task, and its sessions at the task while it runs.
- **Sessions**: live Claude Code sessions (from the local logs in `~/.claude/projects`, active in the last 2 hours) appear at their worktree in **Branches** and at the running tasks of that worktree: whether the agent works or waits for you, its current tool, running sub-agents and last activity, never prompts or commands. A task with sessions gets a ring around its state dot: grey while they wait, a turning blue arc while one works (still and blue with reduced motion). The **Sessions** switch hides them, for example while you share your screen.
- **Everywhere**: click a task to highlight what it builds on and what waits for it, and to see its note, plan, parent ("part of #6") and children. Press Esc to clear. Graph, board and switches update on every change and are remembered per project.

## Where the roadmap lives

A project's roadmap lives in exactly one **roadmap source**, never two copies that drift apart:

- **The TOML source**: the file `docs/roadmap.toml` in the repository.
- **The issue source**: the issues of the project's GitHub or GitLab repository (gitlab.com or self-hosted).

plandeck detects the source on every command:

1. `docs/roadmap.toml` in the current folder or the nearest parent: the TOML source.
2. Otherwise the `origin` remote: on github.com, the issues of that GitHub repository; on gitlab.com or on a host `glab` is logged in to, the issues of that GitLab project.
3. Otherwise plandeck asks you to run `plandeck init`.

`--source toml` or `--source issues` overrides the detection. `--repo owner/name` (GitHub) or `--repo host/group/project` (GitLab) reads the issues of another repository, for example the upstream project from a fork.

The issue source needs the host's CLI, installed and logged in: [`gh`](https://cli.github.com) (`gh auth login`) for GitHub, [`glab`](https://gitlab.com/gitlab-org/cli) (`glab auth login`, for a self-hosted instance `glab auth login --hostname <host>`) for GitLab. plandeck reports a missing CLI or login as a problem and names the command that fixes it.

`plandeck migrate` moves a TOML roadmap to the issues of the `origin` remote's repository, or of the repository `--repo` names; it takes no `--source`. There is no way back.

## The file

In the TOML source, a roadmap is a list of groups, each with its tasks in order:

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
| `part_of` | The id of the task's **parent**, the bigger task it is part of. A parent is a task with its own status, and a roadmap can have any number of levels |
| `note` | Anything else: branch, task range, remarks |
| `comment` | Written by `done --comment`: what was done. `reopen` keeps it, and the next `done --comment` replaces it |

A task is **ready** when it is open and everything in `needs` and `after` is done, otherwise it **waits**. A complete example is [`testdata/gardenshare`](testdata/gardenshare/docs/roadmap.toml).

You can keep the file by hand; the write commands below change it with targeted edits of the affected lines, so your comments, order and formatting stay.

## The issues

In the issue source, every issue is a task, `#42` with the issue's title. Its note is the start of the issue's body with a link to the issue. Pull requests are no tasks.

| On the host | Task |
|---|---|
| open issue | open: ready or waiting |
| open issue with the label `running` | running |
| closed issue | done |
| closed as not planned or as a duplicate (GitHub), closed with the label `wontfix` or as a duplicate (GitLab) | **dropped**: left out of the roadmap, and a dependency or parent pointing at it is a problem |
| label `needs:#41`, `after:#52` | a `needs` or `after` dependency |
| label `group:<name>` | its group. Groups are ordered by their lowest open issue number, tasks by number; issues without a group label form the last group, "Ungrouped" |
| the host's parent link | its parent (see below) |

plandeck loads every open issue, the closed issues open ones depend on or are part of, and the issues closed in the last 90 days, so **Show done** does not fetch years of history. `serve` reads the issues again every 30 s, when the browser tab gains focus, and right after a write command. When the host cannot be reached, the view keeps the last state with a notice "issues not refreshed since 14:02: …".

**Parents** are the host's own parent link, so GitHub, GitLab and plandeck show the same tree:

- **GitHub**: a sub-issue has its parent issue as parent. GitHub allows 8 levels and 100 sub-issues per parent.
- **GitLab**: a GitLab task under an issue has that issue as parent. Inside a project GitLab allows one level, issue → task, as far as the instance reports its rules (plandeck reads them from your instance and assumes one level when it cannot tell).
- A parent outside the project (a GitLab epic, an issue in another GitHub repository) is shown as information, "part of &12 (outside this project)", and is not a task of the roadmap. `edit --part-of` refuses to replace it on both hosts.
- `part-of:` labels mean nothing.

plandeck reads what already exists on the host as it is and reports what is invalid (unknown ids, cycles, a running task whose `needs` are open, an open task under a dropped parent) in `check` and the view.

## Commands

| Command | Effect |
|---|---|
| `plandeck next` | One line per ready task: `id  title` |
| `plandeck check` | Validate the roadmap. Silent with exit 0 when it is fine. Otherwise one line per problem and exit 1. Problems are syntax errors with line numbers, unknown keys and ids, duplicates, `needs` that are not done, cycles of dependencies or parents, labels plandeck cannot read, and dependencies or parents that point at dropped tasks |
| `plandeck show <id>` | One task with its status, group, dependencies, the tasks that wait for it, its parent, its children and its note. On a roadmap with problems it shows the task and prints the problems as a warning |
| `plandeck serve` | Open the board and the graph in the browser. Runs in the foreground; Ctrl-C ends it |
| `plandeck init` | Set up the roadmap and print the paragraph for `AGENTS.md`. Without a roadmap file but with a GitHub or GitLab remote it asks for the source (`--issues` or `--toml` skip the question): for issues it creates the labels `running` and `wontfix` where they are missing; for TOML it creates `docs/roadmap.toml` with an example group and refuses if the file exists |
| `plandeck migrate` | Show which issues moving the TOML roadmap to the issues would create, one line per task with its group, status, dependencies and parent, and every parent the host cannot store (then exit 1). Changes nothing. A roadmap that fails `check` is refused with its problems |
| `plandeck migrate --apply` | Create one issue per task, its note as body, with its labels and parent links, dependencies and parents translated to the new numbers, done tasks created and closed; print `<old id> -> #<number>` for each; then remove `docs/roadmap.toml`. Refused while a parent cannot be stored. If the host fails part of the way, `docs/roadmap.toml` stays and the output lists the issues already created |
| `plandeck help` | Usage |

`next` and `check` read only the roadmap source, never the other worktrees.

`serve` listens on `127.0.0.1` only and answers only requests addressed to `127.0.0.1` or `localhost`. Its port comes from the project (the path of its roadmap file, or its repository; 20000–29999), so the browser keeps your settings per project. If that port is taken, it uses a free one.

### Write commands

The write commands change the roadmap the same way in both sources. Each one loads the roadmap fresh, applies the change, runs the same check as `plandeck check`, and only then writes. A change that would bring a problem, or that the source cannot store, is refused with the problem and exit 1, and nothing changes. A problem the roadmap has already blocks only the writes to the task it names that do not fix it: other tasks can still be changed, and the write that fixes it (`stop`, `edit --remove-needs`, `drop`, …) goes through. There is no `--force`; to bypass the check, edit the file or the issue by hand. A TOML write replaces the file in one step. In the issue source one write can take several calls to the host (an `edit` that changes the parent, labels and title, `done` with a comment); when the host fails part of the way, the calls before stay done and the error lists them.

| Command | Effect |
|---|---|
| `plandeck add "<title>" [flags]` | Add an open task at the end of its group; an unknown group is created at the end ("new group G" in the output) |
| `plandeck edit <id> [flags]` | Change an open or running task. A closed task is refused until you `reopen` it |
| `plandeck start <id>` | Set the task running and print the branch name `<id>-<slug>`. Refused while a `needs` is open. Creates no branch or worktree and assigns nobody |
| `plandeck stop <id>` | Set a running task open again |
| `plandeck done <id> [--comment <text>]` | Mark the task done. In the issue source the comment is posted, then the issue closed; the TOML source keeps it as the task's `comment` |
| `plandeck drop <id> [--reason <text>]` | Drop a task that will not be done: GitHub closes the issue as not planned, GitLab closes it and adds `wontfix`, the TOML source removes the task. The issue source posts the reason; the TOML source keeps it nowhere. Nothing is deleted on the host |
| `plandeck reopen <id>` | Make a done or dropped task open again |

Flags of `add` and `edit`:

| Flag | Effect |
|---|---|
| `--group <name>` | The task's group |
| `--needs <ids>`, `--after <ids>` | Its dependencies; `edit` adds them. Ids repeat or are separated by commas |
| `--part-of <id>` | Its parent, a task of this roadmap; `--part-of none` removes it |
| `--body-file <file>` | Its body (the note in the TOML source) from a file, `-` for stdin |
| `--title <text>` | `edit` only: a new title |
| `--remove-needs <ids>`, `--remove-after <ids>` | `edit` only: remove dependencies |

Every write prints one line (`#42 added`, `1.1 done`, the branch name for `start`); `next`, `check`, `show`, `migrate` and the write commands print JSON instead with `--json`. After a write, a running `serve` of the same project shows the change at once.

Between the sources:

- **Ids**: in the TOML source `add` needs `--id` and refuses an id that is taken. In the issue source the host numbers the task: `add` takes no `--id` and prints the new number, and `42` and `#42` both name issue #42.
- **Labels**: in the issue source, plandeck creates the labels `needs:#n`, `after:#n` and `group:<name>` the first time it needs them.
- **Parents**: `add --part-of 6` creates the task already attached to #6 (on GitHub a sub-issue, on GitLab a GitLab task under #6). `edit 7 --part-of 6` attaches an existing issue; on GitLab this turns issue #7 into a GitLab task first, which is refused, naming what is in the way, when #7 has children or the change would drop data. `--part-of none` removes the link and leaves a GitLab task a task. A parent beyond the host's limits is refused with the limit named, for example "GitLab allows one level: #8 would be part of #7, which is part of #6" or "GitHub allows 100 children per parent: #1 would have 101". The limits count every child the host holds.
- **Comments**: the issue source posts the text of `done --comment` and `drop --reason` on the issue. The TOML source keeps the text of `done --comment` in the task's `comment` key, which `show` and the view show and `migrate` posts on the new issue; `reopen` keeps it, and the next `done --comment` replaces it. `drop --reason` removes the task from the file, so the TOML source keeps its reason nowhere.
- **Worktrees**: in the TOML source, a write command run in a worktree changes that worktree's copy of the file.

## For coding agents

The skill in [`skills/plandeck`](skills/plandeck/SKILL.md) teaches agents the plandeck commands, the same in both roadmap sources, so an agent need not know where the roadmap lives:
- use `plandeck next` to choose what to work on
- `plandeck start` once you approved their proposal, and `plandeck done` once you approved the result
- choose `needs` or `after` by meaning, and add tasks, dependencies and parents only after asking
- change the roadmap only through the write commands, and read what a refusal means instead of working around it

`plandeck init` prints a paragraph for the project's `AGENTS.md` that points agents to the roadmap, the skill and these rules.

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
main.go, init.go, ...         commands
internal/source/              roadmap sources: detection, TOML file and its line edits, issues
internal/issuehost/           GitHub and GitLab through gh and glab, and an in-memory host for the tests
internal/write/               write commands: apply a change, check it, refuse or commit
internal/roadmap/             parse, check, merge worktrees, model: states, columns, critical path
internal/server/              web server, worktree polling, live updates via server-sent events
internal/drift/               notices where the roadmap and the Claude Code sessions disagree
internal/session/             live Claude Code sessions from the local logs
internal/worktree/            read-only git calls
web/                          React view (Vite, Tailwind, shadcn/ui, React Flow), embedded into the binary
skills/plandeck/              agent skill
testdata/gardenshare/         example roadmap used by the tests
```

All logic lives in Go; the web view only displays the model it receives.

## Limitations

- The board sorts tasks by their order in the roadmap. It has no dates, so "Done" shows the last task in the roadmap on top, not the last one finished.
- Issues closed more than 90 days ago are left out of the view unless an open task depends on them or is part of them; a write command still finds them, and the parent limits count every child the host holds. On GitLab, a work item with more than 100 children counts as having 100.
- Two writes at the same moment can produce a problem together; `check` and the view report it.
- The graph layout is simple: longest path, barycenter ordering, and edges routed around tasks where possible. Large roadmaps get wide.
- Prebuilt for macOS on Apple Silicon and Windows (x64, ARM64).

## License

[MIT](LICENSE)
