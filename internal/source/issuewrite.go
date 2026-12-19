package source

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/write"
)

// TaskID returns the id of the task arg names: an issue number, with or without "#".
func (s *Issues) TaskID(arg string) string {
	if n, err := strconv.Atoi(arg); err == nil && n > 0 && !strings.HasPrefix(arg, "+") {
		return taskID(n)
	}
	return arg
}

// Begin reads the issues once for a write. Only a host that can be written can begin one.
func (s *Issues) Begin() (write.Tx, error) {
	w, ok := s.host.(issuehost.Writer)
	if !ok {
		return nil, errors.New("plandeck cannot change the issues of this host yet")
	}
	issues, err := s.fetch()
	if err != nil {
		return nil, err
	}
	r, problems := fromIssues(issues)
	problems = append(problems, roadmap.Check(r)...)
	byNumber := map[int]issuehost.Issue{}
	for _, i := range issues {
		byNumber[i.Number] = i
	}
	return &issuesTx{host: w, list: issues, issues: byNumber, r: r, problems: problems}, nil
}

// setupLabels are the labels a repository needs before it holds a roadmap: running marks a running task, and
// wontfix a Dropped one where the host has no close reason (GitLab).
var setupLabels = []string{running, "wontfix"}

// Setup prepares the repository to hold the roadmap: it creates the labels running and wontfix where they
// are missing and returns those it created. Other labels are created when a write first needs them.
func (s *Issues) Setup() (created []string, err error) {
	w, ok := s.host.(issuehost.Writer)
	if !ok {
		return nil, errors.New("plandeck cannot change the issues of this host yet")
	}
	return w.EnsureLabels(setupLabels)
}

type issuesTx struct {
	host     issuehost.Writer
	list     []issuehost.Issue       // as read by Begin, ordered by number
	issues   map[int]issuehost.Issue // the same by number
	r        roadmap.Roadmap
	problems []string
}

func (tx *issuesTx) Roadmap() (roadmap.Roadmap, []string) { return tx.r, tx.problems }

// Commit performs c on the host, one host operation after the other. Labels the change needs are created on
// the host when missing.
func (tx *issuesTx) Commit(c write.Change, after roadmap.Roadmap) (string, error) {
	n, _ := number(c.ID)
	switch c.Op {
	case write.Add:
		d := issuehost.Draft{Title: deref(c.Title), Body: deref(c.Note)}
		if c.Group != nil && *c.Group != write.Ungrouped {
			d.Labels = append(d.Labels, groupLabel(*c.Group))
		}
		d.Labels = append(d.Labels, depLabels("needs", c.Needs)...)
		d.Labels = append(d.Labels, depLabels("after", c.After)...)
		if c.PartOf != nil && *c.PartOf != "" {
			d.Parent, _ = number(*c.PartOf)
		}
		n, err := tx.host.Create(d)
		if err != nil {
			return "", err
		}
		return taskID(n), nil
	case write.Edit:
		return c.ID, tx.edit(n, c, after)
	case write.Start:
		return c.ID, tx.host.AddLabels(n, []string{running})
	case write.Stop:
		return c.ID, tx.host.RemoveLabels(n, []string{running})
	case write.Done, write.Drop:
		// The comment comes first: GitHub drops the comment of a close on an issue that is closed already.
		if c.Comment != "" {
			if err := tx.host.Comment(n, c.Comment); err != nil {
				return "", err
			}
		}
		as := issuehost.Closed
		if c.Op == write.Drop {
			as = issuehost.Dropped
		}
		return c.ID, tx.host.Close(n, as)
	case write.Reopen:
		if err := tx.host.Reopen(n); err != nil {
			return "", err
		}
		// A running label left from before the close would make the reopened task running.
		if slices.Contains(tx.issues[n].Labels, running) {
			return c.ID, tx.host.RemoveLabels(n, []string{running})
		}
		return c.ID, nil
	}
	return "", fmt.Errorf("plandeck %s cannot change the issue source yet", c.Op)
}

// Restored reads the roadmap as if the Dropped issue of id were closed as done, so that reopen can bring it
// back; an issue closed outside the window is looked up.
func (tx *issuesTx) Restored(id string) (roadmap.Roadmap, []string, bool, error) {
	n, ok := number(id)
	if !ok {
		return roadmap.Roadmap{}, nil, false, nil
	}
	i, loaded := tx.issues[n]
	if !loaded {
		found, err := tx.host.Lookup([]int{n})
		if err != nil || len(found) == 0 {
			return roadmap.Roadmap{}, nil, false, err
		}
		i = found[0]
		tx.issues[n] = i
	}
	if i.State != issuehost.Dropped {
		return roadmap.Roadmap{}, nil, false, nil
	}
	i.State, i.Reason = issuehost.Closed, ""
	issues := slices.DeleteFunc(slices.Clone(tx.list), func(o issuehost.Issue) bool { return o.Number == n })
	issues = append(issues, i)
	slices.SortFunc(issues, func(a, b issuehost.Issue) int { return a.Number - b.Number })
	r, problems := fromIssues(issues)
	return r, append(problems, roadmap.Check(r)...), true, nil
}

