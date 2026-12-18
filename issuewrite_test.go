package main

import (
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
	runRefused(t, h, f, dir, "#5: needs unknown id \"#4\"\n", "drop", "4")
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
		`create label "needs:#2"`,
		`create label "after:#4"`,
		`add labels #3 "group:Social" "needs:#2" "after:#4"`,
		`remove labels #3 "group:Accounts" "needs:#1"`,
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
