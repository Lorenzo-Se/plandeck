package roadmap

import (
	"slices"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/worktree"
)

// State is computed from a task's status and its dependencies.
type State string

const (
	StateDone    State = "done"
	StateRunning State = "running"
	StateReady   State = "ready"
	StateWaiting State = "waiting"
)

// Model is everything the web view shows, computed in one place so CLI and view agree.
type Model struct {
	Groups    []GroupInfo    `json:"groups"`
	Tasks     []TaskView     `json:"tasks"` // file order
	Edges     []Edge         `json:"edges"`
	Problems  []string       `json:"problems"`  // filled by the server
	Worktrees []WorktreeInfo `json:"worktrees"` // filled by the server: every worktree, base first
	Notices   []string       `json:"notices"`   // conflicts, left-out branches and worktree problems; the view stays current
}

// WorktreeInfo is one worktree of the repository: its changed files and, for one with a roadmap, whether the
// view includes it.
type WorktreeInfo struct {
	Label    string                `json:"label"`
	Base     bool                  `json:"base"`           // the worktree serve runs in
	Roadmap  bool                  `json:"roadmap"`        // has the roadmap file, so the view can include it; false for the base
	Included bool                  `json:"included"`       // Roadmap and not excluded
	Task     string                `json:"task,omitempty"` // id of the task it works on, named by its branch (issue source)
	Files    []worktree.FileChange `json:"files"`          // at most MaxFiles, never nil
	More     int                   `json:"more"`           // changed files beyond Files
	Sessions []Session             `json:"sessions"`       // live sessions working in it, newest activity first, never nil
}

// Session is a live Claude Code session: where it works and what it does, never its prompts, commands or paths.
type Session struct {
	ID           string    `json:"id"`
	Worktree     string    `json:"worktree"` // label of the worktree it works in
	LastActivity time.Time `json:"lastActivity"`
	Tool         string    `json:"tool"` // name of the tool that runs right now, "" when none
	Subagents    int       `json:"subagents"`
	Working      bool      `json:"working"` // the agent works rather than waits for the person
}

// MaxFiles is the most changed files a WorktreeInfo lists.
const MaxFiles = 100

type GroupInfo struct {
	Name string    `json:"name"`
	Plan string    `json:"plan,omitempty"`
	View GroupView `json:"view"`
}

type TaskView struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Note          string    `json:"note,omitempty"`
	Comment       string    `json:"comment,omitempty"` // the text of the last done --comment (TOML source)
	Group         string    `json:"group"`
	Parent        string    `json:"parent,omitempty"`        // id of the task this one is part of
	Children      []string  `json:"children"`                // tasks that are part of this one, file order
	OutsideParent string    `json:"outsideParent,omitempty"` // parent outside the project, as "owner/repo#12": shown, no Parent
	Status        Status    `json:"status"`
	State         State     `json:"state"`
	Needs         []string  `json:"needs"`
	After         []string  `json:"after"`
	Ancestors     []string  `json:"ancestors"`    // transitive over needs and after, file order
	Descendants   []string  `json:"descendants"`  // transitive over needs and after, file order
	SkippedAfter  []string  `json:"skippedAfter"` // after-ids not done while this task is running or done
	Open          *Position `json:"open"`         // position in the graph without done tasks; nil for done tasks
	All           Position  `json:"all"`          // position in the graph with all tasks
	Critical      bool      `json:"critical"`
	Origins       []Origin  `json:"origins"`  // branches that changed the task
	Sessions      []Session `json:"sessions"` // live sessions in the worktrees it runs in, newest activity first
}

type Position struct {
	Column int `json:"column"`
	Row    int `json:"row"`
}

type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Kind     string `json:"kind"` // "needs" or "after"
	Critical bool   `json:"critical"`
	// Implied: another path leads from From to To (for a needs edge, a path of needs edges only),
	// so the graph with all tasks can leave the edge out.
	// ImpliedOpen: the same among tasks that are not done, for the graph without them.
	Implied     bool `json:"implied"`
	ImpliedOpen bool `json:"impliedOpen"`
}

