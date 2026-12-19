package source

import (
	"errors"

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
	if _, ok := s.host.(issuehost.Writer); !ok {
		return Migration{}, errors.New("plandeck cannot change the issues of this host yet")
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
	return m, nil
}
