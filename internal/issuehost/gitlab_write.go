package issuehost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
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

// glItem is what a write knows of an issue or GitLab task.
type glItem struct {
	ID            string            // global id, gid://gitlab/WorkItem/<n>
	Type          string            // work item type name, Issue or Task
	Labels        map[string]string // title -> id of the labels it carries
	HasChildren   bool
	Children      []int  // numbers of (some of) its children
	Parent        int    // its Parent in the project; 0 for none
	OutsideParent string // its parent outside the project, as "group&12"
}

// glNode is what a write knows of the project: the items it names and the ids of labels ("" for a label
// the project and its groups lack).
type glNode struct {
	items  map[int]glItem
	labels map[string]string
}

const glItemFields = `id iid workItemType{name} widgets{type ` +
	`... on WorkItemWidgetLabels{labels(first:100){nodes{id title}}} ` +
	`... on WorkItemWidgetHierarchy{hasChildren children(first:20){nodes{iid}} parent{iid workItemType{name} namespace{fullPath}}}}`

// resolve reads the items numbers and the ids of labels in one query.
func (g *GitLab) resolve(numbers []int, labels []string) (glNode, error) {
	nd := glNode{items: map[int]glItem{}, labels: map[string]string{}}
	if len(numbers) == 0 && len(labels) == 0 {
		return nd, nil
	}
	var vars, fields strings.Builder
	var values []string
	if len(numbers) > 0 {
		iids := make([]string, len(numbers))
		for k, n := range numbers {
			iids[k] = strconv.Itoa(n)
		}
		list, _ := json.Marshal(iids)
		vars.WriteString(",$iids:[String!]")
		values = append(values, "-F", "iids="+string(list))
		fields.WriteString(` workItems(first:100,iids:$iids,types:[ISSUE,TASK]){nodes{` + glItemFields + `}}`)
	}
	for k, l := range labels {
		fmt.Fprintf(&vars, ",$l%d:String!", k)
		values = append(values, "-f", fmt.Sprintf("l%d=%s", k, l))
		fmt.Fprintf(&fields, " l%d:labels(title:$l%d,includeAncestorGroups:true,first:20){nodes{id title}}", k, k)
	}
	query := `query($path:ID!` + vars.String() + `){currentUser{username} project(fullPath:$path){fullPath` + fields.String() + `}}`
	var project map[string]json.RawMessage
	if err := g.call(query, &project, values...); err != nil {
		return glNode{}, err
	}
	var fullPath string
	_ = json.Unmarshal(project["fullPath"], &fullPath)
	if raw, ok := project["workItems"]; ok {
		var items struct {
			Nodes []glWriteItem `json:"nodes"`
		}
		if err := json.Unmarshal(raw, &items); err != nil {
			return glNode{}, fmt.Errorf("glab api graphql: unexpected answer: %w", err)
		}
		for _, w := range items.Nodes {
			n, it := w.item(fullPath)
			nd.items[n] = it
		}
	}
	for _, n := range numbers {
		if _, ok := nd.items[n]; !ok {
			return glNode{}, fmt.Errorf("no issue #%d in GitLab project %s/%s", n, g.host, g.path)
		}
	}
	for k, l := range labels {
		var found struct {
			Nodes []struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"nodes"`
		}
		_ = json.Unmarshal(project[fmt.Sprintf("l%d", k)], &found)
		nd.labels[l] = ""
		for _, f := range found.Nodes {
			if f.Title == l {
				nd.labels[l] = f.ID
			}
		}
	}
	return nd, nil
}

// glWriteItem is an issue or GitLab task as the resolve query returns it.
type glWriteItem struct {
	ID           string `json:"id"`
	IID          string `json:"iid"`
	WorkItemType struct {
		Name string `json:"name"`
	} `json:"workItemType"`
	Widgets []struct {
		Type   string `json:"type"`
		Labels struct {
			Nodes []struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"nodes"`
		} `json:"labels"`
		HasChildren bool `json:"hasChildren"`
		Children    struct {
			Nodes []struct {
				IID string `json:"iid"`
			} `json:"nodes"`
		} `json:"children"`
		Parent *struct {
			IID          string `json:"iid"`
			WorkItemType struct {
				Name string `json:"name"`
			} `json:"workItemType"`
			Namespace struct {
				FullPath string `json:"fullPath"`
			} `json:"namespace"`
		} `json:"parent"`
	} `json:"widgets"`
}

// item maps the work item of project and returns its number.
func (w glWriteItem) item(project string) (int, glItem) {
	n, _ := strconv.Atoi(w.IID)
	it := glItem{ID: w.ID, Type: w.WorkItemType.Name, Labels: map[string]string{}}
	for _, wd := range w.Widgets {
		switch wd.Type {
		case "LABELS":
			for _, l := range wd.Labels.Nodes {
				it.Labels[l.Title] = l.ID
			}
		case "HIERARCHY":
			it.HasChildren = wd.HasChildren
			for _, c := range wd.Children.Nodes {
				if k, err := strconv.Atoi(c.IID); err == nil {
					it.Children = append(it.Children, k)
				}
			}
			if p := wd.Parent; p != nil {
				if strings.EqualFold(p.Namespace.FullPath, project) {
					it.Parent, _ = strconv.Atoi(p.IID)
				} else {
					sep := "#"
					if p.WorkItemType.Name == "Epic" {
						sep = "&"
					}
					it.OutsideParent = p.Namespace.FullPath + sep + p.IID
				}
			}
		}
	}
	return n, it
}

