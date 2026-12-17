import { PanelLeft } from "lucide-react"
import { useEffect, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Board } from "./Board"
import { Branches } from "./Branches"
import { Graph } from "./Graph"
import { withoutSessions } from "./model"
import { Notices, Problems } from "./Problems"
import { TaskDetail } from "./TaskDetail"
import { useModel } from "./useModel"
import { useStoredList, useStoredString, useStoredToggle } from "./useStoredToggle"

const allGroups = "*" // select value for all groups; radix Select has no empty value

export default function App() {
  const [excluded, setExcluded] = useStoredList("plandeck.excluded")
  const { model: data, connected } = useModel(excluded)
  const [tab, setTab] = useState("graph")
  const [selected, setSelected] = useState<string | null>(null)
  const [showDone, setShowDone] = useStoredToggle("plandeck.showDone", false)
  const [showList, setShowList] = useStoredToggle("plandeck.showList", false)
  const [storedGroup, setStoredGroup] = useStoredString("plandeck.group", "")
  const [showSessions, setShowSessions] = useStoredToggle("plandeck.showSessions", true)
  const toggle = (id: string) => setSelected((cur) => (cur === id ? null : id))

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setSelected(null)
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  if (!data) {
    return (
      <p className="text-muted-foreground grid h-screen place-items-center text-sm">
        {connected ? "Connecting to plandeck …" : "plandeck serve is not running."}
      </p>
    )
  }
  const model = showSessions ? data : withoutSessions(data)
  // a stored group that the file no longer has falls back to all groups
  const group = model.groups.some((g) => g.name === storedGroup) ? storedGroup : null
  return (
    <div className="flex h-screen flex-col gap-3 p-4">
      <Problems problems={model.problems} />
      <Notices notices={model.notices} />
      <Tabs value={tab} onValueChange={setTab} className="min-h-0 flex-1 gap-3">
        <div className="flex items-center gap-3">
          <TabsList>
            <TabsTrigger value="graph">Graph</TabsTrigger>
            <TabsTrigger value="board">Board</TabsTrigger>
          </TabsList>
          <Select value={group ?? allGroups} onValueChange={(v) => setStoredGroup(v === allGroups ? "" : v)}>
            <SelectTrigger size="sm" aria-label="Group" className="max-w-72">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={allGroups}>All groups</SelectItem>
              {model.groups.map((g) => (
                <SelectItem key={g.name} value={g.name}>
                  {g.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Branches
            worktrees={model.worktrees.map((w) => ({ ...w, included: w.roadmap && !excluded.includes(w.label) }))} // checked at once, before the new stream answers
            onToggle={(label, include) => setExcluded(include ? excluded.filter((l) => l !== label) : [...excluded, label])}
          />
          <label className="flex items-center gap-2 text-sm">
            <Switch checked={showSessions} onCheckedChange={setShowSessions} />
            Sessions
          </label>
          {tab === "graph" && (
            <>
              <Button variant="outline" size="sm" aria-pressed={showList} onClick={() => setShowList(!showList)} className="aria-pressed:bg-accent">
                <PanelLeft />
                List
              </Button>
              <label className="flex items-center gap-2 text-sm">
                <Switch checked={showDone} onCheckedChange={setShowDone} />
                Show done
              </label>
            </>
          )}
          {!connected && (
            <Badge variant="outline" className="text-muted-foreground ml-auto">
              <span aria-hidden className="bg-destructive size-1.5 rounded-full" />
              No connection to plandeck serve
            </Badge>
          )}
        </div>
        <TabsContent value="graph" className="min-h-0">
          <Graph
            model={model}
            selected={selected}
            onSelect={toggle}
            onClear={() => setSelected(null)}
            showDone={showDone}
            showList={showList}
            group={group}
          />
        </TabsContent>
        <TabsContent value="board" className="min-h-0">
          <Board model={model} group={group} selected={selected} onSelect={toggle} />
        </TabsContent>
      </Tabs>
      {selected && <TaskDetail model={model} id={selected} onClose={() => setSelected(null)} />}
    </div>
  )
}
