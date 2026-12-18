import { GitBranch } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import type { FileChange, WorktreeInfo } from "./model"
import { SessionCount, SessionList } from "./Sessions"

const shown = 5 // files listed per worktree

const letter: Record<FileChange["status"], string> = { modified: "M", added: "A", deleted: "D", renamed: "R", untracked: "?" }

// Branches lists every worktree with its changed files and chooses which worktrees' roadmaps the view
// includes; onToggle gets a label and whether to include it.
export function Branches({ worktrees, onToggle }: { worktrees: WorktreeInfo[]; onToggle: (label: string, include: boolean) => void }) {
  if (worktrees.length === 0) return null
  const withRoadmap = worktrees.filter((w) => w.roadmap)
  const included = withRoadmap.filter((w) => w.included).length
  const sessions = worktrees.flatMap((w) => w.sessions)
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm">
          <GitBranch />
          Branches
          {withRoadmap.length > 0 && (
            <span className="text-muted-foreground tabular-nums">
              {included}/{withRoadmap.length}
            </span>
          )}
          <SessionCount sessions={sessions} className="ml-1" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="max-h-[70vh] w-80 overflow-y-auto p-2">
        <div className="px-2 pt-1 pb-2">
          <p className="text-sm font-medium">Worktrees</p>
          <p className="text-muted-foreground text-xs">
            Sessions and changed files per worktree.{withRoadmap.length > 0 && " Check one to include its roadmap."}
          </p>
        </div>
        {worktrees.map((w) => (
          <Row key={w.label} worktree={w} onToggle={onToggle} />
        ))}
      </PopoverContent>
    </Popover>
  )
}

function Row({ worktree: w, onToggle }: { worktree: WorktreeInfo; onToggle: (label: string, include: boolean) => void }) {
  return (
    <div className={w.roadmap ? "hover:bg-accent/60 rounded-md px-2 py-1.5 transition-colors duration-150" : "rounded-md px-2 py-1.5"}>
      <label className={w.roadmap ? "flex cursor-pointer items-center gap-2 text-sm" : "flex items-center gap-2 text-sm"}>
        {w.roadmap ? (
          <Checkbox checked={w.included} onCheckedChange={(v) => onToggle(w.label, v === true)} />
        ) : (
          <span aria-hidden className="size-4 shrink-0" />
        )}
        <span className="min-w-0 truncate font-mono text-xs" title={w.label}>
          {w.label}
        </span>
        {w.base && <span className="text-muted-foreground text-xs">(this)</span>}
        {w.task && <span className="text-muted-foreground font-mono text-xs">{w.task}</span>}
        <span className="text-muted-foreground ml-auto shrink-0 text-xs tabular-nums">{summary(w)}</span>
      </label>
      {w.sessions.length > 0 && (
        <div className="mt-1 ml-6">
          <SessionList sessions={w.sessions} />
        </div>
      )}
      <FileList worktree={w} className="mt-1 ml-6" />
    </div>
  )
}

// FileList lists the first changed files of a worktree.
export function FileList({ worktree: w, className = "" }: { worktree: WorktreeInfo; className?: string }) {
  if (w.files.length === 0) return null
  const rest = w.files.length - shown + w.more
  return (
    <ul className={`text-muted-foreground flex flex-col gap-0.5 font-mono text-xs ${className}`}>
      {w.files.slice(0, shown).map((f) => (
        <li key={f.path} className="flex min-w-0 gap-1.5" title={f.path}>
          <span className="w-2 shrink-0">{letter[f.status]}</span>
          <span className="truncate">{f.path}</span>
        </li>
      ))}
      {rest > 0 && <li className="font-sans">+ {rest} more</li>}
    </ul>
  )
}

// summary words a worktree's changes: "clean" or "3 files · +120 −30" (lines only where git counted them).
export function summary(w: WorktreeInfo): string {
  const n = w.files.length + w.more
  if (n === 0) return "clean"
  let added = 0
  let deleted = 0
  for (const f of w.files) {
    if (f.added > 0) added += f.added
    if (f.deleted > 0) deleted += f.deleted
  }
  const lines = added + deleted > 0 ? ` · +${added} −${deleted}` : ""
  return `${n} ${n === 1 ? "file" : "files"}${lines}`
}
