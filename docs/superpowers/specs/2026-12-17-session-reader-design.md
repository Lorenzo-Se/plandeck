# A.1: Read Claude Code sessions per worktree

## Intent

plandeck should know which Claude Code sessions are working in which worktree. A.2 (show them in
`serve`), A.5 (Codex sessions, same model) and D.1 (drift between roadmap and sessions) build on it.
`next` and `check` stay roadmap-only.

## Goals

- A package `internal/session` with `NewReader(projectsDir string) *Reader` and
  `(*Reader).Read(roots []string, now time.Time) []Session`. The Reader keeps the parsed state per log and
  reads a log again only when its size or modification time changed (`serve` polls every 500 ms).
- Per session: id, worktree root, last activity, current tool (name only), number of running sub-agents.
- Only logs modified in the last 2 h, and only their last 2 MiB.
- Tolerant: unparsable or unknown lines are skipped; a log without a usable `cwd` yields no session.
  An error costs at most a session, never the roadmap.

## Non-goals

- No wiring into `serve` (A.2), no UI, no todos (A.3), no Codex (A.5).
- No prompts, commands or tool inputs in the model (privacy).

## Constraints

- The project folder name is lossy (`/`, `.`, `_` all become `-`, long paths are shortened), so the
  worktree is found from the `cwd` field of the log lines: the longest worktree root that contains it.
- Windows: paths compared case-insensitively, with either separator.
- `CLAUDE_CONFIG_DIR` overrides `~/.claude`.

## Approaches

1. **Match by `cwd` inside the log (picked).** Exact, survives the lossy folder name and subfolders.
2. Match by encoding the worktree path into a folder name. Unreliable: ambiguous encoding, shortened
   long paths, sessions started in a subfolder land in another folder.
3. Wire straight into `serve`. Anticipates A.2 and its switch-off option; kept for A.2.

## Log facts used

- `~/.claude/projects/<folder>/<session-id>.jsonl`, one JSON object per line, each with `type`.
- Lines of type `user`, `assistant`, `attachment` carry `cwd`, `timestamp`, `sessionId`.
- A running tool: an `assistant` content block `tool_use` with an `id` that no later `user` content
  block `tool_result` names in `tool_use_id`.
- Sub-agents: `<folder>/<session-id>/subagents/agent-<id>.jsonl` with `agent-<id>.meta.json`
  (`finished: true` when done). Running = meta not finished and the log modified in the window.

## Left to the builder

Package layout, helper names, test fixtures.
