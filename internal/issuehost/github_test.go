package issuehost

import (
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

// reply is one recorded answer of a command: its stdout and how it exited.
type reply struct {
	file   string // recorded stdout in the recorder's testdata folder, "" for none
	body   string // stdout written by hand, when there is no file
	code   int    // exit code; 0 = success
	stderr string
	err    error // returned as is instead of an exit, e.g. a missing command
}

// recorder is a fake command runner: it answers with the recorded replies in order and records the calls.
type recorder struct {
	t       *testing.T
	dir     string // testdata folder of the recorded files
	replies []reply
	calls   [][]string
}

func (r *recorder) run(name string, args ...string) ([]byte, error) {
	r.t.Helper()
	r.calls = append(r.calls, append([]string{name}, args...))
	if len(r.replies) == 0 {
		r.t.Fatalf("unexpected call %q", append([]string{name}, args...))
	}
	rp := r.replies[0]
	r.replies = r.replies[1:]
	if rp.err != nil {
		return nil, rp.err
	}
	out := []byte(rp.body)
	if rp.file != "" {
		data, err := os.ReadFile(r.dir + "/" + rp.file)
		if err != nil {
			r.t.Fatal(err)
		}
		out = data
	}
	if rp.code != 0 {
		return out, &ExitError{Code: rp.code, Stderr: rp.stderr}
	}
	return out, nil
}

func github(t *testing.T, replies ...reply) (*GitHub, *recorder) {
	rec := &recorder{t: t, dir: "testdata/github", replies: replies}
	return NewGitHub("Lorenzo-Se", "plandeck", rec.run), rec
}

// arg returns the value of the -f or -F field key in a recorded gh call, "" when the call has none.
func arg(call []string, key string) string {
	for i := 0; i+1 < len(call); i++ {
		if (call[i] == "-f" || call[i] == "-F") && strings.HasPrefix(call[i+1], key+"=") {
			return strings.TrimPrefix(call[i+1], key+"=")
		}
	}
	return ""
}

func numbers(issues []Issue) []int {
	var n []int
	for _, i := range issues {
		n = append(n, i.Number)
	}
	return n
}

func byNumber(issues []Issue, n int) Issue {
	for _, i := range issues {
		if i.Number == n {
			return i
		}
	}
	return Issue{}
}

var longAgo = time.Date(2026, 9, 19, 0, 0, 0, 0, time.UTC)

func TestGitHubIssuesOpenAndRecentlyClosed(t *testing.T) {
	gh, rec := github(t, reply{file: "open.json"}, reply{file: "closed.json"})
	issues, err := gh.Issues(longAgo)
	if err != nil {
		t.Fatal(err)
	}
	want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28}
	if got := numbers(issues); !reflect.DeepEqual(got, want) {
		t.Fatalf("numbers %v", got)
	}
	got := byNumber(issues, 17)
	if got.Title != "GitHub read for next and check" || got.State != Open ||
		got.URL != "https://github.com/Lorenzo-Se/plandeck/issues/17" ||
		!reflect.DeepEqual(got.Labels, []string{"ready-for-agent", "running", "group:Issue source", "needs:#15"}) ||
		!strings.HasPrefix(got.Body, "## What to build") || !got.ClosedAt.IsZero() {
		t.Fatalf("#17 = %+v", got)
	}
	dropped := byNumber(issues, 7)
	if dropped.State != Dropped || dropped.Reason != "not planned" ||
		!dropped.ClosedAt.Equal(time.Date(2026, 12, 18, 21, 56, 44, 0, time.UTC)) {
		t.Fatalf("#7 = %+v", dropped)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("calls %q", rec.calls)
	}
	for _, c := range rec.calls {
		if !reflect.DeepEqual(c[:3], []string{"gh", "api", "graphql"}) || arg(c, "owner") != "Lorenzo-Se" || arg(c, "name") != "plandeck" {
			t.Fatalf("call %q", c)
		}
	}
	open, closed := rec.calls[0], rec.calls[1]
	if !strings.Contains(arg(open, "query"), "states:OPEN") || arg(open, "since") != "" {
		t.Fatalf("open call %q", open)
	}
	if !strings.Contains(arg(closed, "query"), "states:CLOSED") || arg(closed, "since") != "2026-09-19T00:00:00Z" {
		t.Fatalf("closed call %q", closed)
	}
}

func TestGitHubIssuesReadsEveryPage(t *testing.T) {
	gh, rec := github(t, reply{file: "open-page1.json"}, reply{file: "open-page2.json"}, reply{file: "closed.json"})
	issues, err := gh.Issues(longAgo)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 28 {
		t.Fatalf("numbers %v", numbers(issues))
	}
	if arg(rec.calls[0], "cursor") != "" || arg(rec.calls[1], "cursor") != "Y3Vyc29yOnYyOpK0MjAyNi0xMi0xOFQyMTo1NTo0OVrPAAAAAaeHjcY=" {
		t.Fatalf("calls %q", rec.calls)
	}
}

