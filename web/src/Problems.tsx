import { CircleAlert, TriangleAlert } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"

export function Problems({ problems }: { problems: string[] }) {
  if (problems.length === 0) return null
  return (
    <Alert variant="destructive" className="border-destructive/40">
      <CircleAlert />
      <AlertTitle>docs/roadmap.toml has {problems.length === 1 ? "one problem" : `${problems.length} problems`}</AlertTitle>
      <AlertDescription>
        <ul className="font-mono text-xs leading-relaxed">
          {problems.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
        <p className="text-muted-foreground">Below is the last valid state.</p>
      </AlertDescription>
    </Alert>
  )
}

// Notices lists conflicts between branches and worktrees left out; unlike problems, the view below is current.
export function Notices({ notices }: { notices: string[] }) {
  if (notices.length === 0) return null
  return (
    <Alert className="border-amber-500/40 text-amber-800 dark:text-amber-300">
      <TriangleAlert />
      <AlertTitle>{notices.length === 1 ? "One notice from the worktrees" : `${notices.length} notices from the worktrees`}</AlertTitle>
      <AlertDescription className="text-amber-800/90 dark:text-amber-300/90">
        <ul className="font-mono text-xs leading-relaxed">
          {notices.map((n) => (
            <li key={n}>{n}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}
