# A.2 Live sessions in serve Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `serve` shows the live Claude Code sessions at their worktree and at the running tasks of that worktree, with a view switch that hides them.

**Architecture:** The server owns one `session.Reader` (A.1) and reads it on the regular list cadence with the paths of all worktrees (A.4) as roots. `model()` puts the sessions into every `WorktreeInfo` and links them to running `TaskView`s by a rule in `internal/server/sessions.go`. The web only displays; the switch strips sessions from the model in `App` before anything renders.

**Tech Stack:** Go 1.x stdlib, React 19 + Tailwind 4 + shadcn/radix (existing).

**Spec:** `docs/superpowers/specs/2026-12-17-live-sessions-design.md`

## Global Constraints

- No prompts, commands, tool inputs or paths in the model or the view; the model carries ID, worktree label, last activity, tool name, sub-agent count only.
- Sessions are read on the regular list cadence (every 2 s, `refresh` in `poll`), never on forced lists.
- No projects folder, an unreadable log or no git repository: no sessions, never a notice.
- `WorktreeInfo.Sessions` and `TaskView.Sessions` are never nil (JSON `[]`), newest activity first.
- The switch is view-only: `localStorage` key `plandeck.showSessions`, default on, label "Sessions", on both tabs.
- `next` and `check` stay roadmap-only.

## Review Focus

1. Claude Code worktrees live **inside** the base checkout (`<repo>/.claude/worktrees/<name>`): a session there must land at the nested worktree, not at the base (longest root wins). → Task 1 test `TestEventsSessionsAtWorktree`.
2. Server tests must not read the developer's real `~/.claude/projects` (slow, and nondeterministic). → Task 1 `TestMain` points `CLAUDE_CONFIG_DIR` at an empty folder.
3. A worktree that only inherited `running` from its fork point must not put its sessions on that task. → Task 2 `TestLinkIgnoresInheritedRunning`.
4. A task running in the base but done after the merge gets no sessions. → Task 2 `TestLinkOnlyRunningTasks`.
5. A last activity slightly in the future (clock skew between log and browser) reads "0 s ago", never negative. → Task 3 `age` clamps at 0.

---

### Task 1: Sessions in the model, read by the server, at their worktree

**Files:**
- Modify: `internal/roadmap/model.go` (type `Session`, fields on `WorktreeInfo` and `TaskView`, `Build` initialises `Sessions: []Session{}`)
- Modify: `internal/server/server.go` (fields, reading in `poll`, conversion in `model`)
- Test: `internal/server/server_test.go`

**Interfaces:**
- Consumes: `session.ProjectsDir() (string, error)`, `session.NewReader(dir) *Reader`, `(*Reader).Read(roots []string, now time.Time) []session.Session` (fields `ID, Root, LastActivity, Tool, Subagents`).
- Produces:
  ```go
  // internal/roadmap/model.go
  type Session struct {
      ID           string    `json:"id"`
      Worktree     string    `json:"worktree"`     // label of the worktree it works in
      LastActivity time.Time `json:"lastActivity"`
      Tool         string    `json:"tool"`         // "" when none runs
      Subagents    int       `json:"subagents"`
  }
  // WorktreeInfo.Sessions []Session `json:"sessions"`; TaskView.Sessions []Session `json:"sessions"`
  ```
  Server: `reader *session.Reader` (nil when `ProjectsDir` fails), `sessions []session.Session` (written under `s.mu`). In `model`, a helper `sessionsByLabel() map[string][]roadmap.Session` (callers hold `s.mu`) that Task 2 reuses.

