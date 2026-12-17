package drift

import (
	"reflect"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// running returns a running task that each of branches set to running; without branches it runs in the base.
func running(id string, branches ...string) roadmap.TaskView {
	t := roadmap.TaskView{ID: id, Status: roadmap.Running, State: roadmap.StateRunning, Origins: []roadmap.Origin{}}
	for _, b := range branches {
		t.Origins = append(t.Origins, roadmap.Origin{Branch: b, Status: roadmap.Running, Fields: []string{}})
	}
	return t
}

func open(id string) roadmap.TaskView {
	return roadmap.TaskView{ID: id, Status: roadmap.Open, State: roadmap.StateReady, Origins: []roadmap.Origin{}}
}

func TestNotices(t *testing.T) {
	main := func(n int) Worktree { return Worktree{Label: "main", Base: true, Kind: Pool, Sessions: n} }
	const poolTail = ", but no Claude Code session is active there or in a worktree without its own roadmap"
	cases := []struct {
		name  string
		tasks []roadmap.TaskView
		wts   []Worktree
		want  []string
	}{
		{"no worktrees (outside git)", []roadmap.TaskView{running("a")}, nil, nil},
		{"nothing", []roadmap.TaskView{open("a")}, []Worktree{main(0)}, nil},
		{"base task without session", []roadmap.TaskView{running("D.1")}, []Worktree{main(0)}, []string{"D.1 is running in main" + poolTail}},
		{"base task, session in pool worktree", []roadmap.TaskView{running("D.1")}, []Worktree{main(0), {Label: "tidy", Kind: Pool, Sessions: 1}}, nil},
		{"base tasks plural", []roadmap.TaskView{running("A.2"), running("C.1")}, []Worktree{main(0)}, []string{"A.2, C.1 are running in main" + poolTail}},
		{"pool sessions, no base task", nil, []Worktree{main(0), {Label: "tidy", Kind: Pool, Sessions: 2}}, []string{"2 Claude Code sessions work in tidy, but no task is running in main"}},
		{"base session, no base task", nil, []Worktree{main(1)}, []string{"A Claude Code session works in main, but no task is running there"}},
		{"branch task without session", []roadmap.TaskView{running("a", "feature")}, []Worktree{main(0), {Label: "feature", Kind: Own}}, []string{"a is running in feature, but no Claude Code session is active there"}},
		{"branch task with session", []roadmap.TaskView{running("a", "feature")}, []Worktree{main(0), {Label: "feature", Kind: Own, Sessions: 1}}, nil},
		{"two branches, one without session", []roadmap.TaskView{running("a", "x", "y")}, []Worktree{{Label: "x", Kind: Own, Sessions: 1}, {Label: "y", Kind: Own}}, []string{"a is running in y, but no Claude Code session is active there"}},
		{"branch session without task", []roadmap.TaskView{open("a")}, []Worktree{{Label: "feature", Kind: Own, Sessions: 1}}, []string{"A Claude Code session works in feature, but no task is running there"}},
		{"ignored worktree", []roadmap.TaskView{running("a", "feature")}, []Worktree{{Label: "feature", Kind: Ignored, Sessions: 3}, main(0)}, nil},
		{"base and branch", []roadmap.TaskView{running("b"), running("a", "feature")}, []Worktree{main(1), {Label: "feature", Kind: Own}}, []string{"a is running in feature, but no Claude Code session is active there"}},
	}
	for _, c := range cases {
		if got := Notices(c.tasks, c.wts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A task that a branch adds as running belongs to that branch: Merge marks it New, without a status.
func TestNoticesTaskNewInBranch(t *testing.T) {
	parse := func(src string) roadmap.Roadmap {
		r, problems := roadmap.Parse([]byte(src), "roadmap.toml")
		if len(problems) > 0 {
			t.Fatal(problems)
		}
		return r
	}
	const base = "[[group]]\nname = \"G\"\n\n[[group.task]]\nid = \"a\"\ntitle = \"A\"\nstatus = \"open\"\n"
	tree := base + "\n[[group.task]]\nid = \"b\"\ntitle = \"B\"\nstatus = \"running\"\n"
	m := roadmap.Merge("main", parse(base), []roadmap.Branch{{Label: "feature", Fork: parse(base), Tree: parse(tree)}}).Model()
	wts := []Worktree{{Label: "main", Base: true, Kind: Pool}, {Label: "feature", Kind: Own, Sessions: 1}}
	if got := Notices(m.Tasks, wts); got != nil {
		t.Fatalf("with a session in feature: %q", got)
	}
	wts[1].Sessions = 0
	if got, want := Notices(m.Tasks, wts), []string{"b is running in feature, but no Claude Code session is active there"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
