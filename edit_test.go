package main

import (
	"strings"
	"testing"
)

func TestEditChangesTheTitle(t *testing.T) {
	changed(t, "A.2 edited\n", `title = "Roles: gardener & admin!"`, `title = "Roles"`, "edit", "A.2", "--title", "Roles")
}

// The task's lines move to the end of the other group; the comment before that group stays where it is.
func TestEditMovesTheTaskToTheEndOfAnotherGroup(t *testing.T) {
	a3 := "[[group.task]]\nid = \"A.3\"\ntitle = \"Profile\"\nstatus = \"open\"\nneeds = [\"A.2\"]\npart_of = \"A.2\"\n"
	dir := project(t, handKept)
	out, errOut, code := runIn(dir, "edit", "A.3", "--group", "Harvest")
	if out != "A.3 edited\n" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	want := strings.Replace(handKept, a3+"\n", "", 1) + "\n" + a3
	if got := roadmapOf(t, dir); got != want {
		t.Fatalf("file:\n%s", got)
	}
	out, errOut, code = runIn(dir, "edit", "A.3", "--group", "Profiles")
	if out != "A.3 edited, new group Profiles\n" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	want = strings.Replace(handKept, a3+"\n", "", 1) + "\n[[group]]\nname = \"Profiles\"\n\n" + a3
	if got := roadmapOf(t, dir); got != want {
		t.Fatalf("file:\n%s", got)
	}
}

const noteOfA2 = "note = \"\"\"\nmulti-line note\nstatus = \"fake\"\n\"\"\"\n"

func TestEditReplacesOrRemovesTheBody(t *testing.T) {
	withStdin(t, "Admins approve gardeners.\n", func() {
		changed(t, "A.2 edited\n", noteOfA2, "note = \"Admins approve gardeners.\"\n", "edit", "A.2", "--body-file", "-")
	})
	withStdin(t, "", func() {
		changed(t, "A.2 edited\n", noteOfA2, "", "edit", "A.2", "--body-file", "-")
	})
	withStdin(t, "Show the name.\nAnd the garden.", func() {
		changed(t, "A.3 edited\n", "part_of = \"A.2\"\n", "part_of = \"A.2\"\nnote = \"\"\"\nShow the name.\nAnd the garden.\n\"\"\"\n",
			"edit", "A.3", "--body-file", "-")
	})
}

// A new key goes after the task's last line, or before its note, which may span lines.
func TestEditSetsOrRemovesTheParent(t *testing.T) {
	changed(t, "H.1 edited\n", endOfFile, endOfFile+"part_of = \"A.1\"\n", "edit", "H.1", "--part-of", "A.1")
	changed(t, "A.2 edited\n", noteOfA2, "part_of = \"A.1\"\n"+noteOfA2, "edit", "A.2", "--part-of", "A.1")
	changed(t, "A.3 edited\n", "part_of = \"A.2\"\n", "part_of = \"H.1\"\n", "edit", "A.3", "--part-of", "H.1")
	changed(t, "A.3 edited\n", "part_of = \"A.2\"\n", "", "edit", "A.3", "--part-of", "none")
}

func TestEditAddsAndRemovesSingleDependencies(t *testing.T) {
	// A list on several lines gets a line for the new id; the comment on the line before stays.
	changed(t, "A.2 edited\n", "  \"A.1\",  # login first\n]", "  \"A.1\",  # login first\n  \"H.1\",\n]", "edit", "A.2", "--needs", "H.1")
	// The last id takes its key with it.
	changed(t, "A.2 edited\n", "needs = [\n  \"A.1\",  # login first\n]\n", "", "edit", "A.2", "--remove-needs", "A.1")
	changed(t, "A.3 edited\n", `needs = ["A.2"]`, `needs = ["A.2", "A.1"]`, "edit", "A.3", "--needs", "A.1")
	changed(t, "A.3 edited\n", `needs = ["A.2"]`, `needs = ["A.1"]`, "edit", "A.3", "--needs", "A.1", "--remove-needs", "A.2")
	changed(t, "H.1 edited\n", `after = ["A.1"]`, `after = ["A.1", "A.2"]`, "edit", "H.1", "--after", "A.2")
	changed(t, "H.1 edited\n", "after = [\"A.1\"]\n", "", "edit", "H.1", "--remove-after", "A.1")
	changed(t, "A.3 edited\n", "part_of = \"A.2\"\n", "part_of = \"A.2\"\nafter = [\"H.1\"]\n", "edit", "A.3", "--after", "H.1")
}

