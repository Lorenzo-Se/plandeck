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
	Pool    Kind = iota // the base, or a worktree without a task of its own (no roadmap of its own, no branch naming a task): shares the base's running tasks
	Own                 // works on tasks of its own (its roadmap is merged into the view, or its branch names a task): checked against those of them that run
	Ignored             // has its own roadmap, but it is excluded or left out: not checked
)

type Worktree struct {
	Label    string
	Base     bool
	Kind     Kind
	Sessions int // active Claude Code sessions in it
}

// Notices returns the drift notices for tasks (file order) and worktrees (base first), nil when none; without
// worktrees (outside git) nothing is checked. runsIn maps a running task's id to the worktrees it runs in, as
// the roadmap source tells. A running task belongs to every worktree it runs in other than the base, else to
// the base; the base's tasks are covered by a session anywhere in the pool.
func Notices(tasks []roadmap.TaskView, runsIn map[string][]string, worktrees []Worktree) []string {
	if len(worktrees) == 0 {
		return nil
	}
	base := ""
	for _, w := range worktrees {
		if w.Base {
			base = w.Label
		}
	}
	var baseTasks []string
	branchTasks := map[string][]string{}
	for _, t := range tasks {
		if t.State != roadmap.StateRunning {
			continue
		}
		owned := false
		for _, label := range runsIn[t.ID] {
			if label != base {
				branchTasks[label] = append(branchTasks[label], t.ID)
				owned = true
			}
		}
		if !owned {
			baseTasks = append(baseTasks, t.ID)
		}
	}
	poolSessions := 0
	for _, w := range worktrees {
		if w.Kind == Pool {
			poolSessions += w.Sessions
		}
	}

	var notices []string
	if len(baseTasks) > 0 && poolSessions == 0 {
		notices = append(notices, runningText(baseTasks, base)+", but no Claude Code session is active there or in a worktree without a task of its own")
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
