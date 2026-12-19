package issuehost

import (
	"reflect"
	"strings"
	"testing"
)

// Node ids in the recorded resolve.json of Lorenzo-Se/plandeck: issue #24 is a sub-issue of #6, the label
// "group:Issue source" exists and "needs:#999" does not.
const (
	repoID    = "R_kgDOWIE4Fg"
	issue24ID = "I_kwDOWIE4Fs8AAAABp-pdAg"
	issue6ID  = "I_kwDOWIE4Fs8AAAABp4d4NA"
	groupID   = "LA_kwDOWIE4Fs8AAAADJpc-Ow"
)

// The replies to mutations are written by hand after GitHub's GraphQL schema (no real issue was changed).
const (
	createdLabel = `{"data":{"createLabel":{"label":{"id":"LA_new999"}}}}`
	createdIssue = `{"data":{"createIssue":{"issue":{"number":29}}}}`
	mutated      = `{"data":{"m":{"clientMutationId":null}}}`
)

// args returns the values of every -f or -F field key in a recorded gh call.
func args(call []string, key string) []string {
	var out []string
	for i := 0; i+1 < len(call); i++ {
		if (call[i] == "-f" || call[i] == "-F") && strings.HasPrefix(call[i+1], key+"=") {
			out = append(out, strings.TrimPrefix(call[i+1], key+"="))
		}
	}
	return out
}

// mutation checks that call runs the GraphQL mutation name with the given fields and nothing else.
func mutation(t *testing.T, call []string, name string, fields map[string]string) {
	t.Helper()
	q := arg(call, "query")
	if !strings.HasPrefix(q, "mutation") || !strings.Contains(q, name+"(input:") {
		t.Fatalf("query %q is no %s", q, name)
	}
	for k, v := range fields {
		if got := arg(call, k); got != v {
			t.Fatalf("%s: %s = %q, want %q", name, k, got, v)
		}
	}
	if arg(call, "owner") != "" {
		t.Fatalf("%s sends owner: %q", name, call)
	}
}

// Create makes the labels the repository lacks and then creates the issue with its Parent in one call.
func TestGitHubCreateWithParentAndLabels(t *testing.T) {
	gh, rec := github(t, reply{file: "resolve.json"}, reply{body: createdLabel}, reply{body: createdIssue})
	n, err := gh.Create(Draft{Title: "Write commands, GitHub", Body: "## What\nall", Labels: []string{"group:Issue source", "needs:#999"}, Parent: 24})
	if err != nil || n != 29 {
		t.Fatalf("got %d %v", n, err)
	}
	if len(rec.calls) != 3 {
		t.Fatalf("calls %q", rec.calls)
	}
	resolve := arg(rec.calls[0], "query")
	if !strings.Contains(resolve, "i24:issue(number:24){id parent{id}}") || !strings.Contains(resolve, "l1:label(name:$l1){id}") ||
		arg(rec.calls[0], "l0") != "group:Issue source" || arg(rec.calls[0], "l1") != "needs:#999" {
		t.Fatalf("resolve call %q", rec.calls[0])
	}
	mutation(t, rec.calls[1], "createLabel", map[string]string{"repo": repoID, "label": "needs:#999", "color": "c5def5"})
	mutation(t, rec.calls[2], "createIssue", map[string]string{"repo": repoID, "title": "Write commands, GitHub", "body": "## What\nall", "parent": issue24ID})
	if got := args(rec.calls[2], "labels[]"); !reflect.DeepEqual(got, []string{groupID, "LA_new999"}) {
		t.Fatalf("labels %q", got)
	}
}

func TestGitHubCreateWithoutParentOrLabels(t *testing.T) {
	gh, rec := github(t, reply{body: `{"data":{"repository":{"id":"R_kgDOWIE4Fg"}}}`}, reply{body: createdIssue})
	if n, err := gh.Create(Draft{Title: "Loose"}); err != nil || n != 29 {
		t.Fatalf("got %d %v", n, err)
	}
	mutation(t, rec.calls[1], "createIssue", map[string]string{"repo": repoID, "title": "Loose", "body": "", "parent": ""})
	if got := args(rec.calls[1], "labels[]"); got != nil {
		t.Fatalf("labels %q", got)
	}
}

func TestGitHubSetParentReplacesIt(t *testing.T) {
	gh, rec := github(t, reply{file: "resolve.json"}, reply{body: mutated})
	if err := gh.SetParent(24, 6); err != nil {
		t.Fatal(err)
	}
	mutation(t, rec.calls[1], "addSubIssue", map[string]string{"parent": issue6ID, "issue": issue24ID})
	if !strings.Contains(arg(rec.calls[1], "query"), "replaceParent:true") {
		t.Fatalf("query %q", arg(rec.calls[1], "query"))
	}
}

