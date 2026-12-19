package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/roadmap"
)

// project creates a folder with docs/roadmap.toml holding content, or the gardenshare copy if content is empty.
func project(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if content == "" {
		data, err := os.ReadFile("testdata/gardenshare/docs/roadmap.toml")
		if err != nil {
			t.Fatal(err)
		}
		content = string(data)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "roadmap.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runIn(cwd string, args ...string) (stdout, stderr string, code int) {
	var out, errOut bytes.Buffer
	code = run(args, cwd, &out, &errOut)
	return out.String(), errOut.String(), code
}

const gardenshareNext = "T.4  Offline mode for the tablet in the garden shed\n" +
	"T.5  Collect feedback on harvest posts from ten gardeners\n" +
	"T.7  Shared pickup point for both gardens\n"

func TestNextGardenshare(t *testing.T) {
	out, errOut, code := runIn(project(t, ""), "next")
	if out != gardenshareNext || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestNextFromSubfolder(t *testing.T) {
	dir := project(t, "")
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	out, _, code := runIn(sub, "next")
	if out != gardenshareNext || code != 0 {
		t.Fatalf("got %q %d", out, code)
	}
}

func TestNextNothingReady(t *testing.T) {
	dir := project(t, "[[group]]\nname = \"A\"\n[[group.task]]\nid = \"1\"\ntitle = \"x\"\nstatus = \"done\"\n")
	out, errOut, code := runIn(dir, "next")
	if out != "" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestNextInvalidFile(t *testing.T) {
	dir := project(t, "[[group]]\nname = \"A\"\n[[group.task]]\nid = \"H.7\"\ntitle = \"x\"\nstatus = \"open\"\nneeds = [\"T.8\"]\n")
	out, errOut, code := runIn(dir, "next")
	if out != "" || errOut != "H.7: needs unknown id \"T.8\"\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestCheckValid(t *testing.T) {
	out, errOut, code := runIn(project(t, ""), "check")
	if out != "" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestCheckSyntaxError(t *testing.T) {
	_, errOut, code := runIn(project(t, "[[group]]\nname = \n"), "check")
	if !strings.HasPrefix(errOut, "docs/roadmap.toml:") || code != 1 {
		t.Fatalf("got %q %d", errOut, code)
	}
}

func TestNoRoadmap(t *testing.T) {
	out, errOut, code := runIn(t.TempDir(), "next")
	if out != "" || errOut != "no docs/roadmap.toml in this folder or above (run plandeck init)\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestHelp(t *testing.T) {
	for _, args := range [][]string{{"help"}, {}} {
		out, errOut, code := runIn(t.TempDir(), args...)
		if !strings.Contains(out, "plandeck next") || errOut != "" || code != 0 {
			t.Fatalf("%v: got %q %q %d", args, out, errOut, code)
		}
	}
	out, errOut, code := runIn(t.TempDir(), "bogus")
	if out != "" || !strings.Contains(errOut, "plandeck next") || code != 2 {
		t.Fatalf("bogus: got %q %q %d", out, errOut, code)
	}
}

func TestInitCreatesValidFile(t *testing.T) {
	dir := t.TempDir()
	out, errOut, code := runIn(dir, "init")
	if errOut != "" || code != 0 {
		t.Fatalf("got %q %d", errOut, code)
	}
	if _, problems := roadmap.Load(filepath.Join(dir, "docs", "roadmap.toml"), "docs/roadmap.toml"); len(problems) != 0 {
		t.Fatalf("problems: %q", problems)
	}
	for _, want := range []string{"AGENTS.md", "plandeck next", "plandeck check", "the skill `plandeck`", "only after approval"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if next, _, _ := runIn(dir, "next"); next == "" {
		t.Error("example has nothing ready")
	}
}

func TestInitRefusesExisting(t *testing.T) {
	dir := project(t, "[[group]]\nname = \"A\"\n")
	out, errOut, code := runIn(dir, "init")
	if out != "" || errOut != "docs/roadmap.toml already exists\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "docs", "roadmap.toml")); string(data) != "[[group]]\nname = \"A\"\n" {
		t.Fatalf("file changed: %q", data)
	}
}

// init creates the file in this folder, even when a parent already has one.
func TestInitIgnoresParent(t *testing.T) {
	sub := filepath.Join(project(t, ""), "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := runIn(sub, "init"); code != 0 {
		t.Fatalf("got %q %d", errOut, code)
	}
	if _, err := os.Stat(filepath.Join(sub, "docs", "roadmap.toml")); err != nil {
		t.Fatal(err)
	}
}

// parents is a roadmap with Parents three levels deep: A.1 <- A.2 <- A.3, and a done Parent B.1 with an open child.
const parents = `[[group]]
name = "A"
[[group.task]]
id = "A.1"
title = "Garden app"
status = "open"
[[group.task]]
id = "A.2"
title = "Harvest posts"
status = "open"
part_of = "A.1"
[[group.task]]
id = "A.3"
title = "Photo upload"
status = "open"
part_of = "A.2"
needs = ["B.2"]
[[group]]
name = "B"
[[group.task]]
id = "B.1"
title = "Accounts"
status = "done"
[[group.task]]
id = "B.2"
title = "Login"
status = "open"
part_of = "B.1"
`

func TestCheckAcceptsParentsOfAnyDepth(t *testing.T) {
	out, errOut, code := runIn(project(t, parents), "check")
	if out != "" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// A Parent neither waits for its children nor makes them wait: next lists every task whose needs are done.
func TestNextIgnoresParents(t *testing.T) {
	out, errOut, code := runIn(project(t, parents), "next")
	want := "A.1  Garden app\nA.2  Harvest posts\nB.2  Login\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestCheckParentProblems(t *testing.T) {
	dir := project(t, `[[group]]
name = "A"
[[group.task]]
id = "A.1"
title = "x"
status = "open"
part_of = "A.2"
[[group.task]]
id = "A.2"
title = "y"
status = "open"
part_of = "A.1"
[[group.task]]
id = "A.3"
title = "z"
status = "open"
part_of = "Z.9"
`)
	out, errOut, code := runIn(dir, "check")
	want := "A.3: part_of unknown id \"Z.9\"\nparent cycle: A.1 -> A.2 -> A.1\n"
	if out != "" || errOut != want || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}
