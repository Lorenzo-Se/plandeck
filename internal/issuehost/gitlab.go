package issuehost

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/labels"
)

// GitLab is the issue host of a GitLab project, on gitlab.com or self-hosted, reached through
// `glab api graphql` (ADR-0003). Its issues and its GitLab tasks are both issues here; they share one number
// sequence. It passes host and project path explicitly instead of leaving them to glab.
type GitLab struct {
	host, path string
	run        Runner
	// types are the project's work item types, read once (workItemTypes); typesErr says why they could not be.
	types    *glTypes
	typesErr error
	// noDuplicates is set once the instance turned out to predate duplicatedToWorkItemUrl (GitLab 17.8): later
	// queries leave the field out, and no closed item counts as a duplicate.
	noDuplicates atomic.Bool
}

// NewGitLab returns the GitLab host of the project path ("group/sub/project") on host; run runs glab.
func NewGitLab(host, path string, run Runner) *GitLab {
	return &GitLab{host: host, path: path, run: run}
}

// glDuplicateField is the work item field that names what an item was closed as a duplicate of.
const glDuplicateField = "duplicatedToWorkItemUrl"

const workItemFields = `iid title webUrl state closedAt ` + glDuplicateField + ` widgets{type ` +
	`... on WorkItemWidgetDescription{description} ` +
	`... on WorkItemWidgetLabels{labels(first:100){nodes{title}}} ` +
	`... on WorkItemWidgetHierarchy{parent{iid workItemType{name} namespace{fullPath}}}}`

// Every query asks for currentUser: without a login glab asks anonymously instead of failing.
const (
	glListQuery = `query($path:ID!,$state:IssuableState!,$closedAfter:Time,$cursor:String){currentUser{username} ` +
		`project(fullPath:$path){fullPath workItems(first:100,after:$cursor,types:[ISSUE,TASK],state:$state,` +
		`closedAfter:$closedAfter,sort:CREATED_ASC){pageInfo{hasNextPage endCursor} nodes{` + workItemFields + `}}}}`
	glLookupQuery = `query($path:ID!,$iids:[String!]){currentUser{username} ` +
		`project(fullPath:$path){fullPath workItems(first:100,iids:$iids,types:[ISSUE,TASK]){nodes{` + workItemFields + `}}}}`
)

