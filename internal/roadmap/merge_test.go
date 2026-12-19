package roadmap

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// grp is a group named name holding tasks.
func grp(name string, tasks ...Task) Group { return Group{Name: name, Tasks: tasks} }

func rm(groups ...Group) Roadmap { return Roadmap{Groups: groups} }

// find returns the task id in r and the name of its group.
func find(t *testing.T, r Roadmap, id string) (Task, string) {
	t.Helper()
	for _, g := range r.Groups {
		for _, task := range g.Tasks {
			if task.ID == id {
				return task, g.Name
			}
		}
	}
	t.Fatalf("no task %q in %+v", id, r)
	return Task{}, ""
}

func has(r Roadmap, id string) bool {
	for _, g := range r.Groups {
		for _, task := range g.Tasks {
			if task.ID == id {
				return true
			}
		}
	}
	return false
}

// layoutOf returns group names with their task ids, in order: "A: a b".
func layoutOf(r Roadmap) []string {
	out := []string{}
	for _, g := range r.Groups {
		s := g.Name + ":"
		for _, t := range g.Tasks {
			s += " " + t.ID
		}
		out = append(out, s)
	}
	return out
}

func titled(t Task, title string) Task { t.Title = title; return t }
func noted(t Task, note string) Task   { t.Note = note; return t }

func TestMergeStatusFurthestWins(t *testing.T) {
	base := one(task("a", Open, nil, nil))
	m := Merge("main", base, []Branch{
		{Label: "b1", Fork: base, Tree: one(task("a", Running, nil, nil))},
		{Label: "b2", Fork: base, Tree: one(task("a", Done, nil, nil))},
	})
	if a, _ := find(t, m.Roadmap, "a"); a.Status != Done {
		t.Fatalf("a: %s", a.Status)
	}
	want := []Origin{{Branch: "b1", Status: Running, Fields: []string{}}, {Branch: "b2", Status: Done, Fields: []string{}}}
	if !reflect.DeepEqual(m.Origins["a"], want) {
		t.Fatalf("origins %+v", m.Origins["a"])
	}
	if base.Groups[0].Tasks[0].Status != Open {
		t.Fatal("Merge changed base")
	}
}

func TestMergeUnchangedStatusDoesNotRevert(t *testing.T) {
	fork := one(task("a", Open, nil, nil))
	m := Merge("main", one(task("a", Done, nil, nil)), []Branch{{Label: "b1", Fork: fork, Tree: fork}})
	if a, _ := find(t, m.Roadmap, "a"); a.Status != Done {
		t.Fatalf("a: %s", a.Status)
	}
	if len(m.Origins["a"]) != 0 {
		t.Fatalf("origins %+v", m.Origins["a"])
	}
}

func TestMergeNewTask(t *testing.T) {
	base := rm(grp("A", task("a", Open, nil, nil), task("c", Open, nil, nil)))
	tree := rm(
		grp("A", task("a", Open, nil, nil), task("b", Open, []string{"a"}, nil), task("c", Open, nil, nil)),
		grp("N", task("n", Open, nil, nil)),
	)
	m := Merge("main", base, []Branch{{Label: "b1", Fork: base, Tree: tree}})
	if got := layoutOf(m.Roadmap); !slices.Equal(got, []string{"A: a b c", "N: n"}) {
		t.Fatalf("layout %q", got)
	}
	if b, _ := find(t, m.Roadmap, "b"); !slices.Equal(b.Needs, []string{"a"}) {
		t.Fatalf("b needs %q", b.Needs)
	}
	for _, id := range []string{"b", "n"} {
		if o := m.Origins[id]; len(o) != 1 || !o[0].New || o[0].Branch != "b1" {
			t.Fatalf("%s origins %+v", id, o)
		}
	}
}

func TestMergeBaseDeletionWins(t *testing.T) {
	base := rm(grp("A", task("a", Open, nil, nil)))
	fork := rm(grp("A", task("a", Open, nil, nil), task("z", Open, nil, nil)))
	tree := rm(grp("A", task("a", Open, nil, nil), task("z", Done, nil, nil), task("b", Open, []string{"z"}, nil)))
	m := Merge("main", base, []Branch{{Label: "b1", Fork: fork, Tree: tree}})
	if got := layoutOf(m.Roadmap); !slices.Equal(got, []string{"A: a b"}) {
		t.Fatalf("layout %q", got)
	}
	if b, _ := find(t, m.Roadmap, "b"); len(b.Needs) != 0 {
		t.Fatalf("b needs %q", b.Needs)
	}
	if problems := Check(m.Roadmap); len(problems) != 0 {
		t.Fatalf("check: %q", problems)
	}
}

