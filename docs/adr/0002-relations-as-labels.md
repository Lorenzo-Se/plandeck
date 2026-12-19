# Dependencies and groups as labels in the issue source

In the issue source, `needs:#41`, `after:#52`, `group:<name>` and `running` are plain labels, and plandeck reads only the labels, not GitHub's native blocked-by. GitLab offers blocked-by only on paid plans and neither host has a native form of `after`, so one label scheme serves both hosts. The labels use a single colon because GitLab's `::` scoped labels allow only one label per scope, which would allow only one dependency per issue. Parents are the exception: they use the host's own parent link (ADR-0006).

## Consequences

- An issue closed as not planned or as a duplicate (on GitLab: closed with `wontfix` or as a duplicate) is Dropped, not done, so a dependency on it is reported instead of being taken as fulfilled.

_Amended 2026-12-19:_ closed as a duplicate counts as Dropped too, on both hosts: the duplicate's work is not done there, and a dependency on it should move to the issue it duplicates.
