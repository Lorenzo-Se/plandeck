// Package issuehost talks to the host of an issue source: GitHub or GitLab (ADR-0003). An issue host
// offers domain-level operations; each adapter owns the differences of its host.
package issuehost

import (
	"slices"
	"time"
)

// State is where an issue stands, in the issue source's terms.
type State string

const (
	Open    State = "open"
	Closed  State = "closed"  // closed as done
	Dropped State = "dropped" // closed without being done
)

// DuplicateReason is the Reason of an issue the host closed as a duplicate of another, which is Dropped on
// both hosts (ADR-0002).
const DuplicateReason = "a duplicate"

// Issue is one issue of the host. Pull requests are never issues.
type Issue struct {
	Number   int
	Title    string
	Body     string
	URL      string
	State    State
	Reason   string    // why a Dropped issue was closed, as in "closed as not planned"
	Labels   []string  // label names as on the host
	ClosedAt time.Time // zero while open
	// Parent is the number of the issue this one is part of, in the host's own parent link (ADR-0006);
	// 0 for none, and for a parent outside the repository.
	Parent int
	// OutsideParent names a parent outside the repository, as "owner/repo#12"; "" for none.
	OutsideParent string
}

// Draft is a new issue.
type Draft struct {
	Title, Body string
	Labels      []string // created on the host when missing
	Parent      int      // the issue the new one is part of from the start; 0 for none
}

// ParentRules are the limits of the host's parent link (ADR-0006). They hold for writes only: what the host
// already holds is read as it is.
type ParentRules struct {
	Host     string // the host's name for refusals, as in "GitHub allows 8 levels"
	Levels   int    // how many levels of Parents a tree may have below its top issue; 0 = no limit
	Children int    // how many children one Parent may have; 0 = no limit
}

// SortByNumber orders issues by number.
func SortByNumber(issues []Issue) {
	slices.SortFunc(issues, func(a, b Issue) int { return a.Number - b.Number })
}

// ByNumber returns issues by their numbers.
func ByNumber(issues []Issue) map[int]Issue {
	m := make(map[int]Issue, len(issues))
	for _, i := range issues {
		m[i.Number] = i
	}
	return m
}

// Host is the issue host of one repository. Each write operation changes the host at once; a failed one
// changes nothing.
type Host interface {
	// Issues returns every open issue and every issue closed at or after since, ordered by number.
	Issues(since time.Time) ([]Issue, error)
	// Lookup returns the issues with the given numbers, ordered by number. Numbers that name no issue
	// (unknown, or a pull request) are left out.
	Lookup(numbers []int) ([]Issue, error)
	// Create opens a new issue and returns its number. A Parent is set in the same call, so the issue never
	// exists without it.
	Create(d Draft) (int, error)
	// SetParent makes parent the Parent of issue n, replacing the one it has; 0 removes it.
	SetParent(n, parent int) error
	// Edit changes the title and the body of issue n; nil leaves one as it is.
	Edit(n int, title, body *string) error
	// AddLabels adds labels to issue n, creating those the repository lacks.
	AddLabels(n int, labels []string) error
	// EnsureLabels creates those of labels the repository lacks and returns them, in the order given.
	EnsureLabels(labels []string) (created []string, err error)
	// RemoveLabels takes labels off issue n.
	RemoveLabels(n int, labels []string) error
	// Comment posts a comment on issue n.
	Comment(n int, body string) error
	// Close closes issue n as done (Closed) or as not done (Dropped).
	Close(n int, as State) error
	// DropReason is the Reason of an issue Close(n, Dropped) closed, as in "closed as not planned".
	DropReason() string
	// Reopen opens a closed issue n again.
	Reopen(n int) error
	// ParentRules returns the limits of the host's parent link for this repository.
	ParentRules() (ParentRules, error)
	// Children returns the children each issue of numbers has on the host, in every state, also those
	// closed long ago. A number that names no issue has none.
	Children(numbers []int) (map[int]Children, error)
	// CheckParent tells whether the host can make parent the Parent of issue child (0: a new issue) without
	// losing anything: nil when it can, a *Refused naming what is in the way when it cannot, any other error
	// when it could not tell. It writes nothing.
	CheckParent(child, parent int) error
}

// Children are the children of one issue in the host's parent link.
type Children struct {
	Numbers []int // those in the repository, ordered by number
	Outside int   // how many are in other repositories
}

// Count is how many children there are.
func (c Children) Count() int { return len(c.Numbers) + c.Outside }

// Refused is a write the host cannot perform; Problem is a complete line naming what is in the way.
type Refused struct {
	Problem string
}

func (r *Refused) Error() string { return r.Problem }
