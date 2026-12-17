import { Background, BaseEdge, Panel, ReactFlow, useReactFlow, type Edge, type EdgeProps } from "@xyflow/react"
import "@xyflow/react/dist/style.css"
import { Maximize, Minus, Plus } from "lucide-react"
import { useMemo } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { GraphNode, nodeHeight, nodeWidth, type TaskNode } from "./GraphNode"
import { isWorking } from "./Sessions"
import { StateDot } from "./Inline"
import { highlighter, stateInfo, stateMap, states, type Model, type Position } from "./model"
import { TaskCard } from "./TaskCard"

const columnWidth = 260
const rowHeight = 90

type EdgeData = { path: string }
type Point = { x: number; y: number }
type Rect = { x: number; y: number; w: number; h: number }

// TaskEdge draws the path that route chose.
function TaskEdge({ data, style }: EdgeProps<Edge<EdgeData>>) {
  return <BaseEdge path={data!.path} style={style} />
}

const nodeTypes = { task: GraphNode }
const edgeTypes = { task: TaskEdge }

// route returns an S-curve from a to b, or, if that runs behind a task, the arc above or below that runs behind the fewest.
// Arcs peak at 3/4 of their control height, so 80 clears half a node (35) with room.
function route(a: Point, b: Point, obstacles: Rect[]): string {
  const dx = b.x - a.x
  const top = Math.min(a.y, b.y)
  const bottom = Math.max(a.y, b.y)
  const candidates: [Point, Point][] = [
    [{ x: a.x + dx / 2, y: a.y }, { x: b.x - dx / 2, y: b.y }],
    ...[80, 130, 180].flatMap((h): [Point, Point][] => [
      [{ x: a.x + dx / 4, y: top - h }, { x: b.x - dx / 4, y: top - h }],
      [{ x: a.x + dx / 4, y: bottom + h }, { x: b.x - dx / 4, y: bottom + h }],
    ]),
  ]
  // hits counts the tasks a candidate runs through; the first candidate with the fewest wins.
  const hits = ([c1, c2]: [Point, Point]) => {
    const hit = new Set<Rect>()
    for (let i = 1; i < 40; i++) {
      const t = i / 40
      const u = 1 - t
      const x = u * u * u * a.x + 3 * u * u * t * c1.x + 3 * u * t * t * c2.x + t * t * t * b.x
      const y = u * u * u * a.y + 3 * u * u * t * c1.y + 3 * u * t * t * c2.y + t * t * t * b.y
      for (const r of obstacles) if (x > r.x - 6 && x < r.x + r.w + 6 && y > r.y - 6 && y < r.y + r.h + 6) hit.add(r)
    }
    return hit.size
  }
  let [c1, c2] = candidates[0]
  let best = Infinity
  for (const c of candidates) {
    const n = hits(c)
    if (n < best) {
      ;[[c1, c2], best] = [c, n]
      if (n === 0) break
    }
  }
  return `M${a.x},${a.y} C${c1.x},${c1.y} ${c2.x},${c2.y} ${b.x},${b.y}`
}

type Props = {
  model: Model
  selected: string | null
  onSelect: (id: string) => void
  onClear: () => void
  showDone: boolean
  showList: boolean
  group: string | null // null: all groups
}

