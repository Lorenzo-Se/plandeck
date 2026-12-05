import { GitBranch } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import type { WorktreeInfo } from "./model"

// Branches chooses which other worktrees the view includes; onToggle gets a label and whether to include it.
export function Branches({ worktrees, onToggle }: { worktrees: WorktreeInfo[]; onToggle: (label: string, include: boolean) => void }) {
  if (worktrees.length === 0) return null
  const included = worktrees.filter((w) => w.included).length
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" size="sm">
          <GitBranch />
          Branches
          <span className="text-muted-foreground tabular-nums">
            {included}/{worktrees.length}
          </span>
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-64 p-2">
        <p className="text-muted-foreground px-2 pt-1 pb-2 text-xs">Include the roadmap of these worktrees</p>
        {worktrees.map((w) => (
          <label key={w.label} className="hover:bg-accent flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-sm">
            <Checkbox checked={w.included} onCheckedChange={(v) => onToggle(w.label, v === true)} />
            <span className="min-w-0 truncate font-mono text-xs" title={w.label}>
              {w.label}
            </span>
          </label>
        ))}
      </PopoverContent>
    </Popover>
  )
}
