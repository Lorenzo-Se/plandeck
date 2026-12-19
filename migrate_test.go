package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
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

// The comment of a done --comment moves along: it is posted on the issue before the issue is closed.
func TestMigratePostsTheDoneComment(t *testing.T) {
	dir, h := migrating(t, "[[group]]\nname = \"A\"\n\n[[group.task]]\nid = \"A.1\"\ntitle = \"Sign-up\"\nstatus = \"done\"\ncomment = \"works with e-mail\"\n")
	f := h.byRepo["acme/garden"]
	out, errOut, code := runEnv(h.env(), dir, "migrate")
	want := "Would create 1 issues in github.com/acme/garden, then remove docs/roadmap.toml:\n" +
		"A.1  Sign-up  [group A; done: created, commented and closed]\n" +
		"Nothing changed: plandeck migrate --apply does it.\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("dry run: got %q %q %d", out, errOut, code)
	}
	if _, errOut, code := runEnv(h.env(), dir, "migrate", "--apply"); code != 0 {
		t.Fatalf("apply: got %q %d", errOut, code)
	}
	wrote(t, f,
		`create label "group:A"`,
		`create #1 "Sign-up" labels "group:A"`,
		`comment #1 "works with e-mail"`,
		`close #1 as done`,
	)
}

// deepTree is a roadmap whose Parents go three levels deep (T.4 under T.3 under T.2 under T.1), and T.1 has
// three children.
const deepTree = `[[group]]
name = "Tree"

[[group.task]]
id = "T.1"
title = "Top"
status = "open"

[[group.task]]
id = "T.2"
title = "Level one"
status = "open"
part_of = "T.1"

[[group.task]]
id = "T.3"
title = "Level two"
status = "open"
part_of = "T.2"

[[group.task]]
id = "T.4"
title = "Level three"
status = "open"
part_of = "T.3"

[[group.task]]
id = "T.5"
title = "Second child"
status = "open"
part_of = "T.1"

[[group.task]]
id = "T.6"
title = "Third child"
status = "open"
part_of = "T.1"
`

const deepTreePlan = "Would create 6 issues in github.com/acme/garden, then remove docs/roadmap.toml:\n" +
	"T.1  Top  [group Tree]\n" +
	"T.2  Level one  [group Tree; part of T.1]\n" +
	"T.3  Level two  [group Tree; part of T.2]\n" +
	"T.4  Level three  [group Tree; part of T.3]\n" +
	"T.5  Second child  [group Tree; part of T.1]\n" +
	"T.6  Third child  [group Tree; part of T.1]\n"

// migrateRefused runs migrate with and without --apply on a roadmap whose Parents the host with rules cannot
// store: both list problems on stderr and exit 1, and nothing changes.
func migrateRefused(t *testing.T, rules issuehost.ParentRules, problems string) {
	t.Helper()
	dir, h := migrating(t, deepTree)
	f := h.byRepo["acme/garden"]
	f.SetRules(rules)
	out, errOut, code := runEnv(h.env(), dir, "migrate")
	want := deepTreePlan + "Nothing changed: plandeck migrate --apply refuses while a parent cannot be stored.\n"
	if out != want || errOut != problems || code != 1 {
		t.Fatalf("dry run: got %q %q %d", out, errOut, code)
	}
	out, errOut, code = runEnv(h.env(), dir, "migrate", "--apply")
	if out != "" || errOut != problems || code != 1 {
		t.Fatalf("apply: got %q %q %d", out, errOut, code)
	}
	wrote(t, f)
	if roadmapOf(t, dir) != deepTree {
		t.Fatal("docs/roadmap.toml changed")
	}
}

func TestMigrateRefusesParentsBeyondGitLabsOneLevel(t *testing.T) {
	migrateRefused(t, issuehost.ParentRules{Host: "GitLab", Levels: 1},
		"GitLab allows one level: T.3 would be part of T.2, which is part of T.1\n"+
			"GitLab allows one level: T.4 would be part of T.3, which is part of T.2\n")
}

func TestMigrateRefusesParentsBeyondTheLevelsAndChildrenTheHostAllows(t *testing.T) {
	migrateRefused(t, issuehost.ParentRules{Host: "GitHub", Levels: 2, Children: 2},
		"GitHub allows 2 children per parent: T.1 would have 3\n"+
			"GitHub allows 2 levels: T.4 would be at level 3\n")
}

// failingCreate is a host whose Create fails once it has created ok issues.
type failingCreate struct {
	*issuehost.Fake
	ok int
}

func (h *failingCreate) Create(d issuehost.Draft) (int, error) {
	if h.ok == 0 {
		return 0, errors.New("gh: network unreachable")
	}
	h.ok--
	return h.Fake.Create(d)
}

func TestMigrateFailurePartWayKeepsTheFileAndNamesWhatWasCreated(t *testing.T) {
	dir, h := migrating(t, toMigrate)
	env := h.env()
	f := issuehost.NewFake()
	env.GitHub = func(owner, name string) issuehost.Host { return &failingCreate{f, 2} }
	out, errOut, code := runEnv(env, dir, "migrate", "--apply")
	if out != "A.1 -> #1\nA.3 -> #2\n" ||
		errOut != "gh: network unreachable\ndocs/roadmap.toml is unchanged; 2 of 4 issues were created (listed above)\n" ||
		code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if roadmapOf(t, dir) != toMigrate {
		t.Fatal("docs/roadmap.toml changed")
	}
}

func TestMigrateRefusesAnInvalidRoadmap(t *testing.T) {
	dir, h := migrating(t, "[[group]]\nname = \"G\"\n\n[[group.task]]\nid = \"a\"\ntitle = \"A\"\nstatus = \"open\"\nneeds = [\"b\"]\n")
	out, errOut, code := runEnv(h.env(), dir, "migrate", "--apply")
	if out != "" || errOut != "a: needs unknown id \"b\"\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	wrote(t, h.byRepo["acme/garden"])
}

func TestMigrateNeedsARoadmapFile(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", garden...)
	out, errOut, code := runEnv(h.env(), dir, "migrate")
	if out != "" || errOut != "no docs/roadmap.toml in this folder or above (run plandeck init)\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestMigrateToTheRepositoryRepoNames(t *testing.T) {
	dir, h := migrating(t, "[[group]]\nname = \"G\"\n\n[[group.task]]\nid = \"a\"\ntitle = \"A\"\nstatus = \"open\"\n")
	lab := issuehost.NewFake()
	h.byRepo["gitlab.example.com/acme/garden"] = lab
	runOK(t, h, dir, "a -> #1\nCreated 1 issues in gitlab.example.com/acme/garden and removed docs/roadmap.toml.\n",
		"migrate", "--apply", "--repo", "gitlab.example.com/acme/garden")
	wrote(t, lab, `create label "group:G"`, `create #1 "A" labels "group:G"`)
	wrote(t, h.byRepo["acme/garden"])
}

func TestMigrateTakesNoSource(t *testing.T) {
	dir, h := migrating(t, toMigrate)
	out, errOut, code := runEnv(h.env(), dir, "migrate", "--source", "issues")
	if out != "" || errOut != "--source does not go with migrate: it moves docs/roadmap.toml to the issues\n" || code != 2 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestHelpNamesMigrate(t *testing.T) {
	out, _, _ := runIn(t.TempDir(), "help")
	if !strings.Contains(out, "plandeck migrate [--apply]") {
		t.Fatalf("help: %q", out)
	}
}
