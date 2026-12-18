package issuehost

import (
	"slices"
	"sync"
	"time"
)

// Fake is an issue host in memory, for tests of everything above the adapters. It answers like a real host:
// Issues honours the closed-date window and Lookup leaves out numbers it does not hold.
type Fake struct {
	mu     sync.Mutex
	issues []Issue
	err    error
}

// NewFake returns a host that holds issues.
func NewFake(issues ...Issue) *Fake {
	return &Fake{issues: slices.Clone(issues)}
}

// Fail makes every later call fail with err, as when gh is missing or offline; nil heals it.
func (f *Fake) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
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
