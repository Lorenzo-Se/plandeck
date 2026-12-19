package main

import (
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
