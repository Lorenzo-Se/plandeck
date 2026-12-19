package issuehost

import (
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The files in testdata/gitlab were recorded from gitlab.com with the adapter's queries, anonymously: their
// currentUser was filled in afterwards, and the issue lists were cut down to a few nodes per page.

func gitlab(t *testing.T, path string, replies ...reply) (*GitLab, *recorder) {
	rec := &recorder{t: t, dir: "testdata/gitlab", replies: replies}
	return NewGitLab("gitlab.com", path, rec.run), rec
}

// flag returns the value after the flag name in a recorded call, "" when the call has none.
func flag(call []string, name string) string {
	for i := 0; i+1 < len(call); i++ {
		if call[i] == name {
			return call[i+1]
		}
	}
	return ""
}

func TestGitLabIssuesOpenAndRecentlyClosed(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/cli",
		reply{file: "open-page1.json"}, reply{file: "open-page2.json"}, reply{file: "closed.json", stderr: "[glab] Update available: 1.136.0\n"})
	issues, err := gl.Issues(longAgo)
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(issues); !reflect.DeepEqual(got, []int{249, 310, 405, 443, 624, 7957, 7999}) {
		t.Fatalf("numbers %v", got)
	}
	got := byNumber(issues, 443)
	if got.Title != "Allow mr checkout to pick a different source branch" || got.State != Open ||
		got.URL != "https://gitlab.com/gitlab-org/cli/-/work_items/443" ||
		len(got.Labels) != 12 || got.Labels[0] != "UI text" || got.Labels[11] != "type::feature" ||
		!strings.HasPrefix(got.Body, "*Created by: maxice8*") || !got.ClosedAt.IsZero() || got.Parent != 0 || got.OutsideParent != "" {
		t.Fatalf("#443 = %+v", got)
	}
	done := byNumber(issues, 310)
	if done.State != Closed || done.Reason != "" || !done.ClosedAt.Equal(time.Date(2026, 10, 21, 2, 17, 11, 0, time.UTC)) {
		t.Fatalf("#310 = %+v", done)
	}
	if len(rec.calls) != 3 {
		t.Fatalf("calls %q", rec.calls)
	}
	for _, c := range rec.calls {
		if !reflect.DeepEqual(c[:3], []string{"glab", "api", "graphql"}) || flag(c, "--hostname") != "gitlab.com" || arg(c, "path") != "gitlab-org/cli" {
			t.Fatalf("call %q", c)
		}
	}
	page1, page2, closed := rec.calls[0], rec.calls[1], rec.calls[2]
	if arg(page1, "state") != "opened" || arg(page1, "closedAfter") != "" || arg(page1, "cursor") != "" {
		t.Fatalf("open call %q", page1)
	}
	if arg(page2, "cursor") != "eyJjcmVhdGVkX2F0IjoiMjAyNS0wNy0zMCAwNToxMDoyMC44NzcxOTIwMDAgKzAwMDAiLCJpZCI6IjE3MTI4NzU5NiJ9" {
		t.Fatalf("second page call %q", page2)
	}
	if arg(closed, "state") != "closed" || arg(closed, "closedAfter") != "2026-09-19T00:00:00Z" {
		t.Fatalf("closed call %q", closed)
	}
	if q := arg(page1, "query"); !strings.Contains(q, "types:[ISSUE,TASK]") {
		t.Fatalf("query %q", q)
	}
}

// GitLab tasks are issues too; a task under an issue of the project has it as Parent, an epic is a Parent
// outside the project, and an issue closed with wontfix is Dropped.
func TestGitLabLookupTasksParentsAndWontfix(t *testing.T) {
	// 999999999 names no work item; GitLab leaves it out of the answer.
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "lookup.json"})
	issues, err := gl.Lookup([]int{629994, 649817, 649865, 999999999})
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(issues); !reflect.DeepEqual(got, []int{629994, 649817, 649865}) {
		t.Fatalf("numbers %v", got)
	}
	if task := byNumber(issues, 649865); task.Parent != 649817 || task.OutsideParent != "" || task.State != Closed ||
		task.URL != "https://gitlab.com/gitlab-org/gitlab/-/work_items/649865" {
		t.Fatalf("task #649865 = %+v", task)
	}
	if parent := byNumber(issues, 649817); parent.Parent != 0 || parent.OutsideParent != "" || parent.State != Open {
		t.Fatalf("issue #649817 = %+v", parent)
	}
	if dropped := byNumber(issues, 629994); dropped.State != Dropped || dropped.Reason != "wontfix" ||
		dropped.Parent != 0 || dropped.OutsideParent != "gitlab-org&23596" ||
		!dropped.ClosedAt.Equal(time.Date(2026, 11, 5, 5, 29, 31, 0, time.UTC)) {
		t.Fatalf("#629994 = %+v", dropped)
	}
	c := rec.calls[0]
	if flag(c, "--hostname") != "gitlab.com" || arg(c, "path") != "gitlab-org/gitlab" ||
		arg(c, "iids") != `["629994","649817","649865","999999999"]` || flag(c, "-F") != `iids=["629994","649817","649865","999999999"]` {
		t.Fatalf("call %q", c)
	}
}

