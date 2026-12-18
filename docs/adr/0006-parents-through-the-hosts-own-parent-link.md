# Parents through the host's own parent link

In the issue source, a Parent is the host's own parent link: a GitHub sub-issue, or on GitLab an issue with GitLab tasks as its children. GitHub and GitLab then show the same tree plandeck shows (sub-issue list, Child items, progress), and no `part-of:` label is needed. GitLab allows only issue → task inside a project on every tier, so the child of a Parent on GitLab is a GitLab task, and how many levels a roadmap can have depends on its roadmap source: no limit in the TOML source, GitHub's documented 8 levels and 100 children per parent, and on GitLab what the connected instance reports at run time (one level when it cannot be asked).

## Considered Options

- **`part-of:#n` labels on both hosts** (the first version of ADR-0002): one scheme for both hosts, but GitHub and GitLab show nothing of the tree, and every parent adds a label to the repository.
- **GitLab linked items**: children would stay issues, but on GitLab Free the only link kind is "relates to", which has no direction and is also used for plain "see also"; "blocks / is blocked by" already means a Dependency.
- **A `Part of #6` line in the issue description**: any depth and the child stays an issue, but GitLab does not treat it as a hierarchy and it is free text an edit can break.

## Consequences

- On GitLab, `add --part-of` creates a GitLab task, and `edit --part-of` turns an issue into a task first; that is refused when the issue has children or the change would drop data. Removing the Parent leaves it a task.
- Write commands refuse a Parent the roadmap source cannot store; a structure that already exists on the host is read as it is. `migrate` refuses a TOML roadmap whose Parents the target cannot store.
- A Parent outside the project (a GitLab epic, an issue in another GitHub repository) is ignored and shown as information; plandeck never creates one.
- A Dropped Parent with open children is a problem, like a Dependency on a Dropped Task.
