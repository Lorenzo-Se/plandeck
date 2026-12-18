# Dependencies, parents and groups as labels in the issue source

In the issue source, `needs:#41`, `after:#52`, `part-of:#12`, `group:<name>` and `running` are plain labels, and plandeck reads only the labels, not GitHub's native blocked-by or sub-issues. GitLab offers blocked-by only on paid plans and has no matching parent link for issues on its free plan, so one label scheme serves both hosts. The labels use a single colon because GitLab's `::` scoped labels allow only one label per scope, which would allow only one dependency per issue.

## Consequences

- An issue closed as "not planned" (on GitLab: closed with the `wontfix` label) is Dropped, not done, so a dependency on it is reported instead of being taken as fulfilled.