func TestGitHubRemoveParent(t *testing.T) {
	gh, rec := github(t, reply{file: "resolve.json"}, reply{body: mutated})
	if err := gh.SetParent(24, 0); err != nil {
		t.Fatal(err)
	}
	mutation(t, rec.calls[1], "removeSubIssue", map[string]string{"parent": issue6ID, "issue": issue24ID})
	// #6 has no parent: nothing to remove.
	gh, rec = github(t, reply{file: "resolve.json"})
	if err := gh.SetParent(6, 0); err != nil || len(rec.calls) != 1 {
		t.Fatalf("got %v, calls %q", err, rec.calls)
	}
}

func TestGitHubEditOnlyWhatIsGiven(t *testing.T) {
	gh, rec := github(t, reply{file: "resolve.json"}, reply{body: mutated})
	title := "New title"
	if err := gh.Edit(24, &title, nil); err != nil {
		t.Fatal(err)
	}
	mutation(t, rec.calls[1], "updateIssue", map[string]string{"issue": issue24ID, "title": title})
	if args(rec.calls[1], "body") != nil {
		t.Fatalf("sends a body: %q", rec.calls[1])
	}
}

func TestGitHubLabels(t *testing.T) {
	gh, rec := github(t, reply{file: "resolve.json"}, reply{body: createdLabel}, reply{body: mutated})
	if err := gh.AddLabels(24, []string{"group:Issue source", "needs:#999"}); err != nil {
		t.Fatal(err)
	}
	mutation(t, rec.calls[2], "addLabelsToLabelable", map[string]string{"issue": issue24ID})
	if got := args(rec.calls[2], "labels[]"); !reflect.DeepEqual(got, []string{groupID, "LA_new999"}) {
		t.Fatalf("labels %q", got)
	}
	// A label the repository lacks is on no issue: removing it removes nothing.
	gh, rec = github(t, reply{file: "resolve.json"}, reply{body: mutated})
	if err := gh.RemoveLabels(24, []string{"group:Issue source", "needs:#999"}); err != nil {
		t.Fatal(err)
	}
	mutation(t, rec.calls[1], "removeLabelsFromLabelable", map[string]string{"issue": issue24ID})
	if got := args(rec.calls[1], "labels[]"); !reflect.DeepEqual(got, []string{groupID}) {
		t.Fatalf("labels %q", got)
	}
}

func TestGitHubCommentCloseReopen(t *testing.T) {
	for _, tc := range []struct {
		name   string
		do     func(*GitHub) error
		want   string
		fields map[string]string
		inline string
	}{
		{"comment", func(g *GitHub) error { return g.Comment(24, "Done in abc123.") }, "addComment", map[string]string{"issue": issue24ID, "body": "Done in abc123."}, ""},
		{"close done", func(g *GitHub) error { return g.Close(24, Closed) }, "closeIssue", map[string]string{"issue": issue24ID}, "stateReason:COMPLETED"},
		{"close dropped", func(g *GitHub) error { return g.Close(24, Dropped) }, "closeIssue", map[string]string{"issue": issue24ID}, "stateReason:NOT_PLANNED"},
		{"reopen", func(g *GitHub) error { return g.Reopen(24) }, "reopenIssue", map[string]string{"issue": issue24ID}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gh, rec := github(t, reply{file: "resolve.json"}, reply{body: mutated})
			if err := tc.do(gh); err != nil {
				t.Fatal(err)
			}
			if len(rec.calls) != 2 {
				t.Fatalf("calls %q", rec.calls)
			}
			mutation(t, rec.calls[1], tc.want, tc.fields)
			if !strings.Contains(arg(rec.calls[1], "query"), tc.inline) {
				t.Fatalf("query %q lacks %s", arg(rec.calls[1], "query"), tc.inline)
			}
		})
	}
}

func TestGitHubWriteToAMissingIssue(t *testing.T) {
	gh, rec := github(t, reply{file: "resolve-missing.json", code: 1, stderr: "gh: Could not resolve to an Issue with the number of 999.\n"})
	err := gh.SetParent(999, 24)
	if err == nil || err.Error() != "no issue #999 in Lorenzo-Se/plandeck" || len(rec.calls) != 1 {
		t.Fatalf("got %v, calls %q", err, rec.calls)
	}
}