func TestEditListsWithoutTrailingComma(t *testing.T) {
	const before = "[[group]]\nname = \"G\"\n\n" +
		"[[group.task]]\nid = \"a\"\ntitle = \"A\"\nstatus = \"done\"\n\n" +
		"[[group.task]]\nid = \"b\"\ntitle = \"B\"\nstatus = \"done\"\n\n" +
		"[[group.task]]\nid = \"c\"\ntitle = \"C\"\nstatus = \"open\"\n\n" +
		"[[group.task]]\nid = \"e\"\ntitle = \"E\"\nstatus = \"open\"\n\n" +
		"[[group.task]]\nid = \"d\"\ntitle = \"D\"\nstatus = \"open\"\nneeds = [\"a\", \"b\"]\nafter = [\n    \"c\",\n    \"e\"  # no comma\n]\n"
	dir := project(t, before)
	for _, args := range [][]string{
		{"edit", "d", "--remove-needs", "b"},
		{"edit", "d", "--after", "b"},
		{"edit", "d", "--remove-after", "c"},
	} {
		if out, errOut, code := runIn(dir, args...); out != "d edited\n" || code != 0 {
			t.Fatalf("%v: got %q %q %d", args, out, errOut, code)
		}
	}
	want := strings.Replace(before, "needs = [\"a\", \"b\"]\nafter = [\n    \"c\",\n    \"e\"  # no comma\n]\n",
		"needs = [\"a\"]\nafter = [\n    \"e\",  # no comma\n    \"b\",\n]\n", 1)
	if got := roadmapOf(t, dir); got != want {
		t.Fatalf("file:\n%s", got)
	}
}

func TestEditRefusals(t *testing.T) {
	refused(t, "A.1 is done (reopen it first)\n", "edit", "A.1", "--title", "Login")
	refused(t, "A.2 already needs A.1\n", "edit", "A.2", "--needs", "A.1")
	refused(t, "A.2 does not need H.1\n", "edit", "A.2", "--remove-needs", "H.1")
	refused(t, "H.1 is already after A.1\n", "edit", "H.1", "--after", "A.1")
	refused(t, "H.1 is not after A.2\n", "edit", "H.1", "--remove-after", "A.2")
	refused(t, "A.2 has no parent\n", "edit", "A.2", "--part-of", "none")
	refused(t, "H.1: running but needs A.2, which is not done\n", "edit", "H.1", "--needs", "A.2")
	refused(t, "parent cycle: A.2 -> A.3 -> A.2\n", "edit", "A.2", "--part-of", "A.3")
	refused(t, "A.3: part_of unknown id \"Z.1\"\n", "edit", "A.3", "--part-of", "Z.1")
	refused(t, "unknown task \"X.9\"\n", "edit", "X.9", "--title", "x")
}

func TestEditNeedsSomethingToChange(t *testing.T) {
	for _, args := range [][]string{{"edit", "A.2"}, {"edit", "--title", "x"}, {"edit", "A.2", "--id", "A.9"}} {
		dir := project(t, handKept)
		out, errOut, code := runIn(dir, args...)
		if out != "" || errOut == "" || code != 2 {
			t.Errorf("%v: got %q %q %d", args, out, errOut, code)
		}
		if got := roadmapOf(t, dir); got != handKept {
			t.Errorf("%v: file changed", args)
		}
	}
}

func TestEditPrintsJSONOnRequest(t *testing.T) {
	out, errOut, code := runIn(project(t, handKept), "edit", "H.1", "--title", "Posts", "--json")
	want := `{"id":"H.1","title":"Posts","status":"running"}` + "\n"
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}
