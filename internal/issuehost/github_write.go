package issuehost

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/labels"
)

// Every write first resolves the node ids it needs in one query, then runs its mutations. Mutations name
// every node by id; they never send owner and name.

// ghResolved is what a write knows of the repository: node ids of issues (with the id of their parent) and of
// labels.
type ghResolved struct {
	repo   string
	issues map[int]ghNode
	labels map[string]string // label name -> id; "" when the repository lacks the label
}

type ghNode struct {
	ID     string `json:"id"`
	Parent *struct {
		ID string `json:"id"`
	} `json:"parent"`
}

// resolve reads the node ids of the repository, of the issues numbers and of the labels.
func (g *GitHub) resolve(numbers []int, labels []string) (ghResolved, error) {
	var vars, fields strings.Builder
	var values []string
	for k, l := range labels {
		fmt.Fprintf(&vars, ",$l%d:String!", k)
		values = append(values, "-f", fmt.Sprintf("l%d=%s", k, l))
	}
	for _, n := range numbers {
		fmt.Fprintf(&fields, " i%d:issue(number:%d){id parent{id}}", n, n)
	}
	for k := range labels {
		fmt.Fprintf(&fields, " l%d:label(name:$l%d){id}", k, k)
	}
	query := `query($owner:String!,$name:String!` + vars.String() + `){repository(owner:$owner,name:$name){id` + fields.String() + `}}`
	var resp struct {
		Data struct {
			Repository map[string]json.RawMessage `json:"repository"`
		} `json:"data"`
		Errors []ghError `json:"errors"`
	}
	if err := g.query(query, &resp, values...); err != nil {
		return ghResolved{}, err
	}
	var others []ghError
	for _, e := range resp.Errors {
		if e.Type == "NOT_FOUND" && len(e.Path) == 2 && strings.HasPrefix(e.Path[1], "i") {
			return ghResolved{}, fmt.Errorf("no issue #%s in %s", strings.TrimPrefix(e.Path[1], "i"), g.repo())
		}
		others = append(others, e)
	}
	repo := resp.Data.Repository
	if len(others) > 0 || repo == nil {
		return ghResolved{}, g.failed(others)
	}
	nd := ghResolved{issues: map[int]ghNode{}, labels: map[string]string{}}
	if err := json.Unmarshal(repo["id"], &nd.repo); err != nil {
		return ghResolved{}, fmt.Errorf("gh api graphql: unexpected answer: %w", err)
	}
	for _, n := range numbers {
		var i *ghNode
		if err := json.Unmarshal(repo[fmt.Sprintf("i%d", n)], &i); err != nil || i == nil {
			return ghResolved{}, fmt.Errorf("no issue #%d in %s", n, g.repo())
		}
		nd.issues[n] = *i
	}
	for k, l := range labels {
		var lb *struct {
			ID string `json:"id"`
		}
		if raw, ok := repo[fmt.Sprintf("l%d", k)]; ok && json.Unmarshal(raw, &lb) == nil && lb != nil {
			nd.labels[l] = lb.ID
		} else {
			nd.labels[l] = ""
		}
	}
	return nd, nil
}

// labelIDs returns the ids of labels, creating those the repository lacks.
func (g *GitHub) labelIDs(nd ghResolved, names []string) ([]string, error) {
	return labelIDs(nd.labels, names, func(l string) (string, error) {
		var resp struct {
			Data struct {
				CreateLabel *struct {
					Label struct {
						ID string `json:"id"`
					} `json:"label"`
				} `json:"createLabel"`
			} `json:"data"`
		}
		err := g.mutate(`mutation($repo:ID!,$label:String!,$color:String!){createLabel(input:{repositoryId:$repo,name:$label,color:$color}){label{id}}}`,
			&resp, "-f", "repo="+nd.repo, "-f", "label="+l, "-f", "color="+labels.Color(l))
		if err != nil {
			return "", err
		}
		if resp.Data.CreateLabel == nil || resp.Data.CreateLabel.Label.ID == "" {
			return "", fmt.Errorf("gh api graphql: label %q not created", l)
		}
		return resp.Data.CreateLabel.Label.ID, nil
	})
}