func TestGitHubIssuesKeepsOnlyThoseClosedInTheWindow(t *testing.T) {
	// The recorded issues #7 to #14 were closed between 21:56:44 and 21:57:03; GitHub filters by update time.
	gh, _ := github(t, reply{file: "open.json"}, reply{file: "closed.json"})
	issues, err := gh.Issues(time.Date(2026, 12, 18, 21, 56, 50, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(issues); !reflect.DeepEqual(got[:8], []int{1, 2, 3, 4, 5, 6, 9, 10}) {
		t.Fatalf("numbers %v", got)
	}
}

func TestGitHubLookupLeavesOutWhatIsNoIssue(t *testing.T) {
	// #999 does not exist; a pull request number answers the same way.
	gh, rec := github(t, reply{file: "lookup.json", code: 1, stderr: "gh: Could not resolve to an Issue with the number of 999.\n"})
	issues, err := gh.Lookup([]int{2, 7, 999})
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(issues); !reflect.DeepEqual(got, []int{2, 7}) {
		t.Fatalf("numbers %v", got)
	}
	if i := byNumber(issues, 7); i.State != Dropped || i.Title != "Roadmap source seam and GitHub read" {
		t.Fatalf("#7 = %+v", i)
	}
	q := arg(rec.calls[0], "query")
	for _, alias := range []string{"i2:issue(number:2)", "i7:issue(number:7)", "i999:issue(number:999)"} {
		if !strings.Contains(q, alias) {
			t.Fatalf("query %q lacks %s", q, alias)
		}
	}
}

func TestGitHubLookupAsksInBatches(t *testing.T) {
	var many []int
	for n := 1; n <= 60; n++ {
		many = append(many, n)
	}
	gh, rec := github(t, reply{file: "lookup.json", code: 1}, reply{file: "lookup.json", code: 1})
	if _, err := gh.Lookup(many); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 2 || !strings.Contains(arg(rec.calls[1], "query"), "i51:issue(number:51)") {
		t.Fatalf("calls %q", rec.calls)
	}
}

func TestGitHubErrors(t *testing.T) {
	notFound := fmt.Errorf(`exec: "gh": %w`, exec.ErrNotFound)
	for _, tc := range []struct {
		name  string
		reply reply
		want  string
	}{
		{"gh missing", reply{err: notFound}, "gh not installed: install the GitHub CLI from https://cli.github.com and run gh auth login"},
		{"not logged in", reply{code: 4, stderr: "To get started with GitHub CLI, please run:  gh auth login\nAlternatively, populate the GH_TOKEN environment variable with a GitHub API authentication token.\n"},
			"gh not logged in: run gh auth login"},
		{"no network", reply{code: 1, stderr: "error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com\n"},
			"gh api graphql failed: error connecting to api.github.com"},
		{"unknown repository", reply{file: "norepo.json", code: 1, stderr: "gh: Could not resolve to a Repository with the name 'Lorenzo-Se/no-such-repo-xyz'.\n"},
			"GitHub repository Lorenzo-Se/plandeck not found, or gh has no access to it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gh, _ := github(t, tc.reply)
			_, err := gh.Issues(longAgo)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v", err)
			}
			gh, _ = github(t, tc.reply)
			if _, err := gh.Lookup([]int{1}); err == nil || err.Error() != tc.want {
				t.Fatalf("lookup got %v", err)
			}
		})
	}
}

func TestGitHubParentsFromSubIssues(t *testing.T) {
	gh, rec := github(t, reply{file: "open.json"}, reply{file: "closed.json"})
	issues, err := gh.Issues(longAgo)
	if err != nil {
		t.Fatal(err)
	}
	if i := byNumber(issues, 18); i.Parent != 6 || i.OutsideParent != "" {
		t.Fatalf("#18 = %+v", i)
	}
	if i := byNumber(issues, 6); i.Parent != 0 || i.OutsideParent != "" {
		t.Fatalf("#6 = %+v", i)
	}
	for _, c := range rec.calls {
		if !strings.Contains(arg(c, "query"), "parent{number repository{nameWithOwner}}") {
			t.Fatalf("query %q asks for no parent", arg(c, "query"))
		}
	}
}

func TestGitHubParentInAnotherRepositoryIsOutside(t *testing.T) {
	gh, _ := github(t, reply{file: "lookup-parents.json"})
	issues, err := gh.Lookup([]int{30, 31})
	if err != nil {
		t.Fatal(err)
	}
	if i := byNumber(issues, 30); i.Parent != 0 || i.OutsideParent != "octo/elsewhere#12" {
		t.Fatalf("#30 = %+v", i)
	}
	// Repository names on GitHub are case-insensitive.
	if i := byNumber(issues, 31); i.Parent != 30 || i.OutsideParent != "" {
		t.Fatalf("#31 = %+v", i)
	}
}