// An issue GitLab closed as a duplicate ("Mark as duplicate", /duplicate) is Dropped, as on GitHub: of an issue
// of the same project or of another one.
func TestGitLabLookupDuplicateIsDropped(t *testing.T) {
	gl, _ := gitlab(t, "gitlab-org/cli", reply{file: "duplicate.json"})
	issues, err := gl.Lookup([]int{8580, 8790, 8791})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{8580, 8791} {
		if i := byNumber(issues, n); i.State != Dropped || i.Reason != "a duplicate" {
			t.Fatalf("#%d = %+v", n, i)
		}
	}
	if done := byNumber(issues, 8790); done.State != Closed || done.Reason != "" {
		t.Fatalf("#8790 = %+v", done)
	}
}

// noDuplicateField is how an instance older than GitLab 17.8 answers a query for duplicatedToWorkItemUrl.
// Hand-made from GitLab's wording for an unknown field, as in gqlerror.json.
var noDuplicateField = reply{body: `{"errors":[{"message":"Field 'duplicatedToWorkItemUrl' doesn't exist on type 'WorkItem'"}]}`,
	code: 1, stderr: "glab: Field 'duplicatedToWorkItemUrl' doesn't exist on type 'WorkItem'\n"}

// An instance without duplicatedToWorkItemUrl (before GitLab 17.8) is read without it: the first query is asked
// again without the field, and every later one of the command leaves it out at once.
func TestGitLabIssuesOnAnInstanceWithoutDuplicates(t *testing.T) {
	gl, rec := gitlab(t, "gitlab-org/cli",
		noDuplicateField, reply{file: "open-page1.json"}, reply{file: "open-page2.json"}, reply{file: "closed.json"})
	issues, err := gl.Issues(longAgo)
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(issues); !reflect.DeepEqual(got, []int{249, 310, 405, 443, 624, 7957, 7999}) {
		t.Fatalf("numbers %v", got)
	}
	if done := byNumber(issues, 310); done.State != Closed || done.Reason != "" {
		t.Fatalf("#310 = %+v", done)
	}
	for k, c := range rec.calls {
		if asks := strings.Contains(arg(c, "query"), "duplicatedToWorkItemUrl"); asks != (k == 0) {
			t.Fatalf("call %d asks for duplicatedToWorkItemUrl: %v", k, asks)
		}
	}
}

// Without duplicates, wontfix still marks a closed issue as Dropped.
func TestGitLabLookupOnAnInstanceWithoutDuplicates(t *testing.T) {
	gl, _ := gitlab(t, "gitlab-org/gitlab", noDuplicateField, reply{file: "lookup.json"})
	issues, err := gl.Lookup([]int{629994, 649817, 649865})
	if err != nil {
		t.Fatal(err)
	}
	if dropped := byNumber(issues, 629994); dropped.State != Dropped || dropped.Reason != "wontfix" {
		t.Fatalf("#629994 = %+v", dropped)
	}
}

func TestGitLabEpicParentIsOutside(t *testing.T) {
	gl, _ := gitlab(t, "gitlab-org/cli", reply{file: "open-page1.json"}, reply{file: "open-page2.json"}, reply{file: "closed.json"})
	issues, err := gl.Issues(longAgo)
	if err != nil {
		t.Fatal(err)
	}
	if i := byNumber(issues, 7999); i.Parent != 0 || i.OutsideParent != "gitlab-org&24373" {
		t.Fatalf("#7999 = %+v", i)
	}
}

func TestGitLabLookupAsksInBatches(t *testing.T) {
	var many []int
	for n := 1; n <= 150; n++ {
		many = append(many, n)
	}
	gl, rec := gitlab(t, "gitlab-org/gitlab", reply{file: "lookup.json"}, reply{file: "lookup.json"})
	if _, err := gl.Lookup(many); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 2 || !strings.HasPrefix(arg(rec.calls[1], "iids"), `["101",`) {
		t.Fatalf("calls %q", rec.calls)
	}
}

