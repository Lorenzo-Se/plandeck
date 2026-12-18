package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// handKept is a roadmap kept by hand with comments, odd spacing, a literal string, a multi-line array and a
// multi-line note that looks like a status line: writes must leave all of it as it is.
const handKept = `# Roadmap of a small handKept app.

[[group]]
name = "Accounts"   # first phase

[[group.task]]
id = "A.1"
title = "Sign-up and login"
status = "done"

[[group.task]]
id    = "A.2"
title = "Roles: gardener & admin!"
status = 'open'   # literal string on purpose
needs = [
  "A.1",  # login first
]
note = """
multi-line note
status = "fake"
"""

[[group.task]]
id = "A.3"
title = "Profile"
status = "open"
needs = ["A.2"]
part_of = "A.2"

# Harvest is the second phase.
[[group]]
name = "Harvest"

[[group.task]]
id = "H.1"
title = "Harvest posts"
status = "running"
after = ["A.1"]
`

// roadmapOf returns the content of docs/roadmap.toml in dir.
func roadmapOf(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "docs", "roadmap.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// replaced returns handKept with old replaced by new exactly once.
func replaced(t *testing.T, old, new string) string {
	t.Helper()
	if strings.Count(handKept, old) != 1 {
		t.Fatalf("%q is not unique in handKept", old)
	}
	return strings.Replace(handKept, old, new, 1)
}

func TestStartPrintsBranchAndSetsOnlyTheStatusLine(t *testing.T) {
	dir := project(t, handKept)
	out, errOut, code := runIn(dir, "start", "A.2")
	if out != "A.2-roles-gardener-admin\n" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	want := replaced(t, "status = 'open'   # literal", "status = \"running\"   # literal")
	if got := roadmapOf(t, dir); got != want {
		t.Fatalf("file:\n%s", got)
	}
}

// refused runs a write that must be refused with wantErr and exit 1, leaving the file as it was.
func refused(t *testing.T, wantErr string, args ...string) {
	t.Helper()
	dir := project(t, handKept)
	out, errOut, code := runIn(dir, args...)
	if out != "" || errOut != wantErr || code != 1 {
		t.Fatalf("%v: got %q %q %d", args, out, errOut, code)
	}
	if got := roadmapOf(t, dir); got != handKept {
		t.Fatalf("%v: file changed:\n%s", args, got)
	}
}

func TestStartRefusedWhileANeedsIsOpen(t *testing.T) {
	refused(t, "A.3: running but needs A.2, which is not done\n", "start", "A.3")
}

// changed runs a write that must succeed with wantOut and leave handKept with old replaced by new.
func changed(t *testing.T, wantOut, old, new string, args ...string) {
	t.Helper()
	dir := project(t, handKept)
	out, errOut, code := runIn(dir, args...)
	if out != wantOut || errOut != "" || code != 0 {
		t.Fatalf("%v: got %q %q %d", args, out, errOut, code)
	}
	if got, want := roadmapOf(t, dir), replaced(t, old, new); got != want {
		t.Fatalf("%v: file:\n%s", args, got)
	}
}

func TestStopSetsARunningTaskOpen(t *testing.T) {
	changed(t, "H.1 stopped\n", "status = \"running\"", "status = \"open\"", "stop", "H.1")
}

// The TOML source has no place for the comment: done takes it, as in the issue source, and changes only the status.
func TestDoneClosesATaskWithAComment(t *testing.T) {
	changed(t, "H.1 done\n", "status = \"running\"", "status = \"done\"", "done", "H.1", "--comment", "posts work on both gardens")
}

func TestDoneRefusedWhileANeedsIsOpen(t *testing.T) {
	refused(t, "A.3: done but needs A.2, which is not done\n", "done", "A.3")
}

func TestReopenSetsADoneTaskOpen(t *testing.T) {
	changed(t, "A.1 reopened\n", "status = \"done\"", "status = \"open\"", "reopen", "A.1")
}

func TestStateCommandsRefuseTheWrongState(t *testing.T) {
	refused(t, "H.1 is already running\n", "start", "H.1")
	refused(t, "A.1 is done (reopen it first)\n", "start", "A.1")
	refused(t, "A.2 is not running\n", "stop", "A.2")
	refused(t, "A.1 is already done\n", "done", "A.1")
	refused(t, "A.2 is not done\n", "reopen", "A.2")
	refused(t, "unknown task \"X.9\"\n", "start", "X.9")
}

// drop removes the task's lines with the blank lines after them; the comment above the next group stays.
func TestDropRemovesTheTask(t *testing.T) {
	changed(t, "A.3 dropped\n",
		"[[group.task]]\nid = \"A.3\"\ntitle = \"Profile\"\nstatus = \"open\"\nneeds = [\"A.2\"]\npart_of = \"A.2\"\n\n", "",
		"drop", "A.3", "--reason", "profiles come later")
}

// The last task of the file leaves no blank line at the end.
func TestDropRemovesTheLastTask(t *testing.T) {
	changed(t, "H.1 dropped\n",
		"\n\n[[group.task]]\nid = \"H.1\"\ntitle = \"Harvest posts\"\nstatus = \"running\"\nafter = [\"A.1\"]\n", "\n",
		"drop", "H.1")
}

func TestDropRefusedWhileATaskDependsOnIt(t *testing.T) {
	refused(t, "A.3: needs unknown id \"A.2\"\nA.3: part_of unknown id \"A.2\"\n", "drop", "A.2")
}

func TestWriteCommandsPrintJSONOnRequest(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"start", "--json", "A.2"}, `{"id":"A.2","title":"Roles: gardener & admin!","status":"running","branch":"A.2-roles-gardener-admin"}`},
		{[]string{"stop", "H.1", "--json"}, `{"id":"H.1","title":"Harvest posts","status":"open"}`},
		{[]string{"done", "H.1", "--json", "--comment=ok"}, `{"id":"H.1","title":"Harvest posts","status":"done"}`},
		{[]string{"reopen", "A.1", "--json"}, `{"id":"A.1","title":"Sign-up and login","status":"open"}`},
		{[]string{"drop", "A.3", "--json"}, `{"id":"A.3","title":"Profile","status":"dropped"}`},
	} {
		out, errOut, code := runIn(project(t, handKept), c.args...)
		if out != c.want+"\n" || errOut != "" || code != 0 {
			t.Errorf("%v: got %q %q %d", c.args, out, errOut, code)
		}
	}
}