// glWorkItem is an issue or GitLab task as GitLab's GraphQL API returns it.
type glWorkItem struct {
	IID      string     `json:"iid"`
	Title    string     `json:"title"`
	WebURL   string     `json:"webUrl"`
	State    string     `json:"state"`
	ClosedAt *time.Time `json:"closedAt"`
	// DuplicatedTo is the URL of the work item this one was closed as a duplicate of; GitLab before 17.8 has
	// no such field and is asked without it (GitLab.query).
	DuplicatedTo *string `json:"duplicatedToWorkItemUrl"`
	// Widgets holds every widget type; those the query selects no fields of are only {"type": ...}.
	Widgets []struct {
		Type        string `json:"type"`
		Description string `json:"description"`
		Labels      struct {
			Nodes []struct {
				Title string `json:"title"`
			} `json:"nodes"`
		} `json:"labels"`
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

// issue maps the work item of the project project ("group/project").
func (w glWorkItem) issue(project string) (Issue, error) {
	n, err := strconv.Atoi(w.IID)
	if err != nil {
		return Issue{}, fmt.Errorf("glab api graphql: unexpected iid %q", w.IID)
	}
	i := Issue{Number: n, Title: w.Title, URL: w.WebURL, State: Open, Labels: []string{}}
	for _, wd := range w.Widgets {
		switch wd.Type {
		case "DESCRIPTION":
			i.Body = wd.Description
		case "LABELS":
			for _, l := range wd.Labels.Nodes {
				i.Labels = append(i.Labels, l.Title)
			}
		case "HIERARCHY":
			// An epic lives in a group, an issue of another project in that project: both are outside.
			// Paths on GitLab are case-insensitive.
			if p := wd.Parent; p != nil {
				if strings.EqualFold(p.Namespace.FullPath, project) {
					i.Parent, _ = strconv.Atoi(p.IID)
				} else {
					sep := "#"
					if p.WorkItemType.Name == "Epic" {
						sep = "&"
					}
					i.OutsideParent = p.Namespace.FullPath + sep + p.IID
				}
			}
		}
	}
	if w.State == "CLOSED" {
		i.State = Closed
		// GitLab has no close reason but its duplicate mark; plandeck marks a Dropped issue with wontfix.
		switch {
		case w.DuplicatedTo != nil && *w.DuplicatedTo != "":
			i.State, i.Reason = Dropped, DuplicateReason
		case slices.ContainsFunc(i.Labels, func(l string) bool { return isWontfix(l) }):
			i.State, i.Reason = Dropped, labels.Wontfix
		}
		if w.ClosedAt != nil {
			i.ClosedAt = w.ClosedAt.UTC()
		}
	}
	return i, nil
}

// glResponse is the answer of a work item query.
type glResponse struct {
	Data struct {
		CurrentUser *struct {
			Username string `json:"username"`
		} `json:"currentUser"`
		Project *struct {
			FullPath  string `json:"fullPath"`
			WorkItems struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []glWorkItem `json:"nodes"`
			} `json:"workItems"`
		} `json:"project"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (g *GitLab) Issues(since time.Time) ([]Issue, error) {
	open, err := g.list("-f", "state=opened")
	if err != nil {
		return nil, err
	}
	closed, err := g.list("-f", "state=closed", "-f", "closedAfter="+since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	issues := append(open, closed...)
	SortByNumber(issues)
	return issues, nil
}

// list reads every page of the project's work items.
func (g *GitLab) list(vars ...string) ([]Issue, error) {
	var issues []Issue
	cursor := ""
	for {
		args := append([]string{}, vars...)
		if cursor != "" {
			args = append(args, "-f", "cursor="+cursor)
		}
		resp, err := g.query(glListQuery, args...)
		if err != nil {
			return nil, err
		}
		more, err := g.issues(resp)
		if err != nil {
			return nil, err
		}
		issues = append(issues, more...)
		page := resp.Data.Project.WorkItems.PageInfo
		if !page.HasNextPage {
			return issues, nil
		}
		cursor = page.EndCursor
	}
}

// glLookupBatch is how many work items one GitLab Lookup query asks for: iids takes at most 100.
const glLookupBatch = 100

func (g *GitLab) Lookup(numbers []int) ([]Issue, error) {
	var issues []Issue
	for chunk := range slices.Chunk(numbers, glLookupBatch) {
		iids := make([]string, len(chunk))
		for k, n := range chunk {
			iids[k] = strconv.Itoa(n)
		}
		list, err := json.Marshal(iids)
		if err != nil {
			return nil, err
		}
		// -F reads a value that starts with [ as JSON; the strings stay strings, as iids are on GitLab.
		resp, err := g.query(glLookupQuery, "-F", "iids="+string(list))
		if err != nil {
			return nil, err
		}
		more, err := g.issues(resp)
		if err != nil {
			return nil, err
		}
		issues = append(issues, more...)
	}
	SortByNumber(issues)
	return issues, nil
}

// issues maps the work items of a response.
func (g *GitLab) issues(resp *glResponse) ([]Issue, error) {
	var issues []Issue
	for _, w := range resp.Data.Project.WorkItems.Nodes {
		i, err := w.issue(resp.Data.Project.FullPath)
		if err != nil {
			return nil, err
		}
		issues = append(issues, i)
	}
	return issues, nil
}

// query runs one GraphQL work item query against the project. On an instance that does not know
// glDuplicateField it runs the query again without it, and leaves it out of every later query.
func (g *GitLab) query(query string, vars ...string) (*glResponse, error) {
	if g.noDuplicates.Load() {
		query = strings.Replace(query, " "+glDuplicateField, "", 1)
	}
	var resp glResponse
	err := g.call(query, &resp.Data.Project, vars...)
	if ge, ok := errors.AsType[*glError](err); ok && !g.noDuplicates.Load() &&
		strings.Contains(ge.message, "'"+glDuplicateField+"' doesn't exist") {
		g.noDuplicates.Store(true)
		return g.query(query, vars...)
	}
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

// glError is a query the GitLab instance answered with errors, as an older instance does for a field
// it does not know.
type glError struct {
	message string
}

func (e *glError) Error() string { return "glab api graphql failed: " + e.message }

// call runs one GraphQL query against the project and decodes the project of its answer into project. The
// query must ask for currentUser and for project(fullPath:$path).
func (g *GitLab) call(query string, project any, vars ...string) error {
	var data struct {
		CurrentUser *struct {
			Username string `json:"username"`
		} `json:"currentUser"`
		Project json.RawMessage `json:"project"`
	}
	if err := g.graphql(&data, append([]string{"-f", "query=" + query, "-f", "path=" + g.path}, vars...)...); err != nil {
		return err
	}
	if data.CurrentUser == nil {
		return fmt.Errorf("glab not logged in to %s: run %s", g.host, g.login())
	}
	if len(data.Project) == 0 || string(data.Project) == "null" {
		return fmt.Errorf("GitLab project %s/%s not found, or glab has no access to it", g.host, g.path)
	}
	if err := json.Unmarshal(data.Project, project); err != nil {
		return fmt.Errorf("glab api graphql: unexpected answer: %w", err)
	}
	return nil
}

// graphql runs glab api graphql on the host with the fields args and decodes the data of its answer into
// data. An answer that names errors is a *glError.
func (g *GitLab) graphql(data any, args ...string) error {
	out, err := g.run("glab", append([]string{"api", "graphql", "--hostname", g.host}, args...)...)
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("glab not installed: install the GitLab CLI from https://gitlab.com/gitlab-org/cli and run %s", g.login())
	}
	// glab exits 1 on GraphQL errors but still prints the answer, which names them.
	var resp struct {
		Data   json.RawMessage `json:"data"`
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
		return &glError{resp.Errors[0].Message}
	}
	if len(resp.Data) == 0 || string(resp.Data) == "null" {
		resp.Data = []byte("{}")
	}
	if err := json.Unmarshal(resp.Data, data); err != nil {
		return fmt.Errorf("glab api graphql: unexpected answer: %w", err)
	}
	return nil
}

// login is the command that logs glab in to the host.
func (g *GitLab) login() string {
	if strings.EqualFold(g.host, "gitlab.com") {
		return "glab auth login"
	}
	return "glab auth login --hostname " + g.host
}

// glabMessage is the first line of glab's stderr that says what went wrong: glab frames errors with an
// ERROR banner and may announce an update first.
func glabMessage(stderr string) string {
	for line := range strings.Lines(stderr) {
		line = strings.TrimSpace(line)
		if line == "" || line == "ERROR" || strings.HasPrefix(line, "[glab]") {
			continue
		}
		return strings.TrimPrefix(line, "glab: ")
	}
	return "no message"
}

// GitLabKnows reports whether glab is logged in to host, which makes host a GitLab instance; run runs glab.
func GitLabKnows(host string, run Runner) bool {
	_, err := run("glab", "auth", "status", "--hostname", host)
	return err == nil
}

// GitLabExec runs glab on this machine for host: tokens in the environment stay only when they are meant for
// host (gitLabEnv).
func GitLabExec(host string) Runner {
	return func(name string, args ...string) ([]byte, error) {
		return execEnv(gitLabEnv(os.Environ(), host), name, args...)
	}
}

// gitLabTokens are the environment variables glab takes a token from, for whatever host it talks to.
var gitLabTokens = []string{"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN"}

// gitLabEnv returns env without glab's token variables unless host is the host they are meant for:
// GITLAB_HOST (a host name or a URL), gitlab.com when it is unset.
func gitLabEnv(env []string, host string) []string {
	tokenHost := "gitlab.com"
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GITLAB_HOST="); ok && v != "" {
			tokenHost = v
			if u, err := url.Parse(v); err == nil && u.Host != "" {
				tokenHost = u.Hostname()
			}
		}
	}
	if strings.EqualFold(host, tokenHost) {
		return env
	}
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(gitLabTokens, name)
	})
}
