// plandeck shows the state of a project from docs/roadmap.toml: what is done, what runs,
// what can start now, and what builds on what. Run `plandeck help` for usage.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/server"
)

const usage = `Usage: plandeck next     one line per task that can start now
       plandeck check    validate docs/roadmap.toml, exit 1 on problems
       plandeck serve    open board and graph in the browser, live
       plandeck init     create docs/roadmap.toml and print the paragraph for AGENTS.md
       plandeck help     this text

next, check and serve use docs/roadmap.toml in this folder or the nearest parent.
`

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(run(os.Args[1:], cwd, os.Stdout, os.Stderr))
}

// run executes one command and returns the exit code.
func run(args []string, cwd string, stdout, stderr io.Writer) int {
	cmd := "help"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "init":
		return initRoadmap(cwd, stdout, stderr)
	case "next", "check", "serve":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	path, ok := find(cwd)
	if !ok {
		fmt.Fprintln(stderr, "no docs/roadmap.toml in this folder or above (run plandeck init)")
		return 1
	}
	display, err := filepath.Rel(cwd, path)
	if err != nil {
		display = path
	}
	display = filepath.ToSlash(display) // messages read docs/roadmap.toml on every system
	if cmd == "serve" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if err := server.Run(ctx, path, display, stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	r, problems := roadmap.Load(path, display)
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(stderr, p)
		}
		return 1
	}
	if cmd == "next" {
		for _, t := range roadmap.Build(r).Tasks {
			if t.State == roadmap.StateReady {
				fmt.Fprintf(stdout, "%s  %s\n", t.ID, t.Title)
			}
		}
	}
	return 0
}

// find returns docs/roadmap.toml in cwd or the nearest parent that has one.
func find(cwd string) (path string, ok bool) {
	for dir := cwd; ; dir = filepath.Dir(dir) {
		path = filepath.Join(dir, "docs", "roadmap.toml")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, true
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
	}
}
