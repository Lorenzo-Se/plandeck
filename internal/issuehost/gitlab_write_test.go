package issuehost

import (
	"errors"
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
