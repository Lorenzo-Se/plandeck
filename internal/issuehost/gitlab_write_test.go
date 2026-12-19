package issuehost

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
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

// refused checks that err is a refusal with problem.
func refused(t *testing.T, err error, problem string) {
	t.Helper()
	if r, ok := errors.AsType[*Refused](err); !ok || r.Problem != problem {
		t.Fatalf("got %v, want refusal %q", err, problem)
	}
}

// resolve-loose.json is resolve.json with the epic of #629994 taken away by hand, so that it could become a
// GitLab task; widgets-data.json is widgets-empty.json with a design and a health status added by hand.

// Turning an issue into a GitLab task is refused when it has children or a parent outside the project, or
// when GitLab would drop data the task type has no place for.
func TestGitLabCheckParentNamesWhatIsInTheWay(t *testing.T) {
	gl, _ := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"})
	refused(t, gl.CheckParent(629994, 649817), "#629994 cannot become a GitLab task: it is part of gitlab-org&23596 (outside this project)")
	gl, _ = gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"})
	refused(t, gl.CheckParent(649817, 629994), "#649817 cannot become a GitLab task: it has children #649865")
	gl, _ = gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"})
	refused(t, gl.CheckParent(0, 649865), "GitLab allows no task under #649865, a GitLab task")
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve-loose.json"},
		reply{file: "unavailable.json"}, reply{file: "widgets-data.json"})
	refused(t, gl.CheckParent(629994, 649817), "#629994 cannot become a GitLab task: it would lose its designs and health status")
	if arg(rec.calls[2], "target") != glTaskType || arg(rec.calls[3], "iids") != `["629994"]` {
		t.Fatalf("calls %q", rec.calls)
	}
	for _, f := range []string{"WorkItemWidgetDesigns", "WorkItemWidgetErrorTracking", "WorkItemWidgetHealthStatus", "WorkItemWidgetVulnerabilities"} {
		if !strings.Contains(arg(rec.calls[3], "query"), "... on "+f+"{") {
			t.Fatalf("widget query lacks %s: %q", f, arg(rec.calls[3], "query"))
		}
	}
}

// Without data in the widgets the task type lacks, an issue can become a GitLab task; a GitLab task is one
// already.
func TestGitLabCheckParentAllows(t *testing.T) {
	gl, _ := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve-loose.json"},
		reply{file: "unavailable.json"}, reply{file: "widgets-empty.json"})
	if err := gl.CheckParent(629994, 649817); err != nil {
		t.Fatal(err)
	}
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"})
	if err := gl.CheckParent(649865, 629994); err != nil || len(rec.calls) != 2 {
		t.Fatalf("got %v, calls %q", err, rec.calls)
	}
}

// When GitLab cannot say what a change of type would drop, or names a widget plandeck cannot check, the
// change is refused: nothing is lost silently.
func TestGitLabCheckParentWhenLossIsUnknown(t *testing.T) {
	gl, _ := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve-loose.json"},
		reply{body: `{"errors":[{"message":"Field 'unavailableWidgetsOnConversion' doesn't exist on type 'WorkItemType'"}]}`, code: 1,
			stderr: "glab: Field 'unavailableWidgetsOnConversion' doesn't exist on type 'WorkItemType'\n"})
	refused(t, gl.CheckParent(629994, 649817), "#629994 cannot become a GitLab task: GitLab does not tell which of its data the change would drop")
	gl, _ = gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve-loose.json"},
		reply{body: `{"data":{"currentUser":{"username":"plandeck-test"},"project":{"fullPath":"gitlab-org/gitlab","workItemTypes":{"nodes":[` +
			`{"name":"Issue","unavailableWidgetsOnConversion":[{"type":"REQUESTER"}]}]}}}}`})
	refused(t, gl.CheckParent(629994, 649817), "#629994 cannot become a GitLab task: plandeck cannot tell whether it would lose its requester")
}