// Build computes the model of a roadmap that passed Check.
func Build(r Roadmap) Model {
	m := Model{Groups: []GroupInfo{}, Tasks: []TaskView{}, Edges: []Edge{}, Problems: []string{}, Worktrees: []WorktreeInfo{}, Notices: []string{}}
	var tasks []Task
	group := map[string]string{}
	for _, g := range r.Groups {
		m.Groups = append(m.Groups, GroupInfo{Name: g.Name, Plan: g.Plan})
		for _, t := range g.Tasks {
			tasks = append(tasks, t)
			group[t.ID] = g.Name
		}
	}

	status := map[string]Status{}
	index := map[string]int{}
	children := map[string][]string{}
	deps := map[string][]string{}            // task -> needs and after
	dependents := map[string][]string{}      // task -> tasks that need or come after it
	needsDependents := map[string][]string{} // task -> tasks that need it
	for i, t := range tasks {
		status[t.ID] = t.Status
		index[t.ID] = i
		if t.Parent != "" {
			children[t.Parent] = append(children[t.Parent], t.ID)
		}
		for _, d := range t.Needs {
			m.Edges = append(m.Edges, Edge{From: d, To: t.ID, Kind: "needs"})
			needsDependents[d] = append(needsDependents[d], t.ID)
		}
		for _, d := range t.After {
			m.Edges = append(m.Edges, Edge{From: d, To: t.ID, Kind: "after"})
		}
		deps[t.ID] = append(append([]string{}, t.Needs...), t.After...)
		for _, d := range deps[t.ID] {
			dependents[d] = append(dependents[d], t.ID)
		}
	}

	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	notDone := func(id string) bool { return status[id] != Done }
	open := layout(ids, deps, dependents, notDone)
	all := layout(ids, deps, dependents, func(string) bool { return true })
	critNodes, critEdges := critical(ids, deps, dependents, notDone)
	impliedAll := implied(m.Edges, dependents, needsDependents, func(string) bool { return true })
	impliedOpen := implied(m.Edges, dependents, needsDependents, notDone)
	for i := range m.Edges {
		key := m.Edges[i].From + "\x00" + m.Edges[i].To
		m.Edges[i].Critical = critEdges[key]
		m.Edges[i].Implied = impliedAll[key]
		m.Edges[i].ImpliedOpen = impliedOpen[key]
	}
	for i := range m.Groups {
		m.Groups[i].View = groupView(m.Groups[i].Name, ids, group, m.Edges, notDone)
	}

	for _, t := range tasks {
		v := TaskView{
			ID: t.ID, Title: t.Title, Note: t.Note, Comment: t.Comment, Group: group[t.ID], Status: t.Status,
			Parent:        t.Parent,
			OutsideParent: t.OutsideParent,
			Children:      orEmpty(children[t.ID]),
			Needs:         orEmpty(t.Needs),
			After:         orEmpty(t.After),
			Ancestors:     reach(t.ID, deps, index),
			Descendants:   reach(t.ID, dependents, index),
			SkippedAfter:  []string{},
			All:           all[t.ID],
			Critical:      critNodes[t.ID],
			Origins:       []Origin{},
			Sessions:      []Session{},
		}
		if p, ok := open[t.ID]; ok {
			v.Open = &p
		}
		switch t.Status {
		case Done:
			v.State = StateDone
		case Running:
			v.State = StateRunning
		default:
			v.State = StateReady
			for _, d := range deps[t.ID] {
				if status[d] != Done {
					v.State = StateWaiting
				}
			}
		}
		if t.Status != Open {
			for _, d := range t.After {
				if status[d] != Done {
					v.SkippedAfter = append(v.SkippedAfter, d)
				}
			}
		}
		m.Tasks = append(m.Tasks, v)
	}
	return m
}

// reach returns every task reachable from id over next, sorted by file order.
func reach(id string, next map[string][]string, index map[string]int) []string {
	seen := map[string]bool{}
	stack := []string{id}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, n := range next[cur] {
			if !seen[n] {
				seen[n] = true
				stack = append(stack, n)
			}
		}
	}
	out := make([]string, 0, len(seen))
	for i := range index {
		if seen[i] {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return index[a] - index[b] })
	return out
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
