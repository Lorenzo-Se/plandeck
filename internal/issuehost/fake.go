package issuehost

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Fake is an issue host in memory, for tests of everything above the adapters. It answers like a real host:
// Issues honours the closed-date window and Lookup leaves out numbers it does not hold. Writes change what
// it holds, so a later read sees them, and are logged in order (Writes).
type Fake struct {
	mu     sync.Mutex
	issues []Issue
	err    error
	labels map[string]bool // the repository's labels
	rules  ParentRules
	blocks map[int]string // issue number -> what is in the way of a Parent link with it
	writes []string
	// writesLeft is how many more write operations succeed before every write fails with writeErr; -1 for
	// no limit.
	writesLeft int
	writeErr   error
}

// GitHubRules are GitHub's documented sub-issue limits (ADR-0006).
var GitHubRules = ParentRules{Host: "GitHub", Levels: 8, Children: 100}

// NewFake returns a host that holds issues; the repository has the labels they carry, and GitHub's parent
// rules.
func NewFake(issues ...Issue) *Fake {
	f := &Fake{issues: slices.Clone(issues), labels: map[string]bool{}, rules: GitHubRules, writesLeft: -1}
	for k, i := range issues {
		f.issues[k].Labels = slices.Clone(i.Labels) // writes must not reach the caller's issues
		for _, l := range i.Labels {
			f.labels[l] = true
		}
	}
	return f
}

// Fail makes every later call fail with err, as when gh is missing or offline; nil heals it.
func (f *Fake) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// FailAfter lets n more write operations succeed and makes every later one fail with err, as when the
// network goes down in the middle of a write command.
func (f *Fake) FailAfter(n int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writesLeft, f.writeErr = n, err
}

// write counts one write operation; it returns the error the operation fails with, nil when it may go on.
// f.mu must be held.
func (f *Fake) write() error {
	if f.err != nil {
		return f.err
	}
	switch f.writesLeft {
	case -1:
		return nil
	case 0:
		return f.writeErr
	}
	f.writesLeft--
	return nil
}

// SetRules sets the parent rules the host reports.
func (f *Fake) SetRules(r ParentRules) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = r
}

// Block makes CheckParent refuse every Parent link with issue n, as child or as Parent, with problem.
func (f *Fake) Block(n int, problem string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.blocks == nil {
		f.blocks = map[int]string{}
	}
	f.blocks[n] = problem
}

// Writes returns the writes the host performed, in order, one line each.
func (f *Fake) Writes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.writes)
}

// Labels returns the labels of the repository, sorted.
func (f *Fake) Labels() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for l := range f.labels {
		out = append(out, l)
	}
	slices.Sort(out)
	return out
}

func (f *Fake) Issues(since time.Time) ([]Issue, error) {
	return f.matching(func(i Issue) bool { return i.State == Open || !i.ClosedAt.Before(since) })
}

func (f *Fake) Lookup(numbers []int) ([]Issue, error) {
	return f.matching(func(i Issue) bool { return slices.Contains(numbers, i.Number) })
}

func (f *Fake) matching(keep func(Issue) bool) ([]Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var out []Issue
	for _, i := range f.issues {
		if keep(i) {
			i.Labels = slices.Clone(i.Labels)
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b Issue) int { return a.Number - b.Number })
	return out, nil
}

func (f *Fake) Create(d Draft) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.write(); err != nil {
		return 0, err
	}
	if d.Parent != 0 && f.issue(d.Parent) == nil {
		return 0, fmt.Errorf("no issue #%d", d.Parent)
	}
	n := 1
	for _, i := range f.issues {
		n = max(n, i.Number+1)
	}
	f.createLabels(d.Labels)
	f.issues = append(f.issues, Issue{Number: n, Title: d.Title, Body: d.Body, State: Open, Parent: d.Parent,
		URL: fmt.Sprintf("https://example.com/issues/%d", n), Labels: slices.Clone(d.Labels)})
	line := fmt.Sprintf("create #%d %q", n, d.Title)
	if d.Body != "" {
		line += fmt.Sprintf(" body %q", d.Body)
	}
	if len(d.Labels) > 0 {
		line += " labels " + quoted(d.Labels)
	}
	if d.Parent != 0 {
		line += fmt.Sprintf(" parent #%d", d.Parent)
	}
	f.writes = append(f.writes, line)
	return n, nil
}