// SetParent turns an issue into a GitLab task first, then links it.
func TestGitLabSetParentConvertsAnIssue(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve-loose.json"},
		reply{file: "unavailable.json"}, reply{file: "widgets-empty.json"}, reply{body: glUpdated}, reply{body: glUpdated})
	if err := gl.SetParent(629994, 649817); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 6 {
		t.Fatalf("calls %q", rec.calls)
	}
	if got := asJSON(t, glMutation(t, rec.calls[4], "workItemConvert")); got != `{"id":"`+glUnderEpic+`","workItemTypeId":"`+glTaskType+`"}` {
		t.Fatalf("workItemConvert %s", got)
	}
	if got := asJSON(t, glMutation(t, rec.calls[5], "workItemUpdate")); got != `{"hierarchyWidget":{"parentId":"`+glIssue+`"},"id":"`+glUnderEpic+`"}` {
		t.Fatalf("workItemUpdate %s", got)
	}
}

// SetParent on a GitLab task only links it; a refusal writes nothing.
func TestGitLabSetParentOfATask(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"}, reply{body: glUpdated})
	if err := gl.SetParent(649865, 629994); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[2], "workItemUpdate")); got != `{"hierarchyWidget":{"parentId":"`+glUnderEpic+`"},"id":"`+glTask+`"}` {
		t.Fatalf("workItemUpdate %s", got)
	}
	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "types.json"}, reply{file: "resolve.json"})
	refused(t, gl.SetParent(649817, 629994), "#649817 cannot become a GitLab task: it has children #649865")
	if len(rec.calls) != 2 {
		t.Fatalf("calls %q", rec.calls)
	}
}

// Removing the Parent leaves a GitLab task a task; without a Parent there is nothing to remove.
func TestGitLabRemoveParent(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glUpdated})
	if err := gl.SetParent(649865, 0); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemUpdate")); got != `{"hierarchyWidget":{"parentId":null},"id":"`+glTask+`"}` {
		t.Fatalf("workItemUpdate %s", got)
	}
	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"})
	if err := gl.SetParent(649817, 0); err != nil || len(rec.calls) != 1 {
		t.Fatalf("got %v, calls %q", err, rec.calls)
	}
}

// The GitLab adapter is an issue host write commands can change.
var _ Writer = (*GitLab)(nil)

func TestGitLabEditLabelsAndComment(t *testing.T) {
	title, body := "Seed packs", "All of them"
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glUpdated})
	if err := gl.Edit(649865, &title, &body); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemUpdate")); got != `{"descriptionWidget":{"description":"All of them"},"id":"`+glTask+`","title":"Seed packs"}` {
		t.Fatalf("edit %s", got)
	}
	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glUpdated})
	if err := gl.Edit(649865, &title, nil); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemUpdate")); got != `{"id":"`+glTask+`","title":"Seed packs"}` {
		t.Fatalf("edit title %s", got)
	}

	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glCreatedLabel}, reply{body: glUpdated})
	if err := gl.AddLabels(649865, []string{"workflow::complete", "needs:#999"}); err != nil {
		t.Fatal(err)
	}
	if arg(rec.calls[0], "l1") != "needs:#999" {
		t.Fatalf("resolve %q", rec.calls[0])
	}
	glMutation(t, rec.calls[1], "labelCreate")
	if got := asJSON(t, glMutation(t, rec.calls[2], "workItemUpdate")); got != `{"id":"`+glTask+`","labelsWidget":{"addLabelIds":["`+glWorkflow+`","gid://gitlab/ProjectLabel/999"],"removeLabelIds":[]}}` {
		t.Fatalf("add labels %s", got)
	}

	// A label the item does not carry needs no removing.
	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glUpdated})
	if err := gl.RemoveLabels(649865, []string{"workflow::complete", "running"}); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemUpdate")); got != `{"id":"`+glTask+`","labelsWidget":{"addLabelIds":[],"removeLabelIds":["`+glWorkflow+`"]}}` {
		t.Fatalf("remove labels %s", got)
	}
	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"})
	if err := gl.RemoveLabels(649865, []string{"running"}); err != nil || len(rec.calls) != 1 {
		t.Fatalf("got %v, calls %q", err, rec.calls)
	}

	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: `{"data":{"m":{"errors":[],"note":{"id":"gid://gitlab/Note/1"}}}}`})
	if err := gl.Comment(649865, "posts work"); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "createNote")); got != `{"body":"posts work","noteableId":"`+glTask+`"}` {
		t.Fatalf("comment %s", got)
	}
}

