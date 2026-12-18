package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/source"
)

// shown is a task as show prints it: the task with its Dependencies, dependents, Parent and children.
type shown struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Group    string `json:"group"`
	Status   string `json:"status"`
	State    string `json:"state"`
	Note     string `json:"note,omitempty"`
	Needs    []ref  `json:"needs"`
	After    []ref  `json:"after"`
	NeededBy []ref  `json:"neededBy"` // tasks that need this one
	Before   []ref  `json:"before"`   // tasks that come after this one
	Parent   *ref   `json:"parent,omitempty"`
	Children []ref  `json:"children"`
}

// ref is a related task.
type ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

// runShow prints one task with its context.
func runShow(args []string, detect func() (source.Source, error), stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the task as JSON")
	id, ok := parseTaskArgs(fs, args, stderr)
	if !ok {
		return 2
	}
	src, err := detect()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	r, problems := src.Load()
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(stderr, p)
		}
		return 1
	}
	id = idOf(src, id)
	s, ok := show(roadmap.Build(r).Tasks, id)
	if !ok {
		fmt.Fprintf(stderr, "unknown task %q\n", id)
		return 1
	}
	if *asJSON {
		return printJSON(stdout, s)
	}
	fmt.Fprintf(stdout, "%s  %s\n", s.ID, s.Title)
	line := func(label, text string) {
		if text != "" {
			fmt.Fprintf(stdout, "%-12s%s\n", label+":", strings.ReplaceAll(text, "\n", "\n"+strings.Repeat(" ", 12)))
		}
	}
	status := s.Status
	if s.State != s.Status {
		status += ", " + s.State
	}
	line("status", status)
	line("group", s.Group)
	line("needs", refs(s.Needs))
	line("after", refs(s.After))
	line("needed by", refs(s.NeededBy))
	line("before", refs(s.Before))
	if s.Parent != nil {
		line("part of", refs([]ref{*s.Parent}))
	}
	line("children", refs(s.Children))
	line("note", strings.TrimRight(s.Note, "\n"))
	return 0
}

// show returns the task id of tasks with its context.
func show(tasks []roadmap.TaskView, id string) (shown, bool) {
	byID := map[string]roadmap.TaskView{}
	for _, t := range tasks {
		byID[t.ID] = t
	}
	t, ok := byID[id]
	if !ok {
		return shown{}, false
	}
	refOf := func(id string) ref { return ref{ID: id, Title: byID[id].Title, State: string(byID[id].State)} }
	refsOf := func(ids []string) []ref {
		out := []ref{}
		for _, id := range ids {
			out = append(out, refOf(id))
		}
		return out
	}
	s := shown{
		ID: t.ID, Title: t.Title, Group: t.Group, Status: string(t.Status), State: string(t.State), Note: t.Note,
		Needs: refsOf(t.Needs), After: refsOf(t.After), NeededBy: []ref{}, Before: []ref{}, Children: refsOf(t.Children),
	}
	for _, o := range tasks {
		if slices.Contains(o.Needs, id) {
			s.NeededBy = append(s.NeededBy, refOf(o.ID))
		}
		if slices.Contains(o.After, id) {
			s.Before = append(s.Before, refOf(o.ID))
		}
	}
	if t.Parent != "" {
		p := refOf(t.Parent)
		s.Parent = &p
	}
	return s, true
}

// refs prints related tasks as "A.1 (done), A.2 (ready)".
func refs(rs []ref) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		parts[i] = fmt.Sprintf("%s (%s)", r.ID, r.State)
	}
	return strings.Join(parts, ", ")
}
