// Types mirror internal/roadmap/model.go one to one.

export type Status = "open" | "running" | "done"
export type State = "done" | "running" | "ready" | "waiting"

export type Model = {
  groups: GroupInfo[]
  tasks: TaskView[] // file order
  edges: Edge[]
  problems: string[]
  worktrees: WorktreeInfo[] // every worktree of the repository, base first, with its changed files
  notices: string[] // conflicts, left-out branches and worktree problems; the view is still current
}

// WorktreeInfo is one worktree: its changed files and, for one with a roadmap, whether the view includes it.
export type WorktreeInfo = {
  label: string
  base: boolean // the worktree serve runs in
  roadmap: boolean // has the roadmap file, so the view can include it; false for the base
  included: boolean
  task?: string // id of the task it works on, named by its branch (issue source)
  files: FileChange[] // at most 100
  more: number // changed files beyond files
  sessions: Session[] // live sessions working in it, newest activity first
}

// Session is a live Claude Code session: where it works and what it does, never its prompts, commands or paths.
export type Session = {
  id: string
  worktree: string // label of the worktree it works in
  lastActivity: string // RFC 3339
  tool: string // name of the tool that runs right now, "" when none
  subagents: number
  working: boolean // the agent works rather than waits for the person
}

// withoutSessions returns model with every session list empty, for the view with sessions switched off.
export function withoutSessions(model: Model): Model {
  return {
    ...model,
    worktrees: model.worktrees.map((w) => ({ ...w, sessions: [] })),
    tasks: model.tasks.map((t) => ({ ...t, sessions: [] })),
  }
}

export type FileChange = {
  path: string
  status: "modified" | "added" | "deleted" | "renamed" | "untracked"
  added: number // lines; -1 when unknown
  deleted: number
}

// Origin tells how one branch changed a task.
export type Origin = { branch: string; new?: boolean; status?: Status; fields: string[] }

// originText words an origin for a card: "new in b", "running in b" or "changed in b".
export function originText(o: Origin): string {
  if (o.new) return `new in ${o.branch}`
  if (o.status) return `${o.status} in ${o.branch}`
  return `changed in ${o.branch}`
}

export type GroupInfo = { name: string; plan?: string; view: GroupView }

// GroupView is the graph of one group: its tasks plus their direct prerequisites from other groups (foreign).
export type GroupView = {
  foreign: string[]
  open: Record<string, Position>
  all: Record<string, Position>
  edges: number[] // indexes into Model.edges
  implied: number[]
  impliedOpen: number[]
}

export type TaskView = {
  id: string
  title: string
  note?: string
  comment?: string // the text of the last done --comment (TOML source)
  group: string
  parent?: string // id of the task this one is part of
  children: string[] // tasks that are part of this one, file order
  outsideParent?: string // parent outside the project, as "owner/repo#12": shown, no Parent
  status: Status
  state: State
  needs: string[]
  after: string[]
  ancestors: string[]
  descendants: string[]
  skippedAfter: string[]
  open: Position | null
  all: Position
  critical: boolean
  origins: Origin[] // branches that changed the task
  sessions: Session[] // live sessions in the worktrees it runs in, newest activity first
}

export type Position = { column: number; row: number }

export type Edge = {
  from: string
  to: string
  kind: "needs" | "after"
  critical: boolean
  implied: boolean // another path covers it among all tasks
  impliedOpen: boolean // the same among tasks that are not done
}

// Board column order (the way work flows: waiting, ready, running, done), labels and the dot colour that marks a state everywhere.
export const states: { state: State; label: string; dot: string }[] = [
  { state: "waiting", label: "Waiting", dot: "border-[1.5px] border-neutral-400 dark:border-neutral-500" }, // hollow: not startable yet
  { state: "ready", label: "Ready", dot: "bg-emerald-500" },
  { state: "running", label: "Running", dot: "bg-blue-500" },
  { state: "done", label: "Done", dot: "bg-neutral-400 dark:bg-neutral-500" },
]

export const stateInfo = Object.fromEntries(states.map((s) => [s.state, s])) as Record<State, (typeof states)[number]>

// stateMap maps every task id to its state, for dependency chips.
export function stateMap(model: Model): Map<string, State> {
  return new Map(model.tasks.map((t) => [t.id, t.state]))
}

export type Highlight = "selected" | "related" | "faded" | null

// highlighter tells how a task looks while selected is chosen: the task itself, what it builds on and what waits for it stay, the rest fades.
export function highlighter(model: Model, selected: string | null): (id: string) => Highlight {
  const sel = model.tasks.find((t) => t.id === selected)
  if (!sel) return () => null
  const related = new Set([...sel.ancestors, ...sel.descendants])
  return (id) => (id === sel.id ? "selected" : related.has(id) ? "related" : "faded")
}
