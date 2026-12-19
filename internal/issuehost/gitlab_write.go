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

	"github.com/Lorenzo-Se/plandeck/internal/labels"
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
		// The title filter may match more than the title itself; an exact match wins over one in another case.
		nd.labels[l] = ""
		for _, f := range found.Nodes {
			if f.Title == l || strings.EqualFold(f.Title, l) && nd.labels[l] == "" {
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
func (g *GitLab) labelIDs(nd glNode, names []string) ([]string, error) {
	var ids []string
	for _, l := range names {
		id := nd.labels[l]
		if id == "" {
			var created struct {
				Label *struct {
					ID string `json:"id"`
				} `json:"label"`
			}
			err := g.mutate("labelCreate", "LabelCreateInput", "label{id}",
				map[string]any{"projectPath": g.path, "title": l, "color": "#" + labels.Color(l)}, &created)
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

const glChildrenQuery = `query($path:ID!,$iids:[String!]){currentUser{username} project(fullPath:$path){fullPath ` +
	`workItems(first:100,iids:$iids,types:[ISSUE,TASK]){nodes{iid widgets{type ` +
	`... on WorkItemWidgetHierarchy{children(first:100){nodes{iid namespace{fullPath}}}}}}}}}`

// Children reads the children of numbers, a batch at a time; of one with more than 100 children it reads the
// first 100.
func (g *GitLab) Children(numbers []int) (map[int]Children, error) {
	out := map[int]Children{}
	for _, n := range numbers {
		out[n] = Children{}
	}
	for chunk := range slices.Chunk(numbers, glLookupBatch) {
		iids := make([]string, len(chunk))
		for k, n := range chunk {
			iids[k] = strconv.Itoa(n)
		}
		list, err := json.Marshal(iids)
		if err != nil {
			return nil, err
		}
		var project struct {
			FullPath  string `json:"fullPath"`
			WorkItems struct {
				Nodes []struct {
					IID     string `json:"iid"`
					Widgets []struct {
						Type     string `json:"type"`
						Children struct {
							Nodes []struct {
								IID       string `json:"iid"`
								Namespace struct {
									FullPath string `json:"fullPath"`
								} `json:"namespace"`
							} `json:"nodes"`
						} `json:"children"`
					} `json:"widgets"`
				} `json:"nodes"`
			} `json:"workItems"`
		}
		if err := g.call(glChildrenQuery, &project, "-F", "iids="+string(list)); err != nil {
			return nil, err
		}
		for _, w := range project.WorkItems.Nodes {
			n, _ := strconv.Atoi(w.IID)
			var c Children
			for _, wd := range w.Widgets {
				for _, k := range wd.Children.Nodes {
					if i, err := strconv.Atoi(k.IID); err == nil && strings.EqualFold(k.Namespace.FullPath, project.FullPath) {
						c.Numbers = append(c.Numbers, i)
					} else {
						c.Outside++
					}
				}
			}
			slices.Sort(c.Numbers)
			out[n] = c
		}
	}
	return out, nil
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

// CheckParent refuses what GitLab cannot store, or what it would lose, before anything is written: a Parent
// whose type takes no GitLab task, and an issue that cannot become a GitLab task because it has children,
// has a parent outside the project, or holds data the task type has no place for.
func (g *GitLab) CheckParent(child, parent int) error {
	_, _, err := g.checkParent(child, parent)
	return err
}

// checkParent is CheckParent; it also returns what it read, and whether child must become a GitLab task.
func (g *GitLab) checkParent(child, parent int) (glNode, bool, error) {
	types, err := g.workItemTypes()
	if err != nil {
		return glNode{}, false, err
	}
	numbers := []int{parent}
	if child != 0 {
		numbers = append(numbers, child)
	}
	nd, err := g.resolve(numbers, nil)
	if err != nil {
		return glNode{}, false, err
	}
	if err := types.canParent(parent, nd.items[parent]); err != nil {
		return glNode{}, false, err
	}
	if child == 0 || nd.items[child].Type == "Task" {
		return nd, false, nil
	}
	it := nd.items[child]
	inTheWay := func(format string, args ...any) error {
		return &Refused{Problem: fmt.Sprintf("#%d cannot become a GitLab task: ", child) + fmt.Sprintf(format, args...)}
	}
	if it.HasChildren {
		ids := make([]string, len(it.Children))
		for k, c := range it.Children {
			ids[k] = "#" + strconv.Itoa(c)
		}
		return glNode{}, false, inTheWay("it has children %s", strings.Join(ids, ", "))
	}
	if it.OutsideParent != "" {
		return glNode{}, false, inTheWay("it is part of %s (outside this project)", it.OutsideParent)
	}
	lost, unchecked, err := g.conversionLoss(child, it.Type, types.ids["Task"])
	if _, old := errors.AsType[*graphQLError](err); old {
		return glNode{}, false, inTheWay("GitLab does not tell which of its data the change would drop")
	}
	if err != nil {
		return glNode{}, false, err
	}
	if len(lost) > 0 {
		return glNode{}, false, inTheWay("it would lose its %s", and(lost))
	}
	if len(unchecked) > 0 {
		return glNode{}, false, inTheWay("plandeck cannot tell whether it would lose its %s", and(unchecked))
	}
	return nd, true, nil
}

// glLossWidgets are the widgets plandeck can check for data GitLab would drop when an item changes type:
// their name in refusals, the fragment that reads them, and whether a read widget holds data.
var glLossWidgets = map[string]struct {
	name, fragment string
	holds          func(raw json.RawMessage) bool
}{
	"DESIGNS": {"designs", `... on WorkItemWidgetDesigns{designCollection{designs(first:1){nodes{id}}}}`, func(raw json.RawMessage) bool {
		var w struct {
			DesignCollection *struct {
				Designs struct {
					Nodes []json.RawMessage `json:"nodes"`
				} `json:"designs"`
			} `json:"designCollection"`
		}
		return json.Unmarshal(raw, &w) != nil || w.DesignCollection != nil && len(w.DesignCollection.Designs.Nodes) > 0
	}},
	"ERROR_TRACKING": {"error tracking", `... on WorkItemWidgetErrorTracking{identifier}`, func(raw json.RawMessage) bool {
		var w struct {
			Identifier json.RawMessage `json:"identifier"`
		}
		return json.Unmarshal(raw, &w) != nil || len(w.Identifier) > 0 && string(w.Identifier) != "null"
	}},
	"HEALTH_STATUS": {"health status", `... on WorkItemWidgetHealthStatus{healthStatus}`, func(raw json.RawMessage) bool {
		var w struct {
			HealthStatus *string `json:"healthStatus"`
		}
		return json.Unmarshal(raw, &w) != nil || w.HealthStatus != nil
	}},
	"VULNERABILITIES": {"vulnerabilities", `... on WorkItemWidgetVulnerabilities{relatedVulnerabilities{count}}`, func(raw json.RawMessage) bool {
		var w struct {
			RelatedVulnerabilities *struct {
				Count int `json:"count"`
			} `json:"relatedVulnerabilities"`
		}
		return json.Unmarshal(raw, &w) != nil || w.RelatedVulnerabilities != nil && w.RelatedVulnerabilities.Count > 0
	}},
}

const glUnavailableQuery = `query($path:ID!,$target:WorkItemsTypeID!){currentUser{username} project(fullPath:$path){fullPath ` +
	`workItemTypes{nodes{name unavailableWidgetsOnConversion(target:$target){type}}}}}`

// conversionLoss returns the widgets of item n (of type from) that hold data GitLab would drop when n became
// of type target, and the widgets GitLab would drop that plandeck cannot check, by their names in refusals.
func (g *GitLab) conversionLoss(n int, from, target string) (lost, unchecked []string, err error) {
	var types struct {
		WorkItemTypes struct {
			Nodes []struct {
				Name        string `json:"name"`
				Unavailable []struct {
					Type string `json:"type"`
				} `json:"unavailableWidgetsOnConversion"`
			} `json:"nodes"`
		} `json:"workItemTypes"`
	}
	if err := g.call(glUnavailableQuery, &types, "-f", "target="+target); err != nil {
		return nil, nil, err
	}
	var fragments []string
	for _, t := range types.WorkItemTypes.Nodes {
		if t.Name != from {
			continue
		}
		for _, w := range t.Unavailable {
			if lw, ok := glLossWidgets[w.Type]; ok {
				fragments = append(fragments, lw.fragment)
			} else {
				unchecked = append(unchecked, strings.ToLower(strings.ReplaceAll(w.Type, "_", " ")))
			}
		}
	}
	if len(fragments) == 0 {
		return nil, unchecked, nil
	}
	query := `query($path:ID!,$iids:[String!]){currentUser{username} project(fullPath:$path){fullPath ` +
		`workItems(first:1,iids:$iids,types:[ISSUE,TASK]){nodes{iid widgets{type ` + strings.Join(fragments, " ") + `}}}}}`
	var items struct {
		WorkItems struct {
			Nodes []struct {
				Widgets []json.RawMessage `json:"widgets"`
			} `json:"nodes"`
		} `json:"workItems"`
	}
	if err := g.call(query, &items, "-F", fmt.Sprintf(`iids=["%d"]`, n)); err != nil {
		return nil, nil, err
	}
	if len(items.WorkItems.Nodes) == 0 {
		return nil, nil, fmt.Errorf("no issue #%d in GitLab project %s/%s", n, g.host, g.path)
	}
	for _, raw := range items.WorkItems.Nodes[0].Widgets {
		var w struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &w)
		if lw, ok := glLossWidgets[w.Type]; ok && lw.holds(raw) && !slices.Contains(lost, lw.name) {
			lost = append(lost, lw.name)
		}
	}
	return lost, unchecked, nil
}

// and joins names as "a, b and c".
func and(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// SetParent makes parent the Parent of issue n, turning an issue into a GitLab task first; 0 removes the
// Parent and leaves a GitLab task a task.
func (g *GitLab) SetParent(n, parent int) error {
	if parent == 0 {
		nd, err := g.resolve([]int{n}, nil)
		if err != nil {
			return err
		}
		if nd.items[n].Parent == 0 {
			return nil
		}
		return g.update(nd.items[n].ID, map[string]any{"hierarchyWidget": map[string]any{"parentId": nil}})
	}
	nd, convert, err := g.checkParent(n, parent)
	if err != nil {
		return err
	}
	if convert {
		in := map[string]any{"id": nd.items[n].ID, "workItemTypeId": g.types.ids["Task"]}
		if err := g.mutate("workItemConvert", "WorkItemConvertInput", "workItem{id}", in, nil); err != nil {
			return err
		}
	}
	return g.update(nd.items[n].ID, map[string]any{"hierarchyWidget": map[string]any{"parentId": nd.items[parent].ID}})
}

// update runs workItemUpdate on the work item id with the fields of in.
func (g *GitLab) update(id string, in map[string]any) error {
	in["id"] = id
	return g.mutate("workItemUpdate", "WorkItemUpdateInput", "workItem{id}", in, nil)
}

func (g *GitLab) Edit(n int, title, body *string) error {
	nd, err := g.resolve([]int{n}, nil)
	if err != nil {
		return err
	}
	in := map[string]any{}
	if title != nil {
		in["title"] = *title
	}
	if body != nil {
		in["descriptionWidget"] = map[string]any{"description": *body}
	}
	return g.update(nd.items[n].ID, in)
}

func (g *GitLab) AddLabels(n int, labels []string) error {
	nd, err := g.resolve([]int{n}, labels)
	if err != nil {
		return err
	}
	ids, err := g.labelIDs(nd, labels)
	if err != nil {
		return err
	}
	return g.update(nd.items[n].ID, map[string]any{"labelsWidget": labelChange(ids, nil)})
}

func (g *GitLab) EnsureLabels(labels []string) ([]string, error) {
	nd, err := g.resolve(nil, labels)
	if err != nil {
		return nil, err
	}
	missing := missingLabels(nd.labels, labels)
	if _, err := g.labelIDs(nd, missing); err != nil {
		return nil, err
	}
	return missing, nil
}

func (g *GitLab) RemoveLabels(n int, labels []string) error {
	nd, err := g.resolve([]int{n}, nil)
	if err != nil {
		return err
	}
	ids := carried(nd.items[n], func(title string) bool { return slices.Contains(labels, title) })
	if len(ids) == 0 {
		return nil
	}
	return g.update(nd.items[n].ID, map[string]any{"labelsWidget": labelChange(nil, ids)})
}

// carried returns the ids of the labels of it whose title matches, in title order.
func carried(it glItem, match func(title string) bool) []string {
	var titles []string
	for title := range it.Labels {
		if match(title) {
			titles = append(titles, title)
		}
	}
	slices.Sort(titles)
	ids := make([]string, len(titles))
	for k, title := range titles {
		ids[k] = it.Labels[title]
	}
	return ids
}

// labelChange is the labels widget input that adds and removes labels by id; GitLab wants both lists.
func labelChange(add, remove []string) map[string]any {
	return map[string]any{"addLabelIds": append([]string{}, add...), "removeLabelIds": append([]string{}, remove...)}
}

func (g *GitLab) Comment(n int, body string) error {
	nd, err := g.resolve([]int{n}, nil)
	if err != nil {
		return err
	}
	return g.mutate("createNote", "CreateNoteInput", "note{id}", map[string]any{"noteableId": nd.items[n].ID, "body": body}, nil)
}

// isWontfix matches the label that marks a closed GitLab issue as Dropped, in any case.
func isWontfix(title string) bool { return strings.EqualFold(title, labels.Wontfix) }

// Close closes issue n; GitLab has no close reason, so a Dropped issue also gets the wontfix label, in the
// same call.
func (g *GitLab) Close(n int, as State) error {
	var add []string
	if as == Dropped {
		add = []string{labels.Wontfix}
	}
	nd, err := g.resolve([]int{n}, add)
	if err != nil {
		return err
	}
	in := map[string]any{"stateEvent": "CLOSE"}
	if as == Dropped && len(carried(nd.items[n], isWontfix)) == 0 {
		ids, err := g.labelIDs(nd, add)
		if err != nil {
			return err
		}
		in["labelsWidget"] = labelChange(ids, nil)
	}
	return g.update(nd.items[n].ID, in)
}

func (g *GitLab) DropReason() string { return labels.Wontfix }

// Reopen opens issue n again and takes away wontfix, which would make it Dropped once closed again.
func (g *GitLab) Reopen(n int) error {
	nd, err := g.resolve([]int{n}, nil)
	if err != nil {
		return err
	}
	in := map[string]any{"stateEvent": "REOPEN"}
	if ids := carried(nd.items[n], isWontfix); len(ids) > 0 {
		in["labelsWidget"] = labelChange(nil, ids)
	}
	return g.update(nd.items[n].ID, in)
}
