# What Claude Code session logs reveal about skills, subagents and headless runs

Research for [#32](https://github.com/Lorenzo-Se/plandeck/issues/32), a child of the map [#31](https://github.com/Lorenzo-Se/plandeck/issues/31). The question: what can plandeck read from Claude Code's local session logs (`~/.claude/projects`) to recognise **Steps** and **Loops** without reading prompts or commands?

Researched 2026-12-19 against Claude Code 2.1.312 to 2.1.353.

## Sources and method

- **plandeck's own reader**: `internal/session/session.go` and `internal/session/parse.go` (what it reads today), `internal/server/server.go` (`readSessions`), and `internal/source/issues.go` (`BranchID`).
- **Official Claude Code docs**: [Sessions: where transcripts are stored](https://code.claude.com/docs/en/sessions.md#where-transcripts-are-stored), [Subagents](https://code.claude.com/docs/en/sub-agents.md), [Hooks](https://code.claude.com/docs/en/hooks.md), [Monitoring](https://code.claude.com/docs/en/monitoring-usage.md), [Worktrees](https://code.claude.com/docs/en/worktrees.md), [Headless](https://code.claude.com/docs/en/headless.md), [Environment variables](https://code.claude.com/docs/en/env-vars.md), [Errors](https://code.claude.com/docs/en/errors.md).
- **Real logs on one machine**: about 390 session logs and 1,600 subagent logs across about 100 project folders. A script counted record types, field names, field types and enum-like values. It printed no message text.
- **Controlled experiment**: a throwaway repo on branch `42-demo-task` with one synthetic skill `hello`. It ran `claude -p "/hello"` and `claude -p "Use the hello skill now."`, once with the parent's environment and once with `CLAUDE_CODE_ENTRYPOINT` unset.
- **Loop definitions**: Matt Pocock's `implement`, `implement-spec` and `software-factory` skills, and Sandcastle's docs ([Kinds of sandbox](https://github.com/mattpocock/sandcastle/blob/main/docs/guide/kinds-of-sandbox.md), [Where commits land](https://github.com/mattpocock/sandcastle/blob/main/docs/guide/where-commits-land.md), [Config directory](https://github.com/mattpocock/sandcastle/blob/main/docs/guide/config-directory.md)).

All example values below are synthetic.

> **Stability warning.** The docs say the entry format "is internal to Claude Code and changes between versions, so scripts that parse these files directly can break on any release" ([Sessions](https://code.claude.com/docs/en/sessions.md#where-transcripts-are-stored)). Every field below was observed, not promised. plandeck's reader already treats a format it does not understand as "no session", never as an error (`internal/session/parse.go`, package doc). Any new signal should keep that rule.

## What plandeck reads today

`session.Reader.Read` walks every folder in the projects directory and every `<session-id>.jsonl` modified in the last 2 hours. It reads the last 2 MiB of each one. From each line it keeps only these fields: `type`, `subtype`, `cwd`, `timestamp`, `isMeta`, `isCompactSummary`, `isApiErrorMessage`, `message.stop_reason` and the content blocks' `type`, `id`, `name` and `tool_use_id` (`internal/session/parse.go`, `line` and `block`). To tell a person's turn from a slash command or an interrupt, it also checks the *prefix* of user text (`userTurn`).

It maps a session to a worktree by the newest `cwd` (`rootOf`). It counts running subagents from `<session-id>/subagents/agent-*.jsonl` and the `finished`/`stoppedByUser` flags in their `.meta.json` (`runningSubagents`). Each subagent counts toward the **parent's** worktree. plandeck reads no skill names, no `gitBranch` and no `entrypoint` today.

## File layout

```
~/.claude/projects/                         # or $CLAUDE_CONFIG_DIR/projects
  <cwd with non-alphanumerics as "-">/       # one folder per working directory a session started in
    <session-id>.jsonl                       # the main session
    <session-id>/subagents/agent-<agentId>.jsonl
    <session-id>/subagents/agent-<agentId>.meta.json
    <session-id>/tool-results/…              # large tool outputs (content, never read)
    memory/                                  # auto memory (content, never read)
```

- The folder rule and the `<session-id>.jsonl` name are documented ([Sessions](https://code.claude.com/docs/en/sessions.md#where-transcripts-are-stored)). So is the subagent path `{sessionId}/subagents/agent-{agentId}.jsonl` ([Subagents](https://code.claude.com/docs/en/sub-agents.md)). The `SubagentStop` hook's `agent_transcript_path` points at that same file ([Hooks](https://code.claude.com/docs/en/hooks.md)).
- A subagent's log lives under its **parent's** project folder, even when the subagent works in another worktree. Every observed log file held exactly one `sessionId`. Subagent lines carry the parent's `sessionId` plus their own `agentId`.
- Every line in a subagent file had `isSidechain: true`. Every line in a main file had `isSidechain: false`.

## Record types

A line is one JSON object with a `type`. The common envelope on `user`, `assistant`, `attachment` and `system` lines is `uuid`, `parentUuid`, `sessionId`, `timestamp`, `cwd`, `gitBranch`, `entrypoint`, `version`, `userType` and `isSidechain`. Subagent lines add `agentId`.

| `type` | What it is | Structure plandeck can use (no text) |
|---|---|---|
| `user` | A person's message, a tool result, or an injected meta line | `isMeta`, `promptSource`, `turnOrigin`, `origin.kind`, `toolUseResult.commandName` (Skill result), `toolUseResult.agentId` (Agent result) |
| `assistant` | One model response block | `message.content[].type` (`tool_use`, `text`, `thinking`), `tool_use.name`, `message.stop_reason`, `attributionSkill`, `attributionAgent` (subagents), `attributionPlugin` |
| `attachment` | Context Claude Code adds | `attachment.type`: `invoked_skills`, `skill_mention`, `skill_listing`, `queued_command`, `task_status`, `environment`, … |
| `system` | Housekeeping | `subtype`: `turn_duration`, `stop_hook_summary`, `compact_boundary`, `local_command`, `api_error`, `away_summary`, … |
| `worktree-state` | The session entered a worktree (`--worktree` or the `EnterWorktree` tool) | `worktreeSession.{worktreeName, worktreeBranch, worktreePath, originalBranch, originalCwd}` |
| `pr-link` | The session opened or linked a PR | `prNumber`, `prRepository`, `prUrl` |
| `derived-from` | This session continues others | `sessions[].{id, type, via}` with `via` `resume` or `compact` |
| `tools-used` | Tools used so far | `tools[]` (tool names) |
| `cost-state` | Running totals | durations, `totalLinesAdded`/`Removed`, per-model usage |
| `call-started` | A tool call began | `name`, `toolUseId` (its `input` is a command: never read) |
| `queue-operation` | A prompt was queued or dequeued | `operation` (`enqueue`, `dequeue`, `remove`); its `content` is **prompt text** |
| `last-prompt`, `ai-title` | Resume-picker metadata | `lastPrompt` is **prompt text**; `aiTitle` is a title generated from it |
| `session-owner`, `mode`, `permission-mode`, `relocated`, `file-history-snapshot`, `api-request*`, … | Account, mode, checkpoints, wire records | not needed |

Off limits under the map's rules: `message.content` text, `tool_use.input` (including the Skill tool's `args` and the Agent tool's `prompt`), `<command-args>`, `queue-operation.content`, `last-prompt.lastPrompt`, `ai-title.aiTitle`, `toolUseResult` bodies, and `attachment.prompt`/`content`. A reader should not even decode them.

## Skill invocations

Skills leave three independent traces. The skill name appears without the prompt in all three.

1. **The Skill tool** (Claude invokes it, or a person tells Claude to). The `assistant` line holds a `tool_use` block with `name: "Skill"` and `input: {"skill": "<name>"}`. The input may also carry `args`, which is prompt text. The `user` line with the result has `toolUseResult: {"success": true, "commandName": "<name>"}`, then an `isMeta: true` line injects the skill body.
2. **A slash command** typed by a person or passed as a `-p` prompt. The `user` line's content is a string of the form `<command-message>hello</command-message>\n<command-name>/hello</command-name>`, with `<command-args>…</command-args>` when arguments were given. An `isMeta: true` line follows with the skill body. **No Skill tool call appears.** plandeck's `userTurn` already recognises the `<command-name>` prefix. The name can be read between `<command-name>/` and `</command-name>` without reading the arguments. Built-ins such as `/clear` and `/compact` use the same form, and some of them also write `system` lines with `subtype: "local_command"`.
3. **`attributionSkill`** on every `assistant` line produced while a skill is active, for example `"attributionSkill": "hello"`, or `"<plugin>:<skill>"` for plugin skills. In the experiment it appeared on both paths (Skill tool and `/hello`). Across real logs, 576 of 618 Skill-tool results were followed by assistant lines whose `attributionSkill` matched the `commandName`. The docs describe the matching OpenTelemetry attribute `skill.name` as "Skill active for the request, set by the Skill tool or a `/` command, or inherited by a spawned subagent" ([Monitoring](https://code.claude.com/docs/en/monitoring-usage.md)). In the JSONL logs, though, inheritance into subagents was **unreliable**: most subagent lines of a real `/implement-spec` run had no `attributionSkill`.

`attributionSkill` is the single best "which skill is active now" signal: one field on the newest assistant line, no text involved. The Skill tool name and `commandName` mark the moment a skill starts, which a **Trail** needs. Nested skills (`/implement` calling `tdd`, then `code-review`) switch `attributionSkill` as each one is called.

Smaller traces: `attachment.type: "invoked_skills"` carries `skills[].{name, path, content}` and is re-injected after compaction, so it tells which skills a session has used (`content` is off limits). `skill_mention` (`skillName`) and `dynamic_skill` (`skillNames[]`) also exist.

## Subagents

- **Spawn**: an `assistant` `tool_use` with `name: "Agent"`. Its input keys are `description`, `prompt`, `subagent_type`, `model`, `run_in_background` and, for a worktree, `isolation: "worktree"`. Only `subagent_type`, `run_in_background` and `isolation` are structural.
- **Link parent and child**: the Agent tool's result line has `toolUseResult.agentId`, the subagent file is `agent-<agentId>.jsonl`, and its `.meta.json` has `toolUseId` equal to the parent's `tool_use.id`.
- **`agent-<id>.meta.json`** (observed keys): `agentType` (for example `general-purpose`, `Explore` or a custom type), `isBuiltIn`, `description` (model-written free text), `model`, `requestShape` (`background` or `foreground`), `spawnDepth` (1, or 2 for nested, with `parentAgentId`), `requestNonInteractive`, `finished`, `stoppedByUser`, `isFork`, and with worktree isolation `spawnedWithWorktree: true`, `worktreeBranch` and `worktreePath`.
- **Worktree subagents**: branch `worktree-agent-<hex>`, path under `.claude/worktrees/agent-<hex>` ([Worktrees](https://code.claude.com/docs/en/worktrees.md)). In 18 of 19 observed worktree subagents, every line's `cwd` was the `worktreePath`. **But `gitBranch` on their lines was the parent's branch in all 19**, not the worktree's. `gitBranch` is not reliable there; the worktree's real branch has to come from `git worktree list`, which plandeck already runs.
- **Subagent lines** carry `attributionAgent` (the agent type) and `agentId`.
- **Today's gap**: `runningSubagents` counts a running subagent toward the parent's worktree. An implementer working in `.claude/worktrees/agent-<hex>` should instead show at *that* worktree. plandeck can get its root from the subagent's `cwd` (or `meta.worktreePath`) through the same `rootOf` it uses for sessions.

## Headless (`claude -p`) versus interactive

| Signal | Interactive terminal | `claude -p` from a shell | Interactive app built on the Agent SDK | Notes |
|---|---|---|---|---|
| `entrypoint` | `cli` | `sdk-cli` | `sdk-ts` (or `sdk-py`) | Documented values also include `claude-vscode`, `claude-desktop` and `remote` ([Monitoring](https://code.claude.com/docs/en/monitoring-usage.md), `app.entrypoint`) |
| First real user line `promptSource` | `typed` | `sdk` (absent for a slash-command prompt) | `sdk` | observed only |
| First real user line `turnOrigin` | `human` | `sdk` | `human` | observed only; later turns can be `peer`, `task_notification` or `scheduled` |
| `system` `turn_duration` | yes (most sessions) | no | no | plandeck's `parse` already treats it as end of turn |
| `file-history-snapshot`, `permission-mode`, `away_summary` | yes | no | no | interactive features (checkpoints, mode switches) |

- **`entrypoint` is inherited.** It comes from the `CLAUDE_CODE_ENTRYPOINT` environment variable. A `claude -p` started from inside another Claude Code session (by an agent's Bash tool, or by a Loop script that an agent launched) logged `entrypoint: "sdk-ts"`, the parent's value. Started with that variable unset, the same run logged `sdk-cli`. A Loop script started from a person's own shell logs `sdk-cli`.
- The sturdier headless marker is **`turnOrigin: "sdk"` on the first non-meta user line**. It was `sdk` in every observed `-p` run, inherited environment or not, and `human` in every interactive session, including SDK-based chat apps. It is an undocumented field, so a reader should prefer `entrypoint == "sdk-cli"` when present and fall back to `turnOrigin`.
- Interactive sessions on the same machine can be `sdk-ts`, so **`entrypoint` alone cannot tell "headless" from "not the terminal CLI"**.
- **No log at all**: `--no-session-persistence`, `CLAUDE_CODE_SKIP_PROMPT_HISTORY`, and an inherited `CLAUDE_CODE_CHILD_SESSION` marker from such a parent ([Env vars](https://code.claude.com/docs/en/env-vars.md), [Errors](https://code.claude.com/docs/en/errors.md)). `CLAUDE_CODE_DISABLE_NESTED_SESSION_ID` makes a nested `claude -p` write into its parent's transcript instead of its own.

## Working directory, branch, worktree, session boundaries

- `cwd` is on every envelope line and follows the session (plandeck already uses the newest one). A `relocated` record (`relocatedCwd`) appears when the directory moves.
- `gitBranch` is per line and follows the checkout: about 120 of 390 main sessions changed it at least once. `HEAD` means detached. It is stale on worktree subagents (see above), so mapping `cwd` → worktree → branch through git stays the reliable route. That is what plandeck does today with `<n>-slug` branches (`BranchID`).
- `worktree-state` tells that a session entered a worktree and which branch it came from (`originalBranch`). The [statusline](https://code.claude.com/docs/en/statusline.md) `worktree.*` fields document the same data.
- **`/clear` starts a new `<session-id>.jsonl`.** Its first user line is the `<command-name>/clear</command-name>` string, and nothing links it back to the cleared session. `derived-from` only records `resume` and `compact`.
- `pr-link` (`prNumber`, `prRepository`, `prUrl`) is a structured trace of the PR Step and needs no text.

## The three Loops

| | Manual Loop | Deterministic Loop | `/implement-spec` |
|---|---|---|---|
| Sessions | One interactive session per ticket, one after another, each a new file (often begun with `/clear`) | A row of headless sessions, one per ticket, back to back | One session, usually interactive, with many subagents |
| Headless marker | `turnOrigin: human`; `entrypoint` `cli` or an SDK chat app | `turnOrigin: sdk`; `entrypoint` `sdk-cli` unless inherited | orchestrator `human`; every subagent has `isSidechain: true` and `requestNonInteractive: true` |
| Skill signal | `<command-name>/implement` (`implement` has `disable-model-invocation: true`, so a person types it), then `attributionSkill: implement` | Only if the run's prompt is a slash command or the model calls a skill; a plain prompt leaves no skill name | `attributionSkill: implement-spec` on the orchestrator; Agent calls with `isolation: "worktree"`, `run_in_background: true` |
| Concurrency | One live session at a time | One live session at a time (by default) | Several live worktree subagents under one parent, plus foreground subagents without a worktree (merger, reviewer) |
| Where it works | Whatever worktree or branch the person chose | Whatever the script chose | Implementers: `.claude/worktrees/agent-<hex>` on `worktree-agent-<hex>`; mergers: the integration branch |
| Which child | Only from the branch name (`<n>-slug`), if the person used one | Only from the branch name, or a declaration in the Flow | **Not structured.** The worktree branch carries no ticket number; `meta.description` often names the ticket, but it is model-written free text |

The separating signals, in order of strength:

1. **Subagents with `isolation: "worktree"` under one session, plus `attributionSkill: implement-spec`** → `/implement-spec`. In the one real run observed, 16 subagents had worktrees (background) and about 19 had none (foreground mergers and reviewers).
2. **Headless marker** (`turnOrigin: sdk` / `entrypoint: sdk-cli`) on sessions in a row → deterministic Loop.
3. **Interactive sessions, one at a time, each starting fresh with `/implement`** → manual Loop.

Neither of the last two Loops can be told apart from ad-hoc work by the logs alone. A person running one interactive session on a ticket looks like one turn of a manual Loop. That fits the charting decision that a deterministic Loop is linked by **declaration** (`plandeck start <n>` branch names or the Flow definition).

## What cannot be observed

- **Which ticket** a session, run or subagent works, unless a branch name carries it. The ticket is in the prompt, `<command-args>`, Skill `args` or the Agent `prompt`, all off limits. `meta.description` is model-written text and only sometimes contains `#<n>`.
- **Sandcastle runs in a sandbox.** Docker, Podman and the native sandboxes (bwrap, Seatbelt) give the agent a private home that "is removed when the sandbox closes", so Claude Code's logs never reach the host's `~/.claude/projects` ([Kinds of sandbox](https://github.com/mattpocock/sandcastle/blob/main/docs/guide/kinds-of-sandbox.md)). Only `noSandbox()` writes host logs. What a Sandcastle run leaves on the host is git (`.sandcastle/worktrees/<branch>`, its branch), a lock in `.sandcastle/locks/`, and a run log per branch in `.sandcastle/logs/` ([Config directory](https://github.com/mattpocock/sandcastle/blob/main/docs/guide/config-directory.md)). Runs on CI runners or remote machines leave nothing local either.
- **Who drives a Loop and what it waits on.** The logs show headless versus interactive and nothing about the script, its queue or its next ticket.
- **The manual Loop as a unit.** `/clear` cuts the chain between sessions; only time order, `cwd` and the skill name relate them.
- **Sessions with saving turned off** (see above).
- **History beyond retention.** Transcripts, subagent transcripts included, are deleted after `cleanupPeriodDays`, 30 days by default ([Subagents](https://code.claude.com/docs/en/sub-agents.md)). A **Trail** must be recorded by plandeck as it observes, not rebuilt from old logs. Today's reader also sees only the last 2 MiB and the last 2 hours; a Trail needs incremental reading from a remembered offset.
- **Format stability.** `attributionSkill`, `turnOrigin`, `promptSource`, `worktree-state`, `pr-link` and the `.meta.json` keys are undocumented and may change in any release.
