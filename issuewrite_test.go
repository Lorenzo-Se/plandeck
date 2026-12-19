package main

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Lorenzo-Se/plandeck/internal/issuehost"
)

// gardenHost returns a GitHub project holding garden and its fake host.
func gardenHost(t *testing.T, issues ...issuehost.Issue) (string, *hosts, *issuehost.Fake) {
	t.Helper()
	if issues == nil {
		issues = garden
	}
	dir, h := github(t, "https://github.com/acme/garden.git", issues...)
	return dir, h, h.byRepo["acme/garden"]
}

// wrote checks what the fake host was asked to write, in order.
func wrote(t *testing.T, f *issuehost.Fake, want ...string) {
	t.Helper()
	if got := f.Writes(); !reflect.DeepEqual(got, want) {
		t.Fatalf("writes %q, want %q", got, want)
	}
}

func TestStartOnGitHubSetsRunning(t *testing.T) {
	dir, h, f := gardenHost(t)
	out, errOut, code := runEnv(h.env(), dir, "start", "2")
	if out != "2-post-a-harvest\n" || errOut != "" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
	wrote(t, f, `add labels #2 "running"`)
	if out, _, _ := runEnv(h.env(), dir, "next"); out != "#3  Password reset\n#8  Delete the account\n#11  Store the profiles\n#6  Fix the footer\n" {
		t.Fatalf("next after start: %q", out)
	}
}

// runOK runs a command that must succeed with want on stdout.
func runOK(t *testing.T, h *hosts, dir, want string, args ...string) {
	t.Helper()
	out, errOut, code := runEnv(h.env(), dir, args...)
	if out != want || errOut != "" || code != 0 {
		t.Fatalf("%q: got %q %q %d", args, out, errOut, code)
	}
}

// runRefused runs a write that must be refused with want on stderr, exit 1 and no write on the host.
func runRefused(t *testing.T, h *hosts, f *issuehost.Fake, dir, want string, args ...string) {
	t.Helper()
	before := f.Writes()
	out, errOut, code := runEnv(h.env(), dir, args...)
	if out != "" || errOut != want || code != 1 {
		t.Fatalf("%q: got %q %q %d", args, out, errOut, code)
	}
	if got := f.Writes(); !reflect.DeepEqual(got, before) {
		t.Fatalf("%q: wrote %q", args, got[len(before):])
	}
}

func TestStateCommandsOnGitHub(t *testing.T) {
	dir, h, f := gardenHost(t)
	runOK(t, h, dir, "#4 stopped\n", "stop", "#4")
	runOK(t, h, dir, "#2 done\n", "done", "2", "--comment", "posts work")
	runOK(t, h, dir, "#6 done\n", "done", "6")
	runOK(t, h, dir, "#8 dropped\n", "drop", "8", "--reason", "accounts stay")
	runOK(t, h, dir, "#3 dropped\n", "drop", "3")
	runOK(t, h, dir, "#2 reopened\n", "reopen", "2")
	wrote(t, f,
		`remove labels #4 "running"`,
		`comment #2 "posts work"`,
		`close #2 as done`,
		`close #6 as done`,
		`comment #8 "accounts stay"`,
		`close #8 as not planned`,
		`close #3 as not planned`,
		`reopen #2`,
	)
	runOK(t, h, dir, "#2  Post a harvest\n#4  Profile page\n#11  Store the profiles\n", "next")
}

func TestStateCommandsOnGitHubRefuseWithoutWriting(t *testing.T) {
	dir, h, f := gardenHost(t)
	runRefused(t, h, f, dir, "#5: running but needs #4, which is not done\n", "start", "5")
	runRefused(t, h, f, dir, "#1 is done (reopen it first)\n", "start", "1")
	runRefused(t, h, f, dir, "#2 is not running\n", "stop", "2")
	runRefused(t, h, f, dir, "#1 is already done\n", "done", "#1")
	runRefused(t, h, f, dir, "#2 is not done\n", "reopen", "2")
	runRefused(t, h, f, dir, "unknown task \"#77\"\n", "start", "77")
	// #4 is needed by the open #5.
	runRefused(t, h, f, dir, "#5: needs #4, which was closed as not planned\n", "drop", "4")
	wrote(t, f)
}

