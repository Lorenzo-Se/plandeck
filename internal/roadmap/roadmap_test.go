package roadmap

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestParseReadsGroupsAndTasks(t *testing.T) {
	src := `
[[group]]
name = "Plan 3"
plan = "docs/plans/3-harvest.md"

[[group.task]]
id = "H.6b"
title = "Garden admin"
status = "running"
note = "branch plan-3-admin"

[[group.task]]
id = "H.7"
title = "Offers across gardens"
status = "open"
needs = ["T.4", "T.7"]
after = ["H.6b"]
`
	r, problems := Parse([]byte(src), "x.toml")
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	want := Roadmap{Groups: []Group{{
		Name: "Plan 3",
		Plan: "docs/plans/3-harvest.md",
		Tasks: []Task{
			{ID: "H.6b", Title: "Garden admin", Status: Running, Note: "branch plan-3-admin"},
			{ID: "H.7", Title: "Offers across gardens", Status: Open, Needs: []string{"T.4", "T.7"}, After: []string{"H.6b"}},
		},
	}}}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("got %+v\nwant %+v", r, want)
	}
}

func TestParseSyntaxErrorHasLine(t *testing.T) {
	src := "[[group]]\n[[group.task]]\nid = H.6b\n"
	_, problems := Parse([]byte(src), "x.toml")
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "x.toml:3: ") {
		t.Fatalf("got %q", problems)
	}
}

func TestParseRejectsUnknownKey(t *testing.T) {
	src := "[[group]]\nname = \"A\"\n[[group.task]]\nid = \"1\"\nprio = 1\n"
	_, problems := Parse([]byte(src), "x.toml")
	want := []string{"x.toml: unknown key group.task.prio"}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("got %q, want %q", problems, want)
	}
}

func TestParseRejectsNumericID(t *testing.T) {
	src := "[[group]]\nname = \"A\"\n[[group.task]]\nid = 4.2\n"
	_, problems := Parse([]byte(src), "x.toml")
	want := []string{"x.toml:4: group.task.id must be a string in quotes"}
	if !reflect.DeepEqual(problems, want) {
		t.Fatalf("got %q, want %q", problems, want)
	}
}

func TestParseEmpty(t *testing.T) {
	r, problems := Parse(nil, "x.toml")
	if len(problems) != 0 || len(r.Groups) != 0 {
		t.Fatalf("got %+v, %q", r, problems)
	}
}

func TestParseGardenshare(t *testing.T) {
	data, err := os.ReadFile("../../testdata/gardenshare/docs/roadmap.toml")
	if err != nil {
		t.Fatal(err)
	}
	r, problems := Parse(data, "docs/roadmap.toml")
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	tasks := map[string]Task{}
	for _, g := range r.Groups {
		for _, task := range g.Tasks {
			tasks[task.ID] = task
		}
	}
	if len(r.Groups) != 6 || len(tasks) != 35 {
		t.Fatalf("got %d groups, %d tasks", len(r.Groups), len(tasks))
	}
	if got := tasks["H.7"]; !reflect.DeepEqual(got.Needs, []string{"T.4", "T.7"}) || !reflect.DeepEqual(got.After, []string{"H.6b"}) {
		t.Fatalf("H.7: %+v", got)
	}
	if tasks["H.6b"].Status != Running {
		t.Fatalf("H.6b: %+v", tasks["H.6b"])
	}
}