// edit changes title and body, then the labels, then the Parent of issue n.
func (tx *issuesTx) edit(n int, c write.Change, after roadmap.Roadmap) error {
	if c.Title != nil || c.Note != nil {
		if err := tx.host.Edit(n, c.Title, c.Note); err != nil {
			return err
		}
	}
	var add, remove []string
	if before, now := groupOf(tx.r, c.ID), groupOf(after, c.ID); before != now {
		for _, l := range tx.issues[n].Labels {
			if strings.HasPrefix(l, "group:") {
				remove = append(remove, l)
			}
		}
		if now != Ungrouped {
			add = append(add, groupLabel(now))
		}
	}
	add = append(add, depLabels("needs", c.Needs)...)
	add = append(add, depLabels("after", c.After)...)
	remove = append(remove, depLabels("needs", c.RemoveNeeds)...)
	remove = append(remove, depLabels("after", c.RemoveAfter)...)
	if len(add) > 0 {
		if err := tx.host.AddLabels(n, add); err != nil {
			return err
		}
	}
	if len(remove) > 0 {
		if err := tx.host.RemoveLabels(n, remove); err != nil {
			return err
		}
	}
	if parent := parentOf(after, c.ID); c.PartOf != nil && parent != parentOf(tx.r, c.ID) {
		p, _ := number(parent) // 0 for none: removes the link
		return tx.host.SetParent(n, p)
	}
	return nil
}

func parentOf(r roadmap.Roadmap, id string) string {
	t, _ := taskIn(r, id)
	return t.PartOf
}

// groupOf returns the name of the group of task id in r.
func groupOf(r roadmap.Roadmap, id string) string {
	_, g := taskIn(r, id)
	return g
}

// CheckParent refuses a Parent beyond the parent rules the host reports (ADR-0006): too many children for
// one Parent, or a tree deeper than the host allows. It counts the tasks of the roadmap; issues the roadmap
// does not load (closed outside the window) are not counted.
func (tx *issuesTx) CheckParent(after roadmap.Roadmap, child, parent string) error {
	rules, err := tx.host.ParentRules()
	if err != nil {
		return err
	}
	parents := map[string]string{}
	children := map[string][]string{}
	for _, g := range after.Groups {
		for _, t := range g.Tasks {
			if t.PartOf != "" {
				parents[t.ID] = t.PartOf
				children[t.PartOf] = append(children[t.PartOf], t.ID)
			}
		}
	}
	if rules.Children > 0 && len(children[parent]) > rules.Children {
		return refuse("%s allows %d children per Parent: %s has %d already", rules.Host, rules.Children, parent, len(children[parent])-1)
	}
	if rules.Levels == 0 {
		return tx.hostCheck(child, parent)
	}
	// The top of a tree is at level 0, its children at level 1.
	parentLevel := 0
	for p := parents[parent]; p != ""; p = parents[p] {
		parentLevel++
	}
	if parentLevel >= rules.Levels {
		if rules.Levels == 1 {
			return refuse("%s allows one level: %s already has a Parent", rules.Host, parent)
		}
		return refuse("%s allows %d levels: %s is at level %d already", rules.Host, rules.Levels, parent, parentLevel)
	}
	deepest, depth := deepestBelow(children, child)
	if level := parentLevel + 1 + depth; level > rules.Levels {
		if rules.Levels == 1 {
			return refuse("%s allows one level: %s has children", rules.Host, child)
		}
		return refuse("%s allows %d levels: %s under %s would put %s at level %d", rules.Host, rules.Levels, child, parent, deepest, level)
	}
	return tx.hostCheck(child, parent)
}

// hostCheck asks the host whether anything is in the way of the Parent link, such as data a GitLab issue
// would lose as a GitLab task. A new task (no number yet) is child 0.
func (tx *issuesTx) hostCheck(child, parent string) error {
	c, _ := number(child)
	p, _ := number(parent)
	err := tx.host.CheckParent(c, p)
	if r, ok := errors.AsType[*issuehost.Refused](err); ok {
		return refuse("%s", r.Problem)
	}
	return err
}

// deepestBelow returns the task deepest below id and how many levels below id it is (0: id itself).
func deepestBelow(children map[string][]string, id string) (string, int) {
	deepest, depth := id, 0
	for _, c := range children[id] {
		if d, n := deepestBelow(children, c); n+1 > depth {
			deepest, depth = d, n+1
		}
	}
	return deepest, depth
}

func refuse(format string, args ...any) *write.Refused {
	return &write.Refused{Problems: []string{fmt.Sprintf(format, args...)}}
}

// running is the label of a running task (ADR-0002).
const running = "running"

// number returns the issue number of the task id "#<n>".
func number(id string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "#"))
	return n, err == nil && strings.HasPrefix(id, "#")
}

func groupLabel(name string) string { return "group:" + name }

// depLabels returns the labels of the Dependencies of kind ("needs", "after") on ids.
func depLabels(kind string, ids []string) []string {
	var labels []string
	for _, id := range ids {
		labels = append(labels, kind+":"+id)
	}
	return labels
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
