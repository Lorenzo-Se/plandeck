package roadmap

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func gardenshare(t *testing.T) Roadmap {
	t.Helper()
	r, problems := Load("../../testdata/gardenshare/docs/roadmap.toml", "docs/roadmap.toml")
	if len(problems) != 0 {
		t.Fatalf("problems: %q", problems)
	}
	return r
}

func byID(m Model) map[string]TaskView {
	out := map[string]TaskView{}
	for _, t := range m.Tasks {
		out[t.ID] = t
	}
	return out
}

func TestBuildStates(t *testing.T) {
	m := Build(gardenshare(t))
	got := map[State][]string{}
	for _, task := range m.Tasks {
		got[task.State] = append(got[task.State], task.ID)
	}
	want := map[State][]string{
		"ready":   {"T.4", "T.5", "T.7"},
		"running": {"H.6b"},
		"waiting": {"H.7", "H.R", "T.6", "O.1", "O.2", "O.3", "O.4", "O.5"},
	}
	for state, ids := range want {
		if !reflect.DeepEqual(got[state], ids) {
			t.Errorf("%s: got %v, want %v", state, got[state], ids)
		}
	}
	if len(got["done"]) != 23 {
		t.Errorf("done: got %d, want 23", len(got["done"]))
	}
}

func TestBuildAncestorsDescendants(t *testing.T) {
	tasks := byID(Build(gardenshare(t)))
	wantAnc := []string{"G.1", "G.2", "A.1", "A.2", "A.3", "A.4", "A.5", "A.R", "B.1", "B.2", "B.3", "B.4", "B.5", "B.R",
		"H.1", "H.2", "H.3", "H.4", "H.5", "H.6a", "H.6b", "T.4", "T.7"}
	if got := tasks["H.7"].Ancestors; !reflect.DeepEqual(got, wantAnc) {
		t.Errorf("H.7 ancestors: got %v", got)
	}
	if got := tasks["O.5"].Descendants; len(got) != 0 {
		t.Errorf("O.5 descendants: got %v", got)
	}
	wantDesc := []string{"H.7", "H.R", "T.6", "O.1", "O.2", "O.3", "O.4", "O.5"}
	if got := tasks["T.4"].Descendants; !reflect.DeepEqual(got, wantDesc) {
		t.Errorf("T.4 descendants: got %v", got)
	}
}

func TestBuildSkippedAfter(t *testing.T) {
	tasks := byID(Build(one(task("A", Open, nil, nil), task("B", Running, nil, []string{"A"}))))
	if b := tasks["B"]; !reflect.DeepEqual(b.SkippedAfter, []string{"A"}) || b.State != "running" {
		t.Fatalf("B: %+v", b)
	}
	if a := tasks["A"]; len(a.SkippedAfter) != 0 || a.State != "ready" {
		t.Fatalf("A: %+v", a)
	}
}

func TestBuildEdges(t *testing.T) {
	var got []Edge
	for _, e := range Build(gardenshare(t)).Edges {
		if e.To == "H.7" {
			got = append(got, e)
		}
	}
	want := []Edge{{From: "T.4", To: "H.7", Kind: "needs", Critical: true}, {From: "T.7", To: "H.7", Kind: "needs", Critical: true}, {From: "H.6b", To: "H.7", Kind: "after", Critical: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestBuildGroups(t *testing.T) {
	m := Build(gardenshare(t))
	if len(m.Groups) != 6 || m.Groups[3].Name != "Plan 3: Harvest sharing" || m.Groups[3].Plan != "docs/plans/3-harvest.md" {
		t.Fatalf("groups: %+v", m.Groups)
	}
	if g := byID(m)["H.7"].Group; g != "Plan 3: Harvest sharing" {
		t.Fatalf("H.7 group: %q", g)
	}
}

func TestBuildEmptyListsAreJSONArrays(t *testing.T) {
	for _, m := range []Model{Build(Roadmap{}), Build(one(task("A", Open, nil, nil))), Merge("main", one(task("A", Open, nil, nil)), nil).Model()} {
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		if key := nullKey(v, ""); key != "" {
			t.Fatalf("%s is null in %s", key, data)
		}
	}
}

// nullKey returns the first key with a null value, except "open", which is null for done tasks.
func nullKey(v any, key string) string {
	switch v := v.(type) {
	case nil:
		if key != "open" {
			return key
		}
	case map[string]any:
		for k, child := range v {
			if found := nullKey(child, k); found != "" {
				return found
			}
		}
	case []any:
		for _, child := range v {
			if found := nullKey(child, key); found != "" {
				return found
			}
		}
	}
	return ""
}

func TestMergedModel(t *testing.T) {
	base := one(task("a", Open, nil, nil), task("b", Open, nil, nil))
	mg := Merge("main", base, []Branch{{Label: "b1", Fork: base, Tree: one(task("a", Running, nil, nil), task("b", Open, nil, nil))}})
	mg.Notices = []string{"x"}
	m := mg.Model()
	if got := m.Tasks[0].Origins; !reflect.DeepEqual(got, []Origin{{Branch: "b1", Status: Running, Fields: []string{}}}) {
		t.Fatalf("a origins %+v", got)
	}
	if got := m.Tasks[1].Origins; got == nil || len(got) != 0 {
		t.Fatalf("b origins %#v", got)
	}
	if m.Tasks[0].State != StateRunning || !slices.Equal(m.Notices, []string{"x"}) {
		t.Fatalf("state %s notices %q", m.Tasks[0].State, m.Notices)
	}
}