// GitLab has no close reason: a Dropped issue is closed and carries wontfix, which reopen takes away.
func TestGitLabCloseDropAndReopen(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glUpdated})
	if err := gl.Close(649865, Closed); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemUpdate")); got != `{"id":"`+glTask+`","stateEvent":"CLOSE"}` {
		t.Fatalf("close %s", got)
	}

	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glCreatedLabel}, reply{body: glUpdated})
	if err := gl.Close(649865, Dropped); err != nil {
		t.Fatal(err)
	}
	if arg(rec.calls[0], "l0") != "wontfix" {
		t.Fatalf("resolve %q", rec.calls[0])
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "labelCreate")); got != `{"color":"#ededed","projectPath":"gitlab-org/gitlab","title":"wontfix"}` {
		t.Fatalf("labelCreate %s", got)
	}
	if got := asJSON(t, glMutation(t, rec.calls[2], "workItemUpdate")); got != `{"id":"`+glTask+`","labelsWidget":{"addLabelIds":["gid://gitlab/ProjectLabel/999"],"removeLabelIds":[]},"stateEvent":"CLOSE"}` {
		t.Fatalf("drop %s", got)
	}

	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{file: "resolve.json"}, reply{body: glUpdated})
	if err := gl.Reopen(649865); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemUpdate")); got != `{"id":"`+glTask+`","stateEvent":"REOPEN"}` {
		t.Fatalf("reopen %s", got)
	}
	dropped := strings.Replace(mustRead(t, "testdata/gitlab/resolve.json"), `"title":"workflow::complete"`, `"title":"Wontfix"`, 1)
	gl, rec = gitlab(t, "gitlab-org/gitlab", reply{body: dropped}, reply{body: glUpdated})
	if err := gl.Reopen(649865); err != nil {
		t.Fatal(err)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "workItemUpdate")); got != `{"id":"`+glTask+`","labelsWidget":{"addLabelIds":[],"removeLabelIds":["`+glWorkflow+`"]},"stateEvent":"REOPEN"}` {
		t.Fatalf("reopen dropped %s", got)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// EnsureLabels creates only the labels the project and its groups lack, and reports them.
func TestGitLabEnsureLabels(t *testing.T) {
	// Hand-made in the shape of the recorded resolve.json: "running" exists in a group, "wontfix" nowhere.
	resolved := `{"data":{"currentUser":{"username":"plandeck-test"},"project":{"fullPath":"acme/garden",` +
		`"l0":{"nodes":[{"id":"gid://gitlab/GroupLabel/1","title":"running"}]},"l1":{"nodes":[]}}}}`
	gl, rec := gitlab(t, "acme/garden", reply{body: resolved}, reply{body: glCreatedLabel})
	created, err := gl.EnsureLabels([]string{"running", "wontfix"})
	if err != nil || len(created) != 1 || created[0] != "wontfix" {
		t.Fatalf("got %q %v", created, err)
	}
	if len(rec.calls) != 2 || strings.Contains(arg(rec.calls[0], "query"), "workItems") {
		t.Fatalf("calls %q", rec.calls)
	}
	if got := asJSON(t, glMutation(t, rec.calls[1], "labelCreate")); got != `{"color":"#ededed","projectPath":"acme/garden","title":"wontfix"}` {
		t.Fatalf("labelCreate %s", got)
	}
}

// Children reads the children of several work items in one query; a number that is no work item has none. The
// reply is recorded anonymously from gitlab.com (currentUser filled in), where #650084 has two GitLab tasks.
func TestGitLabChildren(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "children.json"})
	got, err := gl.Children([]int{650084, 649865, 99999999})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got[650084], Children{Numbers: []int{650086, 650087}}) || got[649865].Count() != 0 || got[99999999].Count() != 0 {
		t.Fatalf("got %v", got)
	}
	if v := flag(rec.calls[0], "-F"); v != `iids=["650084","649865","99999999"]` {
		t.Fatalf("iids %q", v)
	}
}
