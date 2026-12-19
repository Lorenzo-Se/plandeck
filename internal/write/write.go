// Package write is the write layer shared by every Roadmap source (ADR-0004). A write command loads the
// roadmap fresh, applies its Change to it in memory, checks the result like `plandeck check`, and only then
// lets the source store the change. A problem the change would bring refuses the write, and so does a
// problem of the changed task that the change leaves as it is; problems elsewhere do not block a write, so
// that writes can fix them.
package write

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// Op is what a Change does to its task.
type Op string

const (
	Start  Op = "start"  // open -> running
	Stop   Op = "stop"   // running -> open
	Done   Op = "done"   // open or running -> done
	Reopen Op = "reopen" // done -> open
	Drop   Op = "drop"   // the task leaves the roadmap (TOML source: it is removed)
	Add    Op = "add"    // a new open task at the end of its Group
	Edit   Op = "edit"   // title, Group, note, Parent or single Dependencies of an open or running task
)

// NewID stands for the id of a task added without one, in a source that numbers new tasks itself (the issue
// source), until Commit returns the id the source gave it.
const NewID = "(new)"

// Ungrouped is the Group of a task added without one.
const Ungrouped = "Ungrouped"

// Change is one write command's change to one task.
type Change struct {
	Op      Op
	ID      string // the task's id
	Comment string // done: the comment, drop: the reason; a source without comments drops it

	// add and edit. A nil field is left as it is by edit and empty (Group: Ungrouped) by add.
	Title  *string
	Group  *string // a Group that does not exist yet is created at the end
	Note   *string // the task's body; "" removes it
	PartOf *string // the id of the Parent; "" removes it

	Needs, After             []string // add: the task's Dependencies; edit: Dependencies to add
	RemoveNeeds, RemoveAfter []string // edit: Dependencies to remove
}

// Store is a Roadmap source that write commands can change.
type Store interface {
	// Begin loads the roadmap fresh for the write of c. A *Refused error names why the roadmap cannot be
	// written at all, such as a file that does not parse.
	Begin(c Change) (Tx, error)
}

// Tx is one write in progress on the roadmap a Store loaded.
type Tx interface {
	// Roadmap is the roadmap the change applies to and the problems Load reports for the source now.
	Roadmap() (roadmap.Roadmap, []string)
	// Problems returns the problems Load would report once c is stored; after is c applied to Roadmap.
	Problems(c Change, after roadmap.Roadmap) []string
	// Commit stores c in the source; after, which passed the checks, is the roadmap the source must hold
	// once c is stored. It returns the task's id: for an add without one (NewID), the id the source gave the
	// new task. A source that stores a change in one step stores nothing when it fails; one that needs
	// several steps (the issue source) says in the error which of them it took before the failure.
	Commit(c Change, after roadmap.Roadmap) (id string, err error)
	// CheckParent tells whether the source can store parent as the Parent of child in after (ADR-0006): nil
	// when it can, a *Refused naming the limit when it cannot, any other error when it could not tell.
	// The write layer asks it for every add or edit that gives a task a Parent, after the checks.
	CheckParent(after roadmap.Roadmap, child, parent string) error
}

