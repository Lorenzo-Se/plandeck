package server

import (
	"slices"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// link gives every running task the sessions of the worktrees it runs in (runsIn, from the source), newest
// activity first.
func link(tasks []roadmap.TaskView, runsIn map[string][]string, sessions map[string][]roadmap.Session) {
	for i := range tasks {
		t := &tasks[i]
		if t.State != roadmap.StateRunning {
			continue
		}
		var found []roadmap.Session
		for _, label := range runsIn[t.ID] {
			found = append(found, sessions[label]...)
		}
		slices.SortStableFunc(found, func(a, b roadmap.Session) int { return b.LastActivity.Compare(a.LastActivity) })
		t.Sessions = append(t.Sessions, found...)
	}
}
