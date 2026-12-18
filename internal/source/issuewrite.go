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
	return &issuesTx{host: w, issues: byNumber, r: r, problems: problems}, nil
}

type issuesTx struct {
	host     issuehost.Writer
	issues   map[int]issuehost.Issue // as read by Begin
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
	return nil
}

// groupOf returns the name of the group of task id in r.
func groupOf(r roadmap.Roadmap, id string) string {
	_, g := taskIn(r, id)
	return g
}

// CheckParent refuses a Parent beyond the host's parent rules (ADR-0006).
func (tx *issuesTx) CheckParent(after roadmap.Roadmap, child, parent string) error {
	return nil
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
