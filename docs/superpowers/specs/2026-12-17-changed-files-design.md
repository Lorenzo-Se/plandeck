# A.4 Changed files per worktree (short design)

## Intent

The session view (A.1 to A.3, modelled on agenttrail) shows per worktree what an agent is doing. Part of that is which
files are changed there right now. A.4 delivers this data, so A.2 can build its worktree/session card on it.

## Goals

- `serve` knows **every** worktree of the repository: the base, worktrees with their own `docs/roadmap.toml`, and
  worktrees without one (a session can work in any of them).
- Per worktree: the changed files (status, lines added and deleted), read in the existing worktree poll.
- A minimal display until A.2: the Branches popover lists every worktree with its change count.

## Non-goals

- No file watcher, no diff contents, no per-session attribution (that is A.2).
- `next` and `check` stay roadmap-only.
- The roadmap merge is unchanged: only worktrees with a roadmap take part, as today.

## Approaches

1. **Data now, display with A.2** (chosen): git status per worktree in the poll, in the model, minimal display in the
   Branches popover. Independent of A.1/A.2; A.2 builds on it.
2. A.4 builds the worktree card now and A.2 fills sessions in: anticipates A.2's design before A.1 shows what the logs
   hold.
3. Wait (`A.4 needs A.2`): delays the data A.2 needs.

## Design

- `internal/worktree`: `Changes(dir) ([]FileChange, error)` from
  `git status --porcelain=v1 -z --untracked-files=all` plus `git diff HEAD --numstat -z` (renames handled; binary
  files and untracked files have no line counts; without a first commit no line counts).
  `FileChange{Path, Status, Added, Deleted}`, Status one of modified, added, deleted, renamed, untracked.
- `internal/server`: on every list poll (every 2 s) `listTrees` keeps every worktree, reads `Changes` for each outside
  the lock and stores them; only worktrees that have the roadmap file feed the merge as before.
- Model: `WorktreeInfo` becomes the list of all worktrees, base first:
  `{label, base, roadmap (can be included), included, files: FileChange[], more: int}`. At most 100 files per worktree,
  `more` counts the rest. A.2 later adds sessions to this same entry.
- Labels: a detached worktree is labelled with its folder name; when two worktrees end up with the same label, the
  parent folders are added until the labels differ (`milky-haven/plandeck`). Labels key exclusion and React lists, so
  they must be unique once all worktrees are listed.
- Web: Branches popover shows every worktree; the checkbox only for those with a roadmap (not the base). Each row shows
  `3 files · +120 −30` (or `clean`) and below it up to 5 file paths with their status, then `+ N more`. `model.ts` mirrors the Go types.
- A git error for one worktree (for example a worktree removed during the poll) gives that worktree no files and is not
  a notice; the next list poll recovers.

## Proof

- `internal/worktree`: parse tests for the `-z` outputs (rename, untracked, binary) and one test on a real repository.
- `internal/server`: a worktree without a roadmap appears with its changes; base included; colliding detached labels
  become unique; merge behaviour unchanged (existing tests).
- `go test ./...`, `npm --prefix web run build`; look at the popover in `serve` on this repository.

## Left to the builder

Exact wording and layout in the popover, test fixture details.