func TestGitHubMutationFails(t *testing.T) {
	refusal := `{"data":{"addSubIssue":null},"errors":[{"type":"UNPROCESSABLE","path":["addSubIssue"],"message":"Parent cannot have more than 100 sub-issues"}]}`
	gh, _ := github(t, reply{file: "resolve.json"}, reply{body: refusal, code: 1, stderr: "gh: Parent cannot have more than 100 sub-issues\n"})
	if err := gh.SetParent(24, 6); err == nil || err.Error() != "gh api graphql failed: Parent cannot have more than 100 sub-issues" {
		t.Fatalf("got %v", err)
	}
	gh, _ = github(t, reply{code: 4, stderr: "To get started with GitHub CLI, please run:  gh auth login\n"})
	if err := gh.Comment(24, "x"); err == nil || err.Error() != "gh not logged in: run gh auth login" {
		t.Fatalf("got %v", err)
	}
}

func TestGitHubParentRules(t *testing.T) {
	gh, rec := github(t)
	rules, err := gh.ParentRules()
	if err != nil || rules != (ParentRules{Host: "GitHub", Levels: 8, Children: 100}) || len(rec.calls) != 0 {
		t.Fatalf("got %+v %v, calls %q", rules, err, rec.calls)
	}
}

var _ Writer = (*GitHub)(nil)
var _ Writer = (*Fake)(nil)

// EnsureLabels creates only the labels the repository lacks, and reports them; it touches no issue.
func TestGitHubEnsureLabels(t *testing.T) {
	// Hand-made in the shape of the recorded resolve.json: the repository has "running", not "wontfix".
	resolved := `{"data":{"repository":{"id":"R_kgDOWIE4Fg","l0":{"id":"LA_running"},"l1":null}}}`
	gh, rec := github(t, reply{body: resolved}, reply{body: createdLabel})
	created, err := gh.EnsureLabels([]string{"running", "wontfix"})
	if err != nil || !reflect.DeepEqual(created, []string{"wontfix"}) {
		t.Fatalf("got %q %v", created, err)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("calls %q", rec.calls)
	}
	if q := arg(rec.calls[0], "query"); strings.Contains(q, "issue(") || arg(rec.calls[0], "l0") != "running" || arg(rec.calls[0], "l1") != "wontfix" {
		t.Fatalf("resolve call %q", rec.calls[0])
	}
	mutation(t, rec.calls[1], "createLabel", map[string]string{"repo": repoID, "label": "wontfix", "color": "ededed"})

	gh, rec = github(t, reply{body: `{"data":{"repository":{"id":"R_kgDOWIE4Fg","l0":{"id":"LA_running"},"l1":{"id":"LA_wontfix"}}}}`})
	if created, err := gh.EnsureLabels([]string{"running", "wontfix"}); err != nil || created != nil || len(rec.calls) != 1 {
		t.Fatalf("got %q %v, calls %q", created, err, rec.calls)
	}
}

// Children reads the sub-issues of several issues in one query; a number that is no issue has none. The reply
// is recorded from Lorenzo-Se/plandeck, where #15 to #28 are sub-issues of #6.
func TestGitHubChildren(t *testing.T) {
	gh, rec := github(t, reply{file: "children.json", code: 1, stderr: "gh: Could not resolve to an Issue with the number of 9999."})
	got, err := gh.Children([]int{6, 15, 9999})
	if err != nil {
		t.Fatal(err)
	}
	var want []int
	for n := 15; n <= 28; n++ {
		want = append(want, n)
	}
	if !reflect.DeepEqual(got[6].Numbers, want) || got[6].Outside != 0 || got[15].Count() != 0 || got[9999].Count() != 0 {
		t.Fatalf("got %v", got)
	}
	if q := arg(rec.calls[0], "query"); !strings.Contains(q, "i6:issue(number:6){subIssues(first:100){nodes{number repository{nameWithOwner}}}}") {
		t.Fatalf("query %q", q)
	}
}

// A sub-issue in another repository counts, but has no number here.
func TestGitHubChildrenOutside(t *testing.T) {
	gh, _ := github(t, reply{body: `{"data":{"repository":{"i6":{"subIssues":{"nodes":[` +
		`{"number":7,"repository":{"nameWithOwner":"lorenzo-se/Plandeck"}},{"number":3,"repository":{"nameWithOwner":"acme/other"}}]}}}}}`})
	got, err := gh.Children([]int{6})
	if err != nil || !reflect.DeepEqual(got[6], Children{Numbers: []int{7}, Outside: 1}) {
		t.Fatalf("got %v %v", got, err)
	}
}
