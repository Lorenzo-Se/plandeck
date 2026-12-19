package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// init --issues on a GitHub project creates the labels the issue source needs and prints the AGENTS.md
// paragraph for the issue source; it creates no roadmap file.
func TestInitIssuesCreatesLabels(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", open(1, "First"))
	f := h.byRepo["acme/garden"]
	out, errOut, code := runEnv(h.env(), dir, "init", "--issues")
	if errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	wrote(t, f, `create label "running"`, `create label "wontfix"`)
	want := "Created the labels running, wontfix in github.com/acme/garden.\n" +
		"The roadmap lives in its issues. Add this to AGENTS.md:\n\n" + issuesAgentsParagraph
	if out != want {
		t.Fatalf("stdout %q, want %q", out, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs", "roadmap.toml")); err == nil {
		t.Fatal("created docs/roadmap.toml")
	}
	for _, want := range []string{"plandeck next", "plandeck check", "the skill `plandeck`", "only after approval", "plandeck add"} {
		if !strings.Contains(issuesAgentsParagraph, want) {
			t.Errorf("paragraph lacks %q", want)
		}
	}
}

const askGarden = "Keep the roadmap in the issues of github.com/acme/garden or in docs/roadmap.toml? [issues/toml] "

// Without --issues or --toml, init asks when the project has no roadmap file but a GitHub remote, and asks
// again until the answer is one of the two.
func TestInitAsksForTheSource(t *testing.T) {
	dir, h := github(t, "git@github.com:acme/garden.git")
	var out, errOut string
	var code int
	withStdin(t, "maybe\nIssues\n", func() { out, errOut, code = runEnv(h.env(), dir, "init") })
	if errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	want := askGarden + "Answer issues or toml: " + "Created the labels running, wontfix in github.com/acme/garden.\n"
	if !strings.HasPrefix(out, want) || !strings.HasSuffix(out, issuesAgentsParagraph) {
		t.Fatalf("stdout %q", out)
	}
	wrote(t, h.byRepo["acme/garden"], `create label "running"`, `create label "wontfix"`)
}

// Answering toml behaves like init without a remote: it creates docs/roadmap.toml and touches no issue.
func TestInitAnswerTOML(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git")
	var out, errOut string
	var code int
	withStdin(t, "toml\n", func() { out, errOut, code = runEnv(h.env(), dir, "init") })
	if out != askGarden+"Created docs/roadmap.toml. Add this to AGENTS.md:\n\n"+agentsParagraph || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs", "roadmap.toml")); err != nil {
		t.Fatal(err)
	}
	wrote(t, h.byRepo["acme/garden"])
}

// Without an answer (stdin ends) init changes nothing and names the flags that skip the question.
func TestInitWithoutAnswer(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git")
	var out, errOut string
	var code int
	withStdin(t, "", func() { out, errOut, code = runEnv(h.env(), dir, "init") })
	if out != askGarden+"\n" || errOut != "no answer: run plandeck init --issues or plandeck init --toml\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs")); err == nil {
		t.Fatal("created docs")
	}
	wrote(t, h.byRepo["acme/garden"])
}

// --toml skips the question and creates the file as before, and so does --source toml.
func TestInitTOMLFlag(t *testing.T) {
	for _, args := range [][]string{{"init", "--toml"}, {"--source", "toml", "init"}} {
		dir, h := github(t, "https://github.com/acme/garden.git")
		out, errOut, code := runEnv(h.env(), dir, args...)
		if out != "Created docs/roadmap.toml. Add this to AGENTS.md:\n\n"+agentsParagraph || errOut != "" || code != 0 {
			t.Fatalf("%q: got %q %q %d", args, out, errOut, code)
		}
		wrote(t, h.byRepo["acme/garden"])
	}
}

