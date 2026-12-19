package issuehost

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// GitHub is the issue host of a GitHub repository, reached through `gh api graphql` (ADR-0003). It passes
// owner and name explicitly: gh itself would prefer an `upstream` remote over `origin`.
type GitHub struct {
	owner, name string
	run         Runner
}

// NewGitHub returns the GitHub host of the repository owner/name; run runs gh.
func NewGitHub(owner, name string, run Runner) *GitHub {
	return &GitHub{owner: owner, name: name, run: run}
}

const issueFields = `number title body url state stateReason closedAt labels(first:100){nodes{name}} ` +
	`parent{number repository{nameWithOwner}}`

// The connection never holds pull requests. filterBy.since is the update time: every issue closed since then
// was updated since then, and Issues keeps those closed in the window.
const (
	openQuery = `query($owner:String!,$name:String!,$cursor:String){repository(owner:$owner,name:$name){` +
		`issues(first:100,after:$cursor,states:OPEN,orderBy:{field:CREATED_AT,direction:ASC}){` +
		`pageInfo{hasNextPage endCursor} nodes{` + issueFields + `}}}}`
	closedQuery = `query($owner:String!,$name:String!,$since:DateTime!,$cursor:String){repository(owner:$owner,name:$name){` +
		`issues(first:100,after:$cursor,states:CLOSED,filterBy:{since:$since},orderBy:{field:CREATED_AT,direction:ASC}){` +
		`pageInfo{hasNextPage endCursor} nodes{` + issueFields + `}}}}`
)

