package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withStdin runs f while --body-file - reads input.
func withStdin(t *testing.T, input string, f func()) {
	t.Helper()
	saved := stdin
	stdin = strings.NewReader(input)
	defer func() { stdin = saved }()
	f()
}

// endOfAccounts is the last line of the group Accounts in handKept; a new task of that group follows it.
const endOfAccounts = "part_of = \"A.2\"\n"

func TestAddAppendsTheTaskToTheEndOfItsGroup(t *testing.T) {
	changed(t, "A.4 added\n", endOfAccounts,
		endOfAccounts+"\n[[group.task]]\nid = \"A.4\"\ntitle = \"Password reset\"\nstatus = \"open\"\n",
		"add", "Password reset", "--id", "A.4", "--group", "Accounts")
}

// endOfFile is the last line of handKept.
const endOfFile = "after = [\"A.1\"]\n"

func TestAddCreatesAnUnknownGroupAtTheEnd(t *testing.T) {
	changed(t, "P.1 added, new group Payments\n", endOfFile,
		endOfFile+"\n[[group]]\nname = \"Payments\"\n\n[[group.task]]\nid = \"P.1\"\ntitle = \"Pay for seeds\"\nstatus = \"open\"\n",
		"add", "Pay for seeds", "--id", "P.1", "--group", "Payments")
}

func TestAddWithEveryFieldAndABodyFromStdin(t *testing.T) {
	withStdin(t, "Mail a link.\r\nIt expires after \"one\" day.\r\n\r\n", func() {
		changed(t, "A.4 added\n", endOfAccounts,
			endOfAccounts+"\n[[group.task]]\nid = \"A.4\"\ntitle = \"Password \\\"reset\\\"\"\nstatus = \"open\"\n"+
				"needs = [\"A.1\", \"A.2\"]\nafter = [\"H.1\"]\npart_of = \"A.2\"\n"+
				"note = \"\"\"\nMail a link.\nIt expires after \"one\" day.\n\"\"\"\n",
			"add", `Password "reset"`, "--id", "A.4", "--group", "Accounts", "--needs", "A.1,A.2", "--after", "H.1",
			"--part-of", "A.2", "--body-file", "-")
	})
}

func TestAddReadsTheBodyFromAFile(t *testing.T) {
	dir := project(t, handKept)
	if err := os.WriteFile(filepath.Join(dir, "body.md"), []byte("One line.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runIn(filepath.Join(dir, "docs"), "add", "Reset", "--id", "A.4", "--group", "Accounts", "--body-file", "../body.md")
	if out != "A.4 added\n" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	want := replaced(t, endOfAccounts, endOfAccounts+"\n[[group.task]]\nid = \"A.4\"\ntitle = \"Reset\"\nstatus = \"open\"\nnote = \"One line.\"\n")
	if got := roadmapOf(t, dir); got != want {
		t.Fatalf("file:\n%s", got)
	}
}

// A task added without a group goes to the group "Ungrouped", as in the issue source.
func TestAddWithoutAGroup(t *testing.T) {
	changed(t, "X.1 added, new group Ungrouped\n", endOfFile,
		endOfFile+"\n[[group]]\nname = \"Ungrouped\"\n\n[[group.task]]\nid = \"X.1\"\ntitle = \"Loose end\"\nstatus = \"open\"\n",
		"add", "Loose end", "--id", "X.1")
}

func TestAddRefusals(t *testing.T) {
	refused(t, "A.2 already exists\n", "add", "Again", "--id", "A.2", "--group", "Accounts")
	refused(t, "A.4: needs unknown id \"Z.1\"\n", "add", "Reset", "--id", "A.4", "--needs", "Z.1")
	refused(t, "A.4: part_of unknown id \"Z.1\"\n", "add", "Reset", "--id", "A.4", "--part-of", "Z.1")
	refused(t, "A.4: lists A.1 twice\n", "add", "Reset", "--id", "A.4", "--needs", "A.1", "--after", "A.1")
}

func TestAddNeedsAnIDAndATitle(t *testing.T) {
	for _, args := range [][]string{{"add", "Reset"}, {"add", "--id", "A.4"}, {"add", "a", "b", "--id", "A.4"}} {
		dir := project(t, handKept)
		out, errOut, code := runIn(dir, args...)
		if out != "" || !strings.Contains(errOut, "usage: plandeck add") || code != 2 {
			t.Errorf("%v: got %q %q %d", args, out, errOut, code)
		}
		if got := roadmapOf(t, dir); got != handKept {
			t.Errorf("%v: file changed", args)
		}
	}
}

func TestAddPrintsJSONOnRequest(t *testing.T) {
	out, errOut, code := runIn(project(t, handKept), "add", "Pay", "--id", "P.1", "--group", "Payments", "--json")
	want := `{"id":"P.1","title":"Pay","status":"open","newGroup":"Payments"}` + "\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// New lines in a file saved on Windows use its CRLF line endings, inside a multi-line note too.
func TestAddKeepsCRLFLineEndings(t *testing.T) {
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	dir := project(t, crlf(handKept))
	withStdin(t, "first\nsecond\n", func() {
		if out, errOut, code := runIn(dir, "add", "Pay", "--id", "P.1", "--group", "Payments", "--body-file", "-"); code != 0 {
			t.Fatalf("got %q %q %d", out, errOut, code)
		}
	})
	want := handKept + "\n[[group]]\nname = \"Payments\"\n\n[[group.task]]\nid = \"P.1\"\ntitle = \"Pay\"\nstatus = \"open\"\nnote = \"\"\"\nfirst\nsecond\n\"\"\"\n"
	if got := roadmapOf(t, dir); got != crlf(want) {
		t.Fatalf("file:\n%q", got)
	}
}