// Without a GitHub or GitLab remote there is nothing to ask: init creates docs/roadmap.toml.
func TestInitWithoutRemoteCreatesTOML(t *testing.T) {
	dir, h := github(t, "https://example.com/acme/garden.git")
	out, errOut, code := runEnv(h.env(), dir, "init")
	if out != "Created docs/roadmap.toml. Add this to AGENTS.md:\n\n"+agentsParagraph || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// Labels the repository has already are not created again.
func TestInitIssuesKeepsExistingLabels(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", open(1, "First", "running"))
	out, _, code := runEnv(h.env(), dir, "init", "--issues")
	if !strings.HasPrefix(out, "Created the label wontfix in github.com/acme/garden.\n") || code != 0 {
		t.Fatalf("got %q %d", out, code)
	}
	wrote(t, h.byRepo["acme/garden"], `create label "wontfix"`)
	out, _, code = runEnv(h.env(), dir, "init", "--issues")
	if !strings.HasPrefix(out, "The labels running and wontfix exist in github.com/acme/garden already.\n") || code != 0 {
		t.Fatalf("again: got %q %d", out, code)
	}
	wrote(t, h.byRepo["acme/garden"], `create label "wontfix"`)
}

// A GitLab project is set up the same way; --repo names the repository and means the issue source.
func TestInitIssuesOnGitLab(t *testing.T) {
	dir, h := gitlab(t, "git@gitlab.com:acme/garden.git", "gitlab.com/acme/garden")
	out, errOut, code := runEnv(h.env(), dir, "init", "--issues")
	if !strings.HasPrefix(out, "Created the labels running, wontfix in gitlab.com/acme/garden.\n") || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	wrote(t, h.byRepo["gitlab.com/acme/garden"], `create label "running"`, `create label "wontfix"`)

	dir, h = github(t, "https://github.com/someone/fork.git")
	if out, errOut, code := runEnv(h.env(), dir, "init", "--repo", "acme/garden"); !strings.HasPrefix(out, "Created the labels running, wontfix in github.com/acme/garden.\n") || code != 0 {
		t.Fatalf("--repo: got %q %q %d", out, errOut, code)
	}
}

// A roadmap file wins over the issues, so --issues refuses while one applies; the flags cannot contradict
// each other; a host that fails is named.
func TestInitIssuesRefuses(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git")
	sub := filepath.Join(dir, "web")
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "roadmap.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cwd    string
		args   []string
		errOut string
		code   int
	}{
		{dir, []string{"init", "--issues"}, "docs/roadmap.toml holds the roadmap already; plandeck migrate moves it to the issues\n", 1},
		{sub, []string{"init", "--issues"}, "../docs/roadmap.toml holds the roadmap already; plandeck migrate moves it to the issues\n", 1},
		{dir, []string{"init", "--issues", "--toml"}, "init sets up one roadmap source: --issues or --toml\n", 2},
		{dir, []string{"--source", "issues", "init", "--toml"}, "init sets up one roadmap source: --issues or --toml\n", 2},
		{dir, []string{"init", "--toml", "--repo", "acme/garden"}, "--repo names the repository of the issue source; it does not go with --toml\n", 2},
	} {
		out, errOut, code := runEnv(h.env(), c.cwd, c.args...)
		if out != "" || errOut != c.errOut || code != c.code {
			t.Fatalf("%q: got %q %q %d", c.args, out, errOut, code)
		}
	}
	if out, errOut, code := runEnv(h.env(), dir, "init", "--bogus"); out != "" || !strings.Contains(errOut, "plandeck init") || code != 2 {
		t.Fatalf("--bogus: got %q %q %d", out, errOut, code)
	}
	wrote(t, h.byRepo["acme/garden"])

	dir, h = github(t, "https://github.com/acme/garden.git")
	h.byRepo["acme/garden"].Fail(errors.New("gh not logged in: run gh auth login"))
	if out, errOut, code := runEnv(h.env(), dir, "init", "--issues"); out != "" || errOut != "gh not logged in: run gh auth login\n" || code != 1 {
		t.Fatalf("failing host: got %q %q %d", out, errOut, code)
	}
}

// The AGENTS.md paragraph of the TOML source teaches the write commands, as the issue source's does (review M5).
func TestInitTOMLParagraphTeachesTheWriteCommands(t *testing.T) {
	out, _, code := runIn(t.TempDir(), "init", "--toml")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"`plandeck add`", "`edit`", "`start`", "`done`", "`drop`", "never by editing `docs/roadmap.toml` by hand",
		"(`start` once the proposed approach is approved, `done` once the result is approved)"} {
		if !strings.Contains(out, want) {
			t.Errorf("paragraph lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "after every change") {
		t.Errorf("paragraph still asks for check after every change:\n%s", out)
	}
}
