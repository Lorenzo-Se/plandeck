// Package issuehost talks to the host of an issue source: GitHub or GitLab (ADR-0003). An issue host
// offers domain-level operations; each adapter owns the differences of its host.
package issuehost

import "time"

// State is where an issue stands, in the issue source's terms.
type State string

const (
	Open    State = "open"
	Closed  State = "closed"  // closed as done
	Dropped State = "dropped" // closed without being done
)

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

// Host is the issue host of one repository.
type Host interface {
	// Issues returns every open issue and every issue closed at or after since, ordered by number.
	Issues(since time.Time) ([]Issue, error)
	// Lookup returns the issues with the given numbers, ordered by number. Numbers that name no issue
	// (unknown, or a pull request) are left out.
	Lookup(numbers []int) ([]Issue, error)
}
