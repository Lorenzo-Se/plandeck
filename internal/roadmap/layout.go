package roadmap

import (
	"cmp"
	"slices"
)

// layout places the included tasks of ids (file order) in columns by longest path over deps
// (tasks without dependencies right before their first dependent)
// and orders each column so that few edges cross (barycenter sweeps).
func layout(ids []string, deps, dependents map[string][]string, include func(string) bool) map[string]Position {
	var shown []string
	for _, id := range ids {
		if include(id) {
			shown = append(shown, id)
		}
	}
	neighbours := func(next map[string][]string, id string) []string {
		var out []string
		for _, n := range next[id] {
			if include(n) {
				out = append(out, n)
			}
		}
		return out
	}

	col := map[string]int{}
	var column func(string) int
	column = func(id string) int {
		if c, ok := col[id]; ok {
			return c
		}
		c := 0
		for _, d := range neighbours(deps, id) {
			c = max(c, column(d)+1)
		}
		col[id] = c
		return c
	}
	for _, id := range shown {
		column(id)
	}
	// A task without dependencies moves right before its first dependent, so its edges stay short.
	for _, id := range shown {
		if len(neighbours(deps, id)) > 0 {
			continue
		}
		if ds := neighbours(dependents, id); len(ds) > 0 {
			first := col[ds[0]]
			for _, d := range ds[1:] {
				first = min(first, col[d])
			}
			col[id] = first - 1
		}
	}
	var columns [][]string
	for _, id := range shown {
		c := col[id]
		for len(columns) <= c {
			columns = append(columns, nil)
		}
		columns[c] = append(columns[c], id)
	}

	row := map[string]int{}
	for _, ids := range columns {
		for i, id := range ids {
			row[id] = i
		}
	}
	// sortBy orders a column by the mean row of its neighbours in next; tasks without neighbours keep their row.
	sortBy := func(ids []string, next map[string][]string) {
		key := map[string]float64{}
		for _, id := range ids {
			ns := neighbours(next, id)
			key[id] = float64(row[id])
			if len(ns) > 0 {
				sum := 0
				for _, n := range ns {
					sum += row[n]
				}
				key[id] = float64(sum) / float64(len(ns))
			}
		}
		slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(key[a], key[b]) })
		for i, id := range ids {
			row[id] = i
		}
	}
	for pass := range 4 {
		if pass%2 == 0 {
			for c := 1; c < len(columns); c++ {
				sortBy(columns[c], deps)
			}
		} else {
			for c := len(columns) - 2; c >= 0; c-- {
				sortBy(columns[c], dependents)
			}
		}
	}

	out := map[string]Position{}
	for _, id := range shown {
		out[id] = Position{Column: col[id], Row: row[id]}
	}
	return out
}

// critical returns the tasks on the longest chains of open tasks (counted in tasks) and the edges between them.
// An edge is keyed "from\x00to".
func critical(ids []string, deps, dependents map[string][]string, open func(string) bool) (map[string]bool, map[string]bool) {
	chain := func(next map[string][]string) func(string) int {
		memo := map[string]int{}
		var length func(string) int
		length = func(id string) int {
			if n, ok := memo[id]; ok {
				return n
			}
			n := 1
			for _, d := range next[id] {
				if open(d) {
					n = max(n, length(d)+1)
				}
			}
			memo[id] = n
			return n
		}
		return length
	}
	from, to := chain(deps), chain(dependents) // longest chain ending in, starting at a task
	longest := 0
	for _, id := range ids {
		if open(id) {
			longest = max(longest, from(id))
		}
	}
	nodes, edges := map[string]bool{}, map[string]bool{}
	for _, id := range ids {
		if open(id) && from(id)+to(id)-1 == longest {
			nodes[id] = true
		}
	}
	for _, v := range ids {
		for _, u := range deps[v] {
			if nodes[u] && nodes[v] && from(v) == from(u)+1 && to(u) == to(v)+1 {
				edges[u+"\x00"+v] = true
			}
		}
	}
	return nodes, edges
}

// implied returns the edges between included tasks that a longer path over included tasks also covers.
// For a needs edge that path must consist of needs edges: an after rule may be skipped, so a path
// through one does not stand in for a technical dependency. An edge is keyed "from\x00to".
func implied(edges []Edge, dependents, needsDependents map[string][]string, include func(string) bool) map[string]bool {
	out := map[string]bool{}
	for _, e := range edges {
		if !include(e.From) || !include(e.To) {
			continue
		}
		next := dependents
		if e.Kind == "needs" {
			next = needsDependents
		}
		if covered(e.From, e.To, next, include) {
			out[e.From+"\x00"+e.To] = true
		}
	}
	return out
}

// covered tells whether v can be reached from u over next and included tasks without the direct step u -> v.
func covered(u, v string, next map[string][]string, include func(string) bool) bool {
	seen := map[string]bool{}
	var stack []string
	for _, w := range next[u] {
		if w != v && include(w) {
			stack = append(stack, w)
		}
	}
	for len(stack) > 0 {
		w := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if w == v {
			return true
		}
		if seen[w] {
			continue
		}
		seen[w] = true
		for _, x := range next[w] {
			if include(x) {
				stack = append(stack, x)
			}
		}
	}
	return false
}
