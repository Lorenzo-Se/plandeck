# Issue tracker: GitHub

Issues and specs for this repo live as GitHub issues, and those issues are plandeck's roadmap (its issue source). Everything that makes up the roadmap goes through `plandeck`: creating issues, Parents, `needs:`/`after:`/`group:` labels, `running`, closing, dropping and reopening. plandeck checks the whole roadmap before each write and refuses one that would leave a problem (exit 1, the problem on stderr, nothing changed); the `plandeck` skill says what each problem means. Everything else goes through the `gh` CLI: reading, listing, comments, triage labels, `wayfinder:` labels and assignees.

## Conventions

- **Create an issue**: `plandeck add "<title>" --body-file -` with the body on stdin (a heredoc), plus `--group <name>`, `--needs <n>`, `--after <n>` and `--part-of <parent>` as they apply. It prints the new issue's number (`#42 added`). Then add triage labels with `gh`.
- **Read an issue**: `gh issue view <number> --json number,title,body,labels,comments`. Its place in the roadmap (state, dependencies, what waits for it, Parent, children): `plandeck show <number>`.
- **List issues**: `gh issue list --state open --json number,title,body,labels,comments --jq '[.[] | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'` with appropriate `--label` and `--state` filters.
- **Parent** (make an issue part of another): GitHub's own sub-issues, set only by plandeck: `plandeck add ... --part-of <parent>` creates the issue already attached, `plandeck edit <child> --part-of <parent>` attaches or moves an existing one, `--part-of none` detaches it. One Parent per issue. **List children**: the `children:` line of `plandeck show <parent>`.
- **Blocking**: dependencies are the labels `needs:#<n>` (a technical dependency: this issue cannot be built before #<n>) and `after:#<n>` (an order by rule: it could be built, but should come after #<n>), never GitHub's native blocked-by. Set them with `plandeck add`/`edit --needs <n>` or `--after <n>`, remove them with `plandeck edit <n> --remove-needs <m>` / `--remove-after <m>`; plandeck creates missing labels. An issue is startable when everything it needs and comes after is closed: `plandeck next` lists the startable issues, and `plandeck show <n>` gives one issue's state (`ready` or `waiting`).
- **Groups**: `plandeck add`/`edit --group <name>` (the label `group:<name>`); one group per issue.
- **Comment on an issue**: `gh issue comment <number> --body "..."`.
- **Running**: `plandeck start <n>` when work starts (it adds the label `running` and prints the branch name `<n>-<slug>` for the work), `plandeck stop <n>` when the work stops without being done.
- **Apply / remove labels**: `gh issue edit <number> --add-label "..."` / `--remove-label "..."`, for triage and `wayfinder:` labels. Roadmap labels (`needs:`, `after:`, `group:`, `running`) change only through the plandeck commands above.
- **Close**: `plandeck done <n> --comment "..."` posts the explanation, then closes the issue. Work that will not be done: `plandeck drop <n> --reason "..."` posts the reason and closes the issue as not planned. `plandeck reopen <n>` opens a closed issue again.

plandeck and `gh` find the repo from the clone. plandeck reads the `origin` remote; `--repo owner/name` overrides it.

File issues only into the user's own repo. Never file into `mattpocock/skills` (the repo these skills come from) unless the user owns it. In a fork, `gh` can default to the upstream parent, so before the first write of a session, check the target with `gh repo view --json nameWithOwner` and confirm it with the user if it is not their repo.

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

When set to `yes`, PRs run through the same labels and states as issues, using the `gh pr` equivalents:

- **Read a PR**: `gh pr view <number>`, then `gh pr view <number> --comments` (off a TTY, `--comments` prints only the comments, not the body), and `gh pr diff <number>` for the diff.
- **List external PRs for triage**: `gh api --paginate 'repos/{owner}/{repo}/pulls?state=open' --jq '.[] | select(.author_association | IN("OWNER","MEMBER","COLLABORATOR") | not) | {number, title, author: .user.login, author_association, labels: [.labels[].name]}'`.
- **Comment / label / close**: `gh pr comment`, `gh pr edit --add-label`/`--remove-label`, `gh pr close`.

GitHub shares one number space across issues and PRs, so a bare `#42` may be either: resolve with `gh pr view 42` and fall back to `gh issue view 42`.

## When a skill says "publish to the issue tracker"

Create a GitHub issue as in **Create an issue** above.

## When a skill says "fetch the relevant ticket"

Read it as in **Read an issue** above.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single issue with **child** issues as tickets.

- **Map**: a single issue labelled `wayfinder:map`, holding the Notes / Decisions-so-far / Fog body: create it as in **Create an issue**, then `gh issue edit <map> --add-label wayfinder:map`.
- **Child ticket**: an issue whose Parent is the map: `plandeck add "<title>" --part-of <map> --body-file -` (see **Parent**), then `gh issue edit <n> --add-label wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`). Once claimed, the ticket is assigned to the driving dev.
- **Blocking**: see **Blocking** under Conventions (`--needs` / `--after`).
- **Frontier query**: the `children:` line of `plandeck show <map>` marks every startable child `(ready)`. Of those, check the assignees in issue-number order (`gh issue view <n> --json assignees --jq '.assignees | length'`); the first with none wins.
- **Claim**: `gh issue edit <n> --add-assignee @me`, the session's first write.
- **Resolve**: `plandeck done <n> --comment "<answer>"`, then add a context pointer (gist + link) under the map's `## Decisions so far` heading.
