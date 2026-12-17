// Package drift finds where the roadmap and the agents disagree: a task is running where no session is
// active, or a session is active where no task is running.
package drift

import (
	"fmt"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// Kind says how a worktree is checked.
type Kind int

const (
	Pool    Kind = iota // the base, or a worktree without its own roadmap: shares the base's running tasks
	Own                 // its own roadmap is merged into the view: checked against the tasks it set running
	Ignored             // has its own roadmap, but it is excluded or left out: not checked
)

type Worktree struct {
	Label    string
	Base     bool
	Kind     Kind
	Sessions int // active Claude Code sessions in it
}

// Notices returns the drift notices for tasks (file order) and worktrees (base first), nil when none; without
// worktrees (outside git) nothing is checked. A running task belongs to every branch that set it running (or,
// failing that, added it), else to the base; the base's tasks are covered by a session anywhere in the pool.
func Notices(tasks []roadmap.TaskView, worktrees []Worktree) []string {
	if len(worktrees) == 0 {
		return nil
	}
	var baseTasks []string
	branchTasks := map[string][]string{}
	for _, t := range tasks {
		if t.State != roadmap.StateRunning {
			continue
		}
		owners := runningIn(t.Origins)
		for _, b := range owners {
			branchTasks[b] = append(branchTasks[b], t.ID)
		}
		if len(owners) == 0 {
			baseTasks = append(baseTasks, t.ID)
		}
	}
	base, poolSessions := "", 0
	for _, w := range worktrees {
		if w.Base {
			base = w.Label
		}
		if w.Kind == Pool {
			poolSessions += w.Sessions
		}
	}

	var notices []string
	if len(baseTasks) > 0 && poolSessions == 0 {
		notices = append(notices, runningText(baseTasks, base)+", but no Claude Code session is active there or in a worktree without its own roadmap")
	}
	for _, w := range worktrees {
		switch {
		case w.Kind == Own && w.Sessions == 0 && len(branchTasks[w.Label]) > 0:
			notices = append(notices, runningText(branchTasks[w.Label], w.Label)+", but no Claude Code session is active there")
		case w.Kind == Own && w.Sessions > 0 && len(branchTasks[w.Label]) == 0,
			w.Kind == Pool && w.Sessions > 0 && len(baseTasks) == 0 && w.Base:
			notices = append(notices, sessionsText(w)+", but no task is running there")
		case w.Kind == Pool && w.Sessions > 0 && len(baseTasks) == 0:
			notices = append(notices, sessionsText(w)+", but no task is running in "+base)
		}
	}
	return notices
}

// runningIn returns the branches a running task runs in: those that set its status, else the branch that added
// it (Merge marks a new task New, without a status); none when it runs in the base.
func runningIn(origins []roadmap.Origin) []string {
	var set, added []string
	for _, o := range origins {
		switch {
		case o.Status == roadmap.Running:
			set = append(set, o.Branch)
		case o.New:
			added = append(added, o.Branch)
		}
	}
	if len(set) > 0 {
		return set
	}
	return added
}

// runningText words "a is running in label" or "a, b are running in label".
func runningText(ids []string, label string) string {
	verb := "is"
	if len(ids) > 1 {
		verb = "are"
	}
	return strings.Join(ids, ", ") + " " + verb + " running in " + label
}

// sessionsText words "A Claude Code session works in label" or "2 Claude Code sessions work in label".
func sessionsText(w Worktree) string {
	if w.Sessions == 1 {
		return "A Claude Code session works in " + w.Label
	}
	return fmt.Sprintf("%d Claude Code sessions work in %s", w.Sessions, w.Label)
}
