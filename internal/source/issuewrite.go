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

// Begin reads the issues once for the write of c, and the closed issues c names that Load leaves out (closed
// outside the window). For a reopen of a Dropped task, the roadmap holds that task as if it were done, so
// that reopen can bring it back.
func (s *Issues) Begin(c write.Change) (write.Tx, error) {
	w, ok := s.host.(issuehost.Writer)
	if !ok {
		return nil, errors.New("plandeck cannot change the issues of this host yet")
	}
	issues, err := s.fetch()
	if err != nil {
		return nil, err
	}
	tx := &issuesTx{host: w, list: issues, issues: map[int]issuehost.Issue{}}
	for _, i := range issues {
		tx.issues[i.Number] = i
	}
	var missing []int
	for _, id := range named(c) {
		if n, ok := number(id); ok && !slices.Contains(missing, n) {
			if _, loaded := tx.issues[n]; !loaded {
				missing = append(missing, n)
			}
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		found, err := w.Lookup(missing)
		if err != nil {
			return nil, err
		}
		for _, i := range found {
			tx.issues[i.Number] = i
		}
		tx.list = append(tx.list, found...)
		slices.SortFunc(tx.list, func(a, b issuehost.Issue) int { return a.Number - b.Number })
	}
	_, tx.problems = roadmapOf(tx.list)
	list := tx.list
	if n, _ := number(c.ID); c.Op == write.Reopen && tx.issues[n].State == issuehost.Dropped {
		list = slices.Clone(list)
		k := slices.IndexFunc(list, func(i issuehost.Issue) bool { return i.Number == n })
		list[k].State, list[k].Reason = issuehost.Closed, ""
	}
	tx.r, _ = fromIssues(list, true)
	return tx, nil
}

// named returns the ids of the tasks c names.
func named(c write.Change) []string {
	ids := append([]string{c.ID}, c.Needs...)
	ids = append(ids, c.After...)
	if c.PartOf != nil {
		ids = append(ids, *c.PartOf)
	}
	return ids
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
	r        roadmap.Roadmap         // the roadmap of list, with the links of open tasks to Dropped ones
	problems []string                // the problems Load reports for list
}

func (tx *issuesTx) Roadmap() (roadmap.Roadmap, []string) { return tx.r, tx.problems }

// Problems reads the issues as they will be once c is stored.
func (tx *issuesTx) Problems(c write.Change, after roadmap.Roadmap) []string {
	var problems []string
	for _, l := range []struct {
		kind string
		ids  []string
	}{{"needs", c.Needs}, {"after", c.After}, {"part_of", partOf(c)}} {
		for _, id := range l.ids {
			if _, ok := number(id); !ok {
				problems = append(problems, fmt.Sprintf("%s: %s unknown id %q", c.ID, l.kind, id))
			}
		}
	}
	_, more := roadmapOf(tx.stored(c, after))
	return append(problems, more...)
}

func partOf(c write.Change) []string {
	if c.PartOf == nil || *c.PartOf == "" {
		return nil
	}
	return []string{*c.PartOf}
}

// stored returns the issues as they will be once c is stored; a new issue has number 0.
func (tx *issuesTx) stored(c write.Change, after roadmap.Roadmap) []issuehost.Issue {
	list := make([]issuehost.Issue, len(tx.list))
	for k, i := range tx.list {
		i.Labels = slices.Clone(i.Labels)
		list[k] = i
	}
	if c.Op == write.Add {
		d := draft(c)
		return append(list, issuehost.Issue{Title: d.Title, Body: d.Body, State: issuehost.Open, Labels: d.Labels, Parent: d.Parent})
	}
	n, _ := number(c.ID)
	k := slices.IndexFunc(list, func(i issuehost.Issue) bool { return i.Number == n })
	if k < 0 {
		return list
	}
	i := &list[k]
	switch c.Op {
	case write.Edit:
		if c.Title != nil {
			i.Title = *c.Title
		}
		add, remove := tx.labelChange(c, after)
		i.Labels = slices.DeleteFunc(i.Labels, func(l string) bool { return slices.Contains(remove, l) })
		i.Labels = append(i.Labels, add...)
		if c.PartOf != nil {
			i.Parent, _ = number(*c.PartOf)
			i.OutsideParent = ""
		}
	case write.Start:
		i.Labels = append(i.Labels, running)
	case write.Stop:
		i.Labels = slices.DeleteFunc(i.Labels, func(l string) bool { return l == running })
	case write.Done:
		i.State = issuehost.Closed
	case write.Drop:
		i.State, i.Reason = issuehost.Dropped, tx.host.DropReason()
	case write.Reopen:
		i.State, i.Reason = issuehost.Open, ""
		i.Labels = slices.DeleteFunc(i.Labels, func(l string) bool { return l == running })
	}
	return list
}

// draft is the new issue of an add.
func draft(c write.Change) issuehost.Draft {
	d := issuehost.Draft{Title: deref(c.Title), Body: deref(c.Note)}
	if c.Group != nil && *c.Group != write.Ungrouped {
		d.Labels = append(d.Labels, groupLabel(*c.Group))
	}
	d.Labels = append(d.Labels, depLabels("needs", c.Needs)...)
	d.Labels = append(d.Labels, depLabels("after", c.After)...)
	if c.PartOf != nil && *c.PartOf != "" {
		d.Parent, _ = number(*c.PartOf)
	}
	return d
}

// labelChange returns the labels an edit adds to its issue and those it takes off.
func (tx *issuesTx) labelChange(c write.Change, after roadmap.Roadmap) (add, remove []string) {
	n, _ := number(c.ID)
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
	return add, remove
}

// Commit performs c on the host, one host operation after the other, the one most likely to be refused
// first. Labels the change needs are created on the host when missing. When a step fails, the steps before
// it stay done, and the error says which they were.
func (tx *issuesTx) Commit(c write.Change, after roadmap.Roadmap) (string, error) {
	n, _ := number(c.ID)
	if c.Op == write.Add {
		n, err := tx.host.Create(draft(c)) // one call: the issue never exists without its Parent
		if err != nil {
			return "", err
		}
		return taskID(n), nil
	}
	var done []string
	for _, s := range tx.steps(n, c, after) {
		if err := s.do(); err != nil {
			if len(done) == 0 {
				return "", err
			}
			return "", fmt.Errorf("%w\n%s: before the failure plandeck %s", err, c.ID, and(done))
		}
		done = append(done, s.what)
	}
	return c.ID, nil
}

// step is one host operation of a write, and what it did in words, as in "posted the comment".
type step struct {
	what string
	do   func() error
}

// steps returns the host operations that store c on issue n, in order.
func (tx *issuesTx) steps(n int, c write.Change, after roadmap.Roadmap) []step {
	labels := func(verb string, labels []string, do func(int, []string) error) step {
		return step{fmt.Sprintf("%s the labels %s", verb, quotedList(labels)), func() error { return do(n, labels) }}
	}
	switch c.Op {
	case write.Edit:
		var steps []step
		if p, _ := number(deref(c.PartOf)); c.PartOf != nil && p != tx.issues[n].Parent {
			what := "removed its parent"
			if p != 0 {
				what = "set its parent to " + taskID(p)
			}
			steps = append(steps, step{what, func() error { return tx.host.SetParent(n, p) }}) // 0 removes the link
		}
		add, remove := tx.labelChange(c, after)
		if len(remove) > 0 {
			steps = append(steps, labels("took off", remove, tx.host.RemoveLabels))
		}
		if len(add) > 0 {
			steps = append(steps, labels("added", add, tx.host.AddLabels))
		}
		if c.Title != nil || c.Note != nil {
			steps = append(steps, step{"changed its title or body", func() error { return tx.host.Edit(n, c.Title, c.Note) }})
		}
		return steps
	case write.Start:
		return []step{labels("added", []string{running}, tx.host.AddLabels)}
	case write.Stop:
		return []step{labels("took off", []string{running}, tx.host.RemoveLabels)}
	case write.Done, write.Drop:
		var steps []step
		// The comment comes first: GitHub drops the comment of a close on an issue that is closed already.
		if c.Comment != "" {
			steps = append(steps, step{"posted the comment", func() error { return tx.host.Comment(n, c.Comment) }})
		}
		as := issuehost.Closed
		if c.Op == write.Drop {
			as = issuehost.Dropped
		}
		return append(steps, step{"closed it", func() error { return tx.host.Close(n, as) }})
	case write.Reopen:
		var steps []step
		// A running label left from before the close would make the reopened task running; taken off first, a
		// failed reopen leaves a closed issue that is no worse.
		if slices.Contains(tx.issues[n].Labels, running) {
			steps = append(steps, labels("took off", []string{running}, tx.host.RemoveLabels))
		}
		return append(steps, step{"reopened it", func() error { return tx.host.Reopen(n) }})
	}
	return []step{{"", func() error { return fmt.Errorf("unknown change %q", c.Op) }}}
}

// quotedList returns labels as "a" "b".
func quotedList(labels []string) string {
	q := make([]string, len(labels))
	for k, l := range labels {
		q[k] = strconv.Quote(l)
	}
	return strings.Join(q, " ")
}

// and joins words as "a, b and c".
func and(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// groupOf returns the name of the group of task id in r.
func groupOf(r roadmap.Roadmap, id string) string {
	_, g := taskIn(r, id)
	return g
}

// CheckParent refuses a Parent beyond the parent rules the host reports (ADR-0006): too many children for
// one Parent, or a tree deeper than the host allows. It counts what the host holds, also the issues Load does
// not read (closed outside the window). An issue whose parent is outside the project keeps it: plandeck
// shows that parent only as information and does not replace it.
func (tx *issuesTx) CheckParent(child, parent string) error {
	c, _ := number(child) // 0 for a new task
	p, _ := number(parent)
	if outside := tx.issues[c].OutsideParent; outside != "" {
		return refuse("%s is part of %s (outside this project)", child, outside)
	}
	rules, err := tx.host.ParentRules()
	if err != nil {
		return err
	}
	if rules.Children > 0 {
		kids, err := tx.host.Children([]int{p})
		if err != nil {
			return err
		}
		have := kids[p].Count()
		if slices.Contains(kids[p].Numbers, c) {
			have-- // it stays one of them
		}
		if have >= rules.Children {
			return refuse("%s allows %d children per Parent: %s has %d already", rules.Host, rules.Children, parent, have)
		}
	}
	if rules.Levels == 0 {
		return tx.hostCheck(child, parent)
	}
	// The top of a tree is at level 0, its children at level 1.
	parentLevel, err := tx.level(p)
	if err != nil {
		return err
	}
	if parentLevel >= rules.Levels {
		if rules.Levels == 1 {
			return refuse("%s allows one level: %s already has a Parent", rules.Host, parent)
		}
		return refuse("%s allows %d levels: %s is at level %d already", rules.Host, rules.Levels, parent, parentLevel)
	}
	deepest, depth, err := tx.deepestBelow(c, rules.Levels-parentLevel)
	if err != nil {
		return err
	}
	if level := parentLevel + 1 + depth; level > rules.Levels {
		if rules.Levels == 1 {
			return refuse("%s allows one level: %s has children", rules.Host, child)
		}
		return refuse("%s allows %d levels: %s under %s would put %s at level %d", rules.Host, rules.Levels, child, parent,
			taskID(deepest), level)
	}
	return tx.hostCheck(child, parent)
}

// level returns how many Parents issue n has above it on the host, reading those Begin did not.
func (tx *issuesTx) level(n int) (int, error) {
	level := 0
	seen := map[int]bool{n: true}
	for {
		i, ok := tx.issues[n]
		if !ok {
			found, err := tx.host.Lookup([]int{n})
			if err != nil {
				return 0, err
			}
			if len(found) == 0 {
				return level, nil
			}
			i = found[0]
			tx.issues[n] = i
		}
		if i.Parent == 0 || seen[i.Parent] {
			return level, nil
		}
		seen[i.Parent] = true
		n = i.Parent
		level++
	}
}

// deepestBelow returns the issue deepest below issue n on the host and how many levels below n it is (0: n
// itself; a new task, 0, has nothing below it). It stops looking once it is more than limit levels deep.
func (tx *issuesTx) deepestBelow(n, limit int) (deepest, depth int, err error) {
	deepest = n
	seen := map[int]bool{n: true}
	for level := []int{n}; n != 0 && depth <= limit; depth++ {
		kids, err := tx.host.Children(level)
		if err != nil {
			return 0, 0, err
		}
		var next []int
		for _, k := range level {
			for _, c := range kids[k].Numbers {
				if !seen[c] {
					seen[c] = true
					next = append(next, c)
				}
			}
		}
		if len(next) == 0 {
			return deepest, depth, nil
		}
		deepest, level = next[0], next
	}
	return deepest, depth, nil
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