// Result is what a successful write did.
type Result struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`             // the task's status afterwards, or "dropped"
	Branch   string `json:"branch,omitempty"`   // start: the branch name that links a worktree to the task
	NewGroup string `json:"newGroup,omitempty"` // add and edit: the Group the write created
}

// Refused is a write the write layer did not perform; Problems are complete lines.
type Refused struct {
	Problems []string
}

func (r *Refused) Error() string { return fmt.Sprint(r.Problems) }

func refuse(format string, args ...any) *Refused {
	return &Refused{Problems: []string{fmt.Sprintf(format, args...)}}
}

// Do performs c on the roadmap of s. A *Refused error names the problems that stopped it; any other error
// comes from the source.
func Do(s Store, c Change) (Result, error) {
	if c.Op == Add && c.ID == "" {
		c.ID = NewID
	}
	tx, err := s.Begin(c)
	if err != nil {
		return Result{}, err
	}
	before, problems := tx.Roadmap()
	after, res, refusal := apply(before, c)
	if refusal != nil {
		return Result{}, refusal
	}
	if blocking := blocking(c.ID, problems, tx.Problems(c, after)); len(blocking) > 0 {
		return Result{}, &Refused{Problems: blocking}
	}
	if c.PartOf != nil && *c.PartOf != "" {
		if err := tx.CheckParent(after, c.ID, *c.PartOf); err != nil {
			return Result{}, err
		}
	}
	id, err := tx.Commit(c, after)
	if err != nil {
		return Result{}, err
	}
	res.ID = id
	return res, nil
}

// blocking returns the problems that refuse a change of task id from a roadmap with the problems before to one
// with the problems after: those the change brings, or else, when it fixes none, those of task id it leaves.
func blocking(id string, before, after []string) []string {
	var brought, left []string
	for _, p := range after {
		switch {
		case !slices.Contains(before, p):
			brought = append(brought, p)
		case concerns(p, id):
			left = append(left, p)
		}
	}
	if len(brought) > 0 {
		return brought
	}
	for _, p := range before {
		if !slices.Contains(after, p) {
			return nil // the change fixes a problem
		}
	}
	return left
}

// concerns reports whether problem is a problem of task id: one of its own lines ("<id>: ..."), or a cycle
// through it.
func concerns(problem, id string) bool {
	if strings.HasPrefix(problem, id+": ") {
		return true
	}
	for _, prefix := range []string{"cycle: ", "parent cycle: "} {
		if chain, ok := strings.CutPrefix(problem, prefix); ok {
			return slices.Contains(strings.Split(chain, " -> "), id)
		}
	}
	return false
}

// apply returns r with c applied, leaving r unchanged.
func apply(r roadmap.Roadmap, c Change) (roadmap.Roadmap, Result, *Refused) {
	r = clone(r)
	if c.Op == Add {
		return add(r, c)
	}
	gi, ti, ok := find(r, c.ID)
	if !ok {
		return r, Result{}, refuse("unknown task %q", c.ID)
	}
	t := &r.Groups[gi].Tasks[ti]
	res := Result{ID: t.ID, Title: t.Title}
	switch c.Op {
	case Start:
		switch t.Status {
		case roadmap.Running:
			return r, res, refuse("%s is already running", t.ID)
		case roadmap.Done:
			return r, res, refuse("%s is done (reopen it first)", t.ID)
		}
		t.Status = roadmap.Running
		res.Branch = Branch(t.ID, t.Title)
	case Stop:
		if t.Status != roadmap.Running {
			return r, res, refuse("%s is not running", t.ID)
		}
		t.Status = roadmap.Open
	case Done:
		if t.Status == roadmap.Done {
			return r, res, refuse("%s is already done", t.ID)
		}
		t.Status = roadmap.Done
	case Reopen:
		if t.Status != roadmap.Done {
			return r, res, refuse("%s is not done", t.ID)
		}
		t.Status = roadmap.Open
	case Drop:
		g := &r.Groups[gi]
		g.Tasks = append(g.Tasks[:ti:ti], g.Tasks[ti+1:]...)
		res.Status = "dropped"
		return r, res, nil
	case Edit:
		return edit(r, c, gi, ti)
	default:
		return r, res, refuse("unknown change %q", c.Op)
	}
	res.Status = string(t.Status)
	return r, res, nil
}

func find(r roadmap.Roadmap, id string) (gi, ti int, ok bool) {
	for gi, g := range r.Groups {
		for ti, t := range g.Tasks {
			if t.ID == id {
				return gi, ti, true
			}
		}
	}
	return 0, 0, false
}

// clone copies r deeply, keeping nil slices nil.
func clone(r roadmap.Roadmap) roadmap.Roadmap {
	if r.Groups == nil {
		return r
	}
	groups := make([]roadmap.Group, len(r.Groups))
	for gi, g := range r.Groups {
		if g.Tasks != nil {
			tasks := make([]roadmap.Task, len(g.Tasks))
			for ti, t := range g.Tasks {
				t.Needs = cloneIDs(t.Needs)
				t.After = cloneIDs(t.After)
				tasks[ti] = t
			}
			g.Tasks = tasks
		}
		groups[gi] = g
	}
	return roadmap.Roadmap{Groups: groups}
}

func cloneIDs(ids []string) []string {
	if ids == nil {
		return nil
	}
	return append([]string{}, ids...)
}