func TestMergeRemovedTask(t *testing.T) {
	base := rm(grp("A", task("a", Open, nil, nil), task("b", Open, []string{"a"}, nil), task("c", Open, nil, []string{"b"})))
	tree := rm(grp("A", task("a", Open, nil, nil), task("c", Open, nil, []string{"b"})))
	m := Merge("main", base, []Branch{{Label: "b1", Fork: base, Tree: tree}})
	if got := layoutOf(m.Roadmap); !slices.Equal(got, []string{"A: a c"}) {
		t.Fatalf("layout %q", got)
	}
	if c, _ := find(t, m.Roadmap, "c"); len(c.After) != 0 {
		t.Fatalf("c after %q", c.After)
	}
}

func TestMergeFieldsAndDeps(t *testing.T) {
	a, b, c := task("a", Open, nil, nil), task("b", Open, nil, nil), task("c", Open, nil, nil)
	fork := rm(grp("A", a, b, noted(c, "F")))
	base := rm(grp("A", a, b, noted(c, "B")))
	m := Merge("main", base, []Branch{
		{Label: "b1", Fork: fork, Tree: rm(grp("A", titled(a, "New a"), b, noted(task("c", Open, []string{"a"}, nil), "F")))},
		{Label: "b2", Fork: fork, Tree: rm(grp("A", a, b, noted(task("c", Open, nil, []string{"b"}), "F")))},
	})
	gotC, _ := find(t, m.Roadmap, "c")
	if gotC.Note != "B" || !slices.Equal(gotC.Needs, []string{"a"}) || !slices.Equal(gotC.After, []string{"b"}) {
		t.Fatalf("c %+v", gotC)
	}
	if gotA, _ := find(t, m.Roadmap, "a"); gotA.Title != "New a" {
		t.Fatalf("a title %q", gotA.Title)
	}
	if want := []Origin{{Branch: "b1", Fields: []string{"title"}}}; !reflect.DeepEqual(m.Origins["a"], want) {
		t.Fatalf("a origins %+v", m.Origins["a"])
	}
	want := []Origin{{Branch: "b1", Fields: []string{"needs"}}, {Branch: "b2", Fields: []string{"after"}}}
	if !reflect.DeepEqual(m.Origins["c"], want) {
		t.Fatalf("c origins %+v", m.Origins["c"])
	}
}

// A branch that closes a task with a comment brings the comment along with the status.
func TestMergeDoneComment(t *testing.T) {
	base := one(task("a", Running, nil, nil))
	done := task("a", Done, nil, nil)
	done.Comment = "works"
	m := Merge("main", base, []Branch{{Label: "b1", Fork: base, Tree: one(done)}})
	if a, _ := find(t, m.Roadmap, "a"); a.Status != Done || a.Comment != "works" {
		t.Fatalf("a %+v", a)
	}
	if want := []Origin{{Branch: "b1", Status: Done, Fields: []string{"comment"}}}; !reflect.DeepEqual(m.Origins["a"], want) {
		t.Fatalf("a origins %+v", m.Origins["a"])
	}
}

func TestMergeMovedTask(t *testing.T) {
	base := rm(grp("A", task("a", Open, nil, nil)), grp("B", task("x", Open, nil, nil)))
	tree := rm(grp("A"), grp("B", task("x", Open, nil, nil), task("a", Open, nil, nil)))
	m := Merge("main", base, []Branch{{Label: "b1", Fork: base, Tree: tree}})
	if got := layoutOf(m.Roadmap); !slices.Equal(got, []string{"B: x a"}) {
		t.Fatalf("layout %q", got)
	}
	if want := []Origin{{Branch: "b1", Fields: []string{"group"}}}; !reflect.DeepEqual(m.Origins["a"], want) {
		t.Fatalf("a origins %+v", m.Origins["a"])
	}
}

