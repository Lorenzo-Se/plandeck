import { useEffect, useState } from "react"
import type { Model } from "./model"

// useModel follows /api/events, leaving out the worktrees named in exclude; a changed exclude opens a new
// stream. EventSource reconnects by itself if plandeck serve restarts; until then the last model stays and
// connected is false.
export function useModel(exclude: string[]): { model: Model | null; connected: boolean } {
  const [model, setModel] = useState<Model | null>(null)
  const [connected, setConnected] = useState(true)
  const query = new URLSearchParams(exclude.map((label) => ["exclude", label])).toString()
  useEffect(() => {
    const events = new EventSource(query ? `api/events?${query}` : "api/events")
    events.onmessage = (e) => {
      setModel(JSON.parse(e.data))
      setConnected(true)
    }
    events.onerror = () => setConnected(false)
    return () => events.close()
  }, [query])
  return { model, connected }
}