// Files saved on Windows keep their CRLF line endings.
func TestWritesKeepCRLFLineEndings(t *testing.T) {
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	dir := project(t, crlf(handKept))
	if out, errOut, code := runIn(dir, "start", "A.2"); code != 0 {
		t.Fatalf("start: got %q %q %d", out, errOut, code)
	}
	if out, errOut, code := runIn(dir, "drop", "H.1"); code != 0 {
		t.Fatalf("drop: got %q %q %d", out, errOut, code)
	}
	want := replaced(t, "status = 'open'   # literal", "status = \"running\"   # literal")
	want = strings.Replace(want, "\n\n[[group.task]]\nid = \"H.1\"\ntitle = \"Harvest posts\"\nstatus = \"running\"\nafter = [\"A.1\"]\n", "\n", 1)
	if got := roadmapOf(t, dir); got != crlf(want) {
		t.Fatalf("file:\n%q", got)
	}
}

func TestShowPrintsTheTaskWithItsContext(t *testing.T) {
	out, errOut, code := runIn(project(t, handKept), "show", "A.2")
	want := `A.2  Roles: gardener & admin!
status:     open, ready
group:      Accounts
needs:      A.1 (done)
needed by:  A.3 (waiting)
children:   A.3 (waiting)
note:       multi-line note
            status = "fake"
`
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	out, errOut, code = runIn(project(t, handKept), "show", "A.1")
	want = `A.1  Sign-up and login
status:     done
group:      Accounts
needed by:  A.2 (ready)
before:     H.1 (running)
`
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestShowPrintsJSONOnRequest(t *testing.T) {
	out, errOut, code := runIn(project(t, handKept), "show", "A.3", "--json")
	want := `{"id":"A.3","title":"Profile","group":"Accounts","status":"open","state":"waiting",` +
		`"needs":[{"id":"A.2","title":"Roles: gardener & admin!","state":"ready"}],"after":[],"neededBy":[],"before":[],` +
		`"parent":{"id":"A.2","title":"Roles: gardener & admin!","state":"ready"},"children":[]}` + "\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

func TestShowUnknownTask(t *testing.T) {
	out, errOut, code := runIn(project(t, handKept), "show", "X.9")
	if out != "" || errOut != "unknown task \"X.9\"\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// A roadmap that already has problems is not written to: the problems come first.
func TestWritesRefusedOnAnInvalidRoadmap(t *testing.T) {
	invalid := "[[group]]\nname = \"A\"\n[[group.task]]\nid = \"H.7\"\ntitle = \"x\"\nstatus = \"open\"\nneeds = [\"T.8\"]\n"
	dir := project(t, invalid)
	out, errOut, code := runIn(dir, "start", "H.7")
	if out != "" || errOut != "H.7: needs unknown id \"T.8\"\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if got := roadmapOf(t, dir); got != invalid {
		t.Fatalf("file changed:\n%s", got)
	}
}

// Tasks written as inline tables have no lines of their own to edit: the write is refused, not re-encoded.
func TestWritesRefusedWhenTheTaskHasNoLinesOfItsOwn(t *testing.T) {
	inline := "[[group]]\nname = \"A\"\ntask = [ { id = \"A.1\", title = \"x\", status = \"open\" } ]\n"
	dir := project(t, inline)
	out, errOut, code := runIn(dir, "start", "A.1")
	if out != "" || errOut != "docs/roadmap.toml: cannot edit A.1: task not found\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	if got := roadmapOf(t, dir); got != inline {
		t.Fatalf("file changed:\n%s", got)
	}
}

func TestWriteCommandsNeedOneID(t *testing.T) {
	for _, args := range [][]string{{"start"}, {"stop", "A.1", "A.2"}, {"show"}, {"done", "A.1", "--bogus"}} {
		out, errOut, code := runIn(project(t, handKept), args...)
		if out != "" || errOut == "" || code != 2 {
			t.Errorf("%v: got %q %q %d", args, out, errOut, code)
		}
	}
}

// The slug spells umlauts out and stops at a word boundary within 40 characters.
func TestStartBranchSlugOfALongTitle(t *testing.T) {
	dir := project(t, "[[group]]\nname = \"B\"\n[[group.task]]\nid = \"B.1\"\ntitle = \"Größere Übersicht über alle Beete und Ernten im ganzen Garten\"\nstatus = \"open\"\n")
	out, errOut, code := runIn(dir, "start", "B.1")
	if out != "B.1-groessere-uebersicht-ueber-alle-beete\n" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// show reads any roadmap source; the issue source cannot be written to before #24.
func TestShowAndWritesOnTheIssueSource(t *testing.T) {
	dir, h := github(t, "https://github.com/acme/garden.git", garden...)
	out, errOut, code := runEnv(h.env(), dir, "show", "#5")
	want := "#5  Comment on a harvest\nstatus:     open, waiting\ngroup:      Social\nneeds:      #4 (running)\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("show: got %q %q %d", out, errOut, code)
	}
	out, errOut, code = runEnv(h.env(), dir, "start", "#2")
	if out != "" || errOut != "this roadmap source cannot be changed by plandeck start yet\n" || code != 1 {
		t.Fatalf("start: got %q %q %d", out, errOut, code)
	}
}