func TestMergeGroupPlan(t *testing.T) {
	base := one(task("a", Open, nil, nil))
	tree := one(task("a", Open, nil, nil))
	tree.Groups[0].Plan = "docs/plans/a.md"
	m := Merge("main", base, []Branch{{Label: "b1", Fork: base, Tree: tree}})
	if m.Roadmap.Groups[0].Plan != "docs/plans/a.md" {
		t.Fatalf("plan %q", m.Roadmap.Groups[0].Plan)
	}
	if has(base, "x") || base.Groups[0].Plan != "" {
		t.Fatal("Merge changed base")
	}
}

func notices(t *testing.T, m Merged, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !slices.Equal(m.Notices, want) {
		t.Fatalf("notices %q, want %q", m.Notices, want)
	}
}

func TestMergeConflictBetweenBranches(t *testing.T) {
	base := one(task("a", Open, nil, nil))
	m := Merge("main", base, []Branch{
		{Label: "b1", Fork: base, Tree: one(titled(task("a", Open, nil, nil), "X"))},
		{Label: "b2", Fork: base, Tree: one(titled(task("a", Open, nil, nil), "Y"))},
	})
	if a, _ := find(t, m.Roadmap, "a"); a.Title != "Title a" {
		t.Fatalf("title %q", a.Title)
	}
	notices(t, m, "a: b1 and b2 change title differently")
	for _, o := range m.Origins["a"] {
		if slices.Contains(o.Fields, "title") {
			t.Fatalf("origins %+v", m.Origins["a"])
		}
	}
}

func TestMergeConflictWithBase(t *testing.T) {
	a := task("a", Open, nil, nil)
	m := Merge("main", one(titled(a, "B")), []Branch{{Label: "b1", Fork: one(titled(a, "F")), Tree: one(titled(a, "T"))}})
	if got, _ := find(t, m.Roadmap, "a"); got.Title != "B" {
		t.Fatalf("title %q", got.Title)
	}
	notices(t, m, "a: b1 and main change title differently")
}

func TestMergeNewIDTheBaseHas(t *testing.T) {
	a := task("a", Open, nil, nil)
	base := one(titled(a, "B"))
	m := Merge("main", base, []Branch{{Label: "b1", Fork: one(), Tree: one(titled(a, "T"))}})
	if got, _ := find(t, m.Roadmap, "a"); got.Title != "B" {
		t.Fatalf("title %q", got.Title)
	}
	notices(t, m, "a: b1 and main change title differently")

	m = Merge("main", base, []Branch{{Label: "b1", Fork: one(), Tree: base}})
	notices(t, m)
	if len(m.Origins["a"]) != 0 {
		t.Fatalf("origins %+v", m.Origins["a"])
	}
}

func TestMergeRemovalConflicts(t *testing.T) {
	fork := one(task("a", Open, nil, nil), task("b", Open, nil, nil))
	removed := one(task("b", Open, nil, nil))
	m := Merge("main", one(task("a", Running, nil, nil), task("b", Open, nil, nil)), []Branch{{Label: "b1", Fork: fork, Tree: removed}})
	if a, _ := find(t, m.Roadmap, "a"); a.Status != Running {
		t.Fatalf("a %s", a.Status)
	}
	notices(t, m, "a: b1 removes it, main changes it")

	m = Merge("main", fork, []Branch{
		{Label: "b1", Fork: fork, Tree: removed},
		{Label: "b2", Fork: fork, Tree: one(task("a", Running, nil, nil), task("b", Open, nil, nil))},
	})
	if a, _ := find(t, m.Roadmap, "a"); a.Status != Running {
		t.Fatalf("a %s", a.Status)
	}
	notices(t, m, "a: b1 removes it, b2 changes it")
}

func TestMergeLeavesOutBranchThatBreaksCheck(t *testing.T) {
	base := one(task("a", Open, nil, nil), task("b", Open, nil, nil))
	m := Merge("main", base, []Branch{
		{Label: "b1", Fork: base, Tree: one(task("a", Open, nil, nil), task("b", Open, nil, []string{"a"}))},
		{Label: "b2", Fork: base, Tree: one(task("a", Open, nil, []string{"b"}), task("b", Open, nil, nil))},
	})
	a, _ := find(t, m.Roadmap, "a")
	b, _ := find(t, m.Roadmap, "b")
	if len(a.After) != 0 || !slices.Equal(b.After, []string{"a"}) {
		t.Fatalf("a after %q, b after %q", a.After, b.After)
	}
	if len(m.Notices) != 1 || !strings.HasPrefix(m.Notices[0], "b2 left out: cycle: ") {
		t.Fatalf("notices %q", m.Notices)
	}
	if len(m.Origins["a"]) != 0 {
		t.Fatalf("a origins %+v", m.Origins["a"])
	}
}