- [ ] **Step 1: Write the failing tests** in `server_test.go`

  - `TestMain(m *testing.M)`: create an empty temp folder, `os.Setenv("CLAUDE_CONFIG_DIR", it)`, run, remove it.
  - Helper `sessionLog(t, configDir, id, cwd, tool string)`: writes `<configDir>/projects/x/<id>.jsonl` with one `user` line (`cwd`, `timestamp` = now RFC 3339); when `tool != ""` a second `assistant` line with a `tool_use` block `{"id":"t","name":tool}`.
  - `TestEventsSessionsAtWorktree`: `gitRepo`, `add("feature")`, and a nested worktree via `git("worktree", "add", "-q", "-b", "nested", <base>/.claude/worktrees/nested)`. `t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())`; logs `s1` cwd `<base>/docs`, `s2` cwd feature root with tool `Bash`, `s3` cwd nested root. Await 3 worktrees; assert per label: `main` → `[s1]`, `feature` → `[s2]` with `Tool == "Bash"`, `Worktree == "feature"`; `nested` → `[s3]`. Compare IDs, `Worktree`, `Tool`; not times. Use existing directories as cwd (macOS `/var` → `/private/var`: the Reader resolves symlinks only for paths that exist).
  - `TestEventsNoSessionsWithoutProjects`: `gitRepo` with the `TestMain` env; every `m.Worktrees[i].Sessions` and every `m.Tasks[i].Sessions` is non-nil and empty.

- [ ] **Step 2: Run them, expect FAIL** — `go test ./internal/server -run 'Sessions' -v` → compile error (`Sessions` undefined).

- [ ] **Step 3: Implement**
  - `model.go`: type and fields above; `Build` sets `Sessions: []Session{}` next to `Origins: []Origin{}`.
  - `server.go`: `New` sets `reader` from `ProjectsDir`. In `poll`, inside `if list`, when `refresh` and `reader != nil`: roots = the `path` of every entry from `listTrees`, `sess := s.reader.Read(roots, time.Now())` outside the lock, store with `s.repo, s.trees, s.all` under the same lock. Outside git (no entries) store nil.
  - `model`: `sessionsByLabel` maps each `session.Session` to `roadmap.Session` with the label of the entry whose `path == Root`; every `WorktreeInfo` gets `Sessions: byLabel[label]` or `[]roadmap.Session{}`.

- [ ] **Step 4: Run, expect PASS** — `go test ./...` → `ok` for all packages.

- [ ] **Step 5: Commit** — `git commit -m "serve: live sessions at their worktree"` (model.go, server.go, server_test.go).

---

### Task 2: Link sessions to running tasks

**Files:**
- Create: `internal/server/sessions.go`
- Create: `internal/server/sessions_test.go`
- Modify: `internal/server/server.go` (`model` calls `link` after `Merge(...).Model()`)
- Test: `internal/server/server_test.go` (one integration test)

**Interfaces:**
- Consumes: `roadmap.Session`, `sessionsByLabel()` (Task 1), `roadmap.Branch{Label, Fork, Tree}`, `roadmap.Origin{Branch, New, Status}`.
- Produces:
  ```go
  // link gives every task whose merged state is running the sessions of the worktrees it runs in:
  // the base when it is running in the base roadmap; an included branch when its origin for the task
  // has status running, or the task is new there and running in that branch's roadmap. A branch that
  // only inherited running from its fork point does not count. Sessions end newest activity first.
  func link(tasks []roadmap.TaskView, base roadmap.Roadmap, baseLabel string, branches []roadmap.Branch, sessions map[string][]roadmap.Session)
  ```
  `model` passes the `branches` slice it already builds (included, non-failing trees only), so excluded worktrees link nothing.

- [ ] **Step 1: Write the failing unit tests** in `sessions_test.go` (pure, no git). Fixture: base roadmap with task `a`; sessions `{"main": [m1], "feature": [f1]}`; `TaskView{ID:"a", State: StateRunning, Sessions: []roadmap.Session{}}`.
  - `TestLinkBaseRunning`: base has `a` running, no origins → `[m1]`.
  - `TestLinkOriginRunning`: base `a` open, origin `{Branch:"feature", Status: Running}` → `[f1]`.
  - `TestLinkNewAndRunning`: `a` absent from base, origin `{Branch:"feature", New: true}`, feature tree has `a` running → `[f1]`; same with feature tree `a` open → `[]`.
  - `TestLinkIgnoresInheritedRunning`: base `a` running, branch `feature` in `branches` with `a` running in fork and tree, no origin → `[m1]` only.
  - `TestLinkOnlyRunningTasks`: base `a` running, task `State: StateDone` → `[]`.
  - `TestLinkNewestFirst`: base running and origin running, `f1` newer than `m1` → `[f1, m1]`.

