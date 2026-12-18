# One roadmap source per project, no sync

A project keeps its roadmap either in `docs/roadmap.toml` (TOML source) or in its GitHub or GitLab issues (issue source), never in both. plandeck picks the source automatically: the TOML file when it exists, otherwise the issues of a GitHub or GitLab `origin` remote; `--source` and `--repo` override that. One source of truth avoids sync conflicts, and because issues have one central state, merging the roadmap copies of worktrees only exists in the TOML source. Worktrees still matter in both sources for sessions and changed files; in the issue source a worktree belongs to task `#42` through a branch named `42-…`.

## Considered Options

- **Two-way sync between the TOML file and issues**: rejected, because two writable copies need conflict rules, and every conflict would land on the person reading the board.
