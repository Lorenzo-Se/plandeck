// Package write is the write layer shared by every Roadmap source (ADR-0004). A write command loads the
// roadmap fresh, applies its Change to it in memory, checks the result like `plandeck check`, and only then
// lets the source store the change. Any problem refuses the write and the source stays unchanged.
package write

import (
	"fmt"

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
	// Begin loads the roadmap fresh for one write.
	Begin() (Tx, error)
}

// Tx is one write in progress on the roadmap a Store loaded.
type Tx interface {
	// Roadmap is the roadmap as loaded and the problems Load would report for it; the write layer refuses
	// to write while there are any.
	Roadmap() (roadmap.Roadmap, []string)
	// Commit stores c in the source. The write layer has applied c to Roadmap and checked the result, after,
	// which is the roadmap the source must hold once c is stored. It returns the task's id: for an add
	// without one (NewID), the id the source gave the new task. Commit stores nothing when it fails.
	Commit(c Change, after roadmap.Roadmap) (id string, err error)
	// CheckParent tells whether the source can store parent as the Parent of child in after (ADR-0006): nil
	// when it can, a *Refused naming the limit when it cannot, any other error when it could not tell.
	// The write layer asks it for every add or edit that gives a task a Parent, after Check.
	CheckParent(after roadmap.Roadmap, child, parent string) error
}

// Restorer is a Tx whose source keeps Dropped tasks (the issue source), so that reopen can bring one back.
type Restorer interface {
	// Restored returns the roadmap and its problems as the source would load them were the Dropped task id
	// done instead; ok is false when id names no Dropped task.
	Restored(id string) (r roadmap.Roadmap, problems []string, ok bool, err error)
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
	tx, err := s.Begin()
	if err != nil {
		return Result{}, err
	}
	before, problems := tx.Roadmap()
	if rs, ok := tx.(Restorer); ok && c.Op == Reopen {
		if _, _, found := find(before, c.ID); !found {
			r, p, dropped, err := rs.Restored(c.ID)
			if err != nil {
				return Result{}, err
			}
			if dropped {
				before, problems = r, p
			}
		}
	}
	if len(problems) > 0 {
		return Result{}, &Refused{Problems: problems}
	}
	after, res, refusal := apply(before, c)
	if refusal != nil {
		return Result{}, refusal
	}
	if problems := roadmap.Check(after); len(problems) > 0 {
		return Result{}, &Refused{Problems: problems}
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
