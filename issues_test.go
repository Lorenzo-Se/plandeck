package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
	"github.com/Lorenzo-Se/plandeck/internal/source"
)

// today is the date the issue source tests run on; its 90-day window starts on 2026-09-19.
var today = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func open(n int, title string, labels ...string) issuehost.Issue {
	return issuehost.Issue{Number: n, Title: title, State: issuehost.Open, Labels: labels}
}

func closed(n int, title, on string, labels ...string) issuehost.Issue {
	return issuehost.Issue{Number: n, Title: title, State: issuehost.Closed, ClosedAt: day(on), Labels: labels}
}

func dropped(n int, title, on string, labels ...string) issuehost.Issue {
	return issuehost.Issue{Number: n, Title: title, State: issuehost.Dropped, Reason: "not planned", ClosedAt: day(on), Labels: labels}
}

// garden is a GitHub project: Social has the lowest open issue (#2), so it comes before Accounts, which holds
// #1; #6 has no group. #10 was closed long ago but #11 needs it; #9 was dropped; a pull request never shows.
var garden = []issuehost.Issue{
	closed(1, "Sign-up form", "2026-12-01", "group:Accounts"),
	open(2, "Post a harvest", "group:Social"),
	open(3, "Password reset", "group:Accounts", "needs:#1"),
	open(4, "Profile page", "group:Accounts", "running"),
	open(5, "Comment on a harvest", "group:Social", "needs:#4"),
	open(6, "Fix the footer", "bug"),
	open(8, "Delete the account", "group:Accounts", "after:#1"),
	dropped(9, "Login with a magic link", "2026-11-01", "group:Accounts"),
	closed(10, "Pick a database", "2025-01-10", "group:Accounts"),
	open(11, "Store the profiles", "group:Accounts", "needs:#10"),
}

const gardenNext = "#2  Post a harvest\n" +
	"#3  Password reset\n" +
	"#8  Delete the account\n" +
	"#11  Store the profiles\n" +
	"#6  Fix the footer\n"

// hosts opens fake issue hosts and records which repositories were opened: a GitHub repository as
// "owner/name", a GitLab project as "host/path".
type hosts struct {
	byRepo map[string]*issuehost.Fake
	opened []string
	glab   []string // hosts glab is logged in to
}

func (h *hosts) env() source.Env {
	open := func(repo string) issuehost.Host {
		h.opened = append(h.opened, repo)
		if f, ok := h.byRepo[repo]; ok {
			return f
		}
		return issuehost.NewFake()
	}
	return source.Env{
		GitHub:   func(owner, name string) issuehost.Host { return open(owner + "/" + name) },
		GitLab:   func(host, path string) issuehost.Host { return open(host + "/" + path) },
		OnGitLab: func(host string) bool { return slices.Contains(h.glab, host) },
		Now:      func() time.Time { return today },
	}
}

// github creates a git repository whose origin is remote and a fake host for acme/garden that holds issues.
func github(t *testing.T, remote string, issues ...issuehost.Issue) (string, *hosts) {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "remote", "add", "origin", remote}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir, &hosts{byRepo: map[string]*issuehost.Fake{"acme/garden": issuehost.NewFake(issues...)}}
}

func runEnv(env source.Env, cwd string, args ...string) (stdout, stderr string, code int) {
	var out, errOut bytes.Buffer
	code = runWith(env, args, cwd, &out, &errOut)
	return out.String(), errOut.String(), code
}

func TestNextFromGitHubIssues(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", garden...)
	out, errOut, code := runEnv(h.env(), dir, "next")
	if out != gardenNext || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if len(h.opened) != 1 || h.opened[0] != "acme/garden" {
		t.Fatalf("opened %q", h.opened)
	}
}

func TestGitHubRemoteForms(t *testing.T) {
	for _, remote := range []string{
		"https://github.com/acme/garden",
		"git@github.com:acme/garden.git",
		"ssh://git@github.com/acme/garden.git",
		"https://GitHub.com/acme/garden/",
	} {
		dir, h := github(t, remote, garden...)
		if out, errOut, code := runEnv(h.env(), dir, "next"); out != gardenNext || code != 0 {
			t.Fatalf("%s: got %q %q %d", remote, out, errOut, code)
		}
	}
}

