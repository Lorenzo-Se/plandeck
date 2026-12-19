package roadmap

import (
	"fmt"
	"strings"
)

// Check returns one line per semantic problem, prefixed with the task id where there is one.
func Check(r Roadmap) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	byID := map[string]Task{}
	var order []string // ids in file order, each once
	for gi, g := range r.Groups {
		if g.Name == "" {
			add("group %d: name missing", gi+1)
		}
		for ti, t := range g.Tasks {
			switch {
			case t.ID == "":
				add("group %q, task %d: id missing", g.Name, ti+1)
				continue
			case strings.ContainsFunc(t.ID, isSpace):
				add("%s: id contains whitespace", t.ID)
			}
			if _, dup := byID[t.ID]; dup {
				add("%s: duplicate id", t.ID)
				continue
			}
			byID[t.ID] = t
			order = append(order, t.ID)
			if t.Title == "" {
				add("%s: title missing", t.ID)
			}
			switch t.Status {
			case Open, Running, Done:
			default:
				add("%s: invalid status %q (open, running, done)", t.ID, t.Status)
			}
		}
	}

	for _, id := range order {
		t := byID[id]
		seen := map[string]bool{}
		for _, kind := range []struct {
			name string
			ids  []string
		}{{"needs", t.Needs}, {"after", t.After}} {
			for _, dep := range kind.ids {
				if seen[dep] {
					add("%s: lists %s twice", id, dep)
					continue
				}
				seen[dep] = true
				if _, ok := byID[dep]; !ok {
					add("%s: %s unknown id %q", id, kind.name, dep)
				}
			}
		}
		if _, ok := byID[t.Parent]; t.Parent != "" && !ok {
			add("%s: part_of unknown id %q", id, t.Parent)
		}
		if t.Status == Running || t.Status == Done {
			for _, dep := range t.Needs {
				if d, ok := byID[dep]; ok && d.Status != Done {
					add("%s: %s but needs %s, which is not done", id, t.Status, dep)
				}
			}
		}
	}

	deps := func(id string) []string { return append(append([]string{}, byID[id].Needs...), byID[id].After...) }
	for _, cycle := range cycles(order, byID, deps) {
		add("cycle: %s", strings.Join(cycle, " -> "))
	}
	parent := func(id string) []string {
		if p := byID[id].Parent; p != "" {
			return []string{p}
		}
		return nil
	}
	for _, cycle := range cycles(order, byID, parent) {
		add("parent cycle: %s", strings.Join(cycle, " -> "))
	}
	return problems
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }

// cycles finds the cycles over the edges next gives (ids of unknown tasks are skipped) by depth-first search in
// file order. Each cycle is reported once, starting and ending with the task where the search entered it.
func cycles(order []string, byID map[string]Task, next func(id string) []string) [][]string {
	const (
		unvisited = iota
		active
		finished
	)
	state := map[string]int{}
	var stack []string
	var found [][]string
	var visit func(id string)
	visit = func(id string) {
		state[id] = active
		stack = append(stack, id)
		for _, dep := range next(id) {
			if _, ok := byID[dep]; !ok {
				continue
			}
			switch state[dep] {
			case unvisited:
				visit(dep)
			case active:
				start := len(stack) - 1
				for stack[start] != dep {
					start--
				}
				cycle := append(append([]string{}, stack[start:]...), dep)
				found = append(found, cycle)
			}
		}
		stack = stack[:len(stack)-1]
		state[id] = finished
	}
	for _, id := range order {
		if state[id] == unvisited {
			visit(id)
		}
	}
	return found
}