func TestMergeSameNewIDInTwoBranches(t *testing.T) {
	base := one(task("a", Open, nil, nil))
	n := task("n", Open, []string{"a"}, nil)
	m := Merge("main", base, []Branch{
		{Label: "b1", Fork: base, Tree: one(task("a", Open, nil, nil), titled(n, "X"))},
		{Label: "b2", Fork: base, Tree: one(task("a", Open, nil, nil), titled(task("n", Open, nil, nil), "Y"))},
	})
	if got, _ := find(t, m.Roadmap, "n"); got.Title != "X" || !slices.Equal(got.Needs, []string{"a"}) {
		t.Fatalf("n %+v", got)
	}
	notices(t, m, "n: b1 and b2 change title differently", "n: b1 and b2 change needs differently")
}

// Merge must leave its inputs alone: the server merges the same stored worktree roadmaps for every selection.
func TestMergeDoesNotChangeInputs(t *testing.T) {
	base := one(task("a", Open, nil, nil), task("y", Open, nil, nil))
	b0 := Branch{Label: "b0", Fork: base, Tree: one(task("a", Open, nil, nil))}
	b1 := Branch{Label: "b1", Fork: base, Tree: one(task("a", Open, nil, nil), task("y", Open, nil, nil), task("b", Open, []string{"y", "a"}, nil))}
	before := []Roadmap{clone(base), clone(b0.Fork), clone(b0.Tree), clone(b1.Fork), clone(b1.Tree)}
	Merge("main", base, []Branch{b0, b1})
	if after := []Roadmap{base, b0.Fork, b0.Tree, b1.Fork, b1.Tree}; !reflect.DeepEqual(before, after) {
		t.Fatalf("inputs changed:\n%+v\n%+v", before, after)
	}
	m := Merge("main", base, []Branch{b1})
	if b, _ := find(t, m.Roadmap, "b"); !slices.Equal(b.Needs, []string{"y", "a"}) {
		t.Fatalf("b needs %q after an earlier merge with b0", b.Needs)
	}
}

// A branch that gives a task a Parent changes it like its title; two branches that disagree conflict and the
// base value stays.
func TestMergeParent(t *testing.T) {
	a, b, c := task("a", Open, nil, nil), task("b", Open, nil, nil), task("c", Open, nil, nil)
	base := one(a, b, c)
	m := Merge("main", base, []Branch{
		{Label: "b1", Fork: base, Tree: one(a, b, withParent(c, "a"))},
		{Label: "b2", Fork: base, Tree: one(a, withParent(b, "a"), c)},
		{Label: "b3", Fork: base, Tree: one(a, b, withParent(c, "b"))},
	})
	if got, _ := find(t, m.Roadmap, "b"); got.Parent != "a" {
		t.Fatalf("b part_of %q", got.Parent)
	}
	if want := []Origin{{Branch: "b2", Fields: []string{"part_of"}}}; !reflect.DeepEqual(m.Origins["b"], want) {
		t.Fatalf("b origins %+v", m.Origins["b"])
	}
	if got, _ := find(t, m.Roadmap, "c"); got.Parent != "" || len(m.Origins["c"]) != 0 {
		t.Fatalf("c part_of %q, origins %+v", got.Parent, m.Origins["c"])
	}
	notices(t, m, "c: b1 and b3 change part_of differently")
}

// A Parent the base deleted since the fork point is dropped, like a dependency on it.
func TestMergeParentDeletedInBase(t *testing.T) {
	a, b := task("a", Open, nil, nil), task("b", Open, nil, nil)
	fork := one(a, b)
	m := Merge("main", one(b), []Branch{{Label: "b1", Fork: fork, Tree: one(a, withParent(b, "a"))}})
	if got, _ := find(t, m.Roadmap, "b"); got.Parent != "" || len(m.Notices) != 0 {
		t.Fatalf("b part_of %q, notices %q", got.Parent, m.Notices)
	}
}