// add lets the host number the task; labels are created when first needed.
func TestAddOnGitHub(t *testing.T) {
	dir, h, f := gardenHost(t)
	runOK(t, h, dir, "#12 added\n", "add", "Seed swap", "--group", "Social", "--needs", "2", "--after", "#1")
	runOK(t, h, dir, "#13 added, new group Payments\n", "add", "Pay for seeds", "--group", "Payments", "--needs", "2")
	withStdin(t, "Mail a link.\r\nIt expires.\r\n", func() {
		runOK(t, h, dir, `{"id":"#14","title":"Magic link","status":"open"}`+"\n", "add", "Magic link", "--body-file", "-", "--json")
	})
	wrote(t, f,
		`create label "needs:#2"`,
		`create #12 "Seed swap" labels "group:Social" "needs:#2" "after:#1"`,
		`create label "group:Payments"`,
		`create #13 "Pay for seeds" labels "group:Payments" "needs:#2"`,
		`create #14 "Magic link" body "Mail a link.\nIt expires.\n"`,
	)
	runOK(t, h, dir, "#14  Magic link\nstatus:     open, ready\ngroup:      Ungrouped\nnote:       Mail a link. It expires. https://example.com/issues/14\n", "show", "14")
}

func TestAddOnGitHubRefuses(t *testing.T) {
	dir, h, f := gardenHost(t)
	runRefused(t, h, f, dir, "(new): needs unknown id \"#99\"\n", "add", "Badges", "--needs", "99")
	out, errOut, code := runEnv(h.env(), dir, "add", "Badges", "--id", "12")
	if out != "" || errOut != "plandeck add: --id does not go with the issue source, which numbers new tasks itself\n"+
		"usage: plandeck add \"<title>\" [--id <id>] [flags]\n" || code != 2 {
		t.Fatalf("--id: got %q %q %d", out, errOut, code)
	}
	wrote(t, f)
}

func TestEditOnGitHub(t *testing.T) {
	dir, h, f := gardenHost(t)
	withStdin(t, "Send a mail.\n", func() {
		runOK(t, h, dir, "#3 edited\n", "edit", "3", "--title", "Reset the password", "--body-file", "-")
	})
	runOK(t, h, dir, "#3 edited\n", "edit", "3", "--group", "Social", "--needs", "2", "--after", "4", "--remove-needs", "1")
	runOK(t, h, dir, "#6 edited, new group Bugs\n", "edit", "#6", "--group", "Bugs")
	runOK(t, h, dir, "#3 edited, new group Ungrouped\n", "edit", "3", "--group", "Ungrouped")
	runOK(t, h, dir, "#5 edited\n", "edit", "5", "--group", "Social")
	wrote(t, f,
		`edit #3 title "Reset the password" body "Send a mail."`,
		`remove labels #3 "group:Accounts" "needs:#1"`,
		`create label "needs:#2"`,
		`create label "after:#4"`,
		`add labels #3 "group:Social" "needs:#2" "after:#4"`,
		`create label "group:Bugs"`,
		`add labels #6 "group:Bugs"`,
		`remove labels #3 "group:Social"`,
	)
	runOK(t, h, dir, "#3  Reset the password\nstatus:     open, waiting\ngroup:      Ungrouped\nneeds:      #2 (ready)\nafter:      #4 (running)\nnote:       Send a mail.\n", "show", "3")
}

func TestEditOnGitHubRefuses(t *testing.T) {
	dir, h, f := gardenHost(t)
	runRefused(t, h, f, dir, "#1 is done (reopen it first)\n", "edit", "1", "--title", "x")
	runRefused(t, h, f, dir, "#3 does not need #2\n", "edit", "3", "--remove-needs", "2")
	runRefused(t, h, f, dir, "#4: running but needs #5, which is not done\ncycle: #5 -> #4 -> #5\n", "edit", "4", "--needs", "5")
	wrote(t, f)
}

func sub(i issuehost.Issue, parent int) issuehost.Issue {
	i.Parent = parent
	return i
}

// Parents are sub-issue links: add sets one in the same call that creates the issue.
func TestPartOfOnGitHub(t *testing.T) {
	dir, h, f := gardenHost(t)
	runOK(t, h, dir, "#12 added\n", "add", "Seed packs", "--part-of", "2", "--group", "Social")
	runOK(t, h, dir, "#3 edited\n", "edit", "3", "--part-of", "2")
	runOK(t, h, dir, "#3 edited\n", "edit", "3", "--part-of", "#4")
	runOK(t, h, dir, "#3 edited\n", "edit", "3", "--part-of", "none")
	wrote(t, f,
		`create #12 "Seed packs" labels "group:Social" parent #2`,
		`set parent #3 #2`,
		`set parent #3 #4`,
		`remove parent #3`,
	)
	runOK(t, h, dir, "#12  Seed packs\nstatus:     open, ready\ngroup:      Social\npart of:    #2 (ready)\nnote:       https://example.com/issues/12\n", "show", "12")
}

