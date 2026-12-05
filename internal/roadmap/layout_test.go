package roadmap

import (
	"reflect"
	"slices"
	"testing"
)

func TestOpenColumns(t *testing.T) {
	m := Build(gardenshare(t))
	want := map[string]int{
		"H.6b": 0, "T.4": 0, "T.5": 0, "T.7": 0,
		"H.7": 1, "T.6": 1,
		"H.R": 2,
		"L.1": 3, "L.2": 3, "L.3": 3,
		"L.4": 4,
		"L.5": 5,
	}
	for _, task := range m.Tasks {
		col, open := want[task.ID]
		switch {
		case !open && task.Open != nil:
			t.Errorf("%s: done but has open position %+v", task.ID, *task.Open)
		case open && task.Open == nil:
			t.Errorf("%s: no open position", task.ID)
		case open && task.Open.Column != col:
			t.Errorf("%s: column %d, want %d", task.ID, task.Open.Column, col)
		}
	}
}

func TestAllColumns(t *testing.T) {
	m := Build(gardenshare(t))
	tasks := byID(m)
	if c := tasks["G.1"].All.Column; c != 0 {
		t.Errorf("G.1: column %d", c)
	}
	for _, e := range m.Edges {
		if tasks[e.To].All.Column <= tasks[e.From].All.Column {
			t.Errorf("%s -> %s: columns %d -> %d", e.From, e.To, tasks[e.From].All.Column, tasks[e.To].All.Column)
		}
	}
}

func TestRowsAreDense(t *testing.T) {
	m := Build(gardenshare(t))
	for _, view := range []string{"open", "all"} {
		rows := map[int][]int{}
		for _, task := range m.Tasks {
			p := &task.All
			if view == "open" {
				p = task.Open
			}
			if p != nil {
				rows[p.Column] = append(rows[p.Column], p.Row)
			}
		}
		for col, r := range rows {
			slices.Sort(r)
			for i, row := range r {
				if row != i {
					t.Errorf("%s column %d: rows %v", view, col, r)
					break
				}
			}
		}
	}
}

func TestCritical(t *testing.T) {
	m := Build(gardenshare(t))
	var nodes []string
	for _, task := range m.Tasks {
		if task.Critical {
			nodes = append(nodes, task.ID)
		}
	}
	slices.Sort(nodes)
	wantNodes := []string{"H.6b", "H.7", "H.R", "L.2", "L.4", "L.5", "T.4", "T.7"}
	if !reflect.DeepEqual(nodes, wantNodes) {
		t.Errorf("critical tasks %v", nodes)
	}
	var edges []string
	for _, e := range m.Edges {
		if e.Critical {
			edges = append(edges, e.From+"->"+e.To)
		}
	}
	slices.Sort(edges)
	wantEdges := []string{"H.6b->H.7", "H.7->H.R", "H.R->L.2", "L.2->L.4", "L.4->L.5", "T.4->H.7", "T.7->H.7"}
	if !reflect.DeepEqual(edges, wantEdges) {
		t.Errorf("critical edges %v", edges)
	}
}

func TestCriticalIgnoresDone(t *testing.T) {
	m := Build(one(task("A", Done, nil, nil), task("B", Open, []string{"A"}, nil), task("C", Open, []string{"B"}, nil)))
	tasks := byID(m)
	if tasks["A"].Critical || !tasks["B"].Critical || !tasks["C"].Critical {
		t.Errorf("critical A %v, B %v, C %v", tasks["A"].Critical, tasks["B"].Critical, tasks["C"].Critical)
	}
	for _, e := range m.Edges {
		if e.Critical != (e.From == "B") {
			t.Errorf("%s -> %s critical %v", e.From, e.To, e.Critical)
		}
	}
}

// A task without dependencies sits right before its first dependent instead of far left in column 0.
func TestSourcesSitBeforeFirstDependent(t *testing.T) {
	tasks := byID(Build(gardenshare(t)))
	for _, id := range []string{"T.4", "T.7"} {
		if got, want := tasks[id].All.Column, min(tasks["H.7"].All.Column, tasks["T.6"].All.Column)-1; got != want {
			t.Errorf("%s: all column %d, want %d", id, got, want)
		}
	}
	if c := tasks["T.1"].All.Column; c != 0 {
		t.Errorf("T.1: all column %d, want 0", c)
	}
}

// Edges that another path already implies are marked, so the graph can leave them out.
// A needs edge counts as implied only through needs edges: a path through an after rule,
// which may be skipped, does not stand in for a technical dependency.
func TestImpliedEdges(t *testing.T) {
	m := Build(one(
		task("A", Open, nil, nil), task("B", Open, []string{"A"}, nil), task("C", Open, []string{"A", "B"}, nil),
		task("D", Open, nil, nil), task("E", Open, nil, []string{"D"}), task("F", Open, []string{"D", "E"}, nil),
		task("G", Open, nil, nil), task("H", Open, []string{"G"}, nil), task("I", Open, nil, []string{"G", "H"}),
	))
	var implied []string
	for _, e := range m.Edges {
		if e.Implied != e.ImpliedOpen {
			t.Errorf("%s -> %s: implied %v, implied open %v", e.From, e.To, e.Implied, e.ImpliedOpen)
		}
		if e.Implied {
			implied = append(implied, e.From+"->"+e.To)
		}
	}
	slices.Sort(implied)
	if want := []string{"A->C", "G->I"}; !reflect.DeepEqual(implied, want) {
		t.Errorf("implied %v, want %v", implied, want)
	}
}

// In gardenshare every path that could stand in for a needs edge runs through an after rule.
func TestImpliedKeepsNeedsBehindAfter(t *testing.T) {
	for _, e := range Build(gardenshare(t)).Edges {
		if e.Implied || e.ImpliedOpen {
			t.Errorf("%s -> %s (%s) implied", e.From, e.To, e.Kind)
		}
	}
}

// A path through a done task implies an edge only when done tasks are shown.
func TestImpliedOpenIgnoresDone(t *testing.T) {
	m := Build(one(task("A", Open, nil, nil), task("B", Done, nil, []string{"A"}), task("C", Open, nil, []string{"A", "B"})))
	for _, e := range m.Edges {
		if e.From == "A" && e.To == "C" && (!e.Implied || e.ImpliedOpen) {
			t.Errorf("A -> C: implied %v, implied open %v", e.Implied, e.ImpliedOpen)
		}
	}
}
