# Roadmap changes only through validated write commands

Agents and skills change the roadmap only through plandeck's write commands (`add`, `edit`, `start`, `stop`, `done`, `drop`, `reopen`), which work the same in both roadmap sources. Each one applies the change to the freshly loaded roadmap, runs the same check as `plandeck check` and refuses the write when it finds a problem; there is no `--force`. This removes the room for error that hand-written labels and hand-edited TOML leave to an agent. Two agents writing in the same moment can still produce a problem together; that window is accepted, and `check` and the view report the result.

## Consequences

- There is no hard delete: `drop` closes an issue as not planned (GitLab: closed with `wontfix`) or removes a task from the TOML file. GitHub lets only admins delete issues, and permanently.
- The TOML source is written with targeted line edits, not by re-encoding the file, so comments, order and formatting of hand-kept roadmaps survive.
- `start` prints the branch name `42-<slug>` that links a worktree to the task but creates neither branch nor worktree, and assigns nobody.
