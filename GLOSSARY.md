# plandeck

plandeck shows a project's roadmap as a live board and dependency graph and tells people and coding agents what can start now.

## Language

### Sources

**Roadmap source**:
The one place a project's roadmap lives: either a **TOML source** or an **issue source**, never both.
_Avoid_: mode, backend, provider

**TOML source**:
A **Roadmap source** that is the file `docs/roadmap.toml` in the repository.
_Avoid_: file mode, local roadmap

**Issue source**:
A **Roadmap source** that is the issues of the project's GitHub or GitLab repository, with **Parents** carried by the host's own parent link and **Groups** and **Dependencies** carried as labels.
_Avoid_: issue mode, tracker sync

### Roadmap

**Task**:
One unit of work on the roadmap; in an **Issue source**, one issue, or on GitLab a GitLab task when it has a **Parent**.
_Avoid_: ticket, item, card, sub-task

**Group**:
A named set of **Tasks**, such as a phase or a plan; each **Task** belongs to at most one.
_Avoid_: epic, milestone, phase

**Parent**:
The **Task** another **Task** is part of; the parent is a **Task** of its own with its own status. How many levels of **Parents** a roadmap can have depends on its **Roadmap source**.
_Avoid_: sub-issue, sub-task, epic

**Dependency**:
An edge from one **Task** to another of kind `needs` (it cannot be built before the other is done) or `after` (it could be built, but should come after the other).
_Avoid_: blocker, blocked-by, link

**Dropped**:
The state of a **Task** that was closed without being done, also as a duplicate of another; it leaves the roadmap, and a **Dependency** on it is a problem.
_Avoid_: deleted, cancelled, won't do

### Changing the roadmap

**Write command**:
A `plandeck` command that changes the roadmap in its **Roadmap source** after checking that the result is still valid.
_Avoid_: mutation, edit tool

### Flows

**Flow**:
A path of **Steps** that work in a project travels, defined once as data; a built-in **Flow** follows Matt Pocock's skills, and a user can define their own.
_Avoid_: workflow, pipeline, process

**Step**:
One stop on a **Flow**, such as grilling, writing a spec or a merged pull request, recognised by its **Markers**. plandeck recognises a **Step** from what it observes, never from what an agent reports. A **Flow** says which **Steps** may follow each one; work may skip a **Step**.
_Avoid_: phase, stage, skill

**Marker**:
An observable sign that work is at a **Step**: a skill being run, a label, a heading in an issue body, a branch, a pull request or a closed **Task**.
_Avoid_: signal, trigger, event

**Activity**:
A skill run that marks no **Step** of its own, shown under the **Step** the work is at, such as test-driven development during a build.
_Avoid_: sub-step, action

**Entry point**:
A **Step** where work can join a **Flow** without having passed any earlier one, such as triage for an incoming bug.
_Avoid_: on-ramp, start step

**Project Step**:
A **Step** of the project as a whole rather than of one piece of work, such as setting the repository up or a retrospective.
_Avoid_: repo step, maintenance

**Work Step**:
A **Step** walked by a **Parent**, or by a **Task** without children. The children of a **Parent** walk no **Steps**: they show their state and **Activity** inside the **Parent's** build.
_Avoid_: task step

**Trail**:
The **Steps** a **Parent** has already passed and the **Activity** of its children, each with when it happened and which session took it.
_Avoid_: history, log, replay

**Loop**:
The way the children of a **Parent** are worked one after another, driven by a person, by a script (a deterministic **Loop**) or by an orchestrator agent.
_Avoid_: orchestration, run queue
