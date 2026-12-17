# A.2 Live sessions in serve (short design)

## Intent

`serve` shows which Claude Code sessions work in which worktree and on which running task, so the person watching
the board sees at a glance what the agents are doing right now. A.1 reads the sessions, A.4 lists every worktree;
A.2 brings both into the view. A.3 (todo progress) and D.1 (drift) build on it.

## Goals

- Per session: last activity, current tool (name only), running sub-agents.
- Sessions appear at their worktree (Branches popover, also worktrees without a roadmap) and at the running tasks
  of that worktree (board card, graph node, task detail).
- A switch in the view hides all of it, stored like "Show done". Reason: screen sharing and less noise; the server
  keeps reading the logs.

## Non-goals

- No prompts, commands, tool inputs or paths in the model or the view (privacy).
- No todos (A.3), no Codex (A.5), no drift warnings (D.1).
- No server-side switch (`--no-sessions`): not needed for the stated reason.
- `next` and `check` stay roadmap-only.

## Approaches

1. **The server links sessions to tasks** (chosen): sessions go into every `WorktreeInfo` and into every running
   `TaskView`. The linking rule lives in Go and is tested there; the web only displays.
2. The web links tasks to worktrees via `origins`: less JSON, but the rule would sit untested in TypeScript and the
   web would need to know how the base and origins relate.
3. Sessions only in the Branches popover: simplest, but misses "and its running tasks".

A separate sessions panel was dropped: sessions belong to a worktree, and the view already has both places.

## Design

- **Model** (`internal/roadmap/model.go`, mirrored in `web/src/model.ts`):
  `Session{ID, Worktree (label), LastActivity (RFC 3339), Tool ("" when none), Subagents}`.
  `WorktreeInfo.Sessions []Session` and `TaskView.Sessions []Session`, never nil, newest activity first. No root
  path in the model.
- **Server**: one `session.Reader` for `session.ProjectsDir()`; it is read on the regular list cadence (every 2 s,
  together with the changed files), with the paths of all worktrees as roots. Only `poll` uses the Reader. No
  projects folder, an unreadable log or no git repository: no sessions, never a notice.
- **Linking rule** (in the server, after the merge): a task gets the sessions of
  - the base worktree when the task is `running` in the base roadmap;
  - another included worktree when its origin for the task has status `running`, or the task is new there and
    `running` in that worktree's roadmap.
  A worktree that only inherited `running` from its fork point does not count (it would put unrelated sessions on
  the task). An excluded worktree links no tasks; its sessions stay in the popover.
- **Web**:
  - One session line: `● Claude · Bash · 2 sub-agents · 12 s ago` (no tool: no tool part; no sub-agents: no
    sub-agent part). The dot is coloured while the last activity is under 2 minutes old, muted after. The age is
    computed in the browser and ticks, so the server does not push a new model for the clock.
  - Board card and task detail: one line per session (at most 3, then `+ N more`); the detail names the worktree.
  - Graph node (fixed size): a small session dot with the count next to the id.
  - Branches popover: the session lines under each worktree's label; the Branches button shows the number of
    sessions.
  - Toggle "Sessions" in the toolbar, on both tabs, stored in localStorage (`plandeck.showSessions`, default on).
    Off: no session lines, dots or counts anywhere.
- README: a line on sessions and the switch.

## Proof

- `internal/server`: with `CLAUDE_CONFIG_DIR` pointing at fixture logs: a session lands at its worktree (also one
  without a roadmap); linking for base-running, origin-running, new-and-running, inherited-running (no link) and
  excluded worktree (no link).
- `go test ./...`, `npm --prefix web run build`; look at `serve` on this repository with live sessions, toggle on
  and off.

## Left to the builder

Exact wording, colours and spacing; test fixture details; how the age ticks.

## Addendum: working or waiting, with motion (approved 2026-12-17)

Compared with agenttrail, A.2 lacked the one signal that tells whether an agent works right now: between two tools,
or when its turn ended and it waits for the person, a session only showed its age. Motion only makes sense on that
signal, so both come together, still in A.2.

- **Session package:** `Session.Working` from the turn in the log tail, as agenttrail reads it. A turn starts with a
  user line that is not a tool result, not meta, not a compact summary and not a local command; it ends with an
  assistant line whose `stop_reason` is `end_turn`, a `system` line of subtype `turn_duration`, or a user line
  `[Request interrupted by user…`. An assistant `tool_use` or a running tool or sub-agent also counts as working
  (the turn start may lie before the tail). Unknown: not working.
- **Model:** `Session.Working` (`working`).
- **View, per session line:**
  - working: blue dot with a pulsing ring; text `Claude · <tool>` or `Claude · working`;
  - not working: still dot, blue under 2 minutes, muted after; text `Claude · waiting for you`;
  - a session that claims to work but was silent for 30 minutes counts as not working (a killed terminal leaves an
    open turn).
- **Motion:** a graph node with a working session gets a dashed border that travels around it, and its incoming
  `needs` edges move (React Flow `animated`); a waiting session leaves both still. Session lines fade in; a new tool
  name cross-fades. All motion stops under `prefers-reduced-motion`, and the Sessions switch hides it with the rest.
- **Not added:** tool details (commands, paths), activity history, sub-agent names.

### Revision: a ring instead of moving borders (2026-12-17)

The travelling dashed border was too loud, and a second dot next to the task's state dot read as another state.
Replaced, on the person's idea: sessions draw a ring around the task's state dot (graph node) and around a small dot
in each session line, grey and complete while they wait, a violet arc turning like a loading ring while one works.
Violet because every other colour has a meaning (blue running, green ready, grey done and waiting, orange critical
path). No moving border, no animated edges, no session count in the node (tooltip and detail have it). Reduced
motion: the ring is still, violet while working.

Second revision: blue instead of violet (sessions only sit on running tasks, whose dot is blue, so the ring reads as
"running, and someone works on it right now"), a slightly larger ring with a 2 px stroke, and, while a session works,
a light blue tint on the graph node and the board card, still, so it shows from afar. The border stays as it is, so
the orange critical path keeps its meaning.

Third revision: no tint after all (the person's call); blue ring and 2 px stroke stay.