- [ ] **Step 2: Run, expect FAIL** — `go test ./internal/server -run TestLink -v` → `undefined: link`.

- [ ] **Step 3: Implement `link`** in `sessions.go` per the doc comment; a status lookup per roadmap (`map[id]Status` over all groups); stable sort by `LastActivity` descending. Call it in `model` with `m.Tasks`, `s.base`, `s.repo.label`, `branches`, `s.sessionsByLabel()`.

- [ ] **Step 4: Integration test** `TestEventsSessionsOnRunningTask` in `server_test.go`: `gitRepo`, `add("feature")` with `setA("running")`, own `CLAUDE_CONFIG_DIR`, `sessionLog` `f1` in the feature root. Await `a` running with one session; assert `task(m,"a").Sessions[0].ID == "f1"` and `Worktree == "feature"`, `task(m,"b").Sessions` empty. Then `serve(t, path, "?exclude=feature")`: await 2 worktrees; `a` has no sessions, `m.Worktrees[1].Sessions` still `[f1]`.

- [ ] **Step 5: Run, expect PASS** — `go test ./...` → all `ok`.

- [ ] **Step 6: Commit** — `git commit -m "serve: link sessions to the running tasks of their worktree"`.

---

### Task 3: Show sessions in the view, with the switch

**Files:**
- Modify: `web/src/model.ts`
- Create: `web/src/Sessions.tsx`
- Modify: `web/src/TaskCard.tsx`, `web/src/TaskDetail.tsx`, `web/src/GraphNode.tsx`, `web/src/Branches.tsx`, `web/src/App.tsx`
- Modify: `README.md` (one line on sessions and the switch, where `serve` is described)

**Interfaces:**
- Consumes: JSON from Tasks 1–2.
- Produces:
  ```ts
  // model.ts
  export type Session = { id: string; worktree: string; lastActivity: string; tool: string; subagents: number }
  // WorktreeInfo.sessions: Session[]; TaskView.sessions: Session[]
  export function withoutSessions(m: Model): Model // same model, every sessions list empty
  // Sessions.tsx
  export function useNow(everyMs: number): number
  export function age(lastActivity: string, now: number): string // "12 s ago", "3 min ago", "1 h ago"; clamped at 0
  export function SessionList(props: { sessions: Session[]; showWorktree?: boolean; max?: number /* default 3 */ }): JSX.Element | null
  ```

- [ ] **Step 1: Types and `withoutSessions`** in `model.ts` (comments mirror the Go fields, as the file does today).

- [ ] **Step 2: `Sessions.tsx`.** One line per session: dot, then `Claude · <tool> · <n> sub-agent(s) · <age>` — the tool part only when `tool !== ""`, the sub-agent part only when `subagents > 0` ("1 sub-agent", "2 sub-agents"); with `showWorktree` the worktree label follows "Claude" (`Claude in tidy-dune`). Dot `bg-blue-500` while `now - lastActivity < 120_000`, else the muted done colour. Beyond `max`: `+ N more`. `useNow(5000)` ticks the age; return `null` for an empty list.

- [ ] **Step 3: Places.**
  - `TaskCard`: `SessionList` below the origin lines.
  - `TaskDetail`: `SessionList showWorktree`; include `task.sessions.length > 0` in the condition that renders `CardContent`.
  - `GraphNode`: when `task.sessions.length > 0`, at the right end of the header row a blue dot and the count, `title="N sessions"`; the node keeps its fixed size.
  - `Branches`: in `Row`, `SessionList` under the label line (before the files); the trigger button shows a blue dot and the total session count when it is above 0.
  - `App`: `const [showSessions, setShowSessions] = useStoredToggle("plandeck.showSessions", true)`; `const view = showSessions ? model : withoutSessions(model)` and pass `view` instead of `model` to `Branches`, `Graph`, `Board`, `TaskDetail`. A `Switch` labelled "Sessions" next to the Branches button, outside the `tab === "graph"` block.

