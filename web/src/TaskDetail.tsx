import { FileText, GitBranch, MessageSquare, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { FileList, summary } from "./Branches"
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Inline, StateDot } from "./Inline"
import { originText, stateInfo, stateMap, type Model } from "./model"
import { SessionList } from "./Sessions"
import { Deps } from "./TaskCard"

export function TaskDetail({ model, id, onClose }: { model: Model; id: string; onClose: () => void }) {
  const task = model.tasks.find((t) => t.id === id)
  if (!task) return null
  const plan = model.groups.find((g) => g.name === task.group)?.plan
  const worktrees = model.worktrees.filter((w) => w.task === task.id)
  return (
    <Card className="fixed right-4 bottom-4 max-h-[60vh] w-[26rem] gap-4 overflow-y-auto py-4 shadow-lg transition-[opacity,translate] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] starting:translate-y-2 starting:opacity-0 motion-reduce:starting:translate-y-0">
      <CardHeader className="px-4">
        <CardTitle className="leading-snug text-balance">
          <span className="text-muted-foreground mr-1 font-mono text-sm">{task.id}</span>{" "}
          <Inline text={task.title} />
        </CardTitle>
        <CardDescription className="flex items-center gap-1.5">
          <StateDot state={task.state} />
          {stateInfo[task.state].label} · {task.group}
        </CardDescription>
        <CardAction>
          <Button variant="ghost" size="icon-sm" onClick={onClose} aria-label="Clear selection (Esc)">
            <X />
          </Button>
        </CardAction>
      </CardHeader>
      {(task.note ||
        task.comment ||
        plan ||
        task.parent ||
        task.outsideParent ||
        task.children.length > 0 ||
        task.needs.length > 0 ||
        task.after.length > 0 ||
        task.origins.length > 0 ||
        task.sessions.length > 0 ||
        worktrees.length > 0) && (
        <CardContent className="flex flex-col gap-2.5 px-4 text-sm">
          {task.note && (
            <p className="leading-relaxed">
              <Inline text={task.note} />
            </p>
          )}
          {task.comment && (
            <p className="text-muted-foreground flex items-start gap-1.5 text-xs leading-relaxed">
              <MessageSquare className="mt-0.5 size-3.5 shrink-0" />
              <span className="whitespace-pre-line">
                <Inline text={task.comment} />
              </span>
            </p>
          )}
          {(task.parent || task.outsideParent || task.children.length > 0) && (
            <div className="text-muted-foreground flex flex-wrap items-center gap-1 text-xs">
              {task.parent && <Deps label="part of" ids={[task.parent]} states={stateMap(model)} />}
              {task.outsideParent && (
                <span className="not-first:ml-1">
                  part of <span className="font-mono">{task.outsideParent}</span> (outside this project)
                </span>
              )}
              {task.children.length > 0 && <Deps label="children" ids={task.children} states={stateMap(model)} />}
            </div>
          )}
          {(task.needs.length > 0 || task.after.length > 0) && (
            <div className="text-muted-foreground flex flex-wrap items-center gap-1 text-xs">
              {task.needs.length > 0 && <Deps label="needs" ids={task.needs} states={stateMap(model)} />}
              {task.after.length > 0 && <Deps label="after" ids={task.after} states={stateMap(model)} dashed />}
            </div>
          )}
          {task.origins.map((o) => (
            <p key={o.branch} className="text-muted-foreground flex items-center gap-1.5 text-xs">
              <GitBranch className="size-3.5 shrink-0" />
              <span>
                {originText(o)}
                {o.fields.length > 0 && ` · ${o.fields.join(", ")}`}
              </span>
            </p>
          ))}
          <SessionList sessions={task.sessions} showWorktree />
          {worktrees.map((w) => (
            <div key={w.label} className="text-muted-foreground flex flex-col gap-1 text-xs">
              <p className="flex items-center gap-1.5">
                <GitBranch className="size-3.5 shrink-0" />
                <span className="font-mono">{w.label}</span> · {summary(w)}
              </p>
              <FileList worktree={w} className="ml-5" />
            </div>
          ))}
          {plan && (
            <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
              <FileText className="size-3.5 shrink-0" />
              <span className="font-mono">{plan}</span>
            </p>
          )}
        </CardContent>
      )}
    </Card>
  )
}
