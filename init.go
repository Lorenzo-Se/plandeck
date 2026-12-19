package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/source"
)

const exampleRoadmap = `# Roadmap read by plandeck (next, check, serve). Format and rules: skill "plandeck".
# status: open, running or done. needs: technical dependency. after: order by rule.

[[group]]
name = "First stage"

[[group.task]]
id = "1.1"
title = "First step"
status = "open"

[[group.task]]
id = "1.2"
title = "Builds on the first step"
status = "open"
needs = ["1.1"]
`

// agentsParagraph is the AGENTS.md paragraph for a project whose roadmap lives in docs/roadmap.toml. It
// teaches the same commands and rules as issuesAgentsParagraph and the skill plandeck; keep the three in step.
const agentsParagraph = "## Roadmap\n\n" +
	"The state and order of the work are in `docs/roadmap.toml`. `plandeck next` lists what can start now, " +
	"`plandeck show <id>` shows one task. " +
	"Change the roadmap only through plandeck (`plandeck add`, `edit`, `start`, `stop`, `done`, `drop`, `reopen`), " +
	"never by editing `docs/roadmap.toml` by hand: plandeck checks every change and refuses one that would leave a problem. " +
	"Format and rules are in the skill `plandeck`: the AI changes a status only after approval " +
	"(`start` once the proposed approach is approved, `done` once the result is approved), " +
	"and adds tasks or dependencies only after asking. " +
	"Run `plandeck check` when the file was changed outside plandeck and fix problems right away.\n"

// issuesAgentsParagraph is the AGENTS.md paragraph for a project whose roadmap lives in its issues. The skill
// plandeck (skills/plandeck/SKILL.md) and agentsParagraph teach the same commands and rules; keep the three in step.
const issuesAgentsParagraph = "## Roadmap\n\n" +
	"The state and order of the work are in the issues of this repository; plandeck reads them as the roadmap. " +
	"`plandeck next` lists what can start now, `plandeck show <id>` shows one task. " +
	"Change the roadmap only through plandeck (`plandeck add`, `edit`, `start`, `stop`, `done`, `drop`, `reopen`), " +
	"never by setting parents, closing issues or editing the labels `group:`, `needs:`, `after:`, `running` or " +
	"`wontfix` by hand: plandeck checks every change and refuses one that would leave a problem. " +
	"Format and rules are in the skill `plandeck`: the AI changes a status only after approval " +
	"(`start` once the proposed approach is approved, `done` once the result is approved), " +
	"and adds tasks or dependencies only after asking. " +
	"Run `plandeck check` when the issues were changed outside plandeck and fix problems right away.\n"

// runInit sets up the roadmap source of the project in cwd: the issues of its repository (--issues) or
// docs/roadmap.toml (--toml). Without either it asks when the project has no roadmap file but a GitHub or
// GitLab origin, and otherwise creates docs/roadmap.toml. --source toml|issues stands for --toml|--issues,
// and --repo for --issues on that repository.
func runInit(args []string, cwd string, choice source.Choice, env source.Env, stdout, stderr io.Writer) int {
	want := choice.Source
	switch want {
	case "", "toml", "issues":
	default:
		fmt.Fprintf(stderr, "--source must be toml or issues, not %q\n", want)
		return 2
	}
	for _, a := range args {
		var s string
		switch a {
		case "--issues":
			s = "issues"
		case "--toml":
			s = "toml"
		default:
			fmt.Fprint(stderr, usage)
			return 2
		}
		if want != "" && want != s {
			fmt.Fprintln(stderr, "init sets up one roadmap source: --issues or --toml")
			return 2
		}
		want = s
	}
	if choice.Repo != "" {
		if want == "toml" {
			fmt.Fprintln(stderr, "--repo names the repository of the issue source; it does not go with --toml")
			return 2
		}
		want = "issues"
	}
	if want == "" {
		want = "toml"
		if src, err := source.Detect(cwd, source.Choice{}, env); err == nil {
			if issues, ok := src.(*source.Issues); ok {
				var answered bool
				if want, answered = askSource(issues.Key(), stdout); !answered {
					fmt.Fprintln(stderr, "no answer: run plandeck init --issues or plandeck init --toml")
					return 1
				}
			}
		}
	}
	if want == "toml" {
		return initRoadmap(cwd, stdout, stderr)
	}
	return initIssues(cwd, choice.Repo, env, stdout, stderr)
}

// askSource asks on stdout whether the roadmap lives in the issues of repo or in docs/roadmap.toml and
// reads the answer from stdin, asking again until it is one of the two. answered is false when stdin ends
// first.
func askSource(repo string, stdout io.Writer) (source string, answered bool) {
	fmt.Fprintf(stdout, "Keep the roadmap in the issues of %s or in docs/roadmap.toml? [issues/toml] ", repo)
	in := bufio.NewReader(stdin)
	for {
		line, err := in.ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "issues", "i":
			return "issues", true
		case "toml", "t":
			return "toml", true
		}
		if err != nil {
			fmt.Fprintln(stdout)
			return "", false
		}
		fmt.Fprint(stdout, "Answer issues or toml: ")
	}
}

// initIssues prepares the issues of the project's repository (or of repo) to hold the roadmap and prints the
// paragraph for AGENTS.md. A roadmap file would win over the issues, so its presence refuses.
func initIssues(cwd, repo string, env source.Env, stdout, stderr io.Writer) int {
	if src, err := source.Detect(cwd, source.Choice{Source: "toml"}, env); err == nil {
		file := src.Key()
		if rel, err := filepath.Rel(cwd, file); err == nil {
			file = filepath.ToSlash(rel)
		}
		fmt.Fprintf(stderr, "%s holds the roadmap already; plandeck migrate moves it to the issues\n", file)
		return 1
	}
	src, err := source.Detect(cwd, source.Choice{Source: "issues", Repo: repo}, env)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	issues := src.(*source.Issues)
	created, err := issues.Setup()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	switch len(created) {
	case 0:
		fmt.Fprintf(stdout, "The labels running and wontfix exist in %s already.\n", issues.Key())
	case 1:
		fmt.Fprintf(stdout, "Created the label %s in %s.\n", created[0], issues.Key())
	default:
		fmt.Fprintf(stdout, "Created the labels %s in %s.\n", strings.Join(created, ", "), issues.Key())
	}
	fmt.Fprint(stdout, "The roadmap lives in its issues. Add this to AGENTS.md:\n\n"+issuesAgentsParagraph)
	return 0
}

// initRoadmap creates docs/roadmap.toml in cwd (never in a parent) and prints the paragraph for AGENTS.md.
func initRoadmap(cwd string, stdout, stderr io.Writer) int {
	if err := os.MkdirAll(filepath.Join(cwd, "docs"), 0o755); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	f, err := os.OpenFile(filepath.Join(cwd, "docs", "roadmap.toml"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		fmt.Fprintln(stderr, "docs/roadmap.toml already exists")
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if _, err := f.WriteString(exampleRoadmap); err != nil {
		f.Close()
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := f.Close(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprint(stdout, "Created docs/roadmap.toml. Add this to AGENTS.md:\n\n"+agentsParagraph)
	return 0
}
