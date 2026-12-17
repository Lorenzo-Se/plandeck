import { Bot, CircleCheck, Columns3, Layers, Network, PanelLeft } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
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
        {/* left: what the view shows (view, group, branches); right: how it shows it. The right side is aligned to
            the end, so the graph-only options appear and go without moving anything else. */}
        <div className="flex flex-wrap items-center gap-2">
          <TabsList className="h-8!">
            <TabsTrigger value="graph" className="px-2.5">
              <Network />
              Graph
            </TabsTrigger>
            <TabsTrigger value="board" className="px-2.5">
              <Columns3 />
              Board
            </TabsTrigger>
          </TabsList>
          <Select value={group ?? allGroups} onValueChange={(v) => setStoredGroup(v === allGroups ? "" : v)}>
            <SelectTrigger size="sm" aria-label="Group" className="max-w-72 px-2.5">
              <Layers />
              <SelectValue />
            </SelectTrigger>
            <SelectContent position="popper" align="start">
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
          <div className="ml-auto flex items-center gap-1">
            {!connected && (
              <Badge variant="outline" className="text-muted-foreground mr-2">
                <span aria-hidden className="bg-destructive size-1.5 rounded-full" />
                No connection to plandeck serve
              </Badge>
            )}
            {tab === "graph" && (
              <>
                <ViewToggle pressed={showList} onChange={setShowList} icon={<PanelLeft />} title="Show the tasks as a list beside the graph">
                  List
                </ViewToggle>
                <ViewToggle pressed={showDone} onChange={setShowDone} icon={<CircleCheck />} title="Show done tasks in the graph">
                  Done
                </ViewToggle>
                <span aria-hidden className="bg-border mx-1 h-4 w-px" />
              </>
            )}
            <ViewToggle pressed={showSessions} onChange={setShowSessions} icon={<Bot />} title="Show live agent sessions on tasks and branches">
              Sessions
            </ViewToggle>
          </div>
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

// ViewToggle is an on/off display option of the bar: muted while off, filled while on, so its state reads without motion.
function ViewToggle({ pressed, onChange, icon, title, children }: { pressed: boolean; onChange: (v: boolean) => void; icon: ReactNode; title: string; children: ReactNode }) {
  return (
    <Button
      variant="ghost"
      size="sm"
      aria-pressed={pressed}
      title={title}
      onClick={() => onChange(!pressed)}
      className="text-muted-foreground aria-pressed:bg-accent aria-pressed:text-foreground dark:aria-pressed:bg-accent px-2.5"
    >
      {icon}
      {children}
    </Button>
  )
}
