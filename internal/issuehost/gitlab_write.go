package issuehost

import (
	"errors"
	"slices"
)

// glTypes are the work item types of a GitLab project and the child types each allows.
type glTypes struct {
	ids      map[string]string   // type name -> type id
	children map[string][]string // type name -> the type names it allows as children; nil when not reported
}

const (
	glTypesQuery = `query($path:ID!){currentUser{username} project(fullPath:$path){fullPath workItemTypes{nodes{id name ` +
		`widgetDefinitions{type ... on WorkItemWidgetDefinitionHierarchy{allowedChildTypes{nodes{name}}}}}}}}`
	// glTypeIDsQuery is for instances older than 16.7, which do not report widget definitions.
	glTypeIDsQuery = `query($path:ID!){currentUser{username} project(fullPath:$path){fullPath workItemTypes{nodes{id name}}}}`
)

// workItemTypes reads the project's work item types, once.
func (g *GitLab) workItemTypes() (*glTypes, error) {
	if g.types != nil || g.typesErr != nil {
		return g.types, g.typesErr
	}
	var project struct {
		WorkItemTypes struct {
			Nodes []struct {
				ID                string `json:"id"`
				Name              string `json:"name"`
				WidgetDefinitions []struct {
					Type              string `json:"type"`
					AllowedChildTypes struct {
						Nodes []struct {
							Name string `json:"name"`
						} `json:"nodes"`
					} `json:"allowedChildTypes"`
				} `json:"widgetDefinitions"`
			} `json:"nodes"`
		} `json:"workItemTypes"`
	}
	err := g.call(glTypesQuery, &project)
	reported := err == nil
	if _, old := errors.AsType[*graphQLError](err); old {
		err = g.call(glTypeIDsQuery, &project)
	}
	if err != nil {
		g.typesErr = err
		return nil, err
	}
	t := &glTypes{ids: map[string]string{}}
	if reported {
		t.children = map[string][]string{}
	}
	for _, n := range project.WorkItemTypes.Nodes {
		t.ids[n.Name] = n.ID
		for _, w := range n.WidgetDefinitions {
			if w.Type == "HIERARCHY" && t.children != nil {
				for _, c := range w.AllowedChildTypes.Nodes {
					t.children[n.Name] = append(t.children[n.Name], c.Name)
				}
			}
		}
	}
	g.types = t
	return t, nil
}

// glItemTypes are the work item types plandeck reads as issues.
var glItemTypes = []string{"Issue", "Task"}

// ParentRules reads what the project's work item types allow (ADR-0006): how many levels a tree of issues
// and GitLab tasks may have. An instance that cannot be asked, or does not report it, gets one level.
func (g *GitLab) ParentRules() (ParentRules, error) {
	rules := ParentRules{Host: "GitLab", Levels: 1}
	t, err := g.workItemTypes()
	if err != nil || t.children == nil {
		return rules, nil
	}
	var depth func(name string, seen []string) int
	depth = func(name string, seen []string) int {
		deepest := 0
		for _, c := range t.children[name] {
			if slices.Contains(glItemTypes, c) && !slices.Contains(seen, c) {
				deepest = max(deepest, 1+depth(c, append(seen, c)))
			}
		}
		return deepest
	}
	// Where no issue takes a child, CheckParent refuses the link itself.
	rules.Levels = max(1, depth("Issue", []string{"Issue"}))
	return rules, nil
}
