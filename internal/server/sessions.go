package server

import (
	"slices"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// link gives every task whose merged state is running the sessions of the worktrees it runs in: the base when
// it is running in the base roadmap; an included branch when its origin for the task has status running, or
// the task is new there and running in that branch's roadmap. A branch that only inherited running from its
// fork point does not count, so sessions on unrelated work stay off the task. Sessions end newest activity
// first.
func link(tasks []roadmap.TaskView, base roadmap.Roadmap, baseLabel string, branches []roadmap.Branch, sessions map[string][]roadmap.Session) {
	baseStatus := statuses(base)
	treeStatus := map[string]map[string]roadmap.Status{}
	for _, b := range branches {
		treeStatus[b.Label] = statuses(b.Tree)
	}
	for i := range tasks {
		t := &tasks[i]
		if t.State != roadmap.StateRunning {
			continue
		}
		var found []roadmap.Session
		if baseStatus[t.ID] == roadmap.Running {
			found = append(found, sessions[baseLabel]...)
		}
		for _, o := range t.Origins {
			tree, included := treeStatus[o.Branch]
			if included && (o.Status == roadmap.Running || o.New && tree[t.ID] == roadmap.Running) {
				found = append(found, sessions[o.Branch]...)
			}
		}
		slices.SortStableFunc(found, func(a, b roadmap.Session) int { return b.LastActivity.Compare(a.LastActivity) })
		t.Sessions = append(t.Sessions, found...)
	}
}

// statuses returns the status of every task of r by id.
func statuses(r roadmap.Roadmap) map[string]roadmap.Status {
	m := map[string]roadmap.Status{}
	for _, g := range r.Groups {
		for _, t := range g.Tasks {
			m[t.ID] = t.Status
		}
	}
	return m
}