// ghIssue is an issue as GitHub's GraphQL API returns it.
type ghIssue struct {
	Number      int        `json:"number"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	URL         string     `json:"url"`
	State       string     `json:"state"`
	StateReason string     `json:"stateReason"`
	ClosedAt    *time.Time `json:"closedAt"`
	Labels      struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
	Parent *struct {
		Number     int `json:"number"`
		Repository struct {
			NameWithOwner string `json:"nameWithOwner"`
		} `json:"repository"`
	} `json:"parent"`
}

// issue maps the GitHub issue of the repository repo ("owner/name").
func (g ghIssue) issue(repo string) Issue {
	i := Issue{Number: g.Number, Title: g.Title, Body: g.Body, URL: g.URL, State: Open, Labels: []string{}}
	for _, l := range g.Labels.Nodes {
		i.Labels = append(i.Labels, l.Name)
	}
	// Sub-issues can come from other repositories; repository names are case-insensitive.
	if p := g.Parent; p != nil {
		if strings.EqualFold(p.Repository.NameWithOwner, repo) {
			i.Parent = p.Number
		} else {
			i.OutsideParent = fmt.Sprintf("%s#%d", p.Repository.NameWithOwner, p.Number)
		}
	}
	if g.State == "CLOSED" {
		i.State = Closed
		switch g.StateReason {
		case "NOT_PLANNED":
			i.State, i.Reason = Dropped, "not planned"
		case "DUPLICATE":
			i.State, i.Reason = Dropped, "a duplicate"
		}
		if g.ClosedAt != nil {
			i.ClosedAt = g.ClosedAt.UTC()
		}
	}
	return i
}

// repo is the repository as "owner/name".
func (g *GitHub) repo() string { return g.owner + "/" + g.name }

// gqlError is one entry of a GraphQL response's errors.
type gqlError struct {
	Type    string   `json:"type"`
	Path    []string `json:"path"`
	Message string   `json:"message"`
}

func (g *GitHub) Issues(since time.Time) ([]Issue, error) {
	open, err := g.list(openQuery)
	if err != nil {
		return nil, err
	}
	closed, err := g.list(closedQuery, "-f", "since="+since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	issues := open
	for _, i := range closed {
		if !i.ClosedAt.Before(since) {
			issues = append(issues, i)
		}
	}
	SortByNumber(issues)
	return issues, nil
}

// list reads every page of an issues connection.
func (g *GitHub) list(query string, vars ...string) ([]Issue, error) {
	var issues []Issue
	cursor := ""
	for {
		args := append([]string{}, vars...)
		if cursor != "" {
			args = append(args, "-f", "cursor="+cursor)
		}
		var resp struct {
			Data struct {
				Repository *struct {
					Issues struct {
						PageInfo struct {
							HasNextPage bool   `json:"hasNextPage"`
							EndCursor   string `json:"endCursor"`
						} `json:"pageInfo"`
						Nodes []ghIssue `json:"nodes"`
					} `json:"issues"`
				} `json:"repository"`
			} `json:"data"`
			Errors []gqlError `json:"errors"`
		}
		if err := g.query(query, &resp, args...); err != nil {
			return nil, err
		}
		if len(resp.Errors) > 0 || resp.Data.Repository == nil {
			return nil, g.failed(resp.Errors)
		}
		conn := resp.Data.Repository.Issues
		for _, n := range conn.Nodes {
			issues = append(issues, n.issue(g.repo()))
		}
		if !conn.PageInfo.HasNextPage {
			return issues, nil
		}
		cursor = conn.PageInfo.EndCursor
	}
}

// lookupBatch is how many issues one Lookup query asks for.
const lookupBatch = 50

func (g *GitHub) Lookup(numbers []int) ([]Issue, error) {
	var issues []Issue
	for chunk := range slices.Chunk(numbers, lookupBatch) {
		var q strings.Builder
		q.WriteString(`query($owner:String!,$name:String!){repository(owner:$owner,name:$name){`)
		for _, n := range chunk {
			fmt.Fprintf(&q, `i%d:issue(number:%d){%s} `, n, n, issueFields)
		}
		q.WriteString(`}}`)
		var resp struct {
			Data struct {
				Repository map[string]*ghIssue `json:"repository"`
			} `json:"data"`
			Errors []gqlError `json:"errors"`
		}
		if err := g.query(q.String(), &resp); err != nil {
			return nil, err
		}
		if others := withoutMissing(resp.Errors); len(others) > 0 || resp.Data.Repository == nil {
			return nil, g.failed(others)
		}
		for _, n := range chunk {
			if i := resp.Data.Repository[fmt.Sprintf("i%d", n)]; i != nil {
				issues = append(issues, i.issue(g.repo()))
			}
		}
	}
	SortByNumber(issues)
	return issues, nil
}

// query runs one GraphQL query and decodes its response into resp. gh exits 1 on GraphQL errors but still
// prints the response, so a response that decodes is returned for the caller to judge.
func (g *GitHub) query(query string, resp any, vars ...string) error {
	return g.graphql(query, resp, append([]string{"-f", "owner=" + g.owner, "-f", "name=" + g.name}, vars...)...)
}

// graphql runs one GraphQL query or mutation with the variables vars ("-f", "key=value", ...) and decodes
// its response into resp, as query does.
func (g *GitHub) graphql(query string, resp any, vars ...string) error {
	args := append([]string{"api", "graphql", "-f", "query=" + query}, vars...)
	out, err := g.run("gh", args...)
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("gh not installed: install the GitHub CLI from https://cli.github.com and run gh auth login")
	}
	if ee, ok := errors.AsType[*ExitError](err); ok && ee.Code == 4 {
		return errors.New("gh not logged in: run gh auth login")
	}
	if err != nil && !json.Valid(out) {
		if ee, ok := errors.AsType[*ExitError](err); ok {
			return fmt.Errorf("gh api graphql failed: %s", ghMessage(ee.Stderr))
		}
		return fmt.Errorf("gh api graphql failed: %w", err)
	}
	if jerr := json.Unmarshal(out, resp); jerr != nil {
		return fmt.Errorf("gh api graphql: unexpected answer: %w", jerr)
	}
	return nil
}

// withoutMissing returns errs without the NOT_FOUND errors of an alias: a number that is no issue answers
// null and such an error for its alias.
func withoutMissing(errs []gqlError) []gqlError {
	var others []gqlError
	for _, e := range errs {
		if e.Type != "NOT_FOUND" || len(e.Path) != 2 {
			others = append(others, e)
		}
	}
	return others
}

// failed turns the errors of a response that holds no usable data into one error.
func (g *GitHub) failed(errs []gqlError) error {
	if len(errs) == 0 {
		return errors.New("gh api graphql: answer holds no repository")
	}
	e := errs[0]
	if e.Type == "NOT_FOUND" && slices.Equal(e.Path, []string{"repository"}) {
		return fmt.Errorf("GitHub repository %s/%s not found, or gh has no access to it", g.owner, g.name)
	}
	return fmt.Errorf("gh api graphql failed: %s", e.Message)
}

// ghMessage is the first line of gh's stderr without its "gh: " prefix.
func ghMessage(stderr string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	return strings.TrimPrefix(line, "gh: ")
}