// labelIDs returns the ids of names: the one known holds (name -> id, "" for a label the host lacks), or else
// the one create gives the label it creates.
func labelIDs(known map[string]string, names []string, create func(name string) (string, error)) ([]string, error) {
	var ids []string
	for _, l := range names {
		id := known[l]
		if id == "" {
			var err error
			if id, err = create(l); err != nil {
				return nil, err
			}
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func idVars(key string, ids []string) []string {
	var vars []string
	for _, id := range ids {
		vars = append(vars, "-f", key+"[]="+id)
	}
	return vars
}

func (g *GitHub) Create(d Draft) (int, error) {
	var numbers []int
	if d.Parent != 0 {
		numbers = append(numbers, d.Parent)
	}
	nd, err := g.resolve(numbers, d.Labels)
	if err != nil {
		return 0, err
	}
	labels, err := g.labelIDs(nd, d.Labels)
	if err != nil {
		return 0, err
	}
	vars := []string{"-f", "repo=" + nd.repo, "-f", "title=" + d.Title}
	if d.Body != "" {
		vars = append(vars, "-f", "body="+d.Body)
	}
	if d.Parent != 0 {
		vars = append(vars, "-f", "parent="+nd.issues[d.Parent].ID)
	}
	vars = append(vars, idVars("labels", labels)...)
	var resp struct {
		Data struct {
			CreateIssue *struct {
				Issue struct {
					Number int `json:"number"`
				} `json:"issue"`
			} `json:"createIssue"`
		} `json:"data"`
	}
	// parentIssueId sets the Parent in the same call: the issue never exists without it.
	err = g.mutate(`mutation($repo:ID!,$title:String!,$body:String,$parent:ID,$labels:[ID!]){`+
		`createIssue(input:{repositoryId:$repo,title:$title,body:$body,parentIssueId:$parent,labelIds:$labels}){issue{number}}}`, &resp, vars...)
	if err != nil {
		return 0, err
	}
	if resp.Data.CreateIssue == nil || resp.Data.CreateIssue.Issue.Number == 0 {
		return 0, fmt.Errorf("gh api graphql: issue %q not created", d.Title)
	}
	return resp.Data.CreateIssue.Issue.Number, nil
}

func (g *GitHub) SetParent(n, parent int) error {
	numbers := []int{n}
	if parent != 0 {
		numbers = append(numbers, parent)
	}
	nd, err := g.resolve(numbers, nil)
	if err != nil {
		return err
	}
	issue := nd.issues[n]
	if parent != 0 {
		return g.mutate(`mutation($parent:ID!,$issue:ID!){addSubIssue(input:{issueId:$parent,subIssueId:$issue,replaceParent:true}){clientMutationId}}`,
			nil, "-f", "parent="+nd.issues[parent].ID, "-f", "issue="+issue.ID)
	}
	if issue.Parent == nil {
		return nil
	}
	return g.mutate(`mutation($parent:ID!,$issue:ID!){removeSubIssue(input:{issueId:$parent,subIssueId:$issue}){clientMutationId}}`,
		nil, "-f", "parent="+issue.Parent.ID, "-f", "issue="+issue.ID)
}

func (g *GitHub) Edit(n int, title, body *string) error {
	nd, err := g.resolve([]int{n}, nil)
	if err != nil {
		return err
	}
	// A variable left out leaves its field as it is.
	vars := []string{"-f", "issue=" + nd.issues[n].ID}
	if title != nil {
		vars = append(vars, "-f", "title="+*title)
	}
	if body != nil {
		vars = append(vars, "-f", "body="+*body)
	}
	return g.mutate(`mutation($issue:ID!,$title:String,$body:String){updateIssue(input:{id:$issue,title:$title,body:$body}){clientMutationId}}`, nil, vars...)
}

func (g *GitHub) AddLabels(n int, labels []string) error {
	nd, err := g.resolve([]int{n}, labels)
	if err != nil {
		return err
	}
	ids, err := g.labelIDs(nd, labels)
	if err != nil {
		return err
	}
	return g.mutate(`mutation($issue:ID!,$labels:[ID!]){addLabelsToLabelable(input:{labelableId:$issue,labelIds:$labels}){clientMutationId}}`,
		nil, append([]string{"-f", "issue=" + nd.issues[n].ID}, idVars("labels", ids)...)...)
}

func (g *GitHub) EnsureLabels(labels []string) ([]string, error) {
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

// missingLabels returns those of labels that ids, label name -> id, holds no id for.
func missingLabels(ids map[string]string, labels []string) []string {
	var missing []string
	for _, l := range labels {
		if ids[l] == "" {
			missing = append(missing, l)
		}
	}
	return missing
}

func (g *GitHub) RemoveLabels(n int, labels []string) error {
	nd, err := g.resolve([]int{n}, labels)
	if err != nil {
		return err
	}
	var ids []string
	for _, l := range labels {
		if id := nd.labels[l]; id != "" { // a label the repository lacks is on no issue
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return g.mutate(`mutation($issue:ID!,$labels:[ID!]!){removeLabelsFromLabelable(input:{labelableId:$issue,labelIds:$labels}){clientMutationId}}`,
		nil, append([]string{"-f", "issue=" + nd.issues[n].ID}, idVars("labels", ids)...)...)
}

func (g *GitHub) Comment(n int, body string) error {
	return g.onIssue(n, `mutation($issue:ID!,$body:String!){addComment(input:{subjectId:$issue,body:$body}){clientMutationId}}`, "-f", "body="+body)
}

func (g *GitHub) Close(n int, as State) error {
	reason := "COMPLETED"
	if as == Dropped {
		reason = "NOT_PLANNED"
	}
	return g.onIssue(n, `mutation($issue:ID!){closeIssue(input:{issueId:$issue,stateReason:`+reason+`}){clientMutationId}}`)
}

func (g *GitHub) DropReason() string { return "not planned" }

func (g *GitHub) Reopen(n int) error {
	return g.onIssue(n, `mutation($issue:ID!){reopenIssue(input:{issueId:$issue}){clientMutationId}}`)
}

// GitHubRules are GitHub's documented sub-issue limits (ADR-0006).
var GitHubRules = ParentRules{Host: "GitHub", Levels: 8, Children: 100}

// ParentRules are GitHub's documented sub-issue limits; the API does not report them (ADR-0006).
func (g *GitHub) ParentRules() (ParentRules, error) { return GitHubRules, nil }

// Children reads the sub-issues of numbers, a batch at a time. GitHub allows 100 per issue, so the first 100
// are all of them.
func (g *GitHub) Children(numbers []int) (map[int]Children, error) {
	out := map[int]Children{}
	for chunk := range slices.Chunk(numbers, lookupBatch) {
		var q strings.Builder
		q.WriteString(`query($owner:String!,$name:String!){repository(owner:$owner,name:$name){`)
		for _, n := range chunk {
			fmt.Fprintf(&q, `i%d:issue(number:%d){subIssues(first:100){nodes{number repository{nameWithOwner}}}} `, n, n)
		}
		q.WriteString(`}}`)
		var resp struct {
			Data struct {
				Repository map[string]*struct {
					SubIssues struct {
						Nodes []struct {
							Number     int `json:"number"`
							Repository struct {
								NameWithOwner string `json:"nameWithOwner"`
							} `json:"repository"`
						} `json:"nodes"`
					} `json:"subIssues"`
				} `json:"repository"`
			} `json:"data"`
			Errors []ghError `json:"errors"`
		}
		if err := g.query(q.String(), &resp); err != nil {
			return nil, err
		}
		if others := withoutMissing(resp.Errors); len(others) > 0 || resp.Data.Repository == nil {
			return nil, g.failed(others)
		}
		for _, n := range chunk {
			var c Children
			if i := resp.Data.Repository[fmt.Sprintf("i%d", n)]; i != nil {
				for _, s := range i.SubIssues.Nodes {
					if strings.EqualFold(s.Repository.NameWithOwner, g.repo()) {
						c.Numbers = append(c.Numbers, s.Number)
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

// CheckParent has nothing to check: a GitHub issue takes any Parent within the parent rules.
func (g *GitHub) CheckParent(child, parent int) error { return nil }

// onIssue runs a mutation whose $issue is the node id of issue n.
func (g *GitHub) onIssue(n int, mutation string, vars ...string) error {
	nd, err := g.resolve([]int{n}, nil)
	if err != nil {
		return err
	}
	return g.mutate(mutation, nil, append([]string{"-f", "issue=" + nd.issues[n].ID}, vars...)...)
}

// mutate runs one mutation and decodes its data into resp (nil: not decoded). A mutation that answers
// with errors failed.
func (g *GitHub) mutate(mutation string, resp any, vars ...string) error {
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []ghError       `json:"errors"`
	}
	if err := g.graphql(mutation, &answer, vars...); err != nil {
		return err
	}
	if len(answer.Errors) > 0 {
		return fmt.Errorf("gh api graphql failed: %s", answer.Errors[0].Message)
	}
	if resp == nil {
		return nil
	}
	return json.Unmarshal(append(append([]byte(`{"data":`), answer.Data...), '}'), resp)
}
