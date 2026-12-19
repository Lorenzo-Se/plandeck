package server

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/source"
)

// issue returns an open issue, or a closed one an hour ago when closed is set.
func issue(number int, title string, closed bool, labels ...string) issuehost.Issue {
	i := issuehost.Issue{Number: number, Title: title, State: issuehost.Open, Labels: labels,
		URL: "https://github.com/o/r/issues/" + strconv.Itoa(number)}
	if closed {
		i.State, i.ClosedAt = issuehost.Closed, time.Now().Add(-time.Hour)
	}
	return i
}

// serveIssues serves the issue source on a fake host holding issues for the git repository whose base
// worktree holds path, and returns a function that waits for the next event.
func serveIssues(t *testing.T, path string, issues ...issuehost.Issue) func() roadmap.Model {
	t.Helper()
	src := source.NewIssues(issuehost.NewFake(issues...), "github.com/o/r", filepath.Dir(path), time.Now)
	return stream(t, Open(src), "")
}

// worktreeDir returns the folder of the worktree whose roadmap path add returned.
func worktreeDir(path string) string { return filepath.Dir(filepath.Dir(path)) }

func worktreeInfo(m roadmap.Model, label string) roadmap.WorktreeInfo {
	for _, w := range m.Worktrees {
		if w.Label == label {
			return w
		}
	}
	return roadmap.WorktreeInfo{}
}

func TestIssueSourceBoardAndTaskWorktree(t *testing.T) {
	path, add, _ := gitRepo(t)
	wt := worktreeDir(add("42-login"))
	if err := os.WriteFile(filepath.Join(wt, "login.go"), []byte("package login\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	active(t, wt)
	next := serveIssues(t, path,
		issue(41, "Accounts", true, "group:Auth"),
		issue(42, "Login", false, "group:Auth", "needs:#41", "running"),
		issue(43, "Readme", false),
	)
	m := await(t, next, func(m roadmap.Model) bool { return len(task(m, "#42").Sessions) > 0 })

	var groups []string
	for _, g := range m.Groups {
		groups = append(groups, g.Name)
	}
	if !reflect.DeepEqual(groups, []string{"Auth", "Ungrouped"}) || len(m.Edges) != 1 || len(m.Problems) != 0 {
		t.Fatalf("groups %q, edges %+v, problems %q", groups, m.Edges, m.Problems)
	}
	if s := task(m, "#42").Sessions; len(s) != 1 || s[0].Worktree != "42-login" {
		t.Fatalf("sessions at #42 %+v", s)
	}
	w := worktreeInfo(m, "42-login")
	if w.Task != "#42" || w.Roadmap || w.Included || !reflect.DeepEqual(changed(w.Files), []string{"untracked login.go"}) {
		t.Fatalf("worktree 42-login %+v", w)
	}
	if b := worktreeInfo(m, "main"); !b.Base || b.Task != "" || b.Roadmap {
		t.Fatalf("base %+v", b)
	}
	if len(m.Notices) != 0 {
		t.Fatalf("notices %q", m.Notices)
	}
}

func TestIssueSourceDrift(t *testing.T) {
	path, add, _ := gitRepo(t)
	add("42-login") // #42 runs here, but no session does
	idle := worktreeDir(add("43-docs"))
	active(t, idle) // a session where no task runs
	add("tidy")     // shares the base's tasks
	next := serveIssues(t, path,
		issue(42, "Login", false, "running"),
		issue(43, "Docs", false),
		issue(44, "Release", false, "running"),
	)
	want := []string{
		"#44 is running in main, but no Claude Code session is active there or in a worktree without a task of its own",
		"#42 is running in 42-login, but no Claude Code session is active there",
		"A Claude Code session works in 43-docs, but no task is running there",
	}
	m := await(t, next, func(m roadmap.Model) bool { return len(m.Notices) > 0 })
	if !reflect.DeepEqual(m.Notices, want) {
		t.Fatalf("notices %q, want %q", m.Notices, want)
	}
	if s := task(m, "#44").Sessions; len(s) != 0 {
		t.Fatalf("sessions at #44 %+v", s)
	}
}
