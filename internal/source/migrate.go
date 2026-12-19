package source

import (
	"errors"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
	"github.com/Lorenzo-Se/plandeck/internal/labels"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// Migration is the move of a TOML roadmap to the issues of a repository: one issue per task, created in
// Order. There is no way back (ADR-0001).
type Migration struct {
	// Order is the tasks in the order their issues are created: the file's order, except that a Parent
	// comes before its children, as an issue is created with its Parent in one call.
	Order []MigratedTask
	// Unstorable says, one complete line each, which Parents the host cannot store; nothing is created
	// while there is one.
	Unstorable []string
}

// MigratedTask is a task of the TOML roadmap and the group it is in.
type MigratedTask struct {
	roadmap.Task
	Group string
}

// PlanMigration plans the move of r, a roadmap that passed Check, to the issues of s, checking its Parents
// against the host's parent rules (ADR-0006). It changes nothing.
func (s *Issues) PlanMigration(r roadmap.Roadmap) (Migration, error) {
	rules, err := s.host.ParentRules()
	if err != nil {
		return Migration{}, err
	}
	var m Migration
	byID := map[string]MigratedTask{}
	var file []string
	for _, g := range r.Groups {
		for _, t := range g.Tasks {
			byID[t.ID] = MigratedTask{t, g.Name}
			file = append(file, t.ID)
		}
	}
	placed := map[string]bool{}
	var place func(id string)
	place = func(id string) {
		if placed[id] {
			return
		}
		placed[id] = true
		t := byID[id]
		if t.Parent != "" {
			place(t.Parent)
		}
		m.Order = append(m.Order, t)
	}
	for _, id := range file {
		place(id)
	}
	m.Unstorable = unstorable(rules, file, byID)
	return m, nil
}

// unstorable returns the Parents of the tasks (ids in file order) that rules do not allow, one line each: a
// Parent with too many children, then the tasks too deep below the top of their tree.
func unstorable(rules issuehost.ParentRules, ids []string, byID map[string]MigratedTask) []string {
	t := newParentTree()
	for _, id := range ids {
		if p := byID[id].Parent; p != "" {
			t.parent[id] = p
			t.children[p]++
		}
	}
	return t.beyond(rules, ids)
}

// Migrate creates the issues of m in its order, each with its labels and its Parent; Dependencies on an issue
// created later are added once it has its number, and done tasks are closed last, after a task's comment (of
// done --comment) is posted on its issue. created is told each
// task's new number as soon as its issue exists, so that a failure part of the way leaves a record of what
// was created. It refuses, creating nothing, while m has a Parent the host cannot store.
func (s *Issues) Migrate(m Migration, created func(id string, n int)) error {
	if len(m.Unstorable) > 0 {
		return errors.New("the host cannot store every parent")
	}
	numbers := map[string]int{}
	type dep struct {
		kind labels.Kind
		id   string
	}
	later := map[int][]dep{} // issue number -> Dependencies added once all issues exist
	for _, t := range m.Order {
		d := issuehost.Draft{Title: t.Title, Body: t.Note, Parent: numbers[t.Parent]}
		if t.Group != "" {
			d.Labels = append(d.Labels, labels.Group(t.Group))
		}
		if t.Status == roadmap.Running {
			d.Labels = append(d.Labels, labels.Running)
		}
		var missing []dep
		for _, kd := range []struct {
			kind labels.Kind
			ids  []string
		}{{labels.Needs, t.Needs}, {labels.After, t.After}} {
			for _, id := range kd.ids {
				if n, ok := numbers[id]; ok {
					d.Labels = append(d.Labels, labels.Dependencies(kd.kind, []string{taskID(n)})...)
				} else {
					missing = append(missing, dep{kd.kind, id})
				}
			}
		}
		n, err := s.host.Create(d)
		if err != nil {
			return err
		}
		numbers[t.ID] = n
		created(t.ID, n)
		later[n] = missing
	}
	for _, t := range m.Order {
		n := numbers[t.ID]
		if len(later[n]) == 0 {
			continue
		}
		var deps []string
		for _, d := range later[n] {
			deps = append(deps, labels.Dependencies(d.kind, []string{taskID(numbers[d.id])})...)
		}
		if err := s.host.AddLabels(n, deps); err != nil {
			return err
		}
	}
	for _, t := range m.Order {
		// The comment comes first, as in done: GitHub drops the comment of a close on a closed issue.
		if t.Comment != "" {
			if err := s.host.Comment(numbers[t.ID], t.Comment); err != nil {
				return err
			}
		}
		if t.Status == roadmap.Done {
			if err := s.host.Close(numbers[t.ID], issuehost.Closed); err != nil {
				return err
			}
		}
	}
	return nil
}
