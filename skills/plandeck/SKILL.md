---
name: plandeck
description: Use when a project has docs/roadmap.toml or its AGENTS.md mentions plandeck - before picking what to work on, when a proposal for a task is approved, when work on a task is finished, when adding tasks or dependencies, and whenever `plandeck check` reports a problem.
---

# plandeck

`docs/roadmap.toml` is the only record of what is done, what runs and what builds on what. plandeck reads it (`next`, `check`, `serve`); you keep it true. Change it only in the situations below, and run `plandeck check` after every change.

## Commands

Run them in the project folder (or below it); they find `docs/roadmap.toml` upwards.

| Command | Use |
|---|---|
| `plandeck next` | What can start now. Use this, not your own reading of the file. |
| `plandeck check` | Validate the file. Silent and exit 0 when it is fine. |
| `plandeck serve` | Board and graph in the browser for the user. |

## Format

```toml
[[group]]
name = "Plan 3: Harvest sharing"
plan = "docs/plans/3-harvest.md"         # optional

[[group.task]]
id = "H.7"                               # unique, no spaces, always a quoted string
title = "Offers across the gardens of a town"
status = "open"                          # open | running | done
needs = ["T.4", "T.7"]                   # optional: technical dependencies
after = ["H.6b"]                         # optional: order by decision
note = "decisions.md §4, still open"     # optional: branch, task range, remarks
```

No other keys. A new task goes into the group it belongs to, at the place in the order where it comes; its id follows the scheme of its neighbours.

## needs or after

Ask: **would the work fail, or have to be redone, if the other task were not done?**

- Yes → `needs`. H.7 needs T.4 and T.7: what the trial settles must work before the product builds on it.
- No, we only decided it comes first (finish a branch, review first, one thing at a time) → `after`. H.7 comes after H.6b: the branch of H.6b is finished first.

The kind follows from the meaning, never from what `plandeck check` accepts. A task with an unfinished `needs` cannot be `running` or `done`; that error tells you the status is wrong, not the kind.

## When to change what

| Situation | Change |
|---|---|
| The user approved your proposed plan for a task | Set it to `running`, as the first step, before building. |
| The user approved the result | Set it to `done`. |
| Work is finished and tests pass, but the user has not approved the result | Leave it `running`; tell the user it is ready for review. |
| You think a new task or dependency is needed, also when a `running` task turns out to be blocked | Propose it; change nothing until the user agrees. |
| The user asks you to record a new task or dependency | Add exactly that. Dependencies you think of on top (for example an `after` on the previous task) are proposals: name them in your answer, do not write them. |
| The user asks you to record a prerequisite of a `running` task, and the prerequisite is not done | The task cannot run yet: set it back to `open` and add the `needs`. The user's request covers this; say so in your answer. |
| A task should start before its `after` tasks are done | Only with the user's okay; then set it `running` and keep the `after`. plandeck shows the skipped order. |

No other status changes. Do not touch tasks the user did not mention.

## plandeck check

Fix every problem before you answer the user.

| Message | Meaning |
|---|---|
| `X: running but needs Y, which is not done` | X cannot run yet. Set X to `open`, or finish Y first. Do not turn the `needs` into an `after`. |
| `X: needs unknown id "Y"` | Typo, or Y is missing. Fix the id, or add Y (with the user's okay). |
| `cycle: A -> B -> A` | Two tasks wait on each other. One of the dependencies is wrong; ask the user which. |
| `docs/roadmap.toml:12: ... must be a string in quotes` | Write `id = "3.7"`, not `id = 3.7`. |
| `unknown key group.task.prio` | Only the keys above exist. Put the information in `note`. |

## Red flags

- Changing `needs` to `after` (or deleting a dependency) to make `check` pass.
- Setting `done` because the tests are green.
- Adding a task or dependency the user did not ask for or agree to, including "obvious" ones you assume.
- Deciding what to do next from the file instead of `plandeck next`.
