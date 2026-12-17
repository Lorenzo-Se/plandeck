import { useEffect, useState, type ReactNode } from "react"
import { cn } from "@/lib/utils"
import type { Session } from "./model"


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

// isWorking tells whether the agent of s works; the server already counts a turn silent for half an hour as not.
export function isWorking(s: Session): boolean {
  return s.working
}

// anyWorking tells whether one of sessions works; a task or card is tinted then, so it shows from afar.
export function anyWorking(sessions: Session[]): boolean {
  return sessions.some(isWorking)
}

// working is the tint of a task node or card one of whose sessions works.
export const workingTint = "bg-blue-100/80 dark:bg-blue-950/50"

// count words how many sessions there are and how many of them work: "2 sessions, 1 working".
function count(sessions: Session[]): string {
  const working = sessions.filter(isWorking).length
  return `${sessions.length} ${sessions.length === 1 ? "session" : "sessions"}, ${working} working`
}

// SessionRing draws a ring around its child (a task's state dot) when sessions work on it: a full grey ring while they
// wait, a blue arc that turns like a loading ring while one of them works (blue: sessions only sit on running tasks). Without sessions it is just the child.
// The ring takes no layout room, so a dot keeps its place whether a ring is drawn or not.
export function SessionRing({ sessions, children }: { sessions: Session[]; children: ReactNode }) {
  if (sessions.length === 0) return children
  const working = anyWorking(sessions)
  return (
    <span className="relative -m-1 inline-flex size-4 shrink-0 items-center justify-center" title={count(sessions)}>
      <svg aria-hidden viewBox="0 0 16 16" className="absolute inset-0 size-4">
        <circle cx={8} cy={8} r={7} fill="none" strokeWidth={2} className="stroke-neutral-300 dark:stroke-neutral-600" />
        {working && (
          <circle
            cx={8}
            cy={8}
            r={7}
            fill="none"
            strokeWidth={2}
            strokeLinecap="round"
            // a third of the ring turns; with reduced motion the whole ring is blue and still
            className="origin-center animate-spin stroke-blue-500 [animation-duration:1.1s] [stroke-dasharray:14_30] motion-reduce:animate-none motion-reduce:[stroke-dasharray:none]"
          />
        )}
      </svg>
      {children}
    </span>
  )
}

// SessionMark is the mark of one session or a group of them: the ring around a small dot, blue while working.
export function SessionMark({ sessions }: { sessions: Session[] }) {
  return (
    <SessionRing sessions={sessions}>
      <span aria-hidden className={cn("size-1.5 rounded-full", anyWorking(sessions) ? "bg-blue-500" : "bg-neutral-400 dark:bg-neutral-500")} />
    </SessionRing>
  )
}

// SessionCount shows how many sessions there are behind their mark; nothing for none.
export function SessionCount({ sessions, className }: { sessions: Session[]; className?: string }) {
  if (sessions.length === 0) return null
  return (
    <span className={cn("text-muted-foreground flex shrink-0 items-center gap-1.5 tabular-nums", className)} title={count(sessions)}>
      <SessionMark sessions={sessions} />
      {sessions.length}
    </span>
  )
}

// SessionList shows one line per session with its mark, at most max, then how many more there are; nothing for none.
// A line reads "Claude · Bash · 2 sub-agents · 12 s ago" while the agent works, "Claude · waiting for you · …" after.
export function SessionList({ sessions, showWorktree, max = 3 }: { sessions: Session[]; showWorktree?: boolean; max?: number }) {
  const now = useNow(5000)
  if (sessions.length === 0) return null
  return (
    <ul className="text-muted-foreground flex flex-col gap-0.5 text-xs">
      {sessions.slice(0, max).map((s) => {
        const working = isWorking(s)
        const doing = working ? s.tool || "working" : "waiting for you"
        return (
          <li key={s.id} className="animate-in fade-in slide-in-from-bottom-1 flex min-w-0 items-center gap-1.5 duration-300 motion-reduce:animate-none">
            <SessionMark sessions={[s]} />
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