func TestPartOfOnGitHubRefuses(t *testing.T) {
	outside := open(12, "Share recipes", "group:Social")
	outside.OutsideParent = "acme/recipes#4"
	dir, h, f := gardenHost(t, append(append([]issuehost.Issue{}, garden...), outside)...)
	runRefused(t, h, f, dir, "#3 has no parent\n", "edit", "3", "--part-of", "none")
	runRefused(t, h, f, dir, "#12 has no parent\n", "edit", "12", "--part-of", "none")
	// A parent in another repository is not replaced without a word (review L3).
	runRefused(t, h, f, dir, "#12 is part of acme/recipes#4 (outside this project)\n", "edit", "12", "--part-of", "2")
	runRefused(t, h, f, dir, "#3: part of #9, which was closed as not planned\n", "edit", "3", "--part-of", "9")
	runRefused(t, h, f, dir, "#3: part_of unknown id \"#77\"\n", "edit", "3", "--part-of", "77") // no issue
	runRefused(t, h, f, dir, "#3: part_of unknown id \"acme/recipes#4\"\n", "edit", "3", "--part-of", "acme/recipes#4")
	runRefused(t, h, f, dir, "(new): part_of unknown id \"#77\"\n", "add", "x", "--part-of", "77")
	wrote(t, f)
}

// GitHub allows 8 levels of sub-issues and 100 sub-issues per parent.
func TestGitHubParentLimits(t *testing.T) {
	issues := []issuehost.Issue{open(1, "Top")}
	for n := 2; n <= 9; n++ {
		issues = append(issues, sub(open(n, "Level"), n-1)) // #9 is at level 8
	}
	issues = append(issues, open(10, "Loose"), sub(open(11, "Below loose"), 10))
	for n := 20; n < 119; n++ { // with #2, #1 has 100 children
		issues = append(issues, sub(open(n, "Child"), 1))
	}
	dir, h, f := gardenHost(t, issues...)
	runRefused(t, h, f, dir, "GitHub allows 8 levels: (new) would be at level 9\n", "add", "x", "--part-of", "9")
	runRefused(t, h, f, dir, "GitHub allows 8 levels: #11 would be at level 9\n", "edit", "10", "--part-of", "8")
	runRefused(t, h, f, dir, "GitHub allows 100 children per parent: #1 would have 101\n", "edit", "10", "--part-of", "1")
	runRefused(t, h, f, dir, "GitHub allows 100 children per parent: #1 would have 101\n", "add", "x", "--part-of", "1")
	runOK(t, h, dir, "#10 edited\n", "edit", "10", "--part-of", "7")
	runOK(t, h, dir, "#20 edited\n", "edit", "20", "--part-of", "1", "--title", "Child 20") // stays one of the 100
	wrote(t, f, `set parent #10 #7`, `edit #20 title "Child 20"`)
}

// The parent rules come from the host: on a host that allows one level, a Parent cannot have one.
func TestOneLevelParentRule(t *testing.T) {
	dir, h, f := gardenHost(t, open(6, "Spec"), sub(open(7, "Ticket"), 6), open(8, "Other"), sub(open(9, "Below other"), 8))
	f.SetRules(issuehost.ParentRules{Host: "GitLab", Levels: 1})
	runRefused(t, h, f, dir, "GitLab allows one level: (new) would be part of #7, which is part of #6\n", "add", "x", "--part-of", "7")
	runRefused(t, h, f, dir, "GitLab allows one level: #9 would be part of #8, which is part of #6\n", "edit", "8", "--part-of", "6")
	runOK(t, h, dir, "#10 added\n", "add", "x", "--part-of", "6")
}

// reopen brings back a Dropped task, also one closed long ago, and fixes the problems its drop caused.
func TestReopenOnGitHub(t *testing.T) {
	issues := append(append([]issuehost.Issue{}, garden...),
		open(12, "Badges", "group:Social", "needs:#9"),
		closed(15, "Newsletter", "2026-12-10", "group:Social", "running"),
		dropped(16, "Old badges", "2025-01-01", "group:Social"),
	)
	dir, h, f := gardenHost(t, issues...)
	runRefused(t, h, f, dir, "#12: needs #9, which was closed as not planned\n", "start", "12")
	runOK(t, h, dir, "#9 reopened\n", "reopen", "9")
	runOK(t, h, dir, "#15 reopened\n", "reopen", "15")
	runOK(t, h, dir, "#16 reopened\n", "reopen", "16")
	wrote(t, f, `reopen #9`, `remove labels #15 "running"`, `reopen #15`, `reopen #16`)
	runOK(t, h, dir, "#2  Post a harvest\n#15  Newsletter\n#16  Old badges\n#3  Password reset\n#8  Delete the account\n#9  Login with a magic link\n#11  Store the profiles\n#6  Fix the footer\n", "next")
	runRefused(t, h, f, dir, "unknown task \"#77\"\n", "reopen", "77")
}

