package roadmap

import (
	"slices"
	"testing"
)

// view returns the view of the group named name in m.
func view(t *testing.T, m Model, name string) GroupView {
	t.Helper()
	for _, g := range m.Groups {
		if g.Name == name {
			return g.View
		}
	}
	t.Fatalf("no group %q", name)
	return GroupView{}
}

func keys(ps map[string]Position) []string {
	out := []string{}
	for id := range ps {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func TestGroupViewForeign(t *testing.T) {
	v := view(t, Build(gardenshare(t)), "Plan 3: Harvest sharing")
	if !slices.Equal(v.Foreign, []string{"B.R", "T.4", "T.7"}) {
		t.Fatalf("foreign: %q", v.Foreign)
	}
	if len(v.All) != 12 {
		t.Fatalf("all: %q", keys(v.All))
	}
	if got := keys(v.Open); !slices.Equal(got, []string{"H.6b", "H.7", "H.R", "T.4", "T.7"}) {
		t.Fatalf("open: %q", got)
	}
}

func TestGroupViewColumns(t *testing.T) {
	v := view(t, Build(gardenshare(t)), "Plan 3: Harvest sharing")
	for id, want := range map[string]int{"H.6b": 0, "T.4": 0, "H.7": 1, "H.R": 2} {
		if got := v.Open[id].Column; got != want {
			t.Errorf("%s: column %d, want %d", id, got, want)
		}
	}
}

// An edge between two foreign tasks is not part of the view: it neither moves columns nor is drawn.
func TestGroupViewIgnoresForeignEdges(t *testing.T) {
	m := Build(gardenshare(t))
	v := view(t, m, "Operations")
	if !slices.Equal(v.Foreign, []string{"H.7", "H.R"}) {
		t.Fatalf("foreign: %q", v.Foreign)
	}
	for id, want := range map[string]int{"H.R": 0, "H.7": 1, "O.1": 1} {
		if got := v.Open[id].Column; got != want {
			t.Errorf("%s: column %d, want %d", id, got, want)
		}
	}
	for _, i := range v.Edges {
		if e := m.Edges[i]; e.From == "H.7" && e.To == "H.R" {
			t.Errorf("edge H.7 -> H.R is in the view")
		}
	}
}

// a1 -> b1 is implied in the whole roadmap only through a1 -> a2, an edge between foreign tasks of view B.
func TestGroupViewImpliedOwnEdges(t *testing.T) {
	m := Build(Roadmap{Groups: []Group{
		{Name: "A", Tasks: []Task{task("a1", Open, nil, nil), task("a2", Open, []string{"a1"}, nil)}},
		{Name: "B", Tasks: []Task{task("b1", Open, []string{"a1", "a2"}, nil)}},
	}})
	i := slices.IndexFunc(m.Edges, func(e Edge) bool { return e.From == "a1" && e.To == "b1" })
	if i < 0 || !m.Edges[i].Implied {
		t.Fatalf("a1 -> b1 not implied in the model: %+v", m.Edges)
	}
	v := view(t, m, "B")
	if !slices.Contains(v.Edges, i) || slices.Contains(v.Implied, i) || slices.Contains(v.ImpliedOpen, i) {
		t.Fatalf("view B: edges %v implied %v impliedOpen %v, edge a1 -> b1 is %d", v.Edges, v.Implied, v.ImpliedOpen, i)
	}
}

func TestGroupViewNoForeign(t *testing.T) {
	v := view(t, Build(gardenshare(t)), "Groundwork")
	if v.Foreign == nil || len(v.Foreign) != 0 || v.Open == nil || len(v.Open) != 0 {
		t.Fatalf("foreign %#v open %#v", v.Foreign, v.Open)
	}
	if got := keys(v.All); !slices.Equal(got, []string{"G.1", "G.2"}) {
		t.Fatalf("all: %q", got)
	}
}

// A foreign task that only done tasks of the group point to (a skipped after) is no prerequisite
// of what is left: it stays out of the open graph.
func TestGroupViewOpenSkipsForeignOfDoneTasks(t *testing.T) {
	v := view(t, Build(Roadmap{Groups: []Group{
		{Name: "A", Tasks: []Task{task("a", Done, nil, []string{"x"}), task("b", Open, nil, nil)}},
		{Name: "B", Tasks: []Task{task("x", Open, nil, nil)}},
	}}), "A")
	if got := keys(v.Open); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("open: %q", got)
	}
	if got := keys(v.All); !slices.Equal(got, []string{"a", "b", "x"}) {
		t.Fatalf("all: %q", got)
	}
}
