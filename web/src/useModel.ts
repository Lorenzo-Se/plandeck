import { useEffect, useState } from "react"
import type { Model } from "./model"

// useModel follows /api/events, leaving out the worktrees named in exclude; a changed exclude opens a new
// stream. EventSource reconnects by itself if plandeck serve restarts; until then the last model stays and
// connected is false. When the tab gains focus, serve is asked to read the roadmap again at once; the new
// model then arrives on the stream.
export function useModel(exclude: string[]): { model: Model | null; connected: boolean } {
  const [model, setModel] = useState<Model | null>(null)
  const [connected, setConnected] = useState(true)
  useEffect(() => {
    let last = 0
    const refresh = () => {
      // focus and visibilitychange often come together: one request is enough
      if (document.visibilityState !== "visible" || Date.now() - last < 1000) return
      last = Date.now()
      fetch("api/refresh", { method: "POST", headers: { "Plandeck-Refresh": "focus" } }).catch(() => {})
    }
    window.addEventListener("focus", refresh)
    document.addEventListener("visibilitychange", refresh)
    return () => {
      window.removeEventListener("focus", refresh)
      document.removeEventListener("visibilitychange", refresh)
    }
  }, [])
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
