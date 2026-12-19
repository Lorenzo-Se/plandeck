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
	Comment  string `json:"comment,omitempty"` // the text of the last done --comment (TOML source)
	Needs    []ref  `json:"needs"`
	After    []ref  `json:"after"`
	NeededBy []ref  `json:"neededBy"` // tasks that need this one
	Before   []ref  `json:"before"`   // tasks that come after this one
	Parent   *ref   `json:"parent,omitempty"`
	// OutsideParent names a parent outside the project (issue source), as "owner/repo#12".
	OutsideParent string `json:"outsideParent,omitempty"`
	Children      []ref  `json:"children"`
}

// ref is a related task.
type ref struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

// runShow prints one task with its context.
func runShow(args []string, p source.Project, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the task as JSON")
	id, ok := parseTaskArgs(fs, args, stderr)
	if !ok {
		return 2
	}
	src, ok := detected(p, stderr)
	if !ok {
		return 1
	}
	// A roadmap with problems still shows its tasks: show is how an agent looks at what it has to fix.
	r, problems := src.Load()
	id = idOf(src, id)
	s, ok := show(r, id)
	if !ok {
		printLines(stderr, problems)
		fmt.Fprintf(stderr, "unknown task %q\n", id)
		return 1
	}
	if len(problems) > 0 {
		fmt.Fprintln(stderr, "warning: the roadmap has problems:")
		printLines(stderr, problems)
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
	if s.OutsideParent != "" {
		line("part of", s.OutsideParent+" (outside this project)")
	}
	line("children", refs(s.Children))
	line("note", strings.TrimRight(s.Note, "\n"))
	line("comment", strings.TrimRight(s.Comment, "\n"))
	return 0
}

// show returns task id of r with its context. r need not pass Check: an id it does not know shows without
// title and state.
func show(r roadmap.Roadmap, id string) (shown, bool) {
	var tasks []roadmap.Task
	group := map[string]string{}
	byID := map[string]roadmap.Task{}
	for _, g := range r.Groups {
		for _, t := range g.Tasks {
			tasks = append(tasks, t)
			group[t.ID] = g.Name
			byID[t.ID] = t
		}
	}
	t, ok := byID[id]
	if !ok {
		return shown{}, false
	}
	state := func(t roadmap.Task) string {
		switch t.Status {
		case roadmap.Done:
			return string(roadmap.StateDone)
		case roadmap.Running:
			return string(roadmap.StateRunning)
		case roadmap.Open:
			for _, d := range append(slices.Clone(t.Needs), t.After...) {
				if byID[d].Status != roadmap.Done {
					return string(roadmap.StateWaiting)
				}
			}
			return string(roadmap.StateReady)
		}
		return ""
	}
	refOf := func(id string) ref {
		o, ok := byID[id]
		if !ok {
			return ref{ID: id}
		}
		return ref{ID: id, Title: o.Title, State: state(o)}
	}
	refsOf := func(ids []string) []ref {
		out := []ref{}
		for _, id := range ids {
			out = append(out, refOf(id))
		}
		return out
	}
	s := shown{
		ID: t.ID, Title: t.Title, Group: group[t.ID], Status: string(t.Status), State: state(t), Note: t.Note, Comment: t.Comment, OutsideParent: t.OutsideParent,
		Needs: refsOf(t.Needs), After: refsOf(t.After), NeededBy: []ref{}, Before: []ref{}, Children: []ref{},
	}
	for _, o := range tasks {
		if slices.Contains(o.Needs, id) {
			s.NeededBy = append(s.NeededBy, refOf(o.ID))
		}
		if slices.Contains(o.After, id) {
			s.Before = append(s.Before, refOf(o.ID))
		}
		if o.Parent == id {
			s.Children = append(s.Children, refOf(o.ID))
		}
	}
	if t.Parent != "" {
		p := refOf(t.Parent)
		s.Parent = &p
	}
	return s, true
}

// refs prints related tasks as "A.1 (done), A.2 (ready)"; an unknown one as "A.9 (unknown)".
func refs(rs []ref) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		state := r.State
		if state == "" {
			state = "unknown"
		}
		parts[i] = fmt.Sprintf("%s (%s)", r.ID, state)
	}
	return strings.Join(parts, ", ")
}
