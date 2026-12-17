# D.1: Warn when roadmap and sessions disagree

## Intent

The roadmap is only useful while it is true. When an agent works without its task being `running`, or a
task stays `running` with nobody working on it, `serve` should say so as a notice. D.2 (a hook reminding the
agent) builds on the same check.

## Goals

- Two kinds of notice in `serve`, next to the existing ones:
  - a task is `running`, but no Claude Code session is active where it belongs;
  - a session is active in a worktree, but no task is `running` there.
- Active = the session log was modified within `session.Window` (2 h), as A.1 reads it.

## Which worktree a running task belongs to (decided: option B)

- A task whose merged state is `running` and that a branch set to `running` (an origin with status
  `running`) belongs to that branch's worktree. Several such branches: it belongs to each.
- Any other running task runs in the base. It belongs to the **pool**: the base worktree plus every worktree
  without its own roadmap file.
- Checked strictly: worktrees whose roadmap is in the view (has the file, not excluded, not left out).
  - Running task of the branch, no session in that worktree → notice.
  - Session in the worktree, none of its branch's tasks running → notice.
- Checked as pool:
  - Base running tasks exist, no session anywhere in the pool → one notice naming the tasks.
  - Session in a pool worktree, no base running task at all → notice for that worktree.
- Excluded or left-out worktrees are not checked: their tasks are missing from the view, so every result
  would be wrong.
- Outside git (no worktree list) no sessions are read and nothing is checked.

Notice texts (English like the rest of the UI), e.g.:
- `D.1 is running in tidy-dune, but no Claude Code session is active there`
- `A.2, C.1 are running in main, but no Claude Code session is active there or in a worktree without its own roadmap`
- `A Claude Code session works in tidy-dune, but no task is running there`

## Non-goals

- No session cards, tool names or sub-agents in the view (A.2), no switch-off option (A.2), no Codex (A.5).
- Notices name only task ids and worktree labels, nothing from the logs.
- No grace period: a session that is still planning shows a notice until its task is set `running`.
- `next` and `check` stay roadmap-only.

## Approaches

1. **Pure function in a new package `internal/drift` (picked).** Takes the merged tasks and the worktrees
   (label, base, own roadmap in view, excluded, active sessions) and returns notice texts. `serve` reads
   sessions on the changed-files cadence (every 2 s) and appends the texts to `Model.Notices`. Testable
   without files; D.2 can call it.
2. Inside `roadmap.Merge`: origins are there, but the roadmap package would depend on sessions, which `next`
   and `check` must not.
3. In the frontend: anticipates A.2 and would duplicate the logic for D.2 in Go.

## Wiring

- `Server` holds a `session.Reader` for `session.ProjectsDir()`; none when that fails (no drift notices).
- On the regular list cadence it reads sessions for the roots of all worktrees and keeps the count per root.
- `model(exclude)` calls drift per client, since exclusion differs per client.
- README: the line on notices mentions drift.

## Left to the builder

Function and type names, exact wording, order of the notices, test fixtures.
