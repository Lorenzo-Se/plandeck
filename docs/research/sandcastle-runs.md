# What a Sandcastle run leaves for an outside observer

Research for [#34](https://github.com/Lorenzo-Se/plandeck/issues/34), a child of the map [#31](https://github.com/Lorenzo-Se/plandeck/issues/31).

**Question.** What can a process outside Sandcastle (plandeck) observe about Sandcastle runs, to show them at their Tasks?

**Source.** [mattpocock/sandcastle](https://github.com/mattpocock/sandcastle) at commit [`2581ce9`](https://github.com/mattpocock/sandcastle/tree/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51) (2026-12-18). Every link below points at that commit. A claim marked *(inferred)* follows from the code but is not stated or tested by Sandcastle.

## Summary

- On the host, a run leaves three things under `.sandcastle/`, all git-ignored: a **run log** (plain text, append-only), a **worktree** (a real `git worktree`), and a **lock** (JSON holding a pid). Only the lock says whether a run is alive, and only runs on a named branch take one.
- **The branch is the only link from a run to an issue.** Under the `branch` strategy the caller names it. The planner templates and Sandcastle's own loop use `sandcastle/issue-<n>`. The GitHub Actions workflows use `agent/issue-<n>-<slug>`. Under `merge-to-head` the branch is `sandcastle/[<name>/]<timestamp>-<random>` and names no issue. Under `head` there is no branch of the run's own.
- **Iteration counter, idle state and end** are written to the run log as text lines: `Iteration i/N`, `Agent idle for N minutes`, `Agent signaled completion after i iteration(s).`, `Run complete: …`. `stopReason` exists only in the in-process result (`IterationResult`). The log carries only rough text equivalents.
- **Claude Code session logs reach the host's `~/.claude/projects` only after each iteration**, copied by Sandcastle with their `cwd` rewritten to the main checkout. The exception is `noSandbox()`, where Claude writes there live. Docker and Podman keep the live log inside the container. Seatbelt and Bubblewrap keep it in a private home under the host temp dir. Cloud sandboxes never send it to the host.
- **The label-driven GitHub Actions workflows are Sandcastle's own dogfooding, not something `sandcastle init` installs.** They leave `agent:*` labels, a branch `agent/issue-<n>-<slug>`, a draft PR `Fix #<n>: <title>` whose body says `Closes #<n>`, failure comments and Actions runs. They leave nothing on a developer's machine.

## The pieces of a run

A **run** is one call to `run()`. It takes up to `maxIterations` **iterations**, default 1. Each iteration is one invocation of the agent in a fresh context ([pieces-of-a-run.md, Iteration](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/pieces-of-a-run.md#iteration)). A **Loop** in plandeck's sense is the user's own main file around `run()`. Examples are `.sandcastle/main.mts` from an init template, or Sandcastle's own [`.sandcastle/run.ts`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.sandcastle/run.ts), which calls `run()` many times: planner, then implementers in parallel, then reviewer, then merger, in an outer `for` loop of its own. Sandcastle sees each `run()` separately. Nothing on disk ties the runs of one Loop together. Shared branch names are the closest thing to a tie.

Sandcastle writes `locks/`, `logs/` and `worktrees/` under `.sandcastle/`, and its `.gitignore` keeps all three out of git ([config-directory.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/config-directory.md)).

## `.sandcastle/logs/`: the run log

**When.** A run writes the log in log-to-file mode, which is the default display mode. A run with `logging: { type: "stdout" }` writes no log ([run-logs.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/run-logs.md)). The CI workflows run that way, see [below](#label-driven-github-actions-workflows).

**Name.** `.sandcastle/logs/<file>` unless `logging.path` overrides it ([`run.ts` L703-716](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L703-L716), [`buildLogFilename` L147-162](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L147-L162)):

| Branch strategy | File name |
| --- | --- |
| `head` | `<current-branch>[-<name>].log` |
| `branch` | `<branch>[-<name>].log` |
| `merge-to-head` | `<target-branch>-<temp-branch>[-<name>].log` |

In branch names, `/ \ : * ? " < > |` become `-` ([L103-104](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L103-L104)). The run's `name` is lowercased, and each character outside `[a-z0-9_.-]` becomes `-`. For example, the planner template's implementer on issue 42 writes `.sandcastle/logs/sandcastle-issue-42-implementer.log`. `createSandbox()` and `createWorktree()` name their logs the same way, without the target-branch prefix ([`createSandbox.ts` L492](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/createSandbox.ts#L492), [`createWorktree.ts` L436](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/createWorktree.ts#L436)).

**Format.** Plain UTF-8 text, appended (`flag: "a"`), never rotated or truncated. A second run on the same branch with the same name appends to the same file. ([`Display.ts` FileDisplay L60-170](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Display.ts#L60-L170).)

- Each run starts with a delimiter line: `--- Run started: <ISO-8601 timestamp> ---` ([L161](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Display.ts#L161)).
- A summary block follows: `Sandcastle Run`, then `  Agent: …`, `  Sandbox: …`, `  Max iterations: …`, `  Branch: …` ([`run.ts` L784-791](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L784-L791), [`buildRunSummaryRows`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L177-L184)).
- Status lines, with the `[<name>] ` label stripped ([L107-108](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Display.ts#L107-L108)): `Iteration i/N`, `Agent started`, `Agent stopped`, `Capturing session`, `Resuming session`, `Agent idle for N minutes`, `Agent reached its turn limit (maxTurns)`, `Agent reached its budget limit (maxBudgetUsd)`, `Agent signaled completion after i iteration(s).`, `Reached max iterations (N).` ([`Orchestrator.ts` L513, L575, L631-633, L741-750, L880-896](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Orchestrator.ts#L513)).
- Spinner and task lines: `<message>...` then `<message> done (<seconds>s)`, for example `Setting up sandbox` ([L110-140](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Display.ts#L110-L140)).
- The agent's text, streamed as raw chunks, and one line per tool call in the form `<ToolName>(<formatted args>)` ([L147](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Display.ts#L147)).
- At the end: `Run complete: agent finished after N iteration(s).` or `Run complete: reached N iteration(s) without completion signal.`, then `Context window: …` per iteration ([`reportRunEnd` L537-551](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L537-L551)). On failure, the error message is written as a status line ([L831-834](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L831-L834)).
- With `logging.verbose: true`, every raw output line of the agent is written too.

The log records neither the pid nor the agent session id. These lines are human display strings, not a documented format. They can change in any release.

## `.sandcastle/worktrees/`: one git worktree per branch

The `merge-to-head` and `branch` strategies, and `createWorktree()`, create a worktree at `.sandcastle/worktrees/<folder>`. `head` creates none ([where-commits-land.md, Worktree](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/where-commits-land.md#worktree)). The folder is the branch name with each `/` replaced by `-` ([`WorktreeManager.ts` L614](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/WorktreeManager.ts#L614)). It is an ordinary git worktree, so `git worktree list` shows it with its branch, and so does plandeck's worktree scan.

**Lifetime.** Sandcastle removes the worktree when the run ends. It keeps the worktree on disk if it has uncommitted changes, if git can't check it or remove it, or if the run was aborted ([where-commits-land.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/where-commits-land.md#worktree)). A later run on the same branch reuses a kept worktree. When any sandbox starts, Sandcastle removes folders under `.sandcastle/worktrees/` that git no longer lists ([config-directory.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/config-directory.md#sandcastleworktrees)). **So a worktree on disk does not mean a live run.**

## `.sandcastle/locks/`: who holds a branch's worktree

**When.** Only a run on a named branch takes a lock: the `branch` strategy, `createWorktree()`, or `createSandbox()` with `branch`. "merge-to-head branches are unique per run" ([`worktreeLock.ts` header](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/worktreeLock.ts#L1-L20)). A `createSandbox()` handle holds the lock across every `run()` made on it. In the review templates, the implementer and the reviewer share one lock.

**File.** `.sandcastle/locks/<worktree-folder>.lock` ([`worktreeLockFile.ts` L30-31](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/worktreeLockFile.ts#L30-L31)). It holds JSON ([L14-20](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/worktreeLockFile.ts#L14-L20), written at [`worktreeLock.ts` L155-160](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/worktreeLock.ts#L155-L160)):

```json
{"pid": 48213, "branch": "sandcastle/issue-42", "acquiredAt": "2026-12-18T13:26:38.123Z"}
```

It is written whole and hard-linked into place, so a reader never sees half a file. `pid` belongs to the host Node process that runs the Loop's main file, not to the agent. Sandcastle treats the lock as live while `kill(pid, 0)` succeeds (EPERM counts as alive) ([`isProcessAlive`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/worktreeLockFile.ts#L32-L55)). It deletes the lock when the run gives the worktree back. A dead owner's lock is removed by the next opener, so a stale lock can sit on disk until then ([config-directory.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/config-directory.md#sandcastlelocks)). Temp files `<name>.lock.<pid>.<hex>.tmp` can appear briefly beside it.

**For an observer**, a lock whose pid is alive is the one durable "running now" signal on disk. It exists for named-branch runs only.

## Branch names per strategy

| Strategy | `branchStrategy` | Branch the agent commits to | Worktree | Lock |
| --- | --- | --- | --- | --- |
| Head (default for bind-mount and no-sandbox) | `{type:"head"}` | the host's current branch | none, the agent writes in your checkout | none |
| Merge-to-head (default for isolated) | `{type:"merge-to-head"}` | `sandcastle/<YYYYMMDD-HHMMSS>-<random>`, or `sandcastle/<name>/<…>` when the run has a `name`; merged into the current branch afterwards | yes | none |
| Branch | `{type:"branch", branch}` | the name you give | yes | yes |

Sources: [where-commits-land.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/where-commits-land.md#branch-strategy), [`generateTempBranchName` L94-110](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/WorktreeManager.ts#L94-L110), [`resolveRunBranches` L651-676](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L651-L676). A failed merge-to-head run keeps its temporary branch if the agent committed to it.

**What real Loops name their branches:**

| Loop | Branch | Issue in the name? |
| --- | --- | --- |
| `simple-loop` template | merge-to-head, `sandcastle/worker/<ts>-<rand>` ([main.mts L10, L33](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/templates/simple-loop/main.mts#L10)) | no: the agent picks an issue itself ([prompt.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/templates/simple-loop/prompt.md)) |
| `sequential-reviewer` template | `sandcastle/sequential-reviewer/<Date.now()>` ([main.mts L54](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/templates/sequential-reviewer/main.mts#L54)) | no |
| `parallel-planner[-with-review]` templates | `sandcastle/issue-<id>`, which the planner agent is told to use "exactly" ([plan-prompt.md L25](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/templates/parallel-planner/plan-prompt.md#L25)) | yes |
| Sandcastle's own `.sandcastle/run.ts` | `sandcastle/issue-<n>` ([plan-prompt.md L23](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.sandcastle/plan-prompt.md#L23)) | yes |
| GitHub Actions `agent:implement` | `agent/issue-<n>-<slug, ≤50 chars>` ([agent-implement.yml L117](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.github/workflows/agent-implement.yml#L117)) | yes |

With GitHub Issues, init's prompts list only open issues labelled `Sandcastle`. They close a finished issue with `gh issue close <ID> --comment "Completed by Sandcastle"` ([`InitService.ts` L923-925](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/InitService.ts#L923-L925)). The planner templates' implementers are told *not* to close the issue. They leave a comment if the work is unfinished ([implement-prompt.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/templates/parallel-planner/implement-prompt.md)). Init never uses the `ready-for-agent` label. That label comes from Matt's skills, not from Sandcastle.

## Iteration counter, `stopReason` and idle detection

| Signal | In process (`RunResult`) | Readable from outside |
| --- | --- | --- |
| Iteration counter | `result.iterations.length` | `Iteration i/N` lines in the run log. A Loop's outer counter, such as `=== Iteration 3/10 ===` in Sandcastle's `run.ts`, goes to the Loop's stdout only. |
| `stopReason` | `IterationResult.stopReason`: `"completion-signal" \| "max-turns" \| "max-budget" \| "exited"` ([`Orchestrator.ts` L428-447](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Orchestrator.ts#L428-L447)) | Not written as such. Rough equivalents: `Agent signaled completion after i iteration(s).`, `Agent reached its turn limit (maxTurns)`, `Agent reached its budget limit (maxBudgetUsd)`, or just `Agent stopped` for `exited`. |
| Completion | `result.completionSignal`, default `<promise>COMPLETE</promise>` ([L382](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Orchestrator.ts#L382)) | The `Run complete: …` line, or the signal text itself in the streamed output. |
| Idle | the run fails with `AgentIdleTimeoutError` after `idleTimeoutSeconds`, default 600 s ([L383](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Orchestrator.ts#L383)) | `Agent idle for N minutes` once a minute while the agent is silent ([loops-tasks-and-timeouts.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/loops-tasks-and-timeouts.md#idle-timeout)), then the error line. The log file's modification time also stops advancing. |
| Hanging after completion | completion timeout, default 60 s ([L384](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Orchestrator.ts#L384)) | `Completion signal seen but agent process is hanging — force-completing after …` |
| Live per-event stream | `logging.onAgentStreamEvent(event)`, each event tagged with its `iteration` ([run-logs.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/run-logs.md)) | Only if the Loop's own code forwards it somewhere. |

So an outsider learns iteration progress, idle state and how a run ended only by **tailing the run log and matching display strings**. The structured values (`stopReason`, `sessionId`, `usage`, `commits`) never leave the Loop's process unless the Loop writes them out itself.

## Do Claude Code session logs reach the host's `~/.claude/projects`?

Sandcastle starts Claude Code headless and relies on Claude writing its session JSONL inside the sandbox. **Capture** copies that JSONL to the host after each iteration, while the sandbox is still alive. It also does this as a best effort when an iteration fails. Capture is on by default (`captureSessions: true`) for every bind-mount provider ([sessions-and-structured-output.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/sessions-and-structured-output.md#agent-session), [agent-provider-api.md L136-137](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/agent-provider-api.md)). It copies the main session and any `<id>/subagents/agent-*.jsonl` to:

```
~/.claude/projects/<encodeProjectPath(hostRepoDir)>/<session-id>.jsonl
```

Each entry's `cwd` is rewritten from the sandbox path to `hostRepoDir` ([`captureClaudeSession`, `AgentProvider.ts` L704-725](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/AgentProvider.ts#L704-L725), [`rewriteEntryCwd`, `SessionStore.ts` L221-237](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/SessionStore.ts#L221-L237)). `hostRepoDir` is the directory the Loop runs from, normally the **main checkout, not the worktree** ([`Orchestrator.ts` L671-673](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/Orchestrator.ts#L671-L673), [`run.ts` L130](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/run.ts#L130)). `encodeProjectPath` is Claude Code's own scheme: every non-alphanumeric character becomes `-` ([L83-91](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/SessionStore.ts#L83-L91)). The path is built from `os.homedir()` and ignores `CLAUDE_CONFIG_DIR`, unlike plandeck's `ProjectsDir()`. `sessionStorage.hostProjectsDir` moves it.

Where the session log lives **while the agent runs**:

| Sandbox | Home inside the sandbox | Live session log | On the host's `~/.claude/projects` |
| --- | --- | --- | --- |
| `noSandbox()` | your real `$HOME` | `~/.claude/projects/<encoded worktree path, or repo root under head>/` on the host, written live ([`no-sandbox.ts` L206](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/sandboxes/no-sandbox.ts#L206)) | yes, live, at the worktree's path *(inferred: Claude's normal behaviour with cwd set to the worktree)* |
| `docker()`, `podman()` | `/home/agent`. The host home is not mounted unless you add `mounts` ([sandboxes-docker.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/sandboxes-docker.md), [`docker.ts` L96, L147](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/sandboxes/docker.ts#L96)) | inside the container `sandcastle-<uuid>` at `/home/agent/.claude/projects/-home-agent-workspace/` | only after each iteration, copied, with `cwd` = main checkout |
| `seatbelt()` (macOS) | a private dir on the host at `$TMPDIR/sandcastle-seatbelt-*/home` ([`seatbeltPrivateDirs.ts` L62-82](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/seatbeltPrivateDirs.ts#L62-L82)) | `$TMPDIR/sandcastle-seatbelt-*/home/.claude/projects/<encoded real path>/`, deleted when the sandbox closes | only after each iteration, copied, with `cwd` = main checkout |
| `bwrap()` (Linux) | `/home/agent`, bound from `$TMPDIR/sandcastle-bwrap-*/home` ([`bwrapSandbox.ts` L204, L247-251](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/src/bwrapSandbox.ts#L204)) | under that temp dir, deleted when the sandbox closes | only after each iteration, copied, with `cwd` = main checkout |
| cloud: `e2b`, `modal`, `sprites`, `vercel`, `daytona`, `cloudflare` | the cloud machine's | in the cloud only | **never**: "an isolated sandbox provider's sessions stay in the sandbox" ([sessions-and-structured-output.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/sessions-and-structured-output.md#agent-session)) |

What this means for plandeck's session reader, which matches a session to a worktree by the `cwd` in its log ([`internal/session`](../../internal/session/session.go)):

- **`noSandbox()`**: a Sandcastle iteration looks exactly like an interactive session in the worktree, live, tools included.
- **Docker, Podman, Seatbelt, Bubblewrap**: nothing appears during the iteration. When it ends, a complete JSONL appears at once with a fresh modification time and `cwd` = the main checkout. Within plandeck's 2-hour window it would look like a recent idle session at the main checkout, not at the Task. *(inferred)* Claude's own `gitBranch` field in each entry is not rewritten by capture, so it still names the sandbox branch. Reading it would tie a captured session back to its branch.
- The live temp-dir homes of Seatbelt and Bubblewrap could be read by a host process, but that is an undocumented implementation detail. The docs promise only that the private home is "new for each sandbox, and is removed when the sandbox closes" ([kinds-of-sandbox.md](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/docs/guide/kinds-of-sandbox.md#native-sandbox-provider)).
- A Docker or Podman container is visible as `sandcastle-<uuid>` in `docker ps`. *(inferred)* `docker inspect` shows its bind mount of the worktree, and the worktree gives the branch.

## Label-driven GitHub Actions workflows

These live in Sandcastle's own `.github/workflows/agent-*.yml` and `.sandcastle/agent-workflows/`. `sandcastle init` does not scaffold them, and nothing in `docs/guide` mentions `agent:*` labels. A user would copy them. Each runs Sandcastle with `noSandbox()` on the Actions runner and `logging: { type: "stdout" }` ([`implement.ts`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.sandcastle/agent-workflows/implement/implement.ts)). So it leaves **no `.sandcastle/logs`, locks, worktrees or session logs on any developer's machine**. Everything observable is on GitHub:

| Workflow | Trigger | Leaves behind |
| --- | --- | --- |
| [`agent-implement.yml`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.github/workflows/agent-implement.yml) | label `agent:implement` on an **issue** | Removes `agent:implement` and adds `agent:in-progress`, which is always removed at the end. Branch `agent/issue-<n>-<slug>`, commits by `sandcastle-agent[bot]`, force-pushed. A **draft PR** titled `Fix #<n>: <title>` with the body `Closes #<n>` / `Implemented by the Sandcastle agent workflow.`, labelled `agent:review`. On failure: `agent:blocked` plus a comment "`agent:implement` run failed. **Reason:** … **Workflow run:** <url>". It refuses sub-issues and issues that have sub-issues, adding `agent:blocked` and a comment. It refuses an issue a collaborator's open PR already closes, with a comment. One run per issue at a time (`concurrency: agent-implement-issue-<n>`). |
| [`agent-review.yml`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.github/workflows/agent-review.yml) | label `agent:review` on a **PR** | `agent:in-progress` while it runs. A PR review with event `COMMENT`, possibly commits pushed to the branch, replies to review threads. `gh pr ready` turns the draft into a ready PR. On failure: `agent:blocked` plus a comment. |
| [`agent-implement-pr.yml`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.github/workflows/agent-implement-pr.yml) | label `agent:implement` on a **PR** | Works through review feedback: `agent:in-progress`, commits, thread replies, inline and top-level comments. On failure: `agent:blocked` plus a comment. |
| [`agent-update-branch.yml`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.github/workflows/agent-update-branch.yml) | label `agent:update-branch` on a same-repo **PR** | Merges main in and resolves conflicts, then comments on the PR. Same in-progress and blocked labels. |
| [`agent-config-refresh.yml`](https://github.com/mattpocock/sandcastle/blob/2581ce9a6f8cae78ea0aa0a8672fbc397e2a2d51/.github/workflows/agent-config-refresh.yml) | weekly cron | A PR from `chore/agent-config-refresh`, not tied to any issue. |

So for a Task, the CI path shows up as: the issue's labels (`agent:in-progress` live, `agent:blocked` on failure), the issue's comments, a draft PR that `Closes #<n>` on branch `agent/issue-<n>-…`, the PR's `agent:*` labels and draft or ready state, and the Actions runs, which `gh run list --workflow agent-implement.yml` lists live.

## How a run maps to an issue

1. **Branch name.** The only link Sandcastle records. It is free-form under `branch`. It is `sandcastle/issue-<n>` in the planner templates and `agent/issue-<n>-<slug>` in CI. Under `merge-to-head` and `head` it names no issue. A Loop that names its branches `<n>-<slug>` (plandeck's own convention) needs no extra declaration: its worktree under `.sandcastle/worktrees/<n>-<slug>` is a git worktree on branch `<n>-<slug>`.
2. **Log and lock names** follow the branch, so they carry the same information.
3. **Run `name`** (for example `Implementer #42` in Sandcastle's `run.ts`) appears in the log file name and in the merge-to-head temp branch. It is free text.
4. **Agent actions** such as `gh issue view 42`, `gh issue close 42 --comment "Completed by Sandcastle"` or comments on the issue. These show in the log's tool-call lines and in the tracker after the fact. They are the only link for `simple-loop`-style runs, where the agent picks its own issue.

## Implications for plandeck (interpretation, not Sandcastle's claims)

- Under map #31's standing decision (observer only, Loops linked by declaration), a declared branch pattern is enough to link most Loops: `<n>-<slug>` with zero setup, `sandcastle/issue-<n>` for the planner templates, `agent/issue-<n>-<slug>` for CI. Runs on temp branches under `merge-to-head` can be shown as "a Sandcastle run" on the Parent, not at a child.
- "Running now" comes from a live pid in `.sandcastle/locks/*.lock` (named branches only) or a run log that is still growing. A worktree on disk proves nothing.
- Iteration, idle and end states would mean parsing display strings from `.sandcastle/logs/*.log`. That works but is brittle. Unlike session logs, Sandcastle does not treat the run log as a stable format.
- Sessions captured from Docker, Podman, Seatbelt or Bubblewrap would mislead plandeck's current session reader: they show up at the main checkout after the fact. The reader should recognise them, for example by their `gitBranch`, or skip them.
