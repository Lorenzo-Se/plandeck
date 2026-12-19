// plandeck shows the state of a project from its roadmap: what is done, what runs,
// what can start now, and what builds on what. Run `plandeck help` for usage.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/server"
	"github.com/Lorenzo-Se/plandeck/internal/source"
)

const usage = `Usage: plandeck next                              one line per task that can start now
       plandeck check                             validate the roadmap, exit 1 on problems
       plandeck serve                             open board and graph in the browser, live
       plandeck add "<title>" [--id <id>] [flags] add an open task at the end of its group
       plandeck edit <id> [flags]                 change an open or running task
       plandeck show <id>                         the task with its dependencies, dependents, parent and children
       plandeck start <id>                        set the task running and print its branch name <id>-<slug>
       plandeck stop <id>                         set a running task open again
       plandeck done <id> [--comment <text>]      mark the task done
       plandeck drop <id> [--reason <text>]       drop a task that will not be done
       plandeck reopen <id>                       make a done or dropped task open again
       plandeck init [--issues|--toml]            set up the roadmap in the issues of the origin remote's
                                                  repository or in docs/roadmap.toml (asks which when both
                                                  can be), and print the paragraph for AGENTS.md
       plandeck migrate [--apply]                 move docs/roadmap.toml to the issues of the origin
                                                  remote's repository (or --repo); without --apply only
                                                  show what it would create
       plandeck help                              this text

All commands but init, migrate and help use docs/roadmap.toml in this folder or the nearest parent, or else
the issues of the origin remote's repository: on GitHub (needs gh, logged in) or on GitLab, gitlab.com
or self-hosted (needs glab, logged in to that host).
add, edit, start, stop, done, drop and reopen are checked like check first and refused, exit 1,
when the change would bring a problem. Every command but serve, init and help prints JSON with --json.
In the issue source a task's id is its issue number (42 or #42): add prints the number of the new
issue and takes no --id, and a parent is the host's own parent link (on GitHub a sub-issue).

add and edit:  --group <name>        the task's group; a new one is created at the end of the roadmap
               --needs <ids>         tasks it needs, --after <ids> tasks it comes after (edit: adds them)
               --part-of <id|none>   its parent; none removes it
               --body-file <file>    its body from a file, - for stdin
edit only:     --title <text>, --remove-needs <ids>, --remove-after <ids>

Flags:  --source toml|issues        use this roadmap source instead of detecting it
        --repo owner/name           use the issues of this GitHub repository
        --repo host/group/project   use the issues of this GitLab project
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
	return runWith(source.Env{}, args, cwd, stdout, stderr)
}

// runWith is run with env reaching the issue hosts.
func runWith(env source.Env, args []string, cwd string, stdout, stderr io.Writer) int {
	choice, args, ok := globalFlags(args)
	if !ok {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd := "help"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "init":
		return runInit(args[1:], cwd, choice, env, stdout, stderr)
	case "start", "stop", "done", "drop", "reopen":
		return runWrite(cmd, args[1:], detect(cwd, choice, env), stdout, stderr)
	case "add", "edit":
		return runTask(cmd, args[1:], cwd, detect(cwd, choice, env), stdout, stderr)
	case "show":
		return runShow(args[1:], detect(cwd, choice, env), stdout, stderr)
	case "migrate":
		return runMigrate(args[1:], cwd, choice, env, stdout, stderr)
	case "next", "check", "serve":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var asJSON *bool
	if cmd != "serve" {
		asJSON = fs.Bool("json", false, "print the result as JSON")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		line := "usage: plandeck " + cmd
		if asJSON != nil {
			line += " [--json]"
		}
		fmt.Fprintln(stderr, line)
		return 2
	}

	src, err := source.Detect(cwd, choice, env)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if cmd == "serve" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if err := server.Run(ctx, src, stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	r, problems := src.Load()
	if cmd == "check" && *asJSON {
		if printJSON(stdout, struct {
			Problems []string `json:"problems"`
		}{append([]string{}, problems...)}) != 0 || len(problems) > 0 {
			return 1
		}
		return 0
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(stderr, p)
		}
		return 1
	}
	if cmd == "next" {
		type ready struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		}
		list := []ready{}
		for _, t := range roadmap.Build(r).Tasks {
			if t.State == roadmap.StateReady {
				list = append(list, ready{t.ID, t.Title})
			}
		}
		if *asJSON {
			return printJSON(stdout, list)
		}
		for _, t := range list {
			fmt.Fprintf(stdout, "%s  %s\n", t.ID, t.Title)
		}
	}
	return 0
}

// detect returns the detection of the roadmap source, for commands that detect it after parsing their own arguments.
func detect(cwd string, choice source.Choice, env source.Env) func() (source.Source, error) {
	return func() (source.Source, error) { return source.Detect(cwd, choice, env) }
}

// globalFlags takes --source and --repo, as "--flag value" or "--flag=value", out of args. ok is false when
// one lacks its value.
func globalFlags(args []string) (choice source.Choice, rest []string, ok bool) {
	for i := 0; i < len(args); i++ {
		var field *string
		name, value, inline := strings.Cut(args[i], "=")
		switch name {
		case "--source":
			field = &choice.Source
		case "--repo":
			field = &choice.Repo
		default:
			rest = append(rest, args[i])
			continue
		}
		if !inline {
			if i+1 == len(args) {
				return choice, nil, false
			}
			i++
			value = args[i]
		}
		*field = value
	}
	return choice, rest, true
}
