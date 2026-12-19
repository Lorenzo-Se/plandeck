package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
	"github.com/Lorenzo-Se/plandeck/internal/source"
)

// runMigrate moves the TOML roadmap of the project to the issues of its repository: a dry run without --apply.
func runMigrate(args []string, cwd string, choice source.Choice, env source.Env, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apply := fs.Bool("apply", false, "create the issues and remove docs/roadmap.toml")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: plandeck migrate [--apply] [--json] [--repo owner/name|host/group/project]")
		return 2
	}
	if choice.Source != "" {
		fmt.Fprintln(stderr, "--source does not go with migrate: it moves docs/roadmap.toml to the issues")
		return 2
	}
	from, err := source.Detect(cwd, source.Choice{Source: "toml"}, env)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	r, problems := from.Load()
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(stderr, p)
		}
		return 1
	}
	target, err := source.Detect(cwd, source.Choice{Source: "issues", Repo: choice.Repo}, env)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	issues := target.(*source.Issues)
	m, err := issues.PlanMigration(r)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	_, display := from.(*source.TOML).File()
	result := migration{Repository: issues.Key(), File: display, Issues: []migrated{}, Unstorable: append([]string{}, m.Unstorable...)}
	for _, t := range m.Order {
		result.Issues = append(result.Issues, migrated{ID: t.ID, Title: t.Title, Group: t.Group, Status: string(t.Status),
			Needs: append([]string{}, t.Needs...), After: append([]string{}, t.After...), PartOf: t.PartOf})
	}
	if !*apply {
		if *asJSON {
			printJSON(stdout, result)
		} else {
			fmt.Fprintf(stdout, "Would create %d issues in %s, then remove %s:\n", len(m.Order), issues.Key(), display)
			for _, t := range m.Order {
				fmt.Fprintf(stdout, "%s  %s  [%s]\n", t.ID, t.Title, strings.Join(traits(t), "; "))
			}
		}
		if len(m.Unstorable) > 0 {
			if !*asJSON {
				fmt.Fprintln(stdout, "Nothing changed: plandeck migrate --apply refuses while a parent cannot be stored.")
			}
			for _, p := range m.Unstorable {
				fmt.Fprintln(stderr, p)
			}
			return 1
		}
		if !*asJSON {
			fmt.Fprintln(stdout, "Nothing changed: plandeck migrate --apply does it.")
		}
		return 0
	}
	if len(m.Unstorable) > 0 {
		for _, p := range m.Unstorable {
			fmt.Fprintln(stderr, p)
		}
		return 1
	}
	count := 0
	err = issues.Migrate(m, func(id string, n int) {
		result.Issues[count].Number = n
		count++
		if !*asJSON {
			fmt.Fprintf(stdout, "%s -> #%d\n", id, n)
		}
	})
	if err != nil {
		if *asJSON {
			result.Issues = result.Issues[:count]
			printJSON(stdout, result)
		}
		fmt.Fprintf(stderr, "%s\n%s is unchanged; %d of %d issues were created (listed above)\n", err, display, count, len(m.Order))
		return 1
	}
	path, _ := from.(*source.TOML).File()
	if err := os.Remove(path); err != nil {
		if *asJSON {
			printJSON(stdout, result)
		}
		fmt.Fprintf(stderr, "created %d issues, but %s could not be removed: %v\n", count, display, err)
		return 1
	}
	result.Applied = true
	if *asJSON {
		return printJSON(stdout, result)
	}
	fmt.Fprintf(stdout, "Created %d issues in %s and removed %s.\n", count, issues.Key(), display)
	return 0
}

// migration is what migrate prints with --json.
type migration struct {
	Repository string     `json:"repository"`
	File       string     `json:"file"`
	Applied    bool       `json:"applied"` // the issues were created and the file removed
	Issues     []migrated `json:"issues"`  // in the order they are created; with --apply those created
	Unstorable []string   `json:"unstorable"`
}

// migrated is a task of the TOML roadmap and the issue it becomes.
type migrated struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Group  string   `json:"group"`
	Status string   `json:"status"`
	Needs  []string `json:"needs"`
	After  []string `json:"after"`
	PartOf string   `json:"partOf,omitempty"`
	Number int      `json:"number,omitempty"` // the new issue's number, once it is created
}

// traits describes what the issue of t carries besides its title, with ids of the TOML roadmap.
func traits(t source.MigratedTask) []string {
	var out []string
	if t.Group != "" {
		out = append(out, "group "+t.Group)
	}
	switch t.Status {
	case roadmap.Running:
		out = append(out, "running")
	case roadmap.Done:
		out = append(out, "done: created and closed")
	}
	if len(t.Needs) > 0 {
		out = append(out, "needs "+strings.Join(t.Needs, ", "))
	}
	if len(t.After) > 0 {
		out = append(out, "after "+strings.Join(t.After, ", "))
	}
	if t.PartOf != "" {
		out = append(out, "part of "+t.PartOf)
	}
	return out
}
