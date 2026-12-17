import { useEffect, useState } from "react"
import { cn } from "@/lib/utils"
import type { Session } from "./model"

const activeMs = 2 * 60 * 1000 // a session counts as active while its last activity is this recent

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

// anyActive tells whether one of sessions was active within the last 2 minutes at now.
export function anyActive(sessions: Session[], now: number): boolean {
  return sessions.some((s) => now - Date.parse(s.lastActivity) < activeMs)
}

// SessionDot marks live sessions: blue while active, muted after.
export function SessionDot({ active, className }: { active: boolean; className?: string }) {
  return <span aria-hidden className={cn("inline-block size-1.5 shrink-0 rounded-full", active ? "bg-blue-500" : "bg-neutral-400 dark:bg-neutral-500", className)} />
}

// SessionCount shows how many sessions there are behind a dot that is blue while one of them is active; nothing for none.
export function SessionCount({ sessions, className }: { sessions: Session[]; className?: string }) {
  const now = useNow(5000)
  if (sessions.length === 0) return null
  return (
    <span className={cn("text-muted-foreground flex shrink-0 items-center gap-1 tabular-nums", className)} title={`${sessions.length} ${sessions.length === 1 ? "session" : "sessions"}`}>
      <SessionDot active={anyActive(sessions, now)} />
      {sessions.length}
    </span>
  )
}

// SessionList shows one line per session, at most max, then how many more there are; nothing for none.
export function SessionList({ sessions, showWorktree, max = 3 }: { sessions: Session[]; showWorktree?: boolean; max?: number }) {
  const now = useNow(5000)
  if (sessions.length === 0) return null
  return (
    <ul className="text-muted-foreground flex flex-col gap-0.5 text-xs">
      {sessions.slice(0, max).map((s) => (
        <li key={s.id} className="flex min-w-0 items-center gap-1.5">
          <SessionDot active={anyActive([s], now)} />
          <span className="truncate">{line(s, now, showWorktree)}</span>
        </li>
      ))}
      {sessions.length > max && <li className="pl-3">+ {sessions.length - max} more</li>}
    </ul>
  )
}

// line words a session: "Claude · Bash · 2 sub-agents · 12 s ago", with showWorktree "Claude in tidy-dune · …".
function line(s: Session, now: number, showWorktree?: boolean): string {
  const parts = [showWorktree ? `Claude in ${s.worktree}` : "Claude"]
  if (s.tool !== "") parts.push(s.tool)
  if (s.subagents > 0) parts.push(`${s.subagents} ${s.subagents === 1 ? "sub-agent" : "sub-agents"}`)
  parts.push(age(s.lastActivity, now))
  return parts.join(" · ")
}