// labelIDs returns the ids of labels, creating those the project and its groups lack.
func (g *GitLab) labelIDs(nd glNode, labels []string) ([]string, error) {
	var ids []string
	for _, l := range labels {
		id := nd.labels[l]
		if id == "" {
			var created struct {
				Label *struct {
					ID string `json:"id"`
				} `json:"label"`
			}
			err := g.mutate("labelCreate", "LabelCreateInput", "label{id}",
				map[string]any{"projectPath": g.path, "title": l, "color": "#" + labelColor(l)}, &created)
			if err != nil {
				return nil, err
			}
			if created.Label == nil || created.Label.ID == "" {
				return nil, fmt.Errorf("glab api graphql: label %q not created", l)
			}
			id = created.Label.ID
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (g *GitLab) Create(d Draft) (int, error) {
	types, err := g.workItemTypes()
	if err != nil {
		return 0, err
	}
	var numbers []int
	if d.Parent != 0 {
		numbers = append(numbers, d.Parent)
	}
	nd, err := g.resolve(numbers, d.Labels)
	if err != nil {
		return 0, err
	}
	in := map[string]any{"namespacePath": g.path, "title": d.Title, "workItemTypeId": types.ids["Issue"]}
	if d.Parent != 0 {
		// A GitLab task is created already under its Parent: it never exists without it.
		if err := types.canParent(d.Parent, nd.items[d.Parent]); err != nil {
			return 0, err
		}
		in["workItemTypeId"] = types.ids["Task"]
		in["hierarchyWidget"] = map[string]any{"parentId": nd.items[d.Parent].ID}
	}
	if d.Body != "" {
		in["descriptionWidget"] = map[string]any{"description": d.Body}
	}
	if len(d.Labels) > 0 {
		ids, err := g.labelIDs(nd, d.Labels)
		if err != nil {
			return 0, err
		}
		in["labelsWidget"] = map[string]any{"labelIds": ids}
	}
	var created struct {
		WorkItem *struct {
			IID string `json:"iid"`
		} `json:"workItem"`
	}
	if err := g.mutate("workItemCreate", "WorkItemCreateInput", "workItem{iid}", in, &created); err != nil {
		return 0, err
	}
	if created.WorkItem == nil {
		return 0, fmt.Errorf("glab api graphql: issue %q not created", d.Title)
	}
	n, err := strconv.Atoi(created.WorkItem.IID)
	if err != nil {
		return 0, fmt.Errorf("glab api graphql: unexpected iid %q", created.WorkItem.IID)
	}
	return n, nil
}

// canParent refuses a Parent whose type takes no GitLab task as child. Types the instance does not report
// are left to GitLab.
func (t *glTypes) canParent(n int, parent glItem) error {
	if t.children == nil || slices.Contains(t.children[parent.Type], "Task") {
		return nil
	}
	return &Refused{Problem: fmt.Sprintf("GitLab allows no task under #%d, a GitLab %s", n, strings.ToLower(parent.Type))}
}

// mutate runs the GraphQL mutation name with the input in (of GraphQL type inType) and decodes its payload,
// which selects fields besides errors, into payload (nil: not decoded). A payload with errors failed.
func (g *GitLab) mutate(name, inType, fields string, in map[string]any, payload any) error {
	var input bytes.Buffer
	enc := json.NewEncoder(&input)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(in); err != nil {
		return err
	}
	query := `mutation($in:` + inType + `!){m:` + name + `(input:$in){errors ` + fields + `}}`
	// -F reads a value that starts with { as JSON.
	out, err := g.run("glab", "api", "graphql", "--hostname", g.host, "-f", "query="+query, "-F", "in="+strings.TrimSpace(input.String()))
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("glab not installed: install the GitLab CLI from https://gitlab.com/gitlab-org/cli and run %s", g.login())
	}
	var resp struct {
		Data struct {
			M json.RawMessage `json:"m"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	jerr := json.Unmarshal(out, &resp)
	if err != nil && (jerr != nil || len(resp.Errors) == 0) {
		if ee, ok := errors.AsType[*ExitError](err); ok {
			return fmt.Errorf("glab api graphql failed: %s", glabMessage(ee.Stderr))
		}
		return fmt.Errorf("glab api graphql failed: %w", err)
	}
	if jerr != nil {
		return fmt.Errorf("glab api graphql: unexpected answer: %w", jerr)
	}
	if len(resp.Errors) > 0 {
		return fmt.Errorf("glab api graphql failed: %s", resp.Errors[0].Message)
	}
	var m struct {
		Errors []string `json:"errors"`
	}
	if len(resp.Data.M) == 0 || string(resp.Data.M) == "null" || json.Unmarshal(resp.Data.M, &m) != nil {
		return fmt.Errorf("glab api graphql: unexpected answer to %s", name)
	}
	if len(m.Errors) > 0 {
		return fmt.Errorf("GitLab refused %s: %s", name, strings.Join(m.Errors, "; "))
	}
	if payload == nil {
		return nil
	}
	return json.Unmarshal(resp.Data.M, payload)
}
