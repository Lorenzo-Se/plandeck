package issuehost

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// The parent rules come from the project's work item types, read once: on gitlab.com an issue takes GitLab
// tasks as children and a task takes none, so a tree has one level.
func TestGitLabParentRulesFromTheInstance(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"})
	for range 2 {
		rules, err := gl.ParentRules()
		if err != nil || rules != (ParentRules{Host: "GitLab", Levels: 1}) {
			t.Fatalf("got %+v %v", rules, err)
		}
	}
	if len(rec.calls) != 1 || flag(rec.calls[0], "--hostname") != "gitlab.com" || arg(rec.calls[0], "path") != "gitlab-org/gitlab" {
		t.Fatalf("calls %q", rec.calls)
	}
}

// An instance too old to report its rules, or one that cannot be asked, gets one level.
func TestGitLabParentRulesWhenTheInstanceCannotTell(t *testing.T) {
	for name, replies := range map[string][]reply{
		"old instance": {{file: "oldtypes.json", code: 1, stderr: "glab: Field 'widgetDefinitions' doesn't exist on type 'WorkItemType'\n"},
			{body: `{"data":{"currentUser":{"username":"plandeck-test"},"project":{"fullPath":"acme/garden","workItemTypes":{"nodes":[` +
				`{"id":"gid://gitlab/WorkItems::Type/1","name":"Issue"},{"id":"gid://gitlab/WorkItems::Type/5","name":"Task"}]}}}}`}},
		"offline": {{code: 1, stderr: " ERROR \n\nPost \"https://gitlab.com/api/graphql\": dial tcp: lookup gitlab.com: no such host.\n"}},
		"missing": {{err: errors.New("exec: \"glab\": executable file not found in $PATH")}},
	} {
		gl, _ := gitlab(t, "acme/garden", replies...)
		rules, err := gl.ParentRules()
		if err != nil || rules != (ParentRules{Host: "GitLab", Levels: 1}) {
			t.Fatalf("%s: got %+v %v", name, rules, err)
		}
	}
}

// Ids in the recorded resolve.json and types.json of gitlab-org/gitlab: issue #649817 has the GitLab task
// #649865 as child, issue #629994 is part of an epic, the label "workflow::complete" exists and
// "needs:#999" does not.
const (
	glIssueType = "gid://gitlab/WorkItems::Type/1"
	glTaskType  = "gid://gitlab/WorkItems::Type/5"
	glIssue     = "gid://gitlab/WorkItem/215458120" // #649817
	glTask      = "gid://gitlab/WorkItem/215468258" // #649865
	glUnderEpic = "gid://gitlab/WorkItem/203685273" // #629994
	glWorkflow  = "gid://gitlab/GroupLabel/28669354"
)

// The replies to mutations are written by hand after GitLab's GraphQL schema (no real work item was changed).
const (
	glCreatedLabel = `{"data":{"m":{"errors":[],"label":{"id":"gid://gitlab/ProjectLabel/999"}}}}`
	glCreated      = `{"data":{"m":{"errors":[],"workItem":{"iid":"700001"}}}}`
	glUpdated      = `{"data":{"m":{"errors":[]}}}`
)

// glMutation checks that call runs the GraphQL mutation name and returns its input.
func glMutation(t *testing.T, call []string, name string) map[string]any {
	t.Helper()
	if q := arg(call, "query"); !strings.HasPrefix(q, "mutation") || !strings.Contains(q, name+"(input:") {
		t.Fatalf("query %q is no %s", q, name)
	}
	if flag(call, "--hostname") != "gitlab.com" {
		t.Fatalf("%s: call %q", name, call)
	}
	var in map[string]any
	if err := json.Unmarshal([]byte(arg(call, "in")), &in); err != nil {
		t.Fatalf("%s: input %q: %v", name, arg(call, "in"), err)
	}
	return in
}

// asJSON returns v as GitLab gets it, for comparing inputs.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Create makes the labels the project lacks and then creates a GitLab task already under its Parent, in
// one call.
func TestGitLabCreateTaskUnderParent(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"},
		reply{body: glCreatedLabel}, reply{body: glCreated})
	n, err := gl.Create(Draft{Title: "Seed packs", Body: "## What\nall", Labels: []string{"workflow::complete", "needs:#999"}, Parent: 649817})
	if err != nil || n != 700001 {
		t.Fatalf("got %d %v", n, err)
	}
	if len(rec.calls) != 4 {
		t.Fatalf("calls %q", rec.calls)
	}
	resolve := rec.calls[1]
	if arg(resolve, "iids") != `["649817"]` || arg(resolve, "l0") != "workflow::complete" || arg(resolve, "l1") != "needs:#999" ||
		!strings.Contains(arg(resolve, "query"), "l1:labels(title:$l1,includeAncestorGroups:true") {
		t.Fatalf("resolve call %q", resolve)
	}
	label := glMutation(t, rec.calls[2], "labelCreate")
	if got := asJSON(t, label); got != `{"color":"#c5def5","projectPath":"gitlab-org/gitlab","title":"needs:#999"}` {
		t.Fatalf("labelCreate %s", got)
	}
	in := glMutation(t, rec.calls[3], "workItemCreate")
	if got := asJSON(t, in); got != `{"descriptionWidget":{"description":"## What\nall"},"hierarchyWidget":{"parentId":"`+glIssue+`"},`+
		`"labelsWidget":{"labelIds":["`+glWorkflow+`","gid://gitlab/ProjectLabel/999"]},"namespacePath":"gitlab-org/gitlab",`+
		`"title":"Seed packs","workItemTypeId":"`+glTaskType+`"}` {
		t.Fatalf("workItemCreate %s", got)
	}
}

// Without a Parent the new item is an issue; without labels nothing needs resolving.
func TestGitLabCreateIssue(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{body: glCreated})
	if n, err := gl.Create(Draft{Title: "Loose"}); err != nil || n != 700001 {
		t.Fatalf("got %d %v", n, err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemCreate")); got != `{"namespacePath":"gitlab-org/gitlab","title":"Loose","workItemTypeId":"`+glIssueType+`"}` {
		t.Fatalf("workItemCreate %s", got)
	}
}

// A GitLab task takes no children: Create refuses before it writes anything.
func TestGitLabCreateRefusesATaskAsParent(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"})
	_, err := gl.Create(Draft{Title: "Below a task", Parent: 649865})
	if r, ok := errors.AsType[*Refused](err); !ok || r.Problem != "GitLab allows no task under #649865, a GitLab task" {
		t.Fatalf("got %v", err)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("calls %q", rec.calls)
	}
}

// A mutation GitLab answers with errors in its payload failed.
func TestGitLabMutationErrors(t *testing.T) {
	gl, _ := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"},
		reply{body: `{"data":{"m":{"errors":["Title can't be blank"],"workItem":null}}}`})
	if _, err := gl.Create(Draft{Title: " "}); err == nil || err.Error() != "GitLab refused workItemCreate: Title can't be blank" {
		t.Fatalf("got %v", err)
	}
	gl, _ = gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"},
		reply{body: `{"errors":[{"message":"The resource that you are attempting to access does not exist or you don't have permission to perform this action"}]}`,
			code: 1, stderr: "glab: The resource that you are attempting to access does not exist\n"})
	if _, err := gl.Create(Draft{Title: "x"}); err == nil || err.Error() != "glab api graphql failed: The resource that you are attempting to access "+
		"does not exist or you don't have permission to perform this action" {
		t.Fatalf("got %v", err)
	}
}
