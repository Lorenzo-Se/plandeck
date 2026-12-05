import { Badge } from "@/components/ui/badge"
import { StateDot } from "./Inline"
import { highlighter, stateMap, states, type Model } from "./model"
import { TaskCard } from "./TaskCard"

type Props = {
  model: Model
  group: string | null // null: all groups
  selected: string | null
  onSelect: (id: string) => void
}

export function Board({ model, group, selected, onSelect }: Props) {
  const stateOf = stateMap(model)
  const highlight = highlighter(model, selected)
  return (
    <div className="grid h-full grid-cols-[1.4fr_1fr_1fr_0.8fr] gap-3">
      {states.map(({ state, label }) => {
        const tasks = model.tasks.filter((t) => t.state === state && (group === null || t.group === group))
        if (state === "done") tasks.reverse() // latest in the file on top; the file has no dates
        return (
          <section key={state} className="bg-muted/60 flex min-h-0 flex-col rounded-2xl p-1">
            <h2 className="flex items-center gap-2 px-2.5 pt-2 pb-2 text-sm font-medium">
              <StateDot state={state} />
              {label}
              <Badge variant="secondary" className="bg-background/70 ml-auto tabular-nums">
                {tasks.length}
              </Badge>
            </h2>
            <div className="flex min-h-0 flex-col gap-2 overflow-y-auto px-1 pt-0.5 pb-1 [scrollbar-width:thin]">
              {tasks.length === 0 && <p className="text-muted-foreground px-1.5 py-1 text-xs">None</p>}
              {tasks.map((t) => (
                <TaskCard
                  key={t.id}
                  task={t}
                  states={stateOf}
                  onSelect={onSelect}
                  highlight={highlight(t.id)}
                />
              ))}
            </div>
          </section>
        )
      })}
    </div>
  )
}
