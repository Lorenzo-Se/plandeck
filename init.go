package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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

const agentsParagraph = "## Roadmap\n\n" +
	"The state and order of the work are in `docs/roadmap.toml`. `plandeck next` lists what can start now. " +
	"Format and rules are in the skill `plandeck`: the AI changes a status only after approval " +
	"(`running` once the proposed approach is approved, `done` once the result is approved), " +
	"and adds tasks or dependencies only after asking. " +
	"Run `plandeck check` after every change and fix problems right away.\n"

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
