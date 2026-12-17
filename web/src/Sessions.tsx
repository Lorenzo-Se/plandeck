import { useEffect, useState } from "react"
import { cn } from "@/lib/utils"
import type { Session } from "./model"

const activeMs = 2 * 60 * 1000 // a session counts as active while its last activity is this recent
const staleMs = 30 * 60 * 1000 // an open turn this silent is a killed terminal, not work

// useNow returns the current time in milliseconds, updated every everyMs, so ages tick without a new model.
export function useNow(everyMs: number): number {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), everyMs)
    return () => clearInterval(id)
  }, [everyMs])
  return now
}

// age words how long ago lastActivity was: "12 s ago", "3 min ago", "1 h ago"; a time ahead of now reads "0 s ago".
export function age(lastActivity: string, now: number): string {
  const s = Math.max(0, Math.floor((now - Date.parse(lastActivity)) / 1000))
  if (s < 60) return `${s} s ago`
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  return `${Math.floor(s / 3600)} h ago`
}

// isWorking tells whether the agent of s works at now: its turn is open and it was not silent for half an hour.
export function isWorking(s: Session, now: number): boolean {
  return s.working && now - Date.parse(s.lastActivity) < staleMs
}

// anyActive tells whether one of sessions was active within the last 2 minutes at now.
export function anyActive(sessions: Session[], now: number): boolean {
  return sessions.some((s) => now - Date.parse(s.lastActivity) < activeMs)
}

// SessionDot marks live sessions: blue with a pulsing ring while working, blue while recently active, muted after.
export function SessionDot({ working, active, className }: { working?: boolean; active: boolean; className?: string }) {
  return (
    <span aria-hidden className={cn("relative inline-flex size-1.5 shrink-0", className)}>
      {working && <span className="absolute inset-0 animate-ping rounded-full bg-blue-500 opacity-75 motion-reduce:animate-none" />}
      <span className={cn("relative inline-block size-1.5 rounded-full", working || active ? "bg-blue-500" : "bg-neutral-400 dark:bg-neutral-500")} />
    </span>
  )
}

// SessionCount shows how many sessions there are behind a dot that pulses while one of them works; nothing for none.
export function SessionCount({ sessions, className }: { sessions: Session[]; className?: string }) {
  const now = useNow(5000)
  if (sessions.length === 0) return null
  const working = sessions.filter((s) => isWorking(s, now)).length
  return (
    <span
      className={cn("text-muted-foreground flex shrink-0 items-center gap-1 tabular-nums", className)}
      title={`${sessions.length} ${sessions.length === 1 ? "session" : "sessions"}, ${working} working`}
    >
      <SessionDot working={working > 0} active={anyActive(sessions, now)} />
      {sessions.length}
    </span>
  )
}

// SessionList shows one line per session, at most max, then how many more there are; nothing for none.
// A line reads "Claude · Bash · 2 sub-agents · 12 s ago" while the agent works, "Claude · waiting for you · …" after.
export function SessionList({ sessions, showWorktree, max = 3 }: { sessions: Session[]; showWorktree?: boolean; max?: number }) {
  const now = useNow(5000)
  if (sessions.length === 0) return null
  return (
    <ul className="text-muted-foreground flex flex-col gap-0.5 text-xs">
      {sessions.slice(0, max).map((s) => {
        const working = isWorking(s, now)
        const doing = working ? s.tool || "working" : "waiting for you"
        return (
          <li key={s.id} className="animate-in fade-in slide-in-from-bottom-1 flex min-w-0 items-center gap-1.5 duration-300 motion-reduce:animate-none">
            <SessionDot working={working} active={anyActive([s], now)} />
            <span className="truncate">
              {showWorktree ? `Claude in ${s.worktree}` : "Claude"} ·{" "}
              {/* keyed, so a new tool or state fades in instead of replacing the old text at once */}
              <span key={doing} className={cn("animate-in fade-in duration-300 motion-reduce:animate-none", working && "text-foreground")}>
                {doing}
              </span>
              {s.subagents > 0 && ` · ${s.subagents} ${s.subagents === 1 ? "sub-agent" : "sub-agents"}`} · {age(s.lastActivity, now)}
            </span>
          </li>
        )
      })}
      {sessions.length > max && <li className="pl-3">+ {sessions.length - max} more</li>}
    </ul>
  )
}

// WorkingBorder draws a dashed ring that travels around a box of width × height while one of sessions works.
export function WorkingBorder({ sessions, width, height }: { sessions: Session[]; width: number; height: number }) {
  const now = useNow(5000)
  if (!sessions.some((s) => isWorking(s, now))) return null
  return (
    <svg aria-hidden className="pointer-events-none absolute inset-0 overflow-visible" width={width} height={height}>
      {/* a ring 3px outside the node, so it does not mix with the node's own border (critical path) */}
      <rect x={-3.5} y={-3.5} width={width + 7} height={height + 7} rx={13} className="working-border" />
    </svg>
  )
}
