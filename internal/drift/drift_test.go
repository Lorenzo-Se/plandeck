package drift

import (
	"reflect"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

func running(id string) roadmap.TaskView {
	return roadmap.TaskView{ID: id, Status: roadmap.Running, State: roadmap.StateRunning, Origins: []roadmap.Origin{}}
}

func open(id string) roadmap.TaskView {
	return roadmap.TaskView{ID: id, Status: roadmap.Open, State: roadmap.StateReady, Origins: []roadmap.Origin{}}
}

func TestNotices(t *testing.T) {
	main := func(n int) Worktree { return Worktree{Label: "main", Base: true, Kind: Pool, Sessions: n} }
	const poolTail = ", but no Claude Code session is active there or in a worktree without a task of its own"
	cases := []struct {
		name   string
		tasks  []roadmap.TaskView
		runsIn map[string][]string
		wts    []Worktree
		want   []string
	}{
		{"no worktrees (outside git)", []roadmap.TaskView{running("a")}, nil, nil, nil},
		{"nothing", []roadmap.TaskView{open("a")}, nil, []Worktree{main(0)}, nil},
		{"base task without session", []roadmap.TaskView{running("D.1")}, nil, []Worktree{main(0)}, []string{"D.1 is running in main" + poolTail}},
		{"base task, session in pool worktree", []roadmap.TaskView{running("D.1")}, nil, []Worktree{main(0), {Label: "tidy", Kind: Pool, Sessions: 1}}, nil},
		{"base tasks plural", []roadmap.TaskView{running("A.2"), running("C.1")}, nil, []Worktree{main(0)}, []string{"A.2, C.1 are running in main" + poolTail}},
		{"pool sessions, no base task", nil, nil, []Worktree{main(0), {Label: "tidy", Kind: Pool, Sessions: 2}}, []string{"2 Claude Code sessions work in tidy, but no task is running in main"}},
		{"base session, no base task", nil, nil, []Worktree{main(1)}, []string{"A Claude Code session works in main, but no task is running there"}},
		{"branch task without session", []roadmap.TaskView{running("a")}, map[string][]string{"a": {"feature"}}, []Worktree{main(0), {Label: "feature", Kind: Own}}, []string{"a is running in feature, but no Claude Code session is active there"}},
		{"branch task with session", []roadmap.TaskView{running("a")}, map[string][]string{"a": {"feature"}}, []Worktree{main(0), {Label: "feature", Kind: Own, Sessions: 1}}, nil},
		{"two branches, one without session", []roadmap.TaskView{running("a")}, map[string][]string{"a": {"x", "y"}}, []Worktree{{Label: "x", Kind: Own, Sessions: 1}, {Label: "y", Kind: Own}}, []string{"a is running in y, but no Claude Code session is active there"}},
		{"branch session without task", []roadmap.TaskView{open("a")}, nil, []Worktree{{Label: "feature", Kind: Own, Sessions: 1}}, []string{"A Claude Code session works in feature, but no task is running there"}},
		{"ignored worktree", []roadmap.TaskView{running("a")}, map[string][]string{"a": {"feature"}}, []Worktree{{Label: "feature", Kind: Ignored, Sessions: 3}, main(0)}, nil},
		{"runs in the base", []roadmap.TaskView{running("a")}, map[string][]string{"a": {"main"}}, []Worktree{main(0)}, []string{"a is running in main" + poolTail}},
		{"base and branch", []roadmap.TaskView{running("b"), running("a")}, map[string][]string{"a": {"feature"}}, []Worktree{main(1), {Label: "feature", Kind: Own}}, []string{"a is running in feature, but no Claude Code session is active there"}},
	}
	for _, c := range cases {
		if got := Notices(c.tasks, c.runsIn, c.wts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
