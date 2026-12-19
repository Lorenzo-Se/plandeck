package source

import (
	"errors"
	"fmt"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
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
	w, ok := s.host.(issuehost.Writer)
	if !ok {
		return Migration{}, errors.New("plandeck cannot change the issues of this host yet")
	}
	rules, err := w.ParentRules()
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
		if t.PartOf != "" {
			place(t.PartOf)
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
// Parent with too many children, then the tasks too deep below the top of their tree (level 0).
func unstorable(rules issuehost.ParentRules, ids []string, byID map[string]MigratedTask) []string {
	var lines []string
	children := map[string]int{}
	for _, id := range ids {
		if p := byID[id].PartOf; p != "" {
			children[p]++
		}
	}
	if rules.Children > 0 {
		for _, id := range ids {
			if children[id] > rules.Children {
				lines = append(lines, fmt.Sprintf("%s allows %d children per Parent: %s has %d", rules.Host, rules.Children, id, children[id]))
			}
		}
	}
	if rules.Levels > 0 {
		for _, id := range ids {
			level := 0
			for p := byID[id].PartOf; p != ""; p = byID[p].PartOf {
				level++
			}
			switch {
			case level <= rules.Levels:
			case rules.Levels == 1:
				parent := byID[id].PartOf
				lines = append(lines, fmt.Sprintf("%s allows one level: %s is part of %s, which is part of %s", rules.Host, id, parent, byID[parent].PartOf))
			default:
				lines = append(lines, fmt.Sprintf("%s allows %d levels: %s would be at level %d", rules.Host, rules.Levels, id, level))
			}
		}
	}
	return lines
}

// Migrate creates the issues of m in its order, each with its labels and its Parent; Dependencies on an issue
// created later are added once it has its number, and done tasks are closed last. created is told each
// task's new number as soon as its issue exists, so that a failure part of the way leaves a record of what
// was created. It refuses, creating nothing, while m has a Parent the host cannot store.
func (s *Issues) Migrate(m Migration, created func(id string, n int)) error {
	if len(m.Unstorable) > 0 {
		return errors.New("the host cannot store every Parent")
	}
	w, ok := s.host.(issuehost.Writer)
	if !ok {
		return errors.New("plandeck cannot change the issues of this host yet")
	}
	numbers := map[string]int{}
	type dep struct{ kind, id string }
	later := map[int][]dep{} // issue number -> Dependencies added once all issues exist
	for _, t := range m.Order {
		d := issuehost.Draft{Title: t.Title, Body: t.Note, Parent: numbers[t.PartOf]}
		if t.Group != "" {
			d.Labels = append(d.Labels, groupLabel(t.Group))
		}
		if t.Status == roadmap.Running {
			d.Labels = append(d.Labels, running)
		}
		var missing []dep
		for _, kd := range []struct {
			kind string
			ids  []string
		}{{"needs", t.Needs}, {"after", t.After}} {
			for _, id := range kd.ids {
				if n, ok := numbers[id]; ok {
					d.Labels = append(d.Labels, kd.kind+":"+taskID(n))
				} else {
					missing = append(missing, dep{kd.kind, id})
				}
			}
		}
		n, err := w.Create(d)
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
		var labels []string
		for _, d := range later[n] {
			labels = append(labels, d.kind+":"+taskID(numbers[d.id]))
		}
		if err := w.AddLabels(n, labels); err != nil {
			return err
		}
	}
	for _, t := range m.Order {
		if t.Status == roadmap.Done {
			if err := w.Close(numbers[t.ID], issuehost.Closed); err != nil {
				return err
			}
		}
	}
	return nil
}