- [ ] **Step 4: README** line, then build: `npm --prefix web run build && go build -o plandeck .` → no errors.

- [ ] **Step 5: Look at it.** From the main checkout (`/Volumes/Projekte/lse/coding-projects/plandeck`, which has `docs/roadmap.toml` with A.2 running) run this worktree's binary `serve` in the background, open the printed URL with Playwright. Expected: this session appears under the `placid-drift` worktree in the Branches popover; the toggle "Sessions" off removes every session line, dot and count, and survives a reload. Screenshot board and popover in light mode; stop the server by its process id.

- [ ] **Step 6: Commit** — `git commit -m "web: show live sessions at worktrees and running tasks, switchable"` (web/src, web/dist/.gitkeep untouched, README.md).

---

## Addendum (spec addendum "working or waiting, with motion")

### Task 4: Working state in the session package and the model

**Files:** Modify `internal/session/parse.go`, `internal/session/session.go`, `internal/roadmap/model.go`, `internal/server/server.go`; Test `internal/session/parse_test.go`, `internal/server/server_test.go`

**Interfaces:**
- Produces: `state.working bool`; `session.Session.Working bool`; `roadmap.Session.Working bool \`json:"working"\``.

- [ ] **Step 1: Failing parse tests** — `TestParseWorkingAfterUserTurn` (user text line → working), `TestParseNotWorkingAfterEndTurn` (assistant `"stop_reason":"end_turn"` → not), `TestParseNotWorkingAfterTurnDuration` (`{"type":"system","subtype":"turn_duration"}` → not), `TestParseNotWorkingAfterInterrupt` (user text `[Request interrupted by user]` → not), `TestParseWorkingOnToolUse` (only an assistant `tool_use`, no user line → working), `TestParseToolResultKeepsTurn` (user turn, assistant tool_use, user tool_result → still working), `TestParseMetaLinesDoNotStartTurn` (end_turn then a user line with `"isMeta":true` or content `<command-name>` → not working). In `server_test.go`, `TestEventsSessionsAtWorktree` also asserts `Working` is true for `s2` (user line + running tool).
- [ ] **Step 2: Run** `go test ./internal/session ./internal/server` → FAIL (`working` undefined).
- [ ] **Step 3: Implement** the turn rules of the spec addendum in `parse`; `Read` sets `Working: st.working || st.tool != "" || subagents > 0`; server copies it.
- [ ] **Step 4: Run** `go test ./...` → all ok.
- [ ] **Step 5: Commit** `session: tell working from waiting by the turn in the log`.

### Task 5: Working, waiting and motion in the view

**Files:** Modify `web/src/model.ts`, `web/src/Sessions.tsx`, `web/src/GraphNode.tsx`, `web/src/Graph.tsx`, `web/src/index.css`, `README.md`

**Interfaces:**
- Produces: `Session.working: boolean`; `isWorking(s: Session, now: number): boolean` (working and last activity under 30 min); `SessionCount` dot pulses when one session is working.

- [ ] **Step 1:** `model.ts` field; `Sessions.tsx`: `isWorking`, line text per spec (`working` when no tool, `waiting for you` when not working), `SessionDot` gains `pulse` (an `animate-ping` ring, `motion-reduce:animate-none`); line fades in (`animate-in fade-in`), the tool name is keyed so a new one fades in.
- [ ] **Step 2:** `GraphNode`: when a session is working, an SVG rect over the node border, `stroke-dasharray` travelling via a `@keyframes` in `index.css` (`motion-reduce` off). `Graph.tsx`: `animated: true` on `needs` edges whose target has a working session; `index.css` slows React Flow's edge animation to 1.5 s and stops it under `prefers-reduced-motion`.
- [ ] **Step 3:** README sentence: working or waiting. Build `npm --prefix web run build && go build -o plandeck .` → no errors.
- [ ] **Step 4:** Look at it in `serve` from the main checkout with live sessions: this session pulses while working; a finished session reads "waiting for you"; the graph node of a task with a working session has the travelling border; reduced motion (Playwright `emulateMedia`) stops it.
- [ ] **Step 5: Commit** `web: working or waiting, with motion`.
