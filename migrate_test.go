package main

import (
	"os"
	"path/filepath"
	"testing"
)

// toMigrate is a TOML roadmap to move to issues: A.2 is part of A.3, which comes after it in the file, and
// comes after H.1 of a later group, so neither number is known when A.2 is created in file order.
const toMigrate = `[[group]]
name = "Accounts"

[[group.task]]
id = "A.1"
title = "Sign-up"
status = "done"

[[group.task]]
id = "A.2"
title = "Roles"
status = "running"
needs = ["A.1"]
after = ["H.1"]
part_of = "A.3"
note = "who may do what"

[[group.task]]
id = "A.3"
title = "Accounts done right"
status = "open"

[[group]]
name = "Harvest"

[[group.task]]
id = "H.1"
title = "Harvest posts"
status = "open"
`

// migrating returns a GitHub project for acme/garden whose roadmap is still the TOML file content, and the
// fake host of its repository, holding issues.
func migrating(t *testing.T, content string) (string, *hosts) {
	t.Helper()
	dir, h := github(t, "https://github.com/acme/garden.git")
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "roadmap.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, h
}

func TestMigrateDryRunShowsWhatItWouldCreate(t *testing.T) {
	dir, h := migrating(t, toMigrate)
	f := h.byRepo["acme/garden"]
	out, errOut, code := runEnv(h.env(), dir, "migrate")
	want := "Would create 4 issues in github.com/acme/garden, then remove docs/roadmap.toml:\n" +
		"A.1  Sign-up  [group Accounts; done: created and closed]\n" +
		"A.3  Accounts done right  [group Accounts]\n" +
		"A.2  Roles  [group Accounts; running; needs A.1; after H.1; part of A.3]\n" +
		"H.1  Harvest posts  [group Harvest]\n" +
		"Nothing changed: plandeck migrate --apply does it.\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	wrote(t, f)
	if roadmapOf(t, dir) != toMigrate {
		t.Fatal("the dry run changed docs/roadmap.toml")
	}
}

func TestMigrateApplyCreatesTheIssuesAndRemovesTheFile(t *testing.T) {
	dir, h := migrating(t, toMigrate)
	f := h.byRepo["acme/garden"]
	out, errOut, code := runEnv(h.env(), dir, "migrate", "--apply")
	want := "A.1 -> #1\n" +
		"A.3 -> #2\n" +
		"A.2 -> #3\n" +
		"H.1 -> #4\n" +
		"Created 4 issues in github.com/acme/garden and removed docs/roadmap.toml.\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	wrote(t, f,
		`create label "group:Accounts"`,
		`create #1 "Sign-up" labels "group:Accounts"`,
		`create #2 "Accounts done right" labels "group:Accounts"`,
		`create label "running"`,
		`create label "needs:#1"`,
		`create #3 "Roles" body "who may do what" labels "group:Accounts" "running" "needs:#1" parent #2`,
		`create label "group:Harvest"`,
		`create #4 "Harvest posts" labels "group:Harvest"`,
		`create label "after:#4"`,
		`add labels #3 "after:#4"`,
		`close #1 as done`,
	)
	if _, err := os.Stat(filepath.Join(dir, "docs", "roadmap.toml")); !os.IsNotExist(err) {
		t.Fatalf("docs/roadmap.toml is still there: %v", err)
	}
	runOK(t, h, dir, "#2  Accounts done right\n#4  Harvest posts\n", "next")
	runOK(t, h, dir, "", "check")
}
