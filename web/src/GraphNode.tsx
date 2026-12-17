import { Handle, Position, type Node, type NodeProps } from "@xyflow/react"
import { cn } from "@/lib/utils"
import { StateDot } from "./Inline"
import { GitBranch } from "lucide-react"
import { originText, type Highlight, type TaskView } from "./model"
import { SessionCount, WorkingBorder } from "./Sessions"

// foreign: the group of a task shown only as a prerequisite of the chosen group
export type TaskNode = Node<{ task: TaskView; highlight: Highlight; foreign?: string }, "task">

export const nodeWidth = 190
export const nodeHeight = 70

export function GraphNode({ data: { task, highlight, foreign } }: NodeProps<TaskNode>) {
  const done = task.state === "done"
  return (
    <div
      style={{ width: nodeWidth, height: nodeHeight }}
      className={cn(
        "bg-card text-card-foreground relative flex cursor-pointer flex-col gap-0.5 rounded-lg border px-2.5 py-2 text-xs shadow-xs",
        "transition-[opacity,box-shadow,scale] duration-150 ease-out active:scale-[0.98] [@media(hover:hover)]:hover:shadow-md",
        task.critical && "border-orange-400/80 dark:border-orange-500/80",
        done && "bg-muted/50 text-muted-foreground shadow-none",
        foreign && "bg-muted/40 text-muted-foreground border-dashed shadow-none",
        highlight === "selected" && "ring-primary ring-2",
        highlight === "faded" && "opacity-30",
      )}
    >
      <Handle type="target" position={Position.Left} isConnectable={false} className="!invisible" />
      {!foreign && task.sessions.length > 0 && <WorkingBorder sessions={task.sessions} width={nodeWidth} height={nodeHeight} />}
      <div className="flex items-center gap-1.5">
        <StateDot state={task.state} />
        <span className="font-mono font-semibold">{task.id}</span>
        {foreign && <span className="text-muted-foreground min-w-0 truncate" title={foreign}>{foreign}</span>}
        {!foreign && task.origins.length > 0 && (
          <span className="text-muted-foreground flex min-w-0 items-center gap-1" title={task.origins.map(originText).join(", ")}>
            <GitBranch className="size-3 shrink-0" />
            <span className="truncate">{task.origins[0].branch}</span>
          </span>
        )}
        {!foreign && task.sessions.length > 0 && (
          <SessionCount sessions={task.sessions} className="ml-auto" />
        )}
      </div>
      <div className={cn("line-clamp-2 leading-snug", !done && !foreign && "text-foreground")} title={task.title}>
        {task.title.replaceAll("`", "")}
      </div>
      <Handle type="source" position={Position.Right} isConnectable={false} className="!invisible" />
    </div>
  )
}
