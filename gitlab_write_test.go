package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
)

// gitLabHost returns a GitLab project holding issues and its fake host, which allows one level of Parents
// as GitLab does inside a project.
func gitLabHost(t *testing.T, issues ...issuehost.Issue) (string, *hosts, *issuehost.Fake) {
	t.Helper()
	dir, h := gitlab(t, "git@gitlab.com:acme/garden.git", "gitlab.com/acme/garden", issues...)
	f := h.byRepo["gitlab.com/acme/garden"]
	f.SetRules(issuehost.ParentRules{Host: "GitLab", Levels: 1})
	return dir, h, f
}

// add --part-of creates the GitLab task already under its Parent; edit --part-of attaches an issue, and
// --part-of none detaches it.
func TestPartOfOnGitLab(t *testing.T) {
	dir, h, f := gitLabHost(t, open(6, "Spec"), sub(open(7, "Ticket"), 6), open(8, "Other"))
	runOK(t, h, dir, "#9 added\n", "add", "Seed packs", "--part-of", "6")
	runOK(t, h, dir, "#8 edited\n", "edit", "8", "--part-of", "6")
	runOK(t, h, dir, "#7 edited\n", "edit", "7", "--part-of", "none")
	wrote(t, f, `create #9 "Seed packs" parent #6`, `set parent #8 #6`, `remove parent #7`)
}

// What GitLab cannot store is refused before anything is written: a second level, and whatever the host
// names as in the way of turning an issue into a GitLab task.
func TestPartOfOnGitLabRefuses(t *testing.T) {
	dir, h, f := gitLabHost(t, open(6, "Spec"), sub(open(7, "Ticket"), 6), open(8, "Other"), open(9, "Mockups"))
	runRefused(t, h, f, dir, "GitLab allows one level: (new) would be part of #7, which is part of #6\n", "add", "x", "--part-of", "7")
	f.Block(9, "#9 cannot become a GitLab task: it would lose its designs")
	runRefused(t, h, f, dir, "#9 cannot become a GitLab task: it would lose its designs\n", "edit", "9", "--part-of", "6")
	f.Block(8, "GitLab allows no task under #8, a GitLab task")
	runRefused(t, h, f, dir, "GitLab allows no task under #8, a GitLab task\n", "add", "x", "--part-of", "8")
	wrote(t, f)
}

// glabScript answers glab like a GitLab instance whose project acme/garden holds open issues #6 and #8 and
// the GitLab task #7 under #6. reported says whether the instance reports its parent rules; an older
// instance does not know widgetDefinitions. Mutations fail the test: these runs must not write.
func glabScript(t *testing.T, reported bool) issuehost.Runner {
	return func(name string, args ...string) ([]byte, error) {
		t.Helper()
		var query string
		for k := 0; k+1 < len(args); k++ {
			if args[k] == "-f" && strings.HasPrefix(args[k+1], "query=") {
				query = strings.TrimPrefix(args[k+1], "query=")
			}
		}
		const user = `"currentUser":{"username":"plandeck-test"}`
		item := func(n int, title, typ string, parent int) string {
			children := `[]`
			if n == 6 {
				children = `[{"iid":"7","namespace":{"fullPath":"acme/garden"}}]`
			}
			h := `{"type":"HIERARCHY","hasChildren":` + fmt.Sprint(n == 6) + `,"children":{"nodes":` + children + `},"parent":null}`
			if parent != 0 {
				h = fmt.Sprintf(`{"type":"HIERARCHY","hasChildren":false,"children":{"nodes":[]},"parent":{"iid":"%d","workItemType":{"name":"Issue"},"namespace":{"fullPath":"acme/garden"}}}`, parent)
			}
			return fmt.Sprintf(`{"id":"gid://gitlab/WorkItem/%d","iid":"%d","title":%q,"webUrl":"https://gitlab.example.com/acme/garden/-/work_items/%d",`+
				`"state":"OPEN","closedAt":null,"workItemType":{"name":%q},"widgets":[{"type":"LABELS","labels":{"nodes":[]}},%s]}`, 100+n, n, title, n, typ, h)
		}
		switch {
		case strings.HasPrefix(query, "mutation"):
			t.Fatalf("unexpected write %q", args)
		case strings.Contains(query, "widgetDefinitions") && !reported:
			return []byte(`{"errors":[{"message":"Field 'widgetDefinitions' doesn't exist on type 'WorkItemType'"}]}`),
				&issuehost.ExitError{Code: 1, Stderr: "glab: Field 'widgetDefinitions' doesn't exist on type 'WorkItemType'\n"}
		case strings.Contains(query, "workItemTypes"):
			return []byte(`{"data":{` + user + `,"project":{"fullPath":"acme/garden","workItemTypes":{"nodes":[` +
				`{"id":"gid://gitlab/WorkItems::Type/1","name":"Issue","widgetDefinitions":[{"type":"HIERARCHY","allowedChildTypes":{"nodes":[{"name":"Task"}]}}]},` +
				`{"id":"gid://gitlab/WorkItems::Type/5","name":"Task","widgetDefinitions":[{"type":"HIERARCHY","allowedChildTypes":{"nodes":[]}}]}]}}}}`), nil
		case slices.Contains(args, "state=closed"):
			return []byte(`{"data":{` + user + `,"project":{"fullPath":"acme/garden","workItems":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`), nil
		case strings.Contains(query, "workItems"):
			return []byte(`{"data":{` + user + `,"project":{"fullPath":"acme/garden","workItems":{"pageInfo":{"hasNextPage":false},"nodes":[` +
				item(6, "Spec", "Issue", 0) + `,` + item(7, "Ticket", "Task", 6) + `,` + item(8, "Other", "Issue", 0) + `]}}}}`), nil
		}
		t.Fatalf("unexpected glab call %q", args)
		return nil, nil
	}
}

// The parent rules come from the instance; one that does not report them gets one level all the same, and
// the write is refused before anything reaches GitLab.
func TestGitLabParentRulesAtTheCommandLine(t *testing.T) {
	for _, reported := range []bool{true, false} {
		dir, h := gitlab(t, "https://gitlab.example.com/acme/garden.git", "gitlab.example.com/acme/garden")
		h.glab = []string{"gitlab.example.com"}
		env := h.env()
		env.GitLab = func(host, path string) issuehost.Host {
			return issuehost.NewGitLab(host, path, glabScript(t, reported))
		}
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"add", "x", "--part-of", "7"}, "GitLab allows one level: (new) would be part of #7, which is part of #6\n"},
			{[]string{"edit", "6", "--part-of", "8"}, "GitLab allows one level: #7 would be part of #6, which is part of #8\n"},
		} {
			out, errOut, code := runEnv(env, dir, tc.args...)
			if out != "" || errOut != tc.want || code != 1 {
				t.Fatalf("reported %v, %q: got %q %q %d", reported, tc.args, out, errOut, code)
			}
		}
	}
}

// drop and reopen behave as on GitHub; the GitLab adapter adds and takes away wontfix.
func TestStateCommandsOnGitLab(t *testing.T) {
	dir, h, f := gitLabHost(t, garden...)
	runOK(t, h, dir, "2-post-a-harvest\n", "start", "2")
	runOK(t, h, dir, "#8 dropped\n", "drop", "8", "--reason", "accounts stay")
	runOK(t, h, dir, "#8 reopened\n", "reopen", "8")
	runOK(t, h, dir, "#2 done\n", "done", "2")
	wrote(t, f, `add labels #2 "running"`, `comment #8 "accounts stay"`, `close #8 as not planned`, `reopen #8`, `close #2 as done`)
}