export function Graph({ model, selected, onSelect, onClear, showDone, showList, group }: Props) {
  const highlight = useMemo(() => highlighter(model, selected), [model, selected])
  // the chosen group's view, or null for the whole roadmap
  const view = useMemo(() => (group === null ? null : (model.groups.find((g) => g.name === group)?.view ?? null)), [model, group])
  const position = useMemo(() => {
    if (view) return new Map(Object.entries(showDone ? view.all : view.open))
    const out = new Map<string, Position>()
    for (const t of model.tasks) {
      const p = showDone ? t.all : t.open
      if (p) out.set(t.id, p)
    }
    return out
  }, [model, view, showDone])
  const foreign = useMemo(() => new Set(view?.foreign), [view])

  const nodes = useMemo(
    () =>
      model.tasks
        .filter((t) => position.has(t.id))
        .map<TaskNode>((task) => {
          const p = position.get(task.id)!
          return {
            id: task.id,
            type: "task",
            position: { x: p.column * columnWidth, y: p.row * rowHeight },
            width: nodeWidth,
            height: nodeHeight,
            data: { task, highlight: highlight(task.id), foreign: foreign.has(task.id) ? task.group : undefined },
          }
        }),
    [model, position, highlight, foreign],
  )

  const edges = useMemo(() => {
    const rect = (id: string): Rect => {
      const p = position.get(id)!
      return { x: p.column * columnWidth, y: p.row * rowHeight, w: nodeWidth, h: nodeHeight }
    }
    const rects = new Map([...position.keys()].map((id) => [id, rect(id)]))
    const out: Edge<EdgeData>[] = []
    const ownEdges = view && new Set(view.edges)
    const viewImplied = view && new Set(showDone ? view.implied : view.impliedOpen)
    const now = Date.now()
    const working = new Set(model.tasks.filter((t) => t.sessions.some((s) => isWorking(s, now))).map((t) => t.id)) // their needs edges move
    for (const [i, e] of model.edges.entries()) {
      const from = rects.get(e.from)
      const to = rects.get(e.to)
      if (ownEdges && !ownEdges.has(i)) continue
      const implied = viewImplied ? viewImplied.has(i) : showDone ? e.implied : e.impliedOpen
      if (!from || !to || implied) continue
      const obstacles = [...rects].filter(([id]) => id !== e.from && id !== e.to).map(([, r]) => r)
      const path = route({ x: from.x + from.w, y: from.y + from.h / 2 }, { x: to.x, y: to.y + to.h / 2 }, obstacles)
      const faded = selected !== null && (highlight(e.from) === "faded" || highlight(e.to) === "faded")
      out.push({
        id: `${e.from}-${e.to}`,
        source: e.from,
        target: e.to,
        type: "task",
        data: { path },
        selectable: false,
        animated: e.kind === "needs" && working.has(e.to),
        zIndex: e.critical ? 1 : 0,
        style: {
          stroke: e.critical ? "var(--color-orange-400)" : "var(--muted-foreground)",
          strokeWidth: e.critical ? 2 : 1.25,
          strokeDasharray: e.kind === "after" ? "4 4" : undefined,
          opacity: faded ? 0.12 : e.critical ? 0.95 : 0.45,
          transition: "opacity 150ms ease-out",
        },
      })
    }
    return out
  }, [model, view, position, selected, highlight, showDone])

  const openNodes = useMemo(
    () => (view ? Object.keys(view.open) : model.tasks.filter((t) => t.state !== "done").map((t) => t.id)).map((id) => ({ id })),
    [model, view],
  )
  const stateOf = stateMap(model)

  return (
    <div className="flex h-full min-h-0 gap-3">
      {showList && (
        <aside className="bg-muted/60 flex w-72 shrink-0 flex-col gap-3 overflow-y-auto rounded-2xl p-2 [scrollbar-width:thin]">
          {(["running", "ready"] as const).map((state) => {
            const tasks = model.tasks.filter((t) => t.state === state && (group === null || t.group === group))
            return (
              <section key={state} className="flex flex-col gap-2">
                <h2 className="flex items-center gap-2 px-1.5 pt-1 text-sm font-medium">
                  <StateDot state={state} />
                  {stateInfo[state].label}
                  <Badge variant="secondary" className="bg-background/70 ml-auto tabular-nums">
                    {tasks.length}
                  </Badge>
                </h2>
                {tasks.length === 0 && <p className="text-muted-foreground px-1.5 text-xs">None</p>}
                {tasks.map((t) => (
                  <TaskCard key={t.id} task={t} states={stateOf} onSelect={onSelect} highlight={highlight(t.id)} />
                ))}
              </section>
            )
          })}
        </aside>
      )}
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div className="bg-card min-h-0 flex-1 overflow-hidden rounded-2xl border">
          <ReactFlow
            key={`${showDone}-${showList}-${group}`}
            nodes={nodes}
            edges={edges}
            nodeTypes={nodeTypes}
            edgeTypes={edgeTypes}
            onNodeClick={(_, node) => onSelect(node.id)}
            onPaneClick={onClear}
            nodesDraggable={false}
            nodesConnectable={false}
            elementsSelectable={false}
            fitView
            // with done tasks shown, start on the open ones (all shown ones if none is open); the history lies to the left
            fitViewOptions={{ padding: 0.15, nodes: openNodes.length > 0 ? openNodes : undefined, maxZoom: 1 }}
            minZoom={0.2}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={20} size={1} color="var(--border)" />
            <ZoomButtons fit={openNodes} />
          </ReactFlow>
        </div>
        <Legend showDone={showDone} />
      </div>
    </div>
  )
}

function ZoomButtons({ fit }: { fit: { id: string }[] }) {
  const flow = useReactFlow()
  const zoom = { duration: 200 }
  return (
    <Panel position="top-right" className="bg-card flex gap-0.5 rounded-lg border p-0.5 shadow-sm">
      <Button variant="ghost" size="icon-sm" aria-label="Zoom out" onClick={() => flow.zoomOut(zoom)}>
        <Minus />
      </Button>
      <Button variant="ghost" size="icon-sm" aria-label="Zoom in" onClick={() => flow.zoomIn(zoom)}>
        <Plus />
      </Button>
      <Button variant="ghost" size="icon-sm" aria-label="Fit to view" onClick={() => flow.fitView({ padding: 0.15, nodes: fit.length > 0 ? fit : undefined, maxZoom: 1, duration: 250 })}>
        <Maximize />
      </Button>
    </Panel>
  )
}

function Legend({ showDone }: { showDone: boolean }) {
  return (
    <p className="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 px-1 text-xs">
      {states
        .filter((s) => showDone || s.state !== "done")
        .map((s) => (
          <span key={s.state} className="flex items-center gap-1.5">
            <StateDot state={s.state} />
            {s.label}
          </span>
        ))}
      <Line label="needs" />
      <Line label="after" dashed />
      <Line label="critical path" critical />
      <span>Edges implied by other paths hidden{showDone ? "" : " · done tasks hidden"}</span>
    </p>
  )
}

function Line({ label, dashed, critical }: { label: string; dashed?: boolean; critical?: boolean }) {
  return (
    <span className="flex items-center gap-1.5">
      <svg width="24" height="6" aria-hidden className={critical ? "text-orange-400" : "text-muted-foreground"}>
        <line x1="0" y1="3" x2="24" y2="3" stroke="currentColor" strokeWidth={critical ? 2 : 1.25} strokeDasharray={dashed ? "4 4" : undefined} />
      </svg>
      {label}
    </span>
  )
}