func (f *Fake) SetParent(n, parent int) error {
	return f.change(n, func(i *Issue) string {
		i.Parent, i.OutsideParent = parent, ""
		if parent == 0 {
			return fmt.Sprintf("remove parent #%d", n)
		}
		return fmt.Sprintf("set parent #%d #%d", n, parent)
	})
}

func (f *Fake) Edit(n int, title, body *string) error {
	return f.change(n, func(i *Issue) string {
		line := fmt.Sprintf("edit #%d", n)
		if title != nil {
			i.Title = *title
			line += fmt.Sprintf(" title %q", *title)
		}
		if body != nil {
			i.Body = *body
			line += fmt.Sprintf(" body %q", *body)
		}
		return line
	})
}

func (f *Fake) AddLabels(n int, labels []string) error {
	return f.change(n, func(i *Issue) string {
		f.createLabels(labels)
		for _, l := range labels {
			if !slices.Contains(i.Labels, l) {
				i.Labels = append(i.Labels, l)
			}
		}
		return fmt.Sprintf("add labels #%d %s", n, quoted(labels))
	})
}

func (f *Fake) EnsureLabels(labels []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.write(); err != nil {
		return nil, err
	}
	var created []string
	for _, l := range labels {
		if !f.labels[l] {
			created = append(created, l)
		}
	}
	f.createLabels(labels)
	return created, nil
}

func (f *Fake) RemoveLabels(n int, labels []string) error {
	return f.change(n, func(i *Issue) string {
		i.Labels = slices.DeleteFunc(i.Labels, func(l string) bool { return slices.Contains(labels, l) })
		return fmt.Sprintf("remove labels #%d %s", n, quoted(labels))
	})
}

func (f *Fake) Comment(n int, body string) error {
	return f.change(n, func(*Issue) string { return fmt.Sprintf("comment #%d %q", n, body) })
}

func (f *Fake) Close(n int, as State) error {
	return f.change(n, func(i *Issue) string {
		i.State, i.ClosedAt = as, time.Now().UTC()
		if as == Dropped {
			i.Reason = "not planned"
			return fmt.Sprintf("close #%d as not planned", n)
		}
		i.Reason = ""
		return fmt.Sprintf("close #%d as done", n)
	})
}

func (f *Fake) DropReason() string { return "not planned" }

func (f *Fake) Reopen(n int) error {
	return f.change(n, func(i *Issue) string {
		i.State, i.Reason, i.ClosedAt = Open, "", time.Time{}
		return fmt.Sprintf("reopen #%d", n)
	})
}

func (f *Fake) ParentRules() (ParentRules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return ParentRules{}, f.err
	}
	return f.rules, nil
}

func (f *Fake) Children(numbers []int) (map[int]Children, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := map[int]Children{}
	for _, n := range numbers {
		var c Children
		for _, i := range f.issues {
			if i.Parent == n {
				c.Numbers = append(c.Numbers, i.Number)
			}
		}
		slices.Sort(c.Numbers)
		out[n] = c
	}
	return out, nil
}

func (f *Fake) CheckParent(child, parent int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	for _, n := range []int{child, parent} {
		if p, ok := f.blocks[n]; ok && n != 0 {
			return &Refused{Problem: p}
		}
	}
	return nil
}

// change applies do to issue n and logs the line it returns.
func (f *Fake) change(n int, do func(i *Issue) string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.write(); err != nil {
		return err
	}
	i := f.issue(n)
	if i == nil {
		return fmt.Errorf("no issue #%d", n)
	}
	f.writes = append(f.writes, do(i))
	return nil
}

func (f *Fake) issue(n int) *Issue {
	for k := range f.issues {
		if f.issues[k].Number == n {
			return &f.issues[k]
		}
	}
	return nil
}

// createLabels adds the labels the repository lacks, logging each.
func (f *Fake) createLabels(labels []string) {
	for _, l := range labels {
		if !f.labels[l] {
			f.labels[l] = true
			f.writes = append(f.writes, fmt.Sprintf("create label %q", l))
		}
	}
}

func quoted(ss []string) string {
	q := make([]string, len(ss))
	for k, s := range ss {
		q[k] = fmt.Sprintf("%q", s)
	}
	return strings.Join(q, " ")
}
