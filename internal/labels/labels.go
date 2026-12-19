// Package labels is the label vocabulary of the issue source (ADR-0002): the labels that hold a task's
// Group, its Dependencies and its running state, and the label that marks a Dropped issue where the host
// has no close reason (GitLab). The issue source reads and writes them; the hosts color them.
package labels

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	// Running marks a running task.
	Running = "running"
	// Wontfix marks a closed GitLab issue as Dropped; GitLab matches it in any case.
	Wontfix = "wontfix"

	groupPrefix = "group:"
)

// Kind is the kind of a Dependency label.
type Kind string

const (
	Needs Kind = "needs" // a technical Dependency
	After Kind = "after" // an order by decision
)

// Kinds are the Dependency kinds in the order plandeck writes them.
var Kinds = []Kind{Needs, After}

// Group returns the label of the Group name.
func Group(name string) string { return groupPrefix + name }

// GroupName returns the Group a group: label names, trimmed; ok is false for any other label.
func GroupName(label string) (name string, ok bool) {
	name, ok = strings.CutPrefix(label, groupPrefix)
	return strings.TrimSpace(name), ok
}

// IsGroup reports whether label is a group: label.
func IsGroup(label string) bool { return strings.HasPrefix(label, groupPrefix) }

// Dependencies returns the labels of the Dependencies of kind on the tasks ids ("#2").
func Dependencies(kind Kind, ids []string) []string {
	var out []string
	for _, id := range ids {
		out = append(out, string(kind)+":"+id)
	}
	return out
}

var dependency = regexp.MustCompile(`^(needs|after):#([1-9][0-9]*)$`)

// Dependency reads a needs:#n or after:#n label. A label that starts like one but has another form gives
// its kind and ok false; any other label gives kind "".
func Dependency(label string) (kind Kind, n int, ok bool) {
	m := dependency.FindStringSubmatch(label)
	if m == nil {
		for _, k := range Kinds {
			if strings.HasPrefix(label, string(k)+":") {
				return k, 0, false
			}
		}
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	return Kind(m[1]), n, err == nil
}

// Color is the color of a label plandeck creates, by its kind, as six hex digits.
func Color(label string) string {
	switch {
	case strings.HasPrefix(label, string(Needs)+":"), strings.HasPrefix(label, string(After)+":"):
		return "c5def5"
	case IsGroup(label):
		return "bfd4f2"
	case label == Running:
		return "fbca04"
	}
	return "ededed"
}
