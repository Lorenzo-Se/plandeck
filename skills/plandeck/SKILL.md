---
name: plandeck
description: Use when a project's AGENTS.md mentions plandeck or it has docs/roadmap.toml - before picking what to work on, when a proposal for a task is approved, when work on a task is finished, when adding tasks, dependencies or parents, and whenever plandeck reports a problem.
---

# plandeck

The roadmap is the only record of what is done, what runs and what builds on what. It lives in one place, either `docs/roadmap.toml` or the project's GitHub or GitLab issues; plandeck finds it, and its commands work the same in both. You keep the roadmap true, and you change it only with plandeck's write commands: each one checks the whole roadmap first and refuses a change that would leave a problem (exit 1, the problem on stderr, nothing changed).

## Commands

Run them in the project folder or below it.

| Command | Use |
|---|---|
| `plandeck next` | What can start now, one `id  title` per line. Use this, not your own reading of the roadmap. |
| `plandeck show <id>` | One task with its status, dependencies, the tasks that wait for it, its parent and children, its note and the comment of its last `done`. |
| `plandeck check` | Validate the roadmap. Silent and exit 0 when it is fine. |
| `plandeck start <id>` | Set the task running. Prints the branch name `<id>-<slug>`: use it when you create the branch for the work. |
| `plandeck stop <id>` | Set a running task open again. |
| `plandeck done <id> --comment "<what was done>"` | Mark the task done. The comment stays with the task: posted on the issue, or kept as the task's `comment` in `docs/roadmap.toml`. |
| `plandeck drop <id> --reason "<why>"` | Take a task that will not be done off the roadmap. The reason is posted on the issue; `docs/roadmap.toml` removes the task and keeps the reason nowhere. |
| `plandeck reopen <id>` | Make a done or dropped task open again. |
| `plandeck add "<title>" [flags]` | Add an open task at the end of its group. Prints the new task's id. |
| `plandeck edit <id> [flags]` | Change an open or running task. |
| `plandeck serve` | Board and graph in the browser for the user. |

Flags of `add` and `edit`: `--group <name>`, `--needs <ids>`, `--after <ids>`, `--part-of <id>` (`none` removes the parent), `--body-file <file>` (`-` reads stdin). `edit` also takes `--title <text>`, `--remove-needs <ids>` and `--remove-after <ids>`; its `--needs` and `--after` add to the existing ones. Ids repeat or are separated by commas. `next`, `check`, `show`, `migrate` and the write commands print JSON with `--json`.

Ids are what `next` and `show` print. Issue numbers work with or without `#`. Where the ids are not issue numbers, `add` needs `--id <id>`, following the scheme of the group's neighbours; plandeck says when `--id` is required and when it is not allowed.

A `--group` that does not exist yet is created, and the output says `new group <name>`. When you did not mean a new group, the name has a typo: fix it with `plandeck edit <id> --group <name>`.

## needs or after

Ask: **would the work fail, or have to be redone, if the other task were not done?**

- Yes → `needs`. H.7 needs T.4 and T.7: what the trial settles must work before the product builds on it.
- No, we only decided it comes first (finish a branch, review first, one thing at a time) → `after`. H.7 comes after H.6b: the branch of H.6b is finished first.

The kind follows from the meaning, never from what plandeck accepts. A task with an unfinished `needs` cannot be running or done; that refusal tells you the status is wrong, not the kind.

## Parents

`--part-of <id>` makes the task part of a bigger task, its parent. The parent is a task of its own with its own status: finishing all its children does not finish it, and it is marked done only when the user approves it, like any task. How many levels and children a parent can have depends on where the roadmap lives; plandeck refuses a parent that cannot be stored and names the limit.

## When to change what

| Situation | Command |
|---|---|
| The user approved your proposed plan for a task | `plandeck start <id>`, as the first step, before building. |
| The user approved the result | `plandeck done <id> --comment "<what was done>"`. |
| Work is finished and tests pass, but the user has not approved the result | Nothing: the task stays running; tell the user it is ready for review. |
| You think a new task, dependency or parent is needed, also when a running task turns out to be blocked | Propose it; change nothing until the user agrees. |
| The user asks you to record a new task, dependency or parent | Exactly that, with `add` or `edit`. What you think of on top (for example an `--after` on the previous task) is a proposal: name it in your answer. |
| The user asks you to record a prerequisite of a running task, and the prerequisite is not done | The task cannot run yet: `plandeck stop <id>`, then `plandeck edit <id> --needs <prerequisite>`. The user's request covers this; say so in your answer. |
| A task should start before its `after` tasks are done | Only with the user's okay; then `plandeck start <id>`. plandeck shows the skipped order. |
| The user decides a task will not be done | `plandeck drop <id> --reason "<why>"`. |
| The user wants a done or dropped task worked on again | `plandeck reopen <id>`. |

No other changes. Leave tasks the user did not mention as they are.

## When plandeck reports a problem

`check` and a refused write print one problem per line. Fix every problem before you answer the user. A problem blocks only the writes to the task it names that do not fix it; the write that fixes it goes through, and `show` still shows the task, with the problems as a warning.

| Message | Meaning |
|---|---|
| `X: running but needs Y, which is not done` | X cannot run yet. Leave X open (or `stop` it), or finish Y first. Keep the `needs`. |
| `X: needs unknown id "Y"` (also `after`, `part_of`) | Typo, or Y is missing. Fix the id, or add Y with the user's okay. After `drop Y` it means X still depends on Y: ask the user whether to remove that dependency first. |
| `cycle: A -> B -> A`, `parent cycle: A -> B -> A` | Two tasks wait on, or contain, each other. One link is wrong; ask the user which. |
| `X: needs #12, which was closed as not planned`, `X: part of #6, which was closed as not planned` (or `as wontfix`, `as a duplicate`) | X builds on work that was dropped; a refused `drop` of #12 says the same of the open tasks that still build on it. Ask the user: remove the link (`edit --remove-needs`, `--part-of none`), `reopen` the other task, or drop X. |
| `GitHub allows …`, `GitLab allows …`, `#7 cannot become a GitLab task: …` | The host cannot store that parent. Tell the user and propose another structure. |
| `X is done (reopen it first)` | Closed tasks stay as they are. `reopen` only when the user wants X worked on again. |
| `X is already running`, `X is not running`, `X is already done` | The task is not in the state you assumed: `plandeck show X`. |
| A message about a label or a line of `docs/roadmap.toml` | Someone wrote the roadmap by hand. Show the user the message and fix it as they decide. |
| `gh …` or `glab …` not installed or not logged in | The user's tools or login. Tell the user the command the message names. |

## Red flags

- Editing `docs/roadmap.toml`, or roadmap labels and parent links on the issues, by hand: the write commands do it, checked.
- Changing `needs` to `after` (or removing a dependency) to get a write through.
- Running `done` because the tests are green.
- Adding a task, dependency or parent the user did not ask for or agree to, including "obvious" ones you assume.
- Deciding what to do next from the roadmap instead of `plandeck next`.
