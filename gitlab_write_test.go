package main

import (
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
	runRefused(t, h, f, dir, "GitLab allows one level: #7 already has a Parent\n", "add", "x", "--part-of", "7")
	f.Block(9, "#9 cannot become a GitLab task: it would lose its designs")
	runRefused(t, h, f, dir, "#9 cannot become a GitLab task: it would lose its designs\n", "edit", "9", "--part-of", "6")
	f.Block(8, "GitLab allows no task under #8, a GitLab task")
	runRefused(t, h, f, dir, "GitLab allows no task under #8, a GitLab task\n", "add", "x", "--part-of", "8")
	wrote(t, f)
}
