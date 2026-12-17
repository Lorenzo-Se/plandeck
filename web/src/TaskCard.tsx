import { GitBranch, TriangleAlert } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Card } from "@/components/ui/card"
import { cn } from "@/lib/utils"
import { Inline, StateDot } from "./Inline"
import { originText, type Highlight, type State, type TaskView } from "./model"
import { anyWorking, SessionList, workingTint } from "./Sessions"

type Props = {
  task: TaskView
  states: Map<string, State> // state of every task, for the dependency chips
  highlight: Highlight
  onSelect: (id: string) => void
}

export function TaskCard({ task, states, highlight, onSelect }: Props) {
  const needs = task.needs.filter((id) => states.get(id) !== "done")
  const after = task.after.filter((id) => states.get(id) !== "done")
  return (
    <Card
      className={cn(
        "gap-0 rounded-lg py-0 transition-[opacity,scale,box-shadow,background-color] duration-150 ease-out has-[button:active]:scale-[0.98]",
        anyWorking(task.sessions) && workingTint,
        highlight === "selected" && "ring-primary ring-2",
        highlight === "faded" && "opacity-40",
      )}
    >
      <button
        type="button"
        aria-pressed={highlight === "selected"}
        onClick={() => onSelect(task.id)}
        className="focus-visible:ring-ring/50 flex flex-col gap-1 rounded-lg px-3 py-2.5 text-left outline-none focus-visible:ring-[3px]"
      >
        <div className={cn("text-sm leading-snug font-medium text-pretty", task.state === "done" && "text-muted-foreground")}>
          <span className="text-muted-foreground mr-1 font-mono text-xs font-semibold">{task.id}</span>{" "}
          <Inline text={task.title} />
        </div>
        <div className="text-muted-foreground text-xs">{task.group}</div>
        {task.note && (
          <div className="text-muted-foreground text-xs leading-relaxed">
            <Inline text={task.note} />
          </div>
        )}
        {task.origins.map((o) => (
          <div key={o.branch} className="text-muted-foreground flex min-w-0 items-center gap-1.5 text-xs">
            <GitBranch className="size-3.5 shrink-0" />
            <span className="truncate">{originText(o)}</span>
          </div>
        ))}
        <SessionList sessions={task.sessions} />
        {task.state === "waiting" && (
          <div className="text-muted-foreground mt-1 flex flex-wrap items-center gap-1 text-xs">
            {needs.length > 0 && <Deps label="waits for" ids={needs} states={states} />}
            {after.length > 0 && <Deps label="after" ids={after} states={states} dashed />}
          </div>
        )}
        {task.skippedAfter.length > 0 && (
          <div className="mt-1 flex items-center gap-1.5 text-xs text-amber-700 dark:text-amber-400">
            <TriangleAlert className="size-3.5 shrink-0" />
            {task.state === "running" ? "running" : "done"} before {task.skippedAfter.join(", ")}
          </div>
        )}
      </button>
    </Card>
  )
}

// Deps shows dependency ids with the state of each; dashed marks `after`, as in the graph.
export function Deps({ label, ids, states, dashed }: { label: string; ids: string[]; states: Map<string, State>; dashed?: boolean }) {
  return (
    <>
      <span className="mr-0.5 not-first:ml-1">{label}</span>
      {ids.map((id) => (
        <Badge key={id} variant="outline" className={cn("px-1.5 font-mono font-normal", dashed && "border-muted-foreground/50 border-dashed")}>
          <StateDot state={states.get(id)!} className="size-1.5" />
          {id}
        </Badge>
      ))}
    </>
  )
}
