# Session Reader (A.1) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A package `internal/session` that lists the live Claude Code sessions per worktree from the local logs.

**Architecture:** `parse.go` turns the tail of one session log into its state (cwd, last activity, running tool). `session.go` scans the projects folder for recently modified logs, reads their tails, counts running sub-agents and assigns each session to the longest worktree root that contains its cwd. Nothing calls it yet (A.2 wires it into `serve`).

**Tech Stack:** Go 1.27 standard library only (`encoding/json`, `os`, `path`, `path/filepath`).

**Spec:** `docs/superpowers/specs/2026-12-17-session-reader-design.md`

## Global Constraints

- Window: only logs modified in the last 2 h (`Window = 2 * time.Hour`).
- Tail: only the last 2 MiB of a log (`TailBytes = 2 << 20`).
- Tolerant: unparsable lines are skipped; a log without a usable `cwd` yields no session; `Read` never returns an error.
- No prompts, commands or tool inputs in the model: the tool is its name only.
- Windows paths: case-insensitive, `\` and `/` both separators.
- `CLAUDE_CONFIG_DIR` overrides `~/.claude`.
- Code, comments and test names in English; comment style as in `internal/worktree`.

## Review Focus

1. A worktree nested inside another (`repo/.claude/worktrees/x` inside `repo`): the session belongs to the nested one (longest root wins). Test in Task 1.
2. A sibling with a common prefix (`/r/plandeck` vs `/r/plandeck-old`): no match; roots compare by whole path segments. Test in Task 1.
3. The log's cwd goes through a symlink (macOS `/tmp` → `/private/tmp`) while the roots are resolved (`worktree.List` resolves them): resolve the cwd before matching. Test in Task 2.
4. The tail starts mid-line, or the last line is half written: both are skipped, the rest counts. Test in Task 1 and Task 2.
5. No projects folder at all (Claude Code never ran): `Read` returns nil. Test in Task 2.

---

### Task 1: Parse a log tail and match worktree roots

**Files:**
- Create: `internal/session/parse.go`
- Test: `internal/session/parse_test.go`

**Interfaces:**
- Produces:
  - `type state struct { cwd string; last time.Time; tool string }`
  - `func parse(tail []byte) state` — lines are split on `\n`; each line that is a JSON object is read; others are skipped. `cwd`: the last non-empty `cwd` field. `last`: the newest `timestamp` (RFC 3339). `tool`: name of the latest `tool_use` block (in `message.content` of a line with `type` `assistant`) whose `id` no later `tool_result` block (in `message.content` of a `user` line) names in `tool_use_id`; `""` when none is open. `message.content` may also be a string: ignore it.
  - `func rootOf(cwd string, roots []string, fold bool) (string, bool)` — the longest root that equals cwd or is a parent of it by whole segments; returns the root as given. With `fold` (Windows): `\` becomes `/` and comparison is case-insensitive. Paths are cleaned with `path.Clean` after that normalization.

- [ ] **Step 1: Write the failing tests**

```go
func TestParseRunningTool(t *testing.T)      // assistant tool_use id a (Bash), user tool_result a, assistant tool_use id b (Read) → tool "Read", cwd and last from the newest line
func TestParseNoOpenTool(t *testing.T)       // every tool_use answered → tool ""
func TestParseSkipsBrokenLines(t *testing.T) // tail starts with `ll,"cwd":"/x"}`, ends with a half line `{"type":"assi`; middle lines still give cwd "/r/a" and last
func TestParseStringContent(t *testing.T)    // user line with "content":"hello" does not panic; cwd read
func TestParseNoCwd(t *testing.T)            // only ai-title / last-prompt lines → cwd ""
func TestRootOf(t *testing.T)                // table:
//   "/r/main/sub", {"/r/main"} → "/r/main", true
//   "/r/main/.claude/worktrees/x/y", {"/r/main", "/r/main/.claude/worktrees/x"} → the nested root
//   "/r/plandeck-old", {"/r/plandeck"} → false
//   "/r/main", {"/r/main"} → true
//   fold: `C:\Users\Me\Repo\sub`, {`c:\users\me\repo`} → `c:\users\me\repo`, true
//   no fold: "/R/Main", {"/r/main"} → false
```

- [ ] **Step 2: Run** `go test ./internal/session/` — expected: FAIL (undefined: parse, rootOf).

- [ ] **Step 3: Implement `parse` and `rootOf` in `internal/session/parse.go`** with a package comment that says the package only reads. Decode each line into a small struct with only the fields used (`type`, `cwd`, `timestamp`, `message.content` as `json.RawMessage`, then decoded as a list of blocks when it starts with `[`). Keep open tools in insertion order (slice of ids plus map id→name).

- [ ] **Step 4: Run** `go test ./internal/session/` — expected: PASS.

- [ ] **Step 5: Commit** `git add internal/session && git commit -m "session: parse a Claude Code log tail and match worktree roots"`

### Task 2: Read sessions from the projects folder

**Files:**
- Create: `internal/session/session.go`
- Test: `internal/session/session_test.go`

**Interfaces:**
- Consumes: `parse`, `rootOf` from Task 1.
- Produces:
  - `const Window = 2 * time.Hour`, `const TailBytes = 2 << 20`
  - `type Session struct { ID string; Root string; LastActivity time.Time; Tool string; Subagents int }` — `Root` is one of the given roots; `Tool` the running tool's name or `""`; `Subagents` the running sub-agents.
  - `func ProjectsDir() (string, error)` — `$CLAUDE_CONFIG_DIR/projects` when set, else `<home>/.claude/projects`.
  - `func Read(projectsDir string, roots []string, now time.Time) []Session` — newest `LastActivity` first.

- [ ] **Step 1: Write the failing tests** (fixtures written into `t.TempDir()`, mtimes set with `os.Chtimes`)

```go
func TestReadAssignsSessionsToRoots(t *testing.T) // two project folders, logs with cwd under root A and root B → 2 sessions, IDs = file names without .jsonl, sorted newest first
func TestReadSkipsOldLogs(t *testing.T)           // mtime now-3h → no session
func TestReadSkipsForeignCwd(t *testing.T)        // cwd outside all roots, and a log without cwd → none
func TestReadOnlyTail(t *testing.T)               // log: first line with cwd "/elsewhere", then > TailBytes of padding lines, last line with cwd under root → session found (cwd from the tail)
func TestReadCountsRunningSubagents(t *testing.T) // <id>/subagents: agent-a (meta finished:false, recent), agent-b (finished:true), agent-c (no meta, recent), agent-d (finished:false, mtime now-3h) → Subagents 2
func TestReadResolvesSymlinkedCwd(t *testing.T)   // root = EvalSymlinks(dir); cwd written via a symlink to dir → session found
func TestReadMissingDir(t *testing.T)             // Read on a missing path → nil
func TestProjectsDir(t *testing.T)                // t.Setenv("CLAUDE_CONFIG_DIR", d) → d/projects; empty → home/.claude/projects
```

- [ ] **Step 2: Run** `go test ./internal/session/` — expected: FAIL (undefined: Read, ProjectsDir).

- [ ] **Step 3: Implement in `internal/session/session.go`.** `Read`: `os.ReadDir` on the projects folder, then on each folder; take `*.jsonl` whose `ModTime` is after `now-Window`. Tail: seek to `max(0, size-TailBytes)`; when not at 0, drop the bytes up to and including the first `\n`. Resolve the parsed cwd with `filepath.EvalSymlinks` (keep it as is on error), then `rootOf(cwd, roots, runtime.GOOS == "windows")`. `LastActivity` is `state.last`, or the file's mtime when the tail had no timestamp. Sub-agents: `<folder>/<id>/subagents/agent-*.jsonl` modified in the window whose `.meta.json` is missing or has `finished` not true. Every I/O error skips that folder, file or sub-agent.

- [ ] **Step 4: Run** `go test ./...` and `go vet ./...` — expected: PASS, no output from vet.

- [ ] **Step 5: Smoke test against the real logs** with a throwaway `go test -run` or `go run` snippet (not committed): `Read(ProjectsDir(), roots of this repo, time.Now())` lists this session with root = this worktree.

- [ ] **Step 6: Commit** `git add internal/session && git commit -m "session: read live Claude Code sessions per worktree"`