func TestNextFromGitHubSubfolder(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", garden...)
	sub := filepath.Join(dir, "web", "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, errOut, code := runEnv(h.env(), sub, "next"); out != gardenNext || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// docs/roadmap.toml wins over the GitHub remote, unless --source or --repo say otherwise.
func TestTOMLBeforeIssues(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", garden...)
	data, err := os.ReadFile("testdata/gardenshare/docs/roadmap.toml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "roadmap.toml"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, errOut, code := runEnv(h.env(), dir, "next"); out != gardenshareNext || code != 0 || len(h.opened) != 0 {
		t.Fatalf("detected: got %q %q %d, opened %q", out, errOut, code, h.opened)
	}
	for _, args := range [][]string{{"--source", "issues", "next"}, {"next", "--source=issues"}} {
		if out, errOut, code := runEnv(h.env(), dir, args...); out != gardenNext || code != 0 {
			t.Fatalf("%q: got %q %q %d", args, out, errOut, code)
		}
	}
	if out, errOut, code := runEnv(h.env(), dir, "next", "--source", "toml"); out != gardenshareNext || code != 0 {
		t.Fatalf("--source toml: got %q %q %d", out, errOut, code)
	}
}

func TestRepoFlag(t *testing.T) {
	dir, h := github(t, "https://github.com/someone/garden-fork.git")
	h.byRepo["acme/garden"] = issuehost.NewFake(garden...)
	for _, args := range [][]string{{"next", "--repo", "acme/garden"}, {"--repo=acme/garden", "next"}} {
		h.opened = nil
		if out, errOut, code := runEnv(h.env(), dir, args...); out != gardenNext || code != 0 {
			t.Fatalf("%q: got %q %q %d", args, out, errOut, code)
		}
		if len(h.opened) != 1 || h.opened[0] != "acme/garden" {
			t.Fatalf("opened %q", h.opened)
		}
	}
	// --repo needs no git repository at all.
	if out, errOut, code := runEnv(h.env(), t.TempDir(), "next", "--repo", "acme/garden"); out != gardenNext || code != 0 {
		t.Fatalf("outside git: got %q %q %d", out, errOut, code)
	}
}

func TestNoRoadmapSource(t *testing.T) {
	plain := t.TempDir()
	bitbucket, h := github(t, "https://bitbucket.org/acme/garden.git")
	noOrigin := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", noOrigin).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	const none = "no docs/roadmap.toml in this folder or above (run plandeck init)\n"
	for _, tc := range []struct {
		dir  string
		args []string
		want string
	}{
		{plain, []string{"next"}, none},
		{noOrigin, []string{"next"}, none},
		{bitbucket, []string{"check"}, none + "origin is on bitbucket.org: if that is a GitLab instance, run glab auth login --hostname bitbucket.org\n"},
		{plain, []string{"next", "--source", "toml"}, none},
		{plain, []string{"next", "--source", "issues"}, "no GitHub or GitLab origin remote here: name the repository with --repo owner/name or --repo host/group/project\n"},
		{plain, []string{"next", "--source", "jira"}, "--source must be toml or issues, not \"jira\"\n"},
		{plain, []string{"next", "--repo", "garden"}, "--repo must be owner/name or host/group/project, not \"garden\"\n"},
		{plain, []string{"next", "--repo", "gitlab.com/garden"}, "--repo must be owner/name or host/group/project, not \"gitlab.com/garden\"\n"},
		{plain, []string{"next", "--repo", "acme/garden", "--source", "toml"}, "--repo names the repository of the issue source; it does not go with --source toml\n"},
	} {
		out, errOut, code := runEnv(h.env(), tc.dir, tc.args...)
		if out != "" || errOut != tc.want || code != 1 {
			t.Errorf("%q: got %q %q %d", tc.args, out, errOut, code)
		}
	}
	if len(h.opened) != 0 {
		t.Fatalf("opened %q", h.opened)
	}
}

func TestFlagWithoutValue(t *testing.T) {
	out, errOut, code := runEnv(source.Env{}, t.TempDir(), "next", "--repo")
	if out != "" || !strings.Contains(errOut, "plandeck next") || code != 2 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestIssueHostProblem(t *testing.T) {
	dir, h := github(t, "git@github.com:acme/garden.git", garden...)
	h.byRepo["acme/garden"].Fail(errors.New("gh not logged in: run gh auth login"))
	for _, cmd := range []string{"next", "check"} {
		out, errOut, code := runEnv(h.env(), dir, cmd)
		if out != "" || errOut != "gh not logged in: run gh auth login\n" || code != 1 {
			t.Fatalf("%s: got %q %q %d", cmd, out, errOut, code)
		}
	}
}

func TestCheckGitHubValid(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", garden...)
	if out, errOut, code := runEnv(h.env(), dir, "check"); out != "" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// check reports what was done to the issues outside plandeck.
func TestCheckGitHubProblems(t *testing.T) {
	issues := append(append([]issuehost.Issue{}, garden...),
		open(12, "Badges", "group:Social", "needs:#9", "after:#9", "needs::#4", "needs:#99"),
		open(13, "Weekly digest", "group:Social", "running", "needs:#2", "group:Mail", "group:"),
		dropped(14, "Old badges", "2026-12-02", "needs:#9", "needs:x"),
		closed(15, "Newsletter", "2026-12-03", "group:Mail", "needs:#77", "group:Social"),
	)
	dir, h := github(t, "https://github.com/acme/garden.git", issues...)
	out, errOut, code := runEnv(h.env(), dir, "check")
	want := "#12: needs #9, which was closed as not planned\n" +
		"#12: after #9, which was closed as not planned\n" +
		"#12: label \"needs::#4\" is not needs:#<number>\n" +
		"#13: labels group:Social and group:Mail, but a task has one group\n" +
		"#13: label \"group:\" names no group\n" +
		"#12: needs unknown id \"#99\"\n" +
		"#13: running but needs #2, which is not done\n"
	if out != "" || errOut != want || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if out, errOut, code := runEnv(h.env(), dir, "next"); out != "" || errOut != want || code != 1 {
		t.Fatalf("next: got %q %q %d", out, errOut, code)
	}
}

// Parents are the host's sub-issue links: a part-of: label means nothing, a Parent in another repository is
// none, and a Dropped Parent with open children is a problem.
func TestCheckGitHubParents(t *testing.T) {
	sub := func(i issuehost.Issue, parent int) issuehost.Issue { i.Parent = parent; return i }
	outside := open(13, "Share recipes", "group:Social")
	outside.OutsideParent = "acme/recipes#4"
	issues := append(append([]issuehost.Issue{}, garden...),
		sub(open(12, "Badges", "group:Social", "part-of:#77"), 9),
		outside,
		sub(open(14, "Harvest photos", "group:Social"), 2),
	)
	dir, h := github(t, "https://github.com/acme/garden.git", issues...)
	out, errOut, code := runEnv(h.env(), dir, "check")
	if out != "" || errOut != "#12: part of #9, which was closed as not planned\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// gitlab creates a git repository whose origin is remote and a fake GitLab host for project that holds
// issues; project is "host/path".
func gitlab(t *testing.T, remote, project string, issues ...issuehost.Issue) (string, *hosts) {
	t.Helper()
	dir, h := github(t, remote)
	h.byRepo = map[string]*issuehost.Fake{project: issuehost.NewFake(issues...)}
	return dir, h
}

// A GitLab origin selects the issue source: on gitlab.com, or on any host glab is logged in to; subgroups
// belong to the project path.
func TestNextFromGitLabIssues(t *testing.T) {
	for _, tc := range []struct {
		remote, project string
		glab            []string
	}{
		{"https://gitlab.com/acme/garden.git", "gitlab.com/acme/garden", nil},
		{"git@gitlab.com:acme/garden.git", "gitlab.com/acme/garden", nil},
		{"https://gitlab.com/acme/plants/garden", "gitlab.com/acme/plants/garden", nil},
		{"ssh://git@gitlab.example.com:2222/acme/garden.git", "gitlab.example.com/acme/garden", []string{"gitlab.example.com"}},
		{"https://git.example.com/acme/garden.git", "git.example.com/acme/garden", []string{"git.example.com"}},
	} {
		dir, h := gitlab(t, tc.remote, tc.project, garden...)
		h.glab = tc.glab
		out, errOut, code := runEnv(h.env(), dir, "next")
		if out != gardenNext || errOut != "" || code != 0 {
			t.Fatalf("%s: got %q %q %d", tc.remote, out, errOut, code)
		}
		if len(h.opened) != 1 || h.opened[0] != tc.project {
			t.Fatalf("%s: opened %q", tc.remote, h.opened)
		}
	}
}

// A host is GitLab only when glab is logged in to it: a host named gitlab.<domain> is trusted no more than
// any other, so that a cloned repository cannot make glab send its token to a host of its choice.
func TestHostNamedGitLabIsNotTrusted(t *testing.T) {
	dir, h := gitlab(t, "https://gitlab.evil.example/acme/garden.git", "gitlab.evil.example/acme/garden", garden...)
	if out, errOut, code := runEnv(h.env(), dir, "next"); out != "" ||
		errOut != "no docs/roadmap.toml in this folder or above (run plandeck init)\n"+
			"origin is on gitlab.evil.example: if that is a GitLab instance, run glab auth login --hostname gitlab.evil.example\n" ||
		code != 1 || len(h.opened) != 0 {
		t.Fatalf("got %q %q %d, opened %q", out, errOut, code, h.opened)
	}
}

// --source issues on a host glab is not logged in to asks for the host to be named instead of trying it.
func TestSourceIssuesOnUnknownHost(t *testing.T) {
	dir, h := gitlab(t, "https://git.example.com/acme/garden.git", "git.example.com/acme/garden", garden...)
	if out, errOut, code := runEnv(h.env(), dir, "next"); out != "" ||
		errOut != "no docs/roadmap.toml in this folder or above (run plandeck init)\n"+
			"origin is on git.example.com: if that is a GitLab instance, run glab auth login --hostname git.example.com\n" ||
		code != 1 || len(h.opened) != 0 {
		t.Fatalf("detected: got %q %q %d, opened %q", out, errOut, code, h.opened)
	}
	out, errOut, code := runEnv(h.env(), dir, "next", "--source", "issues")
	if out != "" || errOut != "git.example.com is not a GitLab host glab is logged in to: run glab auth login --hostname git.example.com, "+
		"or name the repository with --repo host/group/project\n" || code != 1 || len(h.opened) != 0 {
		t.Fatalf("--source issues: got %q %q %d, opened %q", out, errOut, code, h.opened)
	}
	h.glab = []string{"git.example.com"}
	if out, errOut, code := runEnv(h.env(), dir, "next", "--source", "issues"); out != gardenNext || code != 0 {
		t.Fatalf("--source issues, logged in: got %q %q %d", out, errOut, code)
	}
}

func TestRepoFlagOnGitLab(t *testing.T) {
	for _, repo := range []string{"gitlab.com/acme/garden", "git.example.com/acme/plants/garden"} {
		dir, h := gitlab(t, "https://github.com/someone/garden-fork.git", repo, garden...)
		if out, errOut, code := runEnv(h.env(), dir, "next", "--repo", repo); out != gardenNext || code != 0 {
			t.Fatalf("%s: got %q %q %d", repo, out, errOut, code)
		}
		if len(h.opened) != 1 || h.opened[0] != repo {
			t.Fatalf("%s: opened %q", repo, h.opened)
		}
	}
}

func TestGitLabHostProblem(t *testing.T) {
	dir, h := gitlab(t, "git@gitlab.com:acme/garden.git", "gitlab.com/acme/garden", garden...)
	h.byRepo["gitlab.com/acme/garden"].Fail(errors.New("glab not logged in to gitlab.com: run glab auth login"))
	out, errOut, code := runEnv(h.env(), dir, "check")
	if out != "" || errOut != "glab not logged in to gitlab.com: run glab auth login\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// On GitLab a GitLab task under an issue has that issue as Parent, an epic is a Parent outside the project,
// and issues closed with wontfix are Dropped.
func TestCheckGitLabParentsAndWontfix(t *testing.T) {
	wontfix := func(i issuehost.Issue) issuehost.Issue { i.Reason = "wontfix"; return i }
	task := func(i issuehost.Issue, parent int) issuehost.Issue { i.Parent = parent; return i }
	epic := open(13, "Share recipes", "group:Social")
	epic.OutsideParent = "acme&4"
	issues := []issuehost.Issue{
		open(2, "Post a harvest", "group:Social"),
		task(open(3, "Harvest photos", "group:Social"), 2),
		epic,
		wontfix(dropped(9, "Login with a magic link", "2026-11-01", "group:Accounts", "wontfix")),
		task(open(12, "Magic link mail", "group:Accounts"), 9),
		open(14, "Badges", "group:Social", "needs:#9"),
	}
	dir, h := gitlab(t, "https://gitlab.com/acme/garden.git", "gitlab.com/acme/garden", issues...)
	out, errOut, code := runEnv(h.env(), dir, "check")
	want := "#12: part of #9, which was closed as wontfix\n" +
		"#14: needs #9, which was closed as wontfix\n"
	if out != "" || errOut != want || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	dir, h = gitlab(t, "https://gitlab.com/acme/garden.git", "gitlab.com/acme/garden", issues[:4]...)
	out, errOut, code = runEnv(h.env(), dir, "show", "#3")
	if !strings.Contains(out, "part of") || !strings.Contains(out, "#2 (ready)") || code != 0 {
		t.Fatalf("show #3: got %q %q %d", out, errOut, code)
	}
}
