# Issue tracker: GitHub

Issues and specs for this repo live as GitHub issues. Use the `gh` CLI for all operations.

## Conventions

- **Create an issue**: `gh issue create --title "..." --body "..."`. Use a heredoc for multi-line bodies.
- **Read an issue**: `gh issue view <number> --json number,title,body,labels,comments`.
- **List issues**: `gh issue list --state open --json number,title,body,labels,comments --jq '[.[] | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'` with appropriate `--label` and `--state` filters.
- **Make an issue a sub-issue of a parent**: a **label** `part-of:#<parent>` on the child, never GitHub's native sub-issues or a `Part of #<n>` line, so GitHub and GitLab (whose free plan has no matching parent/child link for issues) work the same way. Create the label if missing, then add it: `gh label create 'part-of:#<parent>' --color ededed --force && gh issue edit <child> --add-label 'part-of:#<parent>'`. One parent per child. **List children**: `gh issue list --state all --label 'part-of:#<parent>' --json number,title,state,assignees`, in issue-number order.
- **Blocking**: dependencies are **labels**, never GitHub's native blocked-by. GitLab offers blocked-by only on paid plans, so plandeck uses one label scheme on both hosts and reads only the labels. `needs:#<n>` is a technical dependency (this issue cannot be built before #<n>); `after:#<n>` is an order by rule (it could be built, but should come after #<n>). Single colon, because GitLab's `::` scoped labels allow only one label per scope. One label per edge: create it if missing, then add it, e.g. `gh label create 'needs:#41' --color ededed --force && gh issue edit <child> --add-label 'needs:#41'`. Remove the label to drop the edge. Do not add native blocked-by edges or `Blocked by:` lines. A ticket is startable when every issue named in its `needs:` and `after:` labels is closed.
- **Groups**: a label `group:<name>` (e.g. `group:Agent activity`) puts an issue into a roadmap group; one group per issue.
- **Count open blockers**: read the labels, then the state of each issue they name: `for n in $(gh issue view <n> --json labels --jq '.labels[].name | select(test("^(needs|after):#")) | sub("^[a-z]+:#"; "")'); do gh issue view "$n" --json state --jq .state; done | grep -c OPEN` (0 means startable).
- **Comment on an issue**: `gh issue comment <number> --body "..."`
- **Running**: the label `running` marks an issue an agent is working on now; add it when work starts and remove it when the work stops or the issue closes.
- **Apply / remove labels**: `gh issue edit <number> --add-label "..."` / `--remove-label "..."`
- **Close**: post the explanation with `gh issue comment <number> --body "..."`, then `gh issue close <number>`. On an already-closed issue, `gh issue close --comment` drops the comment and still exits 0.

Infer the repo from `git remote -v`; `gh` does this automatically when run inside a clone.

File issues only into the user's own repo. Never file into `mattpocock/skills` (the repo these skills come from) unless the user owns it. In a fork, `gh` can default to the upstream parent, so before the first `gh issue create` of a session, check the target with `gh repo view --json nameWithOwner` and confirm it with the user if it is not their repo.

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

When set to `yes`, PRs run through the same labels and states as issues, using the `gh pr` equivalents:

- **Read a PR**: `gh pr view <number>`, then `gh pr view <number> --comments` (off a TTY, `--comments` prints only the comments, not the body), and `gh pr diff <number>` for the diff.
- **List external PRs for triage**: `gh api --paginate 'repos/{owner}/{repo}/pulls?state=open' --jq '.[] | select(.author_association | IN("OWNER","MEMBER","COLLABORATOR") | not) | {number, title, author: .user.login, author_association, labels: [.labels[].name]}'`.
- **Comment / label / close**: `gh pr comment`, `gh pr edit --add-label`/`--remove-label`, `gh pr close`.

GitHub shares one number space across issues and PRs, so a bare `#42` may be either: resolve with `gh pr view 42` and fall back to `gh issue view 42`.

## When a skill says "publish to the issue tracker"

Create a GitHub issue.

## When a skill says "fetch the relevant ticket"

Read it as in **Read an issue** above.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single issue with **child** issues as tickets.

- **Map**: a single issue labelled `wayfinder:map`, holding the Notes / Decisions-so-far / Fog body. `gh issue create --label wayfinder:map`.
- **Child ticket**: an issue with the label `part-of:#<map>` (see **Make an issue a sub-issue of a parent**). Labels: `wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`). Once claimed, the ticket is assigned to the driving dev.
- **Blocking**: see **Blocking** under Conventions (`needs:#<n>` / `after:#<n>` labels).
- **Frontier query**: list the map's open children with no assignee, in issue-number order (`gh issue list --state open --label 'part-of:#<map>' --json number,title,assignees --jq 'sort_by(.number) | .[] | select((.assignees | length) == 0) | "#\(.number) \(.title)"'`), then drop every one with an open blocker as in **Count open blockers**; the first left wins.
- **Claim**: `gh issue edit <n> --add-assignee @me`, the session's first write.
- **Resolve**: `gh issue comment <n> --body "<answer>"`, then `gh issue close <n>`, then add a context pointer (gist + link) under the map's `## Decisions so far` heading.
