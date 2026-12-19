package source

import (
	"fmt"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
)

// parentTree is what a check of the parent rules (ADR-0006) knows of a tree of tasks: the parent of each task
// and how many children each has. Writes and migrate check their trees with it alike.
type parentTree struct {
	parent   map[string]string
	children map[string]int
}

func newParentTree() parentTree {
	return parentTree{parent: map[string]string{}, children: map[string]int{}}
}

// beyond returns, one line each, what of the tasks ids the rules do not allow: those with more children than
// allowed, then those deeper below the top of their tree (level 0) than allowed.
func (t parentTree) beyond(rules issuehost.ParentRules, ids []string) []string {
	var lines []string
	if rules.Children > 0 {
		for _, id := range ids {
			if n := t.children[id]; n > rules.Children {
				lines = append(lines, fmt.Sprintf("%s allows %d children per parent: %s would have %d", rules.Host, rules.Children, id, n))
			}
		}
	}
	if rules.Levels > 0 {
		for _, id := range ids {
			switch level := t.level(id); {
			case level <= rules.Levels:
			case rules.Levels == 1:
				p := t.parent[id]
				lines = append(lines, fmt.Sprintf("%s allows one level: %s would be part of %s, which is part of %s", rules.Host, id, p, t.parent[p]))
			default:
				lines = append(lines, fmt.Sprintf("%s allows %d levels: %s would be at level %d", rules.Host, rules.Levels, id, level))
			}
		}
	}
	return lines
}

// level returns how many parents task id has above it.
func (t parentTree) level(id string) int {
	level := 0
	seen := map[string]bool{id: true}
	for p := t.parent[id]; p != "" && !seen[p]; p = t.parent[p] {
		seen[p] = true
		level++
	}
	return level
}
