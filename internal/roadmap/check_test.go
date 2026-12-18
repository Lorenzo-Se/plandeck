package roadmap

import (
	"reflect"
	"strings"
	"testing"
)

func task(id string, status Status, needs, after []string) Task {
	return Task{ID: id, Title: "Title " + id, Status: status, Needs: needs, After: after}
}

func withParent(t Task, parent string) Task {
	t.PartOf = parent
	return t
}

func one(tasks ...Task) Roadmap {
	return Roadmap{Groups: []Group{{Name: "A", Tasks: tasks}}}
}

func TestCheck(t *testing.T) {
	cases := []struct {
		name string
		r    Roadmap
		want []string
	}{
		{"valid with empty group", Roadmap{Groups: []Group{
			{Name: "A", Tasks: []Task{task("1", Done, nil, nil), task("2", Open, []string{"1"}, nil)}},
			{Name: "B"},
		}}, nil},
		{"group without name", Roadmap{Groups: []Group{{Name: "A"}, {}}}, []string{"group 2: name missing"}},
		{"task without id", one(Task{Title: "x", Status: Open}), []string{`group "A", task 1: id missing`}},
		{"id with whitespace", one(task("a b", Open, nil, nil)), []string{"a b: id contains whitespace"}},
		{"title missing", one(Task{ID: "H.7", Status: Open}), []string{"H.7: title missing"}},
		{"invalid status", one(task("H.7", "doing", nil, nil)), []string{`H.7: invalid status "doing" (open, running, done)`}},
		{"duplicate id", one(task("H.7", Open, nil, nil), task("H.7", Open, nil, nil)), []string{"H.7: duplicate id"}},
		{"unknown needs", one(task("H.7", Open, []string{"T.8"}, nil)), []string{`H.7: needs unknown id "T.8"`}},
		{"unknown after", one(task("H.7", Open, nil, []string{"T.8"})), []string{`H.7: after unknown id "T.8"`}},
		{"needs twice", one(task("T.4", Open, nil, nil), task("H.7", Open, []string{"T.4", "T.4"}, nil)), []string{"H.7: lists T.4 twice"}},
		{"needs and after", one(task("T.4", Open, nil, nil), task("H.7", Open, []string{"T.4"}, []string{"T.4"})), []string{"H.7: lists T.4 twice"}},
		{"cycle over both kinds", one(task("A", Open, []string{"B"}, nil), task("B", Open, nil, []string{"A"})), []string{"cycle: A -> B -> A"}},
		{"self cycle", one(task("A", Open, []string{"A"}, nil)), []string{"cycle: A -> A"}},
		{"running with open needs", one(task("T.4", Open, nil, nil), task("H.7", Running, []string{"T.4"}, nil)), []string{"H.7: running but needs T.4, which is not done"}},
		{"unknown parent", one(withParent(task("H.7", Open, nil, nil), "T.8")), []string{`H.7: part_of unknown id "T.8"`}},
		{"parent self cycle", one(withParent(task("A", Open, nil, nil), "A")), []string{"parent cycle: A -> A"}},
		{"parent cycle", one(withParent(task("A", Open, nil, nil), "C"), withParent(task("B", Open, nil, nil), "A"), withParent(task("C", Open, nil, nil), "B")),
			[]string{"parent cycle: A -> C -> B -> A"}},
		{"parents of any depth", one(task("A", Open, nil, nil), withParent(task("B", Open, nil, nil), "A"), withParent(task("C", Open, nil, nil), "B"), withParent(task("D", Open, nil, nil), "C")), nil},
		{"done parent with open child", one(task("A", Done, nil, nil), withParent(task("B", Open, nil, nil), "A")), nil},
		{"parent and dependency on the same task", one(task("A", Open, nil, nil), withParent(task("B", Open, []string{"A"}, nil), "A")), nil},
		{"done with open after", one(task("H.6b", Open, nil, nil), task("H.7", Done, nil, []string{"H.6b"})), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Check(c.r); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestLoadGardenshare(t *testing.T) {
	if _, problems := Load("../../testdata/gardenshare/docs/roadmap.toml", "docs/roadmap.toml"); len(problems) != 0 {
		t.Fatalf("problems: %q", problems)
	}
}

// A read error names the file as the user knows it, not by its OS path with the system's separators.
func TestLoadReadErrorShowsDisplayPath(t *testing.T) {
	dir := t.TempDir() // reading a directory fails on every system
	_, problems := Load(dir, "docs/roadmap.toml")
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "docs/roadmap.toml: ") || strings.Contains(problems[0], dir) {
		t.Fatalf("got %q", problems)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, problems := Load(t.TempDir()+"/nope.toml", "docs/roadmap.toml")
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "docs/roadmap.toml: ") {
		t.Fatalf("got %q", problems)
	}
}