func TestWriteOnGitHubAsksRunningServeToReload(t *testing.T) {
	dir, h, f := gardenHost(t)
	requests := listenForReload(t, "github.com/acme/garden")
	runRefused(t, h, f, dir, "#5: running but needs #4, which is not done\n", "start", "5")
	runOK(t, h, dir, "#12 added\n", "add", "Seed swap")
	runOK(t, h, dir, "2-post-a-harvest\n", "start", "2")
	if got := requests(); !reflect.DeepEqual(got, []string{"github.com/acme/garden", "github.com/acme/garden"}) {
		t.Fatalf("reload requests %q", got)
	}
}

func TestWriteOnGitHubWhenTheHostFails(t *testing.T) {
	dir, h, f := gardenHost(t)
	f.Fail(errors.New("gh not logged in: run gh auth login"))
	out, errOut, code := runEnv(h.env(), dir, "start", "2")
	if out != "" || errOut != "gh not logged in: run gh auth login\n" || code != 1 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// A problem in the issues blocks only the writes that touch it without fixing it (review H1): here #12 needs
// the Dropped #9 and #13 is part of it.
func TestAnExistingProblemInTheIssuesBlocksOnlyTheWritesThatTouchIt(t *testing.T) {
	issues := append(append([]issuehost.Issue{}, garden...),
		open(12, "Badges", "group:Social", "needs:#9"),
		sub(open(13, "Badge icons", "group:Social"), 9),
	)
	dir, h, f := gardenHost(t, issues...)
	runRefused(t, h, f, dir, "#12: needs #9, which was closed as not planned\n", "start", "12")
	runRefused(t, h, f, dir, "#13: part of #9, which was closed as not planned\n", "edit", "13", "--title", "Icons")
	runOK(t, h, dir, "2-post-a-harvest\n", "start", "2")
	runOK(t, h, dir, "#12 edited\n", "edit", "12", "--remove-needs", "9")
	runOK(t, h, dir, "#13 edited\n", "edit", "13", "--part-of", "none")
	wrote(t, f, `add labels #2 "running"`, `remove labels #12 "needs:#9"`, `remove parent #13`)
	runOK(t, h, dir, "", "check")
}

// A task with a problem can be dropped: the problem leaves with it.
func TestDropATaskWithAProblem(t *testing.T) {
	issues := append(append([]issuehost.Issue{}, garden...), open(12, "Badges", "group:Social", "needs:#9"))
	dir, h, f := gardenHost(t, issues...)
	runOK(t, h, dir, "#12 dropped\n", "drop", "12")
	wrote(t, f, `close #12 as not planned`)
}

// show prints a task even while the issues have a problem elsewhere.
func TestShowWhileTheIssuesHaveAProblem(t *testing.T) {
	issues := append(append([]issuehost.Issue{}, garden...), open(12, "Badges", "group:Social", "needs:#9"))
	dir, h := github(t, "https://github.com/acme/garden.git", issues...)
	out, errOut, code := runEnv(h.env(), dir, "show", "5")
	if out != "#5  Comment on a harvest\nstatus:     open, waiting\ngroup:      Social\nneeds:      #4 (running)\n" ||
		errOut != "warning: the roadmap has problems:\n#12: needs #9, which was closed as not planned\n" || code != 0 {
		t.Fatalf("got %q %q %d", out, errOut, code)
	}
}

// drop is refused only for what the issues would show afterwards: closed tasks that built on the dropped one
// are history (review M2).
func TestDropATaskOnlyClosedTasksBuildOn(t *testing.T) {
	issues := []issuehost.Issue{
		open(6, "Spec"),
		sub(closed(7, "Ticket", "2026-12-01"), 6),
		closed(8, "Done before", "2026-12-02", "needs:#6"),
		open(9, "Still open", "after:#10"),
		open(10, "Later"),
	}
	dir, h, f := gardenHost(t, issues...)
	runOK(t, h, dir, "#6 dropped\n", "drop", "6")
	runRefused(t, h, f, dir, "#9: after #10, which was closed as not planned\n", "drop", "10")
	wrote(t, f, `close #6 as not planned`)
}

// A write may name an issue closed long ago, outside the window Load reads (review M1).
func TestWritesNameAnIssueClosedLongAgo(t *testing.T) {
	issues := append(append([]issuehost.Issue{}, garden...),
		closed(12, "Old spec", "2025-02-01"), dropped(13, "Old idea", "2025-02-01"))
	dir, h, f := gardenHost(t, issues...)
	runOK(t, h, dir, "#14 added\n", "add", "Follow-up", "--needs", "12")
	runOK(t, h, dir, "#2 edited\n", "edit", "2", "--part-of", "12")
	runRefused(t, h, f, dir, "#3: needs #13, which was closed as not planned\n", "edit", "3", "--needs", "13")
	runRefused(t, h, f, dir, "#12 is done (reopen it first)\n", "edit", "12", "--title", "x")
	wrote(t, f, `create label "needs:#12"`, `create #14 "Follow-up" labels "needs:#12"`, `set parent #2 #12`)
	runOK(t, h, dir, "", "check")
}

// The parent limits count what the host holds, also the issues Load does not read (review M3).
func TestParentLimitsCountWhatTheHostHolds(t *testing.T) {
	issues := []issuehost.Issue{open(1, "Top"), open(2, "Loose"), open(3, "Other top"), sub(open(4, "Below other"), 3)}
	for n := 100; n < 200; n++ { // #1 has 100 children, closed long ago
		issues = append(issues, sub(closed(n, "Old child", "2025-01-01"), 1))
	}
	for n, parent := 30, 2; n < 37; n, parent = n+1, n { // seven levels below #2, closed long ago: #36 at level 7
		issues = append(issues, sub(closed(n, "Old level", "2025-01-01"), parent))
	}
	for n, parent := 60, 0; n < 68; n, parent = n+1, n { // #60 to #67, closed long ago: #67 at level 7
		issues = append(issues, sub(closed(n, "Old tree", "2025-01-01"), parent))
	}
	issues = append(issues, sub(closed(68, "Recent leaf", "2026-12-01"), 67)) // at level 8
	dir, h, f := gardenHost(t, issues...)
	runRefused(t, h, f, dir, "GitHub allows 100 children per parent: #1 would have 101\n", "edit", "2", "--part-of", "1")
	runRefused(t, h, f, dir, "GitHub allows 8 levels: #36 would be at level 9\n", "edit", "2", "--part-of", "4")
	runRefused(t, h, f, dir, "GitHub allows 8 levels: (new) would be at level 9\n", "add", "x", "--part-of", "68")
	runOK(t, h, dir, "#2 edited\n", "edit", "2", "--part-of", "3")
	wrote(t, f, `set parent #2 #3`)
}

// A host that fails part of the way through a write leaves what was done before; the error says what that
// was (review L4). The riskiest step, the parent, comes first.
func TestAWriteThatFailsPartOfTheWaySaysWhatWasDone(t *testing.T) {
	dir, h, f := gardenHost(t)
	timeout := errors.New("gh api graphql failed: timeout")
	f.FailAfter(2, timeout)
	out, errOut, code := runEnv(h.env(), dir, "edit", "3", "--title", "Reset", "--part-of", "2", "--needs", "2", "--remove-needs", "1")
	if out != "" || errOut != "gh api graphql failed: timeout\n"+
		"#3: before the failure plandeck set its parent to #2 and took off the labels \"needs:#1\"\n" || code != 1 {
		t.Fatalf("edit: got %q %q %d", out, errOut, code)
	}
	wrote(t, f, `set parent #3 #2`, `remove labels #3 "needs:#1"`)

	dir, h, f = gardenHost(t)
	f.FailAfter(1, timeout)
	out, errOut, code = runEnv(h.env(), dir, "done", "2", "--comment", "posts work")
	if out != "" || errOut != "gh api graphql failed: timeout\n#2: before the failure plandeck posted the comment\n" || code != 1 {
		t.Fatalf("done: got %q %q %d", out, errOut, code)
	}
	wrote(t, f, `comment #2 "posts work"`)

	// A single step that fails says nothing more.
	dir, h, f = gardenHost(t)
	f.FailAfter(0, timeout)
	if _, errOut, code := runEnv(h.env(), dir, "start", "2"); errOut != "gh api graphql failed: timeout\n" || code != 1 {
		t.Fatalf("start: got %q %d", errOut, code)
	}
}

// reopen takes off a leftover running label before it reopens: if the reopen fails, the issue stays closed.
func TestReopenTakesOffRunningFirst(t *testing.T) {
	dir, h, f := gardenHost(t, append(append([]issuehost.Issue{}, garden...), closed(15, "Newsletter", "2026-12-10", "running"))...)
	runOK(t, h, dir, "#15 reopened\n", "reopen", "15")
	wrote(t, f, `remove labels #15 "running"`, `reopen #15`)
}