func TestGitLabErrors(t *testing.T) {
	notFound := fmt.Errorf(`exec: "glab": %w`, exec.ErrNotFound)
	for _, tc := range []struct {
		name, host string
		reply      reply
		want       string
	}{
		{"glab missing", "gitlab.com", reply{err: notFound},
			"glab not installed: install the GitLab CLI from https://gitlab.com/gitlab-org/cli and run glab auth login"},
		{"glab missing, self-hosted", "git.example.com", reply{err: notFound},
			"glab not installed: install the GitLab CLI from https://gitlab.com/gitlab-org/cli and run glab auth login --hostname git.example.com"},
		// Without a login glab asks anonymously and succeeds.
		{"not logged in", "gitlab.com", reply{file: "anonymous.json"}, "glab not logged in to gitlab.com: run glab auth login"},
		{"not logged in, self-hosted", "git.example.com", reply{file: "anonymous.json"},
			"glab not logged in to git.example.com: run glab auth login --hostname git.example.com"},
		{"no network", "git.example.com", reply{code: 1, stderr: "   ERROR  \n          \n  Post \"https://git.example.com/api/graphql\": dial tcp: lookup git.example.com: no such host.                 \n\n"},
			`glab api graphql failed: Post "https://git.example.com/api/graphql": dial tcp: lookup git.example.com: no such host.`},
		{"unknown project", "gitlab.com", reply{file: "noproject.json"},
			"GitLab project gitlab.com/acme/garden not found, or glab has no access to it"},
		{"GraphQL error", "gitlab.com", reply{file: "gqlerror.json", code: 1, stderr: "glab: Field 'nope' doesn't exist on type 'Project'\n"},
			"glab api graphql failed: Field 'nope' doesn't exist on type 'Project'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, call := range []func(*GitLab) error{
				func(gl *GitLab) error { _, err := gl.Issues(longAgo); return err },
				func(gl *GitLab) error { _, err := gl.Lookup([]int{1}); return err },
			} {
				rec := &recorder{t: t, dir: "testdata/gitlab", replies: []reply{tc.reply}}
				if err := call(NewGitLab(tc.host, "acme/garden", rec.run)); err == nil || err.Error() != tc.want {
					t.Fatalf("got %v", err)
				}
			}
		})
	}
}

// A host is GitLab when glab is logged in to it: glab auth status exits 0 then, 1 for any other host.
func TestGitLabKnows(t *testing.T) {
	for _, tc := range []struct {
		reply reply
		want  bool
	}{
		{reply{}, true},
		{reply{code: 1, stderr: "x could not authenticate to one or more of the configured GitLab instances.\n"}, false},
		{reply{err: fmt.Errorf(`exec: "glab": %w`, exec.ErrNotFound)}, false},
	} {
		rec := &recorder{t: t, dir: "testdata/gitlab", replies: []reply{tc.reply}}
		if got := GitLabKnows("git.example.com", rec.run); got != tc.want {
			t.Fatalf("%+v: got %v", tc.reply, got)
		}
		if !reflect.DeepEqual(rec.calls[0], []string{"glab", "auth", "status", "--hostname", "git.example.com"}) {
			t.Fatalf("call %q", rec.calls[0])
		}
	}
}

// glab sends a token from the environment to whatever host it talks to, so the environment keeps those tokens
// only for the host they are meant for: GITLAB_HOST, gitlab.com when it is unset.
func TestGitLabEnvKeepsTokensForTheirHostOnly(t *testing.T) {
	tokens := []string{"GITLAB_TOKEN=t1", "GITLAB_ACCESS_TOKEN=t2", "OAUTH_TOKEN=t3"}
	base := []string{"PATH=/bin", "HOME=/home/me"}
	withTokens := append(append([]string{}, base...), tokens...)
	for _, tc := range []struct {
		env  []string
		host string
		want []string
	}{
		{withTokens, "gitlab.com", withTokens},
		{withTokens, "GitLab.com", withTokens},
		{withTokens, "gitlab.evil.example", base},
		{append([]string{"GITLAB_HOST=https://git.example.com:8443"}, withTokens...), "git.example.com",
			append([]string{"GITLAB_HOST=https://git.example.com:8443"}, withTokens...)},
		{append([]string{"GITLAB_HOST=git.example.com"}, withTokens...), "git.example.com",
			append([]string{"GITLAB_HOST=git.example.com"}, withTokens...)},
		{append([]string{"GITLAB_HOST=git.example.com"}, withTokens...), "gitlab.com",
			append([]string{"GITLAB_HOST=git.example.com"}, base...)},
	} {
		if got := gitLabEnv(tc.env, tc.host); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q for %s: got %q, want %q", tc.env, tc.host, got, tc.want)
		}
	}
}
