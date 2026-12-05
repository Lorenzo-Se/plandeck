import { cn } from "@/lib/utils"
import { stateInfo, type State } from "./model"

// Inline renders text from the roadmap, showing `backtick` spans as code like the markdown they come from.
export function Inline({ text }: { text: string }) {
  return text.split("`").map((part, i) =>
    i % 2 === 1 ? (
      <code key={i} className="bg-muted rounded px-1 py-px font-mono text-[0.9em]">
        {part}
      </code>
    ) : (
      part
    ),
  )
}

export function StateDot({ state, className }: { state: State; className?: string }) {
  return <span aria-hidden className={cn("inline-block size-2 shrink-0 rounded-full", stateInfo[state].dot, className)} />
}
